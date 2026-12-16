package realip

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"golang.org/x/net/http/httpguts"
)

func parseCaddyfile(d httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	d.Next()
	if d.NextArg() {
		return nil, d.ArgErr()
	}
	h := new(Handler)
	for d.NextBlock(0) {
		s := Source{Provider: d.Val()}
		if d.NextArg() {
			return nil, d.ArgErr()
		}
		seen := make(map[string]bool)
		for d.NextBlock(1) {
			key := d.Val()
			if seen[key] {
				return nil, d.Errf("duplicate real_ip option %q", key)
			}
			seen[key] = true
			var raw string
			switch key {
			case "headers":
				s.Headers = d.RemainingArgs()
				if len(s.Headers) == 0 {
					return nil, d.ArgErr()
				}
			case "trusted_proxies":
				s.TrustedProxies = d.RemainingArgs()
				if len(s.TrustedProxies) == 0 {
					return nil, d.ArgErr()
				}
			case "trust_all":
				s.TrustAll = true
				if d.NextArg() {
					return nil, d.ArgErr()
				}
			case "zone_id":
				if !d.AllArgs(&s.ZoneID) || s.ZoneID == "" {
					return nil, d.ArgErr()
				}
			case "site_id":
				if !d.AllArgs(&raw) {
					return nil, d.ArgErr()
				}
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || id <= 0 {
					return nil, d.Err("site_id must be a positive integer")
				}
				s.SiteID = id
			case "refresh":
				if !d.AllArgs(&raw) {
					return nil, d.ArgErr()
				}
				interval, err := caddy.ParseDuration(raw)
				if err != nil || interval <= 0 {
					return nil, d.Err("invalid refresh duration")
				}
				s.Refresh = caddy.Duration(interval)
			default:
				return nil, d.Errf("unknown real_ip option %q", key)
			}
		}
		h.Sources = append(h.Sources, s)
	}
	return h, nil
}

// Provision checks every source before starting any background requests.
func (h *Handler) Provision(ctx caddy.Context) error {
	if len(h.Sources) == 0 {
		return fmt.Errorf("real_ip requires at least one source")
	}
	h.rules = make([]*rule, len(h.Sources))
	for i, s := range h.Sources {
		if s.TrustAll && i != len(h.Sources)-1 {
			return fmt.Errorf("trust_all must be the last real_ip source")
		}
		r, err := s.compile()
		if err != nil {
			return fmt.Errorf("real_ip source %d (%s): %w", i+1, s.Provider, err)
		}
		h.rules[i] = r
	}
	for _, r := range h.rules {
		if r.Refresh > 0 {
			go r.watch(ctx, ctx.Slogger(), cloudClient)
		}
	}
	return nil
}

func (s Source) compile() (*rule, error) {
	var header string
	switch s.Provider {
	case "cloudflare":
		header = "CF-Connecting-IP"
	case "edgeone":
		header = "EO-Connecting-IP"
	case "esa":
		header = "ali-real-client-ip"
	case "custom":
		if len(s.Headers) == 0 {
			return nil, fmt.Errorf("custom requires headers")
		}
	default:
		return nil, fmt.Errorf("unknown provider")
	}
	if len(s.Headers) == 0 {
		s.Headers = []string{header}
	}
	for _, name := range s.Headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, fmt.Errorf("invalid header name %q", name)
		}
	}
	if s.ZoneID != "" && (s.Provider != "edgeone" || strings.TrimSpace(s.ZoneID) == "") {
		return nil, fmt.Errorf("zone_id requires an EdgeOne zone")
	}
	if s.SiteID != 0 && (s.Provider != "esa" || s.SiteID < 0) {
		return nil, fmt.Errorf("site_id requires a positive ESA site ID")
	}
	if s.TrustAll || len(s.TrustedProxies) > 0 {
		if (s.TrustAll && len(s.TrustedProxies) > 0) || s.ZoneID != "" || s.SiteID != 0 || s.Refresh != 0 {
			return nil, fmt.Errorf("choose only one of trusted_proxies, trust_all or automatic updates")
		}
		prefixes, err := parseRanges(s.TrustedProxies)
		if err != nil {
			return nil, err
		}
		r := &rule{Source: s}
		r.current.Store(&allowlist{prefixes: prefixes})
		return r, nil
	}
	if s.Provider != "cloudflare" && s.ZoneID == "" && s.SiteID == 0 {
		return nil, fmt.Errorf("missing trusted_proxies, trust_all or provider site identifier")
	}
	if s.Refresh == 0 {
		s.Refresh = caddy.Duration(24 * time.Hour)
		if s.Provider == "edgeone" {
			s.Refresh = caddy.Duration(72 * time.Hour)
		}
	}
	if time.Duration(s.Refresh) < time.Minute {
		return nil, fmt.Errorf("refresh must be at least 1m")
	}
	if _, _, err := s.credentials(); err != nil {
		return nil, err
	}
	return &rule{Source: s}, nil
}

func parseRanges(values []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		if ip, err := netip.ParseAddr(value); err == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(ip, ip.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(value)
		if err != nil || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, fmt.Errorf("invalid trusted IP or CIDR %q", value)
		}
		prefixes = append(prefixes, p.Masked())
	}
	return prefixes, nil
}
