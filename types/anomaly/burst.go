package anomaly

import (
	"errors"
	"hash/maphash"
	"math"
	"sync"
	"time"
)

// BurstConfig configures a [Burst]. Zero fields use the defaults.
type BurstConfig struct {
	// Window is the period over which occurrences are counted. Default 1 minute.
	Window time.Duration
	// Alpha is the weight, in (0, 1], of the latest window in the baseline.
	// Higher values adapt faster and forget sooner. Default 0.1.
	Alpha float64
	// Floor is the count per window treated as normal for every key, so that
	// new and quiet keys are not flagged for modest activity. Default 10.
	Floor float64
	// Width and Depth size the sketches, which take 8*Width*Depth bytes.
	// Defaults 2048 and 4 (64 KiB).
	Width, Depth int
	// Now returns the current time. Default time.Now.
	Now func() time.Time
}

// Burst scores how far a key's count in the current window exceeds its usual
// count per window. The baseline is an exponentially weighted moving average,
// so it follows gradual changes. It is safe for concurrent use.
//
// It is a variant of MIDAS (Bhatia et al., 2020), which also compares a current
// and a historical count-min sketch.
type Burst struct {
	window time.Duration
	alpha  float64
	floor  float64
	now    func() time.Time
	seed   maphash.Seed

	mu       sync.Mutex
	start    time.Time // of the current window; zero before the first Add
	weight   float64   // total weight in baseline; approaches 1 as windows complete
	current  sketch[uint32]
	baseline sketch[float32]
}

// NewBurst returns a Burst, or an error if cfg is invalid.
func NewBurst(cfg BurstConfig) (*Burst, error) {
	width, depth, err := sketchSize(cfg.Width, cfg.Depth)
	if err != nil {
		return nil, err
	}
	if cfg.Window == 0 {
		cfg.Window = time.Minute
	}
	if cfg.Alpha == 0 {
		cfg.Alpha = 0.1
	}
	if cfg.Floor == 0 {
		cfg.Floor = 10
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Window < 0 {
		return nil, errors.New("anomaly: Window must not be negative")
	}
	if !(cfg.Alpha > 0 && cfg.Alpha <= 1) {
		return nil, errors.New("anomaly: Alpha must be in (0, 1]")
	}
	if !(cfg.Floor > 0) || math.IsInf(cfg.Floor, 1) {
		return nil, errors.New("anomaly: Floor must be positive and finite")
	}
	return &Burst{
		window:   cfg.Window,
		alpha:    cfg.Alpha,
		floor:    cfg.Floor,
		now:      cfg.Now,
		seed:     maphash.MakeSeed(),
		current:  newSketch[uint32](width, depth),
		baseline: newSketch[float32](width, depth),
	}, nil
}

// Add counts one occurrence of key and returns its score: the number of
// standard deviations by which the key's count in this window exceeds its
// baseline, assuming Poisson arrivals. It returns 0 for a count at or below
// the baseline, and until the first window has completed.
func (b *Burst) Add(key string) float64 {
	h := maphash.String(b.seed, key)

	b.mu.Lock()
	defer b.mu.Unlock()

	b.advance(b.now())
	b.current.add(h)
	if b.weight == 0 {
		return 0
	}

	// Dividing by weight corrects the bias of an average that started at 0.
	expected := max(b.baseline.estimate(h)/b.weight, b.floor)
	return max(0, (b.current.estimate(h)-expected)/math.Sqrt(expected))
}

// advance folds the current window into the baseline once it has ended, along
// with any empty windows since.
func (b *Burst) advance(now time.Time) {
	if b.start.IsZero() {
		b.start = now
		return
	}
	windows := now.Sub(b.start) / b.window
	if windows <= 0 {
		return
	}
	b.start = b.start.Add(windows * b.window)

	// The first ended window holds current; the others only decay the baseline.
	idle := math.Pow(1-b.alpha, float64(windows-1))
	keep, gain := float32(idle*(1-b.alpha)), float32(idle*b.alpha)
	for i, n := range b.current.cells {
		b.baseline.cells[i] = b.baseline.cells[i]*keep + float32(n)*gain
	}
	clear(b.current.cells)
	b.weight = 1 - (1-b.weight)*idle*(1-b.alpha)
}
