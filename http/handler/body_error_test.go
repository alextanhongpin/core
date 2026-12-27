package handler_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/http/handler"
)

func TestNextInvalidBody(t *testing.T) {
	var logs bytes.Buffer
	h := handler.BaseHandler{}.WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{"))
	var v struct{}
	h.Next(w, r, h.ReadJSON(r, &v))
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
	if s := logs.String(); !strings.Contains(s, "level=WARN") || !strings.Contains(s, "code=400") {
		t.Errorf("unexpected log: %s", s)
	}
}
