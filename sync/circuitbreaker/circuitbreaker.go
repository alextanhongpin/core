package circuitbreaker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type Status int

func (s Status) Int() int {
	return int(s)
}

func (s Status) String() string {
	return statusText[s]
}

func ParseStatus(status string) Status {
	for k, v := range statusText {
		if v == status {
			return k
		}
	}
	return Unknown
}

var statusText = map[Status]string{
	Unknown:    "unknown",
	Closed:     "closed",
	HalfOpen:   "half-open",
	Opened:     "opened",
	Disabled:   "disabled",
	ForcedOpen: "forced-open",
}

const (
	Unknown Status = iota
	Closed
	HalfOpen
	Opened
	Disabled
	ForcedOpen
)

var ErrOpened = errors.New("circuitbreaker: opened")

type Config struct {
	FailureThreshold int
	FailurePeriod    time.Duration
	SuccessThreshold int
	// SuccessPeriod is the longest gap between two half-open successes that
	// still count together. Each success restarts it.
	SuccessPeriod time.Duration
	OpenTimeout   time.Duration
	// HalfOpenMaxCalls bounds concurrent in-flight probes while half-open.
	// Extra callers get ErrOpened. Zero means unlimited; negative is invalid.
	HalfOpenMaxCalls int
	FailureCount     func(cause error) int
	SlowCallCount    func(duration time.Duration) int
}

func DefaultConfig() Config {
	return Config{
		FailureThreshold: 100,
		FailurePeriod:    time.Second,
		SuccessThreshold: 20,
		SuccessPeriod:    time.Second,
		OpenTimeout:      time.Minute,
		FailureCount: func(cause error) int {
			if errors.Is(cause, context.DeadlineExceeded) {
				return 2
			}
			return 0
		},
		SlowCallCount: func(duration time.Duration) int {
			if duration >= time.Minute {
				return 4
			}
			if duration >= 30*time.Second {
				return 2
			}
			if duration > time.Second {
				return 1
			}

			return 0
		},
	}
}

var _ circuitbreaker = (*CircuitBreaker)(nil)

// WithDefaults returns an effective copy. Zero thresholds and durations select
// defaults. Nil hooks select default weighting; use a zero-returning hook to
// disable extra weighting. Hook functions remain shared dependencies.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.FailureThreshold == 0 {
		c.FailureThreshold = d.FailureThreshold
	}
	if c.FailurePeriod == 0 {
		c.FailurePeriod = d.FailurePeriod
	}
	if c.SuccessThreshold == 0 {
		c.SuccessThreshold = d.SuccessThreshold
	}
	if c.SuccessPeriod == 0 {
		c.SuccessPeriod = d.SuccessPeriod
	}
	if c.OpenTimeout == 0 {
		c.OpenTimeout = d.OpenTimeout
	}
	if c.FailureCount == nil {
		c.FailureCount = d.FailureCount
	}
	if c.SlowCallCount == nil {
		c.SlowCallCount = d.SlowCallCount
	}
	return c
}

// Validate checks effective configuration without mutating it.
func (c Config) Validate() error {
	if c.FailureThreshold <= 0 || c.SuccessThreshold <= 0 {
		return fmt.Errorf("circuitbreaker: thresholds must be positive")
	}
	if c.FailurePeriod <= 0 || c.SuccessPeriod <= 0 || c.OpenTimeout <= 0 {
		return fmt.Errorf("circuitbreaker: durations must be positive")
	}
	if c.HalfOpenMaxCalls < 0 {
		return fmt.Errorf("circuitbreaker: HalfOpenMaxCalls must not be negative")
	}
	return nil
}

// CircuitBreaker is safe for concurrent calls. Its configuration is privately
// owned; callbacks remain shared and may execute concurrently. Construct with
// New; the zero value is not usable.
type CircuitBreaker struct {
	cfg           Config
	mu            sync.RWMutex
	counter       int
	counterExpiry time.Time
	inflight      int // admitted half-open probes not yet settled
	status        Status
	generation    uint64
	timeout       time.Time
}

// New defaults and validates a configuration copy without starting work.
func New(cfg Config) (*CircuitBreaker, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &CircuitBreaker{cfg: cfg, status: Closed}, nil
}

// MustNew is New for startup wiring that must panic on invalid configuration.
func MustNew(cfg Config) *CircuitBreaker {
	cb, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return cb
}

