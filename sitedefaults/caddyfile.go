// Package sitedefaults expands site_defaults into native Caddy response header rules.
package sitedefaults

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"
)

func init() {
	httpcaddyfile.RegisterHandlerDirective("site_defaults", parseCaddyfile)
	httpcaddyfile.RegisterDirectiveOrder("site_defaults", httpcaddyfile.Before, "header")
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	h.Next()
	if h.NextArg() {
		return nil, h.ArgErr()
	}
	values := http.Header{}
	values.Set("X-Frame-Options", "SAMEORIGIN")
	values.Set("X-Content-Type-Options", "nosniff")
	values.Set("Referrer-Policy", "origin")
	seen := make(map[string]bool)
	var cache *caddyhttp.Route
	for h.NextBlock(0) {
		key := h.Val()
		if seen[key] {
			return nil, h.Errf("duplicate site_defaults option %s", key)
		}
		seen[key] = true
		switch key {
		case "hide_server", "overwrite":
			if h.NextArg() {
				return nil, h.ArgErr()
			}
		case "static_cache":
			var err error
			cache, err = cacheRoute(h)
			if err != nil {
				return nil, err
			}
		default:
			if err := securityHeader(h, key, values); err != nil {
				return nil, err
			}
		}
	}

	var security caddyhttp.Route
	if seen["hide_server"] {
		security.HandlersRaw = append(security.HandlersRaw, responseHeaders(&headers.HeaderOps{Delete: []string{"Server", "X-Powered-By"}}, nil))
	}
	// Each missing header needs its own matcher. A shared matcher would skip
	// all defaults whenever an upstream provided even one of the fields.
	for _, name := range slices.Sorted(maps.Keys(values)) {
		var require *caddyhttp.ResponseMatcher
		if !seen["overwrite"] {
			require = &caddyhttp.ResponseMatcher{Headers: http.Header{name: nil}}
		}
		ops := &headers.HeaderOps{Set: http.Header{name: values[name]}}
		security.HandlersRaw = append(security.HandlersRaw, responseHeaders(ops, require))
	}
	routes := caddyhttp.RouteList{security}
	if cache != nil {
		routes = append(routes, *cache)
	}
	return &caddyhttp.Subroute{Routes: routes}, nil
}

func securityHeader(h httpcaddyfile.Helper, key string, values http.Header) error {
	var value string
	if !h.AllArgs(&value) || value == "" {
		return h.ArgErr()
	}
	var name string
	switch key {
	case "frame":
		name = "X-Frame-Options"
		if value != "SAMEORIGIN" && value != "DENY" && value != "off" {
			return h.Err("frame must be SAMEORIGIN, DENY or off")
		}
	case "referrer":
		name = "Referrer-Policy"
	case "nosniff":
		if value != "off" {
			return h.Err("expected nosniff off")
		}
		name = "X-Content-Type-Options"
	case "csp":
		name = "Content-Security-Policy"
	case "csp_report_only":
		name = "Content-Security-Policy-Report-Only"
	case "hsts":
		seconds, err := durationSeconds(h, value)
		if err != nil {
			return err
		}
		name, value = "Strict-Transport-Security", "max-age="+seconds
	default:
		return h.Errf("unknown site_defaults option %s", key)
	}
	if value == "off" {
		values.Del(name)
	} else {
		values.Set(name, value)
	}
	return nil
}

func durationSeconds(h httpcaddyfile.Helper, value string) (string, error) {
	d, err := caddy.ParseDuration(value)
	if err != nil || d < 0 || d%time.Second != 0 {
		return "", h.Errf("expected a non-negative duration in whole seconds, got %q", value)
	}
	return strconv.FormatInt(int64(d/time.Second), 10), nil
}

func responseHeaders(ops *headers.HeaderOps, require *caddyhttp.ResponseMatcher) json.RawMessage {
	handler := headers.Handler{Response: &headers.RespHeaderOps{HeaderOps: ops, Deferred: true, Require: require}}
	return caddyconfig.JSONModuleObject(handler, "handler", "headers", nil)
}
