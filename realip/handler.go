// Package realip resolves Caddy client IPs from source-specific proxy headers.
package realip

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() {
	caddy.RegisterModule(Handler{})
	httpcaddyfile.RegisterHandlerDirective("real_ip", parseCaddyfile)
	httpcaddyfile.RegisterDirectiveOrder("real_ip", httpcaddyfile.Before, "tracing")
}

// Handler selects the first source matching the original connection peer.
type Handler struct {
	Sources []Source

	rules []*rule
}

// Source configures one proxy's headers and exactly one trust policy.
type Source struct {
	Provider       string
	Headers        []string       `json:",omitzero"`
	TrustedProxies []string       `json:",omitzero"`
	TrustAll       bool           `json:",omitzero"`
	ZoneID         string         `json:",omitzero"`
	SiteID         int64          `json:",omitzero"`
	Refresh        caddy.Duration `json:",omitzero"`
}

type rule struct {
	Source
	current atomic.Pointer[allowlist]
}

type allowlist struct {
	prefixes []netip.Prefix
	expires  time.Time
}

func (a *allowlist) contains(ip netip.Addr) bool {
	return slices.ContainsFunc(a.prefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// CaddyModule describes the real_ip HTTP handler.
func (Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.real_ip",
		New: func() caddy.Module { return new(Handler) },
	}
}

// ServeHTTP updates the native Caddy variable without changing the transport peer
// or granting blanket trust to forwarded host and scheme headers.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	peer, ok := parseIP(r.RemoteAddr)
	if ok {
		ip := h.resolve(peer, r.Header).String()
		caddyhttp.SetVar(r.Context(), caddyhttp.ClientIPVarKey, ip)
		r.Context().Value(caddy.ReplacerCtxKey).(*caddy.Replacer).Set("real_ip", ip)
	}
	return next.ServeHTTP(w, r)
}

func (h *Handler) resolve(peer netip.Addr, headers http.Header) netip.Addr {
	for _, rule := range h.rules {
		list := rule.current.Load()
		// An unavailable earlier policy must not demote its peers to a
		// broader policy (especially trust_all) with different headers.
		if list == nil || (!list.expires.IsZero() && time.Now().After(list.expires)) {
			return peer
		}
		if !rule.TrustAll && !list.contains(peer) {
			continue
		}
		for _, name := range rule.Headers {
			if addr, ok := list.client(headers.Values(name)); ok {
				return addr
			}
		}
		return peer
	}
	return peer
}

func (a *allowlist) client(lines []string) (netip.Addr, bool) {
	for _, line := range slices.Backward(lines) {
		for {
			i := strings.LastIndexByte(line, ',')
			addr, ok := parseIP(strings.TrimSpace(line[i+1:]))
			// Never skip a malformed hop and accept an unverified prefix.
			if !ok || !a.contains(addr) {
				return addr, ok
			}
			if i < 0 {
				break
			}
			line = line[:i]
		}
	}
	return netip.Addr{}, false
}

func parseIP(s string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		pair, err := netip.ParseAddrPort(s)
		if err != nil {
			return netip.Addr{}, false
		}
		addr = pair.Addr()
	}
	return addr.Unmap(), addr.Zone() == ""
}
