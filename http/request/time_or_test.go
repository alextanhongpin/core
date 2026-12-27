package request_test

import (
	"testing"
	"time"

	"github.com/alextanhongpin/core/http/request"
)

func TestValueTimeOr(t *testing.T) {
	def := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)
	for in, want := range map[request.Value]time.Time{
		"":           def,
		"invalid":    def,
		"2024-05-06": time.Date(2024, 5, 6, 0, 0, 0, 0, time.UTC),
	} {
		if got := in.TimeOr(time.DateOnly, def); !got.Equal(want) {
			t.Errorf("Value(%q).TimeOr = %v, want %v", in, got, want)
		}
	}
}
