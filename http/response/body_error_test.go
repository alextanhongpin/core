package response_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/http/request"
	"github.com/alextanhongpin/core/http/response"
)

func TestErrorJSONRequestBody(t *testing.T) {
	type input struct {
		Name string `json:"name"`
	}
	decode := func(r *http.Request) error {
		return request.DecodeJSON(r, &input{}, request.WithRequired(), request.WithMaxBodySize(64))
	}
	tests := []struct {
		name     string
		body     string
		maxBytes int64
		decode   func(*http.Request) error
		status   int
		code     string
	}{
		{name: "invalid", body: `{"name":secret}`, decode: decode, status: 400, code: "INVALID_REQUEST_BODY"},
		{name: "wrong type", body: `{"name":1}`, decode: decode, status: 400, code: "INVALID_REQUEST_BODY"},
		{name: "empty", decode: decode, status: 400, code: "EMPTY_REQUEST_BODY"},
		{name: "too large", body: `"` + strings.Repeat("x", 64) + `"`, decode: decode, status: 413, code: "REQUEST_BODY_TOO_LARGE"},
		{name: "above MaxBytesReader", body: `{"name":"secret"}`, maxBytes: 4, decode: decode, status: 413, code: "REQUEST_BODY_TOO_LARGE"},
		{
			name: "form above MaxBytesReader", body: "name=secret", maxBytes: 4, status: 413, code: "REQUEST_BODY_TOO_LARGE",
			decode: func(r *http.Request) error {
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				return request.DecodeForm(r, &input{})
			},
		},
		{
			name: "invalid destination", body: `{}`, status: 500, code: "INTERNAL_SERVER_ERROR",
			decode: func(r *http.Request) error { return request.DecodeJSON(r, input{}) },
		},
		{
			name: "other error", status: 500, code: "INTERNAL_SERVER_ERROR",
			decode: func(*http.Request) error { return errors.New("secret") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.maxBytes > 0 {
				r.Body = http.MaxBytesReader(w, r.Body, tt.maxBytes)
			}
			err := tt.decode(r)
			if err == nil {
				t.Fatal("want an error")
			}
			response.ErrorJSON(w, fmt.Errorf("wrapped: %w", err))
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.code) {
				t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, tt.status, tt.code)
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("response leaks the input: %s", w.Body)
			}
		})
	}
}
