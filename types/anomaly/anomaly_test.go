package anomaly_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/alextanhongpin/core/types/anomaly"
)

type clock struct{ t time.Time }

func (c *clock) Now() time.Time          { return c.t }
func (c *clock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func newBurst(t testing.TB, cfg anomaly.BurstConfig) (*anomaly.Burst, *clock) {
	t.Helper()
	c := &clock{t: time.Unix(1000, 0)}
	cfg.Now = c.Now
	b, err := anomaly.NewBurst(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b, c
}

func addN(b *anomaly.Burst, key string, n int) (score float64) {
	for range n {
		score = b.Add(key)
	}
	return score
}

func near(got, want float64) bool { return math.Abs(got-want) < 1e-3 }

func TestBurstScore(t *testing.T) {
	b, c := newBurst(t, anomaly.BurstConfig{})
	if got := addN(b, "alice", 100); got != 0 {
		t.Fatalf("first window: got %v, want 0", got)
	}
	for range 20 {
		c.Advance(time.Minute)
		if got := addN(b, "alice", 100); !near(got, 0) {
			t.Fatalf("steady traffic: got %v, want 0", got)
		}
	}
	c.Advance(time.Minute)
	// Baseline 100, so (200-100)/sqrt(100).
	if got := addN(b, "alice", 200); !near(got, 10) {
		t.Fatalf("burst: got %v, want 10", got)
	}
	// Unseen key: the floor of 10 is the baseline.
	if got := addN(b, "bob", 10); got != 0 {
		t.Fatalf("new key at floor: got %v, want 0", got)
	}
	if got, want := addN(b, "bob", 30), 30/math.Sqrt(10); !near(got, want) {
		t.Fatalf("new key burst: got %v, want %v", got, want)
	}
}

func TestBurstSkippedWindows(t *testing.T) {
	// One jump over several windows must equal visiting each of them.
	jump, jumpClock := newBurst(t, anomaly.BurstConfig{Floor: 1})
	step, stepClock := newBurst(t, anomaly.BurstConfig{Floor: 1})
	addN(jump, "k", 500)
	addN(step, "k", 500)
	jumpClock.Advance(5 * time.Minute)
	for range 5 {
		stepClock.Advance(time.Minute)
		step.Add("other")
	}
	got, want := addN(jump, "k", 600), addN(step, "k", 600)
	if got == 0 || !near(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// A long idle period forgets the key without producing NaN or Inf.
	jumpClock.Advance(10 * 365 * 24 * time.Hour)
	if got, want := addN(jump, "k", 100), 99.0; !near(got, want) {
		t.Fatalf("after idle: got %v, want %v", got, want)
	}
}

func TestBurstClockGoesBack(t *testing.T) {
	b, c := newBurst(t, anomaly.BurstConfig{})
	b.Add("k")
	c.Advance(-time.Hour)
	if got := b.Add("k"); got != 0 {
		t.Fatalf("got %v, want 0", got)
	}
}

func TestBurstManyKeys(t *testing.T) {
	// 10,000 users in 64 KiB: only the abuser should stand out.
	b, c := newBurst(t, anomaly.BurstConfig{})
	flagged := map[string]bool{}
	for window := range 10 {
		for i := range 20_000 {
			key := fmt.Sprint("user-", i%10_000)
			if b.Add(key) > 8 {
				flagged[key] = true
			}
		}
		if window == 9 {
			if addN(b, "abuser", 300) > 8 {
				flagged["abuser"] = true
			}
		}
		c.Advance(time.Minute)
	}
	if len(flagged) != 1 || !flagged["abuser"] {
		t.Fatalf("flagged %v, want only abuser", flagged)
	}
}

func newRarity(t testing.TB, cfg anomaly.RarityConfig) *anomaly.Rarity {
	t.Helper()
	r, err := anomaly.NewRarity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRarityScore(t *testing.T) {
	r := newRarity(t, anomaly.RarityConfig{})
	if got := r.Add("alice", "read"); got != 0 {
		t.Fatalf("first event: got %v, want 0", got)
	}
	for range 999 {
		if got := r.Add("alice", "read"); got > 1 {
			t.Fatalf("habitual action: got %v", got)
		}
	}
	for range 1000 {
		r.Add("admin", "delete")
	}

	// 2000 events, half of them deletes, none among alice's 1000.
	if got, want := r.Add("alice", "delete"), -math.Log2(1001.0/2001/1001); !near(got, want) {
		t.Fatalf("unusual for actor: got %v, want %v", got, want)
	}
	if got := r.Add("admin", "delete"); got > 0.1 {
		t.Fatalf("usual for actor: got %v", got)
	}
	if got := r.Add("newcomer", "delete"); got > 1.1 {
		t.Fatalf("common action by new actor: got %v", got)
	}
	if got := r.Add("newcomer-2", "never-seen"); got < 10 {
		t.Fatalf("unseen action by new actor: got %v", got)
	}
}

func TestRarityForgets(t *testing.T) {
	r := newRarity(t, anomaly.RarityConfig{History: 100})
	r.Add("alice", "export")
	for range 1000 {
		r.Add("alice", "read")
	}
	if got := r.Add("alice", "export"); got < 10 {
		t.Fatalf("forgotten action: got %v, want at least 10", got)
	}
}

func TestRaritySameNameActorAndAction(t *testing.T) {
	r := newRarity(t, anomaly.RarityConfig{})
	for range 1000 {
		r.Add("x", "read")
	}
	// "x" as an actor must not count towards "x" as an action.
	if got := r.Add("bob", "x"); got < 9 {
		t.Fatalf("got %v, want at least 9", got)
	}
}

func TestRarityManyActors(t *testing.T) {
	r := newRarity(t, anomaly.RarityConfig{})
	rng := rand.New(rand.NewPCG(1, 2))
	actions := []string{"list", "read", "update", "comment"}
	var flagged int
	const n = 200_000
	for range n {
		if r.Add(fmt.Sprint("user-", rng.IntN(5000)), actions[rng.IntN(4)]) > 12 {
			flagged++
		}
	}
	if flagged > 0 {
		t.Fatalf("flagged %d of %d ordinary events", flagged, n)
	}

	// About 25,000 distinct keys fill the default sketch enough to hide 1% of
	// unusual actions. Hashing is randomly seeded, so allow a wide margin.
	const tries = 500
	var missed int
	for i := range tries {
		if r.Add(fmt.Sprint("user-", i), "admin.delete") <= 12 {
			missed++
		}
	}
	if missed > tries/20 {
		t.Fatalf("missed %d of %d unusual actions", missed, tries)
	}
}

func TestConfigErrors(t *testing.T) {
	for _, cfg := range []anomaly.BurstConfig{
		{Window: -1}, {Alpha: -1}, {Alpha: 1.1}, {Alpha: math.NaN()},
		{Floor: -1}, {Floor: math.NaN()}, {Floor: math.Inf(1)}, {Width: -1}, {Depth: -1},
	} {
		if _, err := anomaly.NewBurst(cfg); err == nil {
			t.Errorf("NewBurst(%+v): want error", cfg)
		}
	}
	for _, cfg := range []anomaly.RarityConfig{{History: -1}, {History: 1 << 32}, {Width: -1}, {Depth: -1}} {
		if _, err := anomaly.NewRarity(cfg); err == nil {
			t.Errorf("NewRarity(%+v): want error", cfg)
		}
	}
}

func TestConcurrent(t *testing.T) {
	b, err := anomaly.NewBurst(anomaly.BurstConfig{Window: time.Microsecond})
	if err != nil {
		t.Fatal(err)
	}
	r := newRarity(t, anomaly.RarityConfig{History: 10})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				b.Add("k")
				r.Add("k", "a")
			}
		})
	}
	wg.Wait()
}

func BenchmarkBurst(b *testing.B) {
	d, _ := newBurst(b, anomaly.BurstConfig{})
	b.ReportAllocs()
	for b.Loop() {
		d.Add("user-1")
	}
}

func BenchmarkRarity(b *testing.B) {
	d := newRarity(b, anomaly.RarityConfig{})
	b.ReportAllocs()
	for b.Loop() {
		d.Add("user-1", "GET /orders/{id}")
	}
}
