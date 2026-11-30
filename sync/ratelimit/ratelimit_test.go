package ratelimit

import (
	"testing"
	"time"
)

type limitCase struct {
	name          string
	cfg           Config
	n             int // 0 means Limit, otherwise LimitN(n)
	wantRemaining int
	wantReset     time.Duration
}

func runLimitCases[R interface {
	Limit(string) *Result
	LimitN(string, int) *Result
}](t *testing.T, newLimiter func(Config) R, tests []limitCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.cfg.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			r := newLimiter(tt.cfg)
			var res *Result
			if tt.n == 0 {
				res = r.Limit("user1")
			} else {
				res = r.LimitN("user1", tt.n)
			}
			if !res.Allow {
				t.Error("Allow = false, want true")
			}
			if res.Remaining != tt.wantRemaining {
				t.Errorf("Remaining = %d, want %d", res.Remaining, tt.wantRemaining)
			}
			if res.ResetAfter != tt.wantReset {
				t.Errorf("ResetAfter = %v, want %v", res.ResetAfter, tt.wantReset)
			}
		})
	}
}

func TestFixedWindow(t *testing.T) {
	runLimitCases(t, func(c Config) *FixedWindow { return MustNewFixedWindow(c) }, []limitCase{
		{"valid allow", Config{Limit: 5, Period: time.Second}, 0, 4, time.Second},
		{"first of two", Config{Limit: 2, Period: time.Second}, 0, 1, time.Second},
		{"limit n", Config{Limit: 5, Period: time.Second}, 3, 2, time.Second},
		{"single slot", Config{Limit: 1, Period: time.Second}, 0, 0, time.Second},
	})
}

func TestGCRA(t *testing.T) {
	runLimitCases(t, func(c Config) *GCRA { return MustNewGCRA(c) }, []limitCase{
		{"valid allow", Config{Limit: 5, Period: time.Second}, 0, 0, 0},
		{"first of two", Config{Limit: 2, Period: time.Second}, 0, 0, 0},
		{"burst allow", Config{Limit: 2, Period: time.Second, Burst: 2}, 0, 2, 0},
	})
}