func (cb *CircuitBreaker) Do(fn func() error) error {
	cb.mu.Lock()
	status := cb.begin()
	generation := cb.generation
	if status == HalfOpen && cb.cfg.HalfOpenMaxCalls > 0 {
		if cb.inflight >= cb.cfg.HalfOpenMaxCalls {
			cb.mu.Unlock()
			return ErrOpened
		}
		cb.inflight++
	}
	cb.mu.Unlock()

	switch status {
	case Closed, HalfOpen:
		settled := false
		if status == HalfOpen && cb.cfg.HalfOpenMaxCalls > 0 {
			// Release the probe slot if fn panics.
			defer func() {
				if settled {
					return
				}
				cb.mu.Lock()
				if cb.generation == generation && cb.inflight > 0 {
					cb.inflight--
				}
				cb.mu.Unlock()
			}()
		}
		start := time.Now()
		err := fn()
		settled = true
		var neutral neutralError
		if errors.As(err, &neutral) {
			// Neither a success nor a failure: only release the probe slot.
			cb.mu.Lock()
			if cb.generation == generation && status == HalfOpen && cb.cfg.HalfOpenMaxCalls > 0 && cb.inflight > 0 {
				cb.inflight--
			}
			cb.mu.Unlock()
			return neutral.err
		}
		failureCount, successCount := 0, 0
		if err != nil {
			failureCount = 1
			if cb.cfg.FailureCount != nil {
				failureCount += cb.cfg.FailureCount(err)
			}
			if cb.cfg.SlowCallCount != nil {
				failureCount += cb.cfg.SlowCallCount(time.Since(start))
			}
		} else {
			successCount = 1
		}
		cb.mu.Lock()
		// Results admitted by an older state must not change the current state.
		if cb.generation == generation {
			if status == HalfOpen {
				if cb.cfg.HalfOpenMaxCalls > 0 && cb.inflight > 0 {
					cb.inflight--
				}
				cb.halfOpen(failureCount, successCount)
			} else if err != nil {
				cb.close(failureCount)
			}
		}
		cb.mu.Unlock()
		return err
	case Opened, ForcedOpen:
		return ErrOpened
	case Disabled:
		err := fn()
		var neutral neutralError
		if errors.As(err, &neutral) {
			return neutral.err
		}
		return err
	default:
		panic("unknown status")
	}
}

func (cb *CircuitBreaker) SetStatus(status Status) {
	cb.mu.Lock()
	cb.generation++
	cb.counter = 0
	cb.counterExpiry = time.Time{}
	cb.inflight = 0
	cb.status = status
	if status == Opened {
		cb.timeout = time.Now().Add(cb.cfg.OpenTimeout)
	}
	cb.mu.Unlock()
}

func (cb *CircuitBreaker) Status() Status {
	cb.mu.RLock()
	status := cb.status
	cb.mu.RUnlock()
	return status
}

func (cb *CircuitBreaker) begin() Status {
	if cb.status == Opened && !time.Now().Before(cb.timeout) {
		return cb.onHalfOpened()
	}

	return cb.status
}

func (cb *CircuitBreaker) onOpened() Status {
	cb.generation++
	cb.status = Opened
	cb.inflight = 0
	cb.timeout = time.Now().Add(cb.cfg.OpenTimeout)
	return Opened
}

func (cb *CircuitBreaker) onClosed() Status {
	cb.generation++
	cb.status = Closed
	cb.inflight = 0
	cb.counter = 0
	cb.counterExpiry = time.Time{}
	return Closed
}

func (cb *CircuitBreaker) onHalfOpened() Status {
	cb.generation++
	cb.status = HalfOpen
	cb.inflight = 0
	cb.counter = 0
	cb.counterExpiry = time.Time{}
	cb.timeout = time.Time{}
	return HalfOpen
}

func (cb *CircuitBreaker) halfOpen(failureCount, successCount int) Status {
	// If success.
	if failureCount == 0 {
		// Increment success counter.
		totalCount := cb.inc(successCount, cb.cfg.SuccessPeriod)
		// Extend the period. In a fixed window, few or slow probes could never
		// reach the threshold and the breaker would stay half-open forever.
		cb.counterExpiry = time.Now().Add(cb.cfg.SuccessPeriod)

		// If success count threshold reached.
		if totalCount >= cb.cfg.SuccessThreshold {
			return cb.onClosed()
		}

		return HalfOpen
	}

	return cb.onOpened()
}

func (cb *CircuitBreaker) close(failureCount int) Status {
	// Increment failure counter.
	totalCount := cb.inc(failureCount, cb.cfg.FailurePeriod)

	// If failure threshold exceeded
	if totalCount >= cb.cfg.FailureThreshold {
		return cb.onOpened()
	}

	return Closed
}

// inc adds count to a fixed window. The window expires ttl after its first
// event and is not extended by later events, unless the caller does so.
func (cb *CircuitBreaker) inc(count int, ttl time.Duration) int {
	now := time.Now()
	if !now.Before(cb.counterExpiry) {
		cb.counter = 0
		cb.counterExpiry = now.Add(ttl)
	}
	cb.counter += count
	return cb.counter
}

// Ignore marks err as saying nothing about the dependency, such as a validation
// error or a local rate-limit denial. When fn returns it, Do records neither a
// success nor a failure and returns err itself. Ignore(nil) is nil.
func Ignore(err error) error {
	if err == nil {
		return nil
	}
	return neutralError{err}
}

// ignoreCanceled ignores err if it was caused by the caller canceling ctx. An
// expired deadline is not ignored: it can mean the dependency is slow.
func ignoreCanceled(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) {
		return Ignore(err)
	}
	return err
}

// neutralError marks a call outcome that says nothing about the dependency,
// such as the caller canceling. Do records neither success nor failure for it
// and returns the wrapped error.
type neutralError struct{ err error }

func (e neutralError) Error() string { return e.err.Error() }
func (e neutralError) Unwrap() error { return e.err }
