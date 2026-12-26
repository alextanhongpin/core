// Package clientip finds the IP address of the client behind trusted proxies.
//
// Headers such as X-Forwarded-For are written by anyone, so they are only read
// when the request comes from a proxy you trust, and only as far as trusted
// proxies vouch for them.
package clientip

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/alextanhongpin/core/http/contextkey"
)

const forwardedFor = "X-Forwarded-For"

var addrKey = contextkey.New[netip.Addr]("client_ip")

// Config configures New. The zero value always uses the direct peer.
type Config struct {
	// TrustedProxies are the addresses of your own proxies and load balancers.
	// Keep them narrow: anyone who can connect from a trusted address can
	// choose the client IP. If empty, Header is never read.
	TrustedProxies []netip.Prefix

	// Header is the only header that is read. Default X-Forwarded-For, which
	// is read as a list. Any other header, such as X-Real-IP or
	// CF-Connecting-IP, must hold a single address, and your proxy must
	// overwrite whatever value the client sent.
	Header string
}

// New returns HTTP middleware that stores the client IP in the request
// context, where FromContext finds it. r.RemoteAddr is not modified.
//
//   - If the direct peer is not trusted, the peer is the client.
//   - X-Forwarded-For is walked from right to left, and the first address that
//     is not trusted is the client. If all are trusted, it is the leftmost.
//   - A malformed entry stops the walk at the last trusted address before it.
//   - If the peer has no IP address, such as on a unix socket, nothing is
//     stored.
//
// Addresses are stored without zone, and IPv4-mapped IPv6 as IPv4.
func New(cfg Config) (func(http.Handler) http.Handler, error) {
	res, err := newResolver(cfg)
	if err != nil {
		return nil, err
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if addr, ok := res.resolve(r); ok {
				r = r.WithContext(addrKey.WithValue(r.Context(), addr))
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// MustNew is like New but panics on error. Use it for startup configuration
// that is known to be valid.
func MustNew(cfg Config) func(http.Handler) http.Handler {
	mw, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return mw
}

// FromContext returns the client IP stored by the middleware, and false if
// there is none.
func FromContext(ctx context.Context) (netip.Addr, bool) {
	return addrKey.Value(ctx)
}

// RateLimitKey returns the key to rate limit addr by: the address itself for
// IPv4, and the /64 prefix for IPv6, because one client usually owns a whole
// /64 and could use a new address for every request. It returns "" for the zero
// Addr.
func RateLimitKey(addr netip.Addr) string {
	addr = addr.Unmap()
	if !addr.Is6() {
		if !addr.IsValid() {
			return ""
		}
		return addr.String()
	}
	prefix, _ := addr.Prefix(64) // Only fails for more than 128 bits.
	return prefix.String()
}

type resolver struct {
	trusted []netip.Prefix
	header  string
}

func newResolver(cfg Config) (*resolver, error) {
	res := &resolver{header: http.CanonicalHeaderKey(cfg.Header)}
	switch res.header {
	case "":
		res.header = forwardedFor
	case "Forwarded":
		return nil, errors.New("clientip: the Forwarded header is not supported")
	}
	for _, p := range cfg.TrustedProxies {
		if !p.IsValid() {
			return nil, errors.New("clientip: invalid prefix in TrustedProxies")
		}
		// Addresses are unmapped before they are compared, so prefixes must be too.
		if p.Addr().Is4In6() {
			if p.Bits() < 96 {
				return nil, fmt.Errorf("clientip: trusted proxy %s is wider than all of IPv4", p)
			}
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		res.trusted = append(res.trusted, p)
	}
	return res, nil
}

func (res *resolver) resolve(r *http.Request) (netip.Addr, bool) {
	peer, ok := parseAddr(r.RemoteAddr)
	if !ok || !res.isTrusted(peer) {
		return peer, ok
	}

	lines := r.Header.Values(res.header)
	if res.header != forwardedFor {
		// With several values there is no telling which one the proxy wrote.
		if len(lines) == 1 {
			if addr, ok := parseAddr(lines[0]); ok {
				return addr, true
			}
		}
		return peer, true
	}

	// Several lines are equivalent to one line joined with commas.
	last := peer
	rest, more := strings.Join(lines, ","), len(lines) > 0
	for more {
		entry := rest
		i := strings.LastIndexByte(rest, ',')
		if more = i >= 0; more {
			rest, entry = rest[:i], rest[i+1:]
		}
		addr, ok := parseAddr(entry)
		if !ok {
			break
		}
		last = addr
		if !res.isTrusted(addr) {
			break
		}
	}
	return last, true
}

func (res *resolver) isTrusted(addr netip.Addr) bool {
	for _, p := range res.trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// parseAddr parses an address with optional port, and brackets if IPv6.
func parseAddr(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	addr, err := netip.ParseAddr(s)
	if err != nil {
		if strings.HasSuffix(s, "]") {
			s += ":0"
		}
		ap, err := netip.ParseAddrPort(s)
		if err != nil {
			return netip.Addr{}, false
		}
		addr = ap.Addr()
	}
	return addr.WithZone("").Unmap(), true
}
