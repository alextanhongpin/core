package anomaly

import (
	"errors"
	"hash/maphash"
	"math"
	"sync"
)

// maxHistory keeps every counter within uint32.
const maxHistory = math.MaxUint32

// RarityConfig configures a [Rarity]. Zero fields use the defaults.
type RarityConfig struct {
	// History is the number of events after which all counts are halved, so
	// that old behavior fades. Default 1,000,000.
	History int
	// Width and Depth size the sketch, which takes 4*Width*Depth bytes.
	// Defaults 65536 and 4 (1 MiB). Unusual actions are missed when the sketch
	// is too full: at depth 4, keep Width at least 3 times the number of
	// distinct actors, actions, and actor-action pairs to miss under 1%.
	Width, Depth int
}

// Rarity scores how unexpected an action is for the actor performing it, given
// what that actor and all actors did before. It is safe for concurrent use.
type Rarity struct {
	history uint64
	seed    maphash.Seed

	mu     sync.Mutex
	total  uint64
	counts sketch[uint32]
}

// NewRarity returns a Rarity, or an error if cfg is invalid.
func NewRarity(cfg RarityConfig) (*Rarity, error) {
	if cfg.Width == 0 {
		// Every actor-action pair is counted, so this needs more room than Burst.
		cfg.Width = 65536
	}
	width, depth, err := sketchSize(cfg.Width, cfg.Depth)
	if err != nil {
		return nil, err
	}
	if cfg.History == 0 {
		cfg.History = 1_000_000
	}
	if cfg.History < 0 || uint64(cfg.History) > maxHistory {
		return nil, errors.New("anomaly: History must be between 0 and 2^32-1")
	}
	return &Rarity{
		history: uint64(cfg.History),
		seed:    maphash.MakeSeed(),
		counts:  newSketch[uint32](width, depth),
	}, nil
}

// Add scores action by actor against the events seen before it, then counts
// it. The score is the surprisal in bits: 0 is fully expected, and each extra
// bit is half as likely, so 10 is about 1 in 1,000.
//
// An actor with no history is scored by how rare the action is among all
// actors. Scores cannot exceed what the history supports, so they start at 0.
func (r *Rarity) Add(actor, action string) float64 {
	actorHash := r.hash('u', actor)
	actionHash := r.hash('a', action)
	pairHash := mix(actorHash ^ mix(actionHash))

	r.mu.Lock()
	defer r.mu.Unlock()

	// The share of the action among all actors acts as one prior event in the
	// actor's own history.
	overall := (r.counts.estimate(actionHash) + 1) / (float64(r.total) + 1)
	p := (r.counts.estimate(pairHash) + overall) / (r.counts.estimate(actorHash) + 1)

	r.counts.add(actorHash)
	r.counts.add(actionHash)
	r.counts.add(pairHash)
	r.total++
	if r.total >= r.history {
		r.total /= 2
		for i := range r.counts.cells {
			r.counts.cells[i] /= 2
		}
	}

	// Collisions can push p above 1.
	return max(0, -math.Log2(p))
}

// hash keeps actors and actions with the same name apart.
func (r *Rarity) hash(kind byte, s string) uint64 {
	var h maphash.Hash
	h.SetSeed(r.seed)
	h.WriteByte(kind)
	h.WriteString(s)
	return h.Sum64()
}
