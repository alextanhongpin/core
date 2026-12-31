package metrics_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alextanhongpin/core/metrics"
	redis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
)

// Regression: the Redis error, which names the server address, was sent to the
// client.
func TestTrackerStatsHandlerHidesError(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer client.Close()

	w := httptest.NewRecorder()
	metrics.TrackerStatsHandler(metrics.NewTracker("test", client)).
		ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Equal(t, "Internal Server Error\n", w.Body.String())
}
