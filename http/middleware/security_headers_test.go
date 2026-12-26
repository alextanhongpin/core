package middleware_test

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alextanhongpin/core/http/middleware"
)

const year = 365 * 24 * time.Hour

func TestSecurityHeaders(t *testing.T) {
	off := middleware.SecurityHeadersConfig{
		HSTSMaxAge:     -1,
		DisableNosniff: true,
		FrameOptions:   middleware.HeaderOff,
		ReferrerPolicy: middleware.HeaderOff,
	}
	tests := []struct {
		name string
		cfg  middleware.SecurityHeadersConfig
		want map[string]string
	}{
		{"defaults", middleware.SecurityHeadersConfig{}, map[string]string{
			"Strict-Transport-Security": "max-age=15552000",
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "SAMEORIGIN",
			"Referrer-Policy":           "strict-origin-when-cross-origin",
		}},
		{"all off", off, map[string]string{}},
		{"all set", middleware.SecurityHeadersConfig{
			HSTSMaxAge:            year,
			HSTSIncludeSubdomains: true,
			HSTSPreload:           true,
			FrameOptions:          "DENY",
			ReferrerPolicy:        "no-referrer",
			ContentSecurityPolicy: "default-src 'self'",
			PermissionsPolicy:     "camera=()",
		}, map[string]string{
			"Strict-Transport-Security": "max-age=31536000; includeSubDomains; preload",
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "DENY",
			"Referrer-Policy":           "no-referrer",
			"Content-Security-Policy":   "default-src 'self'",
			"Permissions-Policy":        "camera=()",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := middleware.MustNewSecurityHeaders(tt.cfg)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			got := make(map[string]string)
			for name := range w.Header() {
				got[name] = w.Header().Get(name)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("headers = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSecurityHeadersHandlerOverrides(t *testing.T) {
	mw := middleware.MustNewSecurityHeaders(middleware.SecurityHeadersConfig{})
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Del("X-Frame-Options")
	}))
	for range 2 { // An override must not leak into the next response.
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := w.Header().Values("Referrer-Policy"); len(got) != 1 || got[0] != "no-referrer" {
			t.Errorf("Referrer-Policy = %q, want the handler's", got)
		}
		if got := w.Header().Get("X-Frame-Options"); got != "" {
			t.Errorf("X-Frame-Options = %q, want it deleted", got)
		}
	}
}

func TestSecurityHeadersConfig(t *testing.T) {
	for name, cfg := range map[string]middleware.SecurityHeadersConfig{
		"max-age rounds to zero":     {HSTSMaxAge: time.Millisecond},
		"subdomains without HSTS":    {HSTSMaxAge: -1, HSTSIncludeSubdomains: true},
		"preload without subdomains": {HSTSMaxAge: year, HSTSPreload: true},
		"preload with default age":   {HSTSIncludeSubdomains: true, HSTSPreload: true},
		"unknown frame options":      {FrameOptions: "ALLOW-FROM https://a.example"},
		"line break in CSP":          {ContentSecurityPolicy: "default-src 'self';\nimg-src *"},
	} {
		if _, err := middleware.NewSecurityHeaders(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
