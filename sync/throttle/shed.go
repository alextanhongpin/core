package throttle

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
)

// Priority says how important a call is to a Shedder. The zero value is
// Normal, and unknown values are treated as Low.
type Priority int

const (
	// Normal calls are rejected before Critical ones.
	Normal Priority = iota

	// Critical calls may use the whole limit. Keep them a small part of the
	// traffic, or there is nothing left to shed.
	Critical

	// Low calls are rejected first.
	Low
)

// String returns "normal", "critical" or "low", for example as a metric label.
func (p Priority) String() string {
	switch p {
	case Critical:
		return "critical"
	case Normal:
		return "normal"
	default:
		return "low"
	}
}

// ShedderConfig configures NewShedder. Limit is required.
//
// Each limit is compared with all calls in flight, whatever their priority:
// with LowLimit 50, a Low call is rejected once 50 calls of any kind are running.
type ShedderConfig struct {
	// Limit is how many calls may run at once. There is no default, because
	// shedding only helps if this is close to what the process can handle.
	Limit int

	// NormalLimit is the number of running calls at which Normal calls are
	// rejected. The difference with Limit is reserved for Critical calls.
	// Default 90% of Limit, reserving at least one slot.
	NormalLimit int

	// LowLimit is the number of running calls at which Low calls are rejected.
	// Default half of Limit, but at most NormalLimit.
	LowLimit int

	// OnReject, if set, is called synchronously for every call rejected for
	// lack of capacity. It must be safe for concurrent use.
	OnReject func(context.Context, Priority)
}

func (c ShedderConfig) withDefaults() ShedderConfig {
	if c.NormalLimit == 0 {
		c.NormalLimit = c.Limit - max(c.Limit/10, 1)
	}
	if c.LowLimit == 0 {
		c.LowLimit = min(c.Limit/2, c.NormalLimit)
	}
	return c
}

func (c ShedderConfig) validate() error {
	if c.Limit <= 0 {
		return errors.New("throttle: shedder Limit must be greater than 0")
	}
	// A priority without slots would never be served, not even when idle.
	if c.LowLimit <= 0 || c.NormalLimit <= 0 {
		return errors.New("throttle: shedder NormalLimit and LowLimit must be at least 1; set them explicitly if Limit is too small for the defaults")
	}
	if c.LowLimit > c.NormalLimit || c.NormalLimit > c.Limit {
		return errors.New("throttle: shedder limits must satisfy LowLimit <= NormalLimit <= Limit")
	}
	return nil
}

// Shedder limits how many calls run at once and, as it fills up, rejects the
// less important ones first. It never queues.
type Shedder struct {
	cfg      ShedderConfig
	inFlight atomic.Int64
}

// NewShedder returns a Shedder, or an error if cfg is invalid.
func NewShedder(cfg ShedderConfig) (*Shedder, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &Shedder{cfg: cfg}, nil
}

// MustNewShedder is like NewShedder but panics on error. Use it for startup
// configuration that is known to be valid.
func MustNewShedder(cfg ShedderConfig) *Shedder {
	s, err := NewShedder(cfg)
	if err != nil {
		panic(err)
	}
	return s
}

// Do runs fn if there is room for priority p, and otherwise returns
// ErrCapacityExceeded at once. If ctx is already done, it returns its cause.
// The slot is released when fn returns or panics.
func (s *Shedder) Do(ctx context.Context, p Priority, fn func(context.Context) error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	limit := s.cfg.LowLimit
	switch p {
	case Critical:
		limit = s.cfg.Limit
	case Normal:
		limit = s.cfg.NormalLimit
	default:
		p = Low
	}
	if !s.acquire(int64(limit)) {
		if s.cfg.OnReject != nil {
			s.cfg.OnReject(ctx, p)
		}
		return ErrCapacityExceeded
	}
	defer s.inFlight.Add(-1)
	return fn(ctx)
}

// acquire takes a slot unless limit slots are taken. Checking and taking are
// one atomic step, so concurrent callers cannot exceed limit.
func (s *Shedder) acquire(limit int64) bool {
	for {
		n := s.inFlight.Load()
		if n >= limit {
			return false
		}
		if s.inFlight.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// ShedHTTP is HTTP with priorities: when s fills up, less important requests
// get 503 Service Unavailable with Retry-After: 1 first. Share one Shedder
// between all handlers that use the same capacity.
//
// classify runs for every request, before admission, so it must be cheap and
// safe for concurrent use. Base it on what the server knows, such as the route
// or an authenticated identity. Do not trust a client-supplied header by
// itself: any client could claim to be Critical.
//
// ShedHTTP panics if s or classify is nil.
func ShedHTTP(next http.Handler, s *Shedder, classify func(*http.Request) Priority) http.Handler {
	if s == nil || classify == nil {
		panic("throttle: ShedHTTP needs a Shedder and a classify function")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		HTTP(next, withPriority{s, classify(r)}).ServeHTTP(w, r)
	})
}

// withPriority adapts a Shedder to the throttler interface.
type withPriority struct {
	s *Shedder
	p Priority
}

func (t withPriority) Do(ctx context.Context, fn func(context.Context) error) error {
	return t.s.Do(ctx, t.p, fn)
}
