package sitedefaults

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"
)

func cacheRoute(h httpcaddyfile.Helper) (*caddyhttp.Route, error) {
	if h.NextArg() {
		return nil, h.ArgErr()
	}
	paths := strings.Fields("*.ico *.css *.js *.gif *.webp *.avif *.jpg *.jpeg *.png *.svg *.woff *.woff2")
	var exclude []string
	ages := map[string]string{"max_age": "604800", "stale_while_revalidate": "5184000", "stale_if_error": "86400"}
	seen := make(map[string]bool)
	for nesting := h.Nesting(); h.NextBlock(nesting); {
		key := h.Val()
		args := h.RemainingArgs()
		if len(args) == 0 || seen[key] {
			return nil, h.Errf("missing value or duplicate static_cache option %s", key)
		}
		seen[key] = true
		switch key {
		case "paths":
			paths = args
		case "exclude":
			exclude = args
		default:
			if _, ok := ages[key]; !ok || len(args) != 1 {
				return nil, h.Errf("invalid static_cache option %s", key)
			}
			seconds, err := durationSeconds(h, args[0])
			if err != nil {
				return nil, err
			}
			ages[key] = seconds
		}
	}

	match := caddy.ModuleMap{
		"method": h.JSON([]string{"GET", "HEAD"}),
		"path":   h.JSON(paths),
		"header": h.JSON(http.Header{"Authorization": nil, "Cookie": nil}),
	}
	if len(exclude) > 0 {
		match["not"] = h.JSON([]caddy.ModuleMap{{"path": h.JSON(exclude)}})
	}
	value := "public, max-age=" + ages["max_age"] + ", stale-while-revalidate=" + ages["stale_while_revalidate"] + ", stale-if-error=" + ages["stale_if_error"]
	ops := &headers.HeaderOps{Set: http.Header{"Cache-Control": {value}}}
	require := &caddyhttp.ResponseMatcher{
		StatusCode: []int{http.StatusOK},
		Headers:    http.Header{"Cache-Control": nil, "Set-Cookie": nil},
	}
	return &caddyhttp.Route{
		MatcherSetsRaw: []caddy.ModuleMap{match},
		HandlersRaw:    []json.RawMessage{responseHeaders(ops, require)},
	}, nil
}
