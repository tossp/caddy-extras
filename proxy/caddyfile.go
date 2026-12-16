// Package proxy expands the proxy directive into Caddy's reverse proxy and optional error pages.
package proxy

import (
	"net/http"

	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
	"github.com/tossp/caddy-extras/errorpages"
)

func init() {
	httpcaddyfile.RegisterDirective("proxy", parseCaddyfile)
	httpcaddyfile.RegisterDirectiveOrder("proxy", httpcaddyfile.Before, "reverse_proxy")
}

func parseCaddyfile(h httpcaddyfile.Helper) ([]httpcaddyfile.ConfigValue, error) {
	h.Next()
	matcher, err := h.ExtractMatcherSet()
	if err != nil {
		return nil, err
	}
	h.Next()
	if len(h.RemainingArgs()) == 0 {
		return nil, h.Err("proxy requires at least one upstream address")
	}

	ops := &headers.HeaderOps{Set: make(http.Header)}
	seen, err := extractOptions(h, ops)
	if err != nil {
		return nil, err
	}
	h.Reset()
	rp := new(reverseproxy.Handler)
	if err := rp.UnmarshalCaddyfile(h.Dispenser); err != nil {
		return nil, err
	}
	if err := rp.FinalizeUnmarshalCaddyfile(h); err != nil {
		return nil, err
	}
	if seen["streaming"] {
		if seen["flush_interval"] {
			return nil, h.Err("streaming conflicts with flush_interval")
		}
		rp.FlushInterval = -1
	}
	if len(ops.Set)+len(ops.Delete) > 0 {
		if rp.Headers == nil {
			rp.Headers = new(headers.Handler)
		}
		if rp.Headers.Request != nil {
			return nil, h.Err("use either proxy header shortcuts or header_up")
		}
		rp.Headers.Request = ops
	}
	var routes []httpcaddyfile.ConfigValue
	if seen["error_pages"] {
		routes = h.NewRoute(matcher, &errorpages.Handler{Source: "response"})
	}
	return append(routes, h.NewRoute(matcher, rp)...), nil
}

func extractOptions(h httpcaddyfile.Helper, ops *headers.HeaderOps) (map[string]bool, error) {
	// Remove only our shorthand options. Caddy parses the remaining tokens,
	// including nested transport and handle_response blocks, in their original order.
	seen := make(map[string]bool)
	for h.NextBlock(0) {
		name := h.Val()
		switch name {
		case "real_ip", "forwarded_for", "host", "proto", "strip", "streaming", "error_pages":
		default:
			if name == "flush_interval" {
				seen[name] = true
			}
			h.NextSegment()
			continue
		}
		if seen[name] && name != "strip" {
			return nil, h.Errf("duplicate proxy option %s", name)
		}
		seen[name] = true
		args := h.RemainingArgs()
		if h.NextBlock(1) || h.Val() == "}" {
			return nil, h.Errf("proxy option %s does not accept a block", name)
		}
		switch name {
		case "host":
			if len(args) != 1 || args[0] == "" {
				return nil, h.ArgErr()
			}
			ops.Set.Set("Host", args[0])
			ops.Set.Set("X-Forwarded-Host", args[0])
		case "proto":
			if len(args) != 1 || (args[0] != "http" && args[0] != "https") {
				return nil, h.Err("proto must be http or https")
			}
			ops.Set.Set("X-Forwarded-Proto", args[0])
		case "strip":
			if len(args) == 0 {
				return nil, h.ArgErr()
			}
			ops.Delete = append(ops.Delete, args...)
		default:
			if len(args) != 0 {
				return nil, h.ArgErr()
			}
			if name == "real_ip" {
				ops.Set.Set("X-Real-IP", "{http.vars.client_ip}")
			}
			if name == "forwarded_for" {
				ops.Set.Set("X-Forwarded-For", "{http.vars.client_ip}")
			}
		}
		h.DeleteN(1 + len(args))
	}
	return seen, nil
}
