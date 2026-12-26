package killswitch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"sync/atomic"
	"time"

	redis "github.com/redis/go-redis/v9"
)

var (
	// ErrOff is returned by Check, wrapped with the name, when a switch is off.
	ErrOff = errors.New("killswitch: switched off")

	// ErrEmptyName is returned when a switch name is empty.
	ErrEmptyName = errors.New("killswitch: empty name")
)

// Config configures a set of switches. The zero value is usable.
type Config struct {
	// Key is the Redis hash that holds the switches. Processes with the same
	// key share them. Default "killswitch".
	Key string

	// Interval is the longest pause between two refreshes in Run. Each pause is
	// up to 20% shorter at random, so that replicas spread out. Default 5s.
	Interval time.Duration

	// Timeout bounds each Redis call. Default 1s. go-redis only honors it while
	// waiting for a reply if redis.Options.ContextTimeoutEnabled is set;
	// otherwise the client's ReadTimeout and retries apply.
	Timeout time.Duration

	// RetryAfter is sent by Middleware in the Retry-After header, in whole
	// seconds, rounded up. Default 30s.
	RetryAfter time.Duration

	// OnError is called by Run, in its goroutine, with every failed refresh.
	// By default the error is logged with slog.
	OnError func(error)
}

func (c Config) withDefaults() Config {
	if c.Key == "" {
		c.Key = "killswitch"
	}
	if c.Interval == 0 {
		c.Interval = 5 * time.Second
	}
	if c.Timeout == 0 {
		c.Timeout = time.Second
	}
	if c.RetryAfter == 0 {
		c.RetryAfter = 30 * time.Second
	}
	if c.OnError == nil {
		c.OnError = func(err error) {
			slog.Warn("killswitch: refresh failed, keeping the last known state", "error", err)
		}
	}
	return c
}

func (c Config) validate() error {
	if c.Interval < 0 || c.Timeout < 0 || c.RetryAfter < 0 {
		return errors.New("killswitch: Interval, Timeout and RetryAfter cannot be negative")
	}
	return nil
}

// Switches is a set of named switches shared through Redis. A switch that was
// never turned off is on; names do not have to be registered. It is safe for
// concurrent use.
type Switches struct {
	client redis.UniversalClient
	cfg    Config

	// off maps the name of each switch that is off to its reason. The map is
	// never modified once stored.
	off atomic.Pointer[map[string]string]

	// sem is held during every Redis call and the update of off that follows.
	// It keeps a slow refresh from overwriting a newer change with older state.
	// It is a channel so that waiting for it stops with the context.
	sem chan struct{}
}

// New returns a set of switches, all on until the first Load or Run. It does
// not contact Redis or start a goroutine, and it never closes the client.
func New(client redis.UniversalClient, cfg Config) (*Switches, error) {
	if client == nil {
		return nil, errors.New("killswitch: client is nil")
	}
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	s := &Switches{client: client, cfg: cfg, sem: make(chan struct{}, 1)}
	s.off.Store(&map[string]string{})
	return s, nil
}

// MustNew is like New but panics on error. Use it for startup configuration
// that is known to be valid.
func MustNew(client redis.UniversalClient, cfg Config) *Switches {
	s, err := New(client, cfg)
	if err != nil {
		panic(err)
	}
	return s
}

// Load refreshes the state from Redis once. If it fails, the last known state
// is kept. Call it at startup, before serving, to have the switches in effect
// from the first request.
func (s *Switches) Load(ctx context.Context) error {
	err := s.exclusive(ctx, func(ctx context.Context) error {
		off, err := s.client.HGetAll(ctx, s.cfg.Key).Result()
		if err != nil {
			return err
		}
		s.off.Store(&off)
		return nil
	})
	if err != nil {
		return fmt.Errorf("killswitch: load: %w", err)
	}
	return nil
}

// Run refreshes the state right away and then every Interval. It blocks until
// ctx is done, so start it in a goroutine. Failures go to Config.OnError and do
// not stop it.
func (s *Switches) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.Load(ctx); err != nil && ctx.Err() == nil {
			s.cfg.OnError(err)
		}
		pause := s.cfg.Interval - rand.N(s.cfg.Interval/5+1)
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// TurnOff switches name off: in this process before it returns, in the others
// at their next refresh. The reason is for operators, may be empty, and is
// never sent to clients. Turning off a switch again replaces its reason.
//
// After an error the change may or may not have reached Redis. It is safe to
// call again.
func (s *Switches) TurnOff(ctx context.Context, name, reason string) error {
	if name == "" {
		return ErrEmptyName
	}
	err := s.exclusive(ctx, func(ctx context.Context) error {
		if err := s.client.HSet(ctx, s.cfg.Key, name, reason).Err(); err != nil {
			return err
		}
		off := s.All()
		off[name] = reason
		s.off.Store(&off)
		return nil
	})
	if err != nil {
		return fmt.Errorf("killswitch: turn off %q: %w", name, err)
	}
	return nil
}

// TurnOn switches name on again, with the same timing and errors as TurnOff.
// It does nothing if the switch is already on.
func (s *Switches) TurnOn(ctx context.Context, name string) error {
	if name == "" {
		return ErrEmptyName
	}
	err := s.exclusive(ctx, func(ctx context.Context) error {
		if err := s.client.HDel(ctx, s.cfg.Key, name).Err(); err != nil {
			return err
		}
		off := s.All()
		delete(off, name)
		s.off.Store(&off)
		return nil
	})
	if err != nil {
		return fmt.Errorf("killswitch: turn on %q: %w", name, err)
	}
	return nil
}

// IsOff reports whether name is switched off, from memory.
func (s *Switches) IsOff(name string) bool {
	_, off := (*s.off.Load())[name]
	return off
}

// Check returns an error matching ErrOff if name is switched off, and nil
// otherwise, from memory. The error does not contain the operator's reason.
func (s *Switches) Check(name string) error {
	if s.IsOff(name) {
		return fmt.Errorf("%w: %s", ErrOff, name)
	}
	return nil
}

// All returns the switches that are off with their reasons, from memory. The
// map is a copy.
func (s *Switches) All() map[string]string {
	return maps.Clone(*s.off.Load())
}

// exclusive runs fn with the configured timeout, one call at a time.
func (s *Switches) exclusive(ctx context.Context, fn func(context.Context) error) error {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	return fn(ctx)
}
