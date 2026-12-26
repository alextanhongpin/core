package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HeaderOff turns off a header in SecurityHeadersConfig that has a default.
const HeaderOff = "off"

// preloadMinAge is the shortest max-age that browser preload lists accept.
const preloadMinAge = 365 * 24 * time.Hour

// SecurityHeadersConfig configures NewSecurityHeaders. The zero value sends
// the defaults below, which are safe for most sites.
type SecurityHeadersConfig struct {
	// HSTSMaxAge is how long browsers must use HTTPS for this host, in
	// Strict-Transport-Security. Default 180 days. Negative turns the header
	// off. Browsers remember it, so turning it off does not undo it.
	HSTSMaxAge time.Duration

	// HSTSIncludeSubdomains extends HSTS to every subdomain. Any subdomain
	// that is only served over HTTP becomes unreachable.
	HSTSIncludeSubdomains bool

	// HSTSPreload allows the domain to be built into browsers, which takes
	// months to undo. It needs HSTSIncludeSubdomains and an HSTSMaxAge of at
	// least 365 days.
	HSTSPreload bool

	// DisableNosniff turns off "X-Content-Type-Options: nosniff".
	DisableNosniff bool

	// FrameOptions is X-Frame-Options: DENY, SAMEORIGIN or HeaderOff. Default
	// SAMEORIGIN. Browsers ignore it if ContentSecurityPolicy has a
	// frame-ancestors directive.
	FrameOptions string

	// ReferrerPolicy is Referrer-Policy, or HeaderOff. Default
	// strict-origin-when-cross-origin.
	ReferrerPolicy string

	// ContentSecurityPolicy is Content-Security-Policy. It is not sent by
	// default, because it must match what the site loads.
	ContentSecurityPolicy string

	// PermissionsPolicy is Permissions-Policy. It is not sent by default.
	PermissionsPolicy string
}

func (c SecurityHeadersConfig) withDefaults() SecurityHeadersConfig {
	if c.HSTSMaxAge == 0 {
		c.HSTSMaxAge = 180 * 24 * time.Hour
	}
	if c.FrameOptions == "" {
		c.FrameOptions = "SAMEORIGIN"
	}
	if c.ReferrerPolicy == "" {
		c.ReferrerPolicy = "strict-origin-when-cross-origin"
	}
	return c
}

func (c SecurityHeadersConfig) validate() error {
	if c.HSTSMaxAge > 0 && c.HSTSMaxAge < time.Second {
		// It would be sent as max-age=0, which makes browsers forget HSTS.
		return errors.New("middleware: HSTSMaxAge must be at least a second")
	}
	if c.HSTSMaxAge < 0 && (c.HSTSIncludeSubdomains || c.HSTSPreload) {
		return errors.New("middleware: HSTS options are set but HSTS is off")
	}
	if c.HSTSPreload && (!c.HSTSIncludeSubdomains || c.HSTSMaxAge < preloadMinAge) {
		return errors.New("middleware: HSTSPreload needs HSTSIncludeSubdomains and an HSTSMaxAge of at least 365 days")
	}
	switch c.FrameOptions {
	case "DENY", "SAMEORIGIN", HeaderOff:
	default:
		return fmt.Errorf("middleware: FrameOptions must be DENY, SAMEORIGIN or HeaderOff, got %q", c.FrameOptions)
	}
	for name, value := range map[string]string{
		"ReferrerPolicy":        c.ReferrerPolicy,
		"ContentSecurityPolicy": c.ContentSecurityPolicy,
		"PermissionsPolicy":     c.PermissionsPolicy,
	} {
		// Go drops such headers silently on HTTP/2.
		if strings.ContainsFunc(value, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f }) {
			return fmt.Errorf("middleware: %s contains a line break or control character", name)
		}
	}
	return nil
}

func (c SecurityHeadersConfig) headers() map[string]string {
	h := make(map[string]string)
	set := func(name, value string) {
		if value != "" && value != HeaderOff {
			h[name] = value
		}
	}
	if c.HSTSMaxAge > 0 {
		hsts := "max-age=" + strconv.FormatInt(int64(c.HSTSMaxAge/time.Second), 10)
		if c.HSTSIncludeSubdomains {
			hsts += "; includeSubDomains"
		}
		if c.HSTSPreload {
			hsts += "; preload"
		}
		set("Strict-Transport-Security", hsts)
	}
	if !c.DisableNosniff {
		set("X-Content-Type-Options", "nosniff")
	}
	set("X-Frame-Options", c.FrameOptions)
	set("Referrer-Policy", c.ReferrerPolicy)
	set("Content-Security-Policy", c.ContentSecurityPolicy)
	set("Permissions-Policy", c.PermissionsPolicy)
	return h
}

// NewSecurityHeaders returns HTTP middleware that adds security headers to
// every response. They are set before the handler runs, so a handler can
// replace or delete them.
//
// Strict-Transport-Security is also sent on plain HTTP requests, because TLS
// often ends at a proxy. Browsers ignore it there.
func NewSecurityHeaders(cfg SecurityHeadersConfig) (func(http.Handler) http.Handler, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	headers := cfg.headers()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for name, value := range headers {
				w.Header().Set(name, value)
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// MustNewSecurityHeaders is like NewSecurityHeaders but panics on error. Use
// it for startup configuration that is known to be valid.
func MustNewSecurityHeaders(cfg SecurityHeadersConfig) func(http.Handler) http.Handler {
	mw, err := NewSecurityHeaders(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}
