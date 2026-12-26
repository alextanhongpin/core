package clientip_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/alextanhongpin/core/http/clientip"
)

func prefixes(ss ...string) (res []netip.Prefix) {
	for _, s := range ss {
		res = append(res, netip.MustParsePrefix(s))
	}
	return res
}

// resolve returns the client IP the handler sees, or "none".
func resolve(t *testing.T, cfg clientip.Config, remoteAddr string, header http.Header) string {
	t.Helper()
	got := "none"
	h := clientip.MustNew(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if addr, ok := clientip.FromContext(r.Context()); ok {
			got = addr.String()
		}
		if r.RemoteAddr != remoteAddr {
			t.Errorf("RemoteAddr = %q, want it unchanged", r.RemoteAddr)
		}
	}))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remoteAddr
	r.Header = header
	h.ServeHTTP(httptest.NewRecorder(), r)
	return got
}

func TestForwardedFor(t *testing.T) {
	trusted := prefixes("10.0.0.0/8", "fd00::/8")
	const proxy = "10.0.0.1:1234"
	tests := []struct {
		name       string
		trusted    []netip.Prefix
		remoteAddr string
		xff        []string
		want       string
	}{
		{"no header", trusted, proxy, nil, "10.0.0.1"},
		{"one proxy", trusted, proxy, []string{"1.1.1.1"}, "1.1.1.1"},
		{"two proxies", trusted, proxy, []string{"1.1.1.1, 10.0.0.2"}, "1.1.1.1"},
		{"all trusted uses leftmost", trusted, proxy, []string{"10.0.0.4,10.0.0.3", "10.0.0.2"}, "10.0.0.4"},

		{"spoofed by a direct client", trusted, "6.6.6.6:1234", []string{"1.1.1.1"}, "6.6.6.6"},
		{"spoofed without trusted proxies", nil, proxy, []string{"1.1.1.1"}, "10.0.0.1"},
		{"spoofed prefix", trusted, proxy, []string{"1.1.1.1, 6.6.6.6"}, "6.6.6.6"},
		{"spoofed trusted address", trusted, proxy, []string{"1.1.1.1, 10.0.0.9, 6.6.6.6, 10.0.0.2"}, "6.6.6.6"},
		{"spoofed first line", trusted, proxy, []string{"1.1.1.1", "6.6.6.6"}, "6.6.6.6"},
		{"spoofed first line, two proxies", trusted, proxy, []string{"1.1.1.1", "6.6.6.6", "10.0.0.2"}, "6.6.6.6"},
		{"garbage before the client", trusted, proxy, []string{"garbage, 6.6.6.6"}, "6.6.6.6"},

		{"malformed", trusted, proxy, []string{"1.1.1.1, garbage"}, "10.0.0.1"},
		{"malformed after a trusted hop", trusted, proxy, []string{"1.1.1.1, unknown, 10.0.0.2"}, "10.0.0.2"},
		{"empty entry", trusted, proxy, []string{"1.1.1.1, , 10.0.0.2"}, "10.0.0.2"},
		{"empty line", trusted, proxy, []string{"1.1.1.1", ""}, "10.0.0.1"},
		{"leading comma", trusted, proxy, []string{",10.0.0.2"}, "10.0.0.2"},
		{"bad port", trusted, proxy, []string{"1.1.1.1:x"}, "10.0.0.1"},
		{"bad brackets", trusted, proxy, []string{"[1.1.1.1]"}, "10.0.0.1"},

		{"port", trusted, proxy, []string{"1.1.1.1:80, 10.0.0.2:80"}, "1.1.1.1"},
		{"IPv6", trusted, "[fd00::1]:1234", []string{"2001:db8::1, fd00::2"}, "2001:db8::1"},
		{"IPv6 brackets", trusted, proxy, []string{"[2001:db8::1]"}, "2001:db8::1"},
		{"IPv6 brackets and port", trusted, proxy, []string{"[2001:db8::1]:80"}, "2001:db8::1"},
		{"zones", trusted, "[fd00::1%eth0]:1234", []string{"fe80::1%eth0, fd00::2%eth0"}, "fe80::1"},
		{"IPv4-mapped", trusted, "[::ffff:10.0.0.1]:1234", []string{"::ffff:1.1.1.1, ::ffff:10.0.0.2"}, "1.1.1.1"},
		{"IPv4-mapped prefix", prefixes("::ffff:10.0.0.0/104"), proxy, []string{"1.1.1.1"}, "1.1.1.1"},

		{"unix socket", trusted, "@", []string{"1.1.1.1"}, "none"},
		{"empty RemoteAddr", trusted, "", []string{"1.1.1.1"}, "none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{"X-Real-Ip": {"9.9.9.9"}} // Never read.
			if tt.xff != nil {
				header["X-Forwarded-For"] = tt.xff
			}
			cfg := clientip.Config{TrustedProxies: tt.trusted}
			if got := resolve(t, cfg, tt.remoteAddr, header); got != tt.want {
				t.Errorf("client IP = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestSingleValueHeader(t *testing.T) {
	cfg := clientip.Config{TrustedProxies: prefixes("10.0.0.0/8"), Header: "cf-connecting-ip"}
	tests := []struct {
		name       string
		remoteAddr string
		values     []string
		want       string
	}{
		{"set", "10.0.0.1:1", []string{"1.1.1.1"}, "1.1.1.1"},
		{"missing", "10.0.0.1:1", nil, "10.0.0.1"},
		{"untrusted peer", "6.6.6.6:1", []string{"1.1.1.1"}, "6.6.6.6"},
		{"malformed", "10.0.0.1:1", []string{"garbage"}, "10.0.0.1"},
		{"list", "10.0.0.1:1", []string{"1.1.1.1, 2.2.2.2"}, "10.0.0.1"},
		{"repeated", "10.0.0.1:1", []string{"1.1.1.1", "2.2.2.2"}, "10.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{"X-Forwarded-For": {"9.9.9.9"}} // Never read.
			if tt.values != nil {
				header["Cf-Connecting-Ip"] = tt.values
			}
			if got := resolve(t, cfg, tt.remoteAddr, header); got != tt.want {
				t.Errorf("client IP = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestConfig(t *testing.T) {
	for name, cfg := range map[string]clientip.Config{
		"invalid prefix":     {TrustedProxies: []netip.Prefix{{}}},
		"wide mapped prefix": {TrustedProxies: prefixes("::ffff:0:0/90")},
		"Forwarded":          {Header: "forwarded"},
	} {
		if _, err := clientip.New(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRateLimitKey(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4":              "1.2.3.4",
		"::ffff:1.2.3.4":       "1.2.3.4",
		"2001:db8:1:2::1":      "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::9": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":      "2001:db8:1:3::/64",
		"fe80::1%eth0":         "fe80::/64",
	} {
		if got := clientip.RateLimitKey(netip.MustParseAddr(in)); got != want {
			t.Errorf("RateLimitKey(%s) = %q, want %q", in, got, want)
		}
	}
	if got := clientip.RateLimitKey(netip.Addr{}); got != "" {
		t.Errorf("RateLimitKey(zero) = %q, want empty", got)
	}
}

func ExampleNew() {
	mw := clientip.MustNew(clientip.Config{
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	})
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr, ok := clientip.FromContext(r.Context())
		fmt.Println(addr, ok)
	}))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	// The client sent 1.1.1.1 itself; the proxy appended its real address.
	r.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.7")
	h.ServeHTTP(httptest.NewRecorder(), r)
	// Output: 203.0.113.7 true
}
