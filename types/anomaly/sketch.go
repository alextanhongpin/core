package anomaly

import (
	"errors"
	"math"
)

const (
	defaultWidth = 2048
	defaultDepth = 4
)

var errSize = errors.New("anomaly: Width and Depth must not be negative")

// sketchSize applies the defaults to a configured width and depth.
func sketchSize(width, depth int) (int, int, error) {
	if width < 0 || depth < 0 {
		return 0, 0, errSize
	}
	if width == 0 {
		width = defaultWidth
	}
	if depth == 0 {
		depth = defaultDepth
	}
	return width, depth, nil
}

// sketch is a count-min sketch: depth rows of width counters. An estimate is
// never below the true count, but collisions can raise it.
type sketch[T uint32 | float32] struct {
	width int
	cells []T
}

func newSketch[T uint32 | float32](width, depth int) sketch[T] {
	return sketch[T]{width: width, cells: make([]T, width*depth)}
}

// add counts one occurrence of the key with hash h.
func (s sketch[T]) add(h uint64) {
	for row := 0; row < len(s.cells); row += s.width {
		h = mix(h)
		s.cells[row+int(h%uint64(s.width))]++
	}
}

// estimate returns the approximate count of the key with hash h.
func (s sketch[T]) estimate(h uint64) float64 {
	least := math.Inf(1)
	for row := 0; row < len(s.cells); row += s.width {
		h = mix(h)
		least = min(least, float64(s.cells[row+int(h%uint64(s.width))]))
	}
	return least
}

// mix is the SplitMix64 step. It derives an independent hash for each row.
func mix(h uint64) uint64 {
	h += 0x9e3779b97f4a7c15
	h = (h ^ h>>30) * 0xbf58476d1ce4e5b9
	h = (h ^ h>>27) * 0x94d049bb133111eb
	return h ^ h>>31
}
