package sitedefaults

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestIdentityHeaders(t *testing.T) {
	upstream := http.Header{
		"Server":       {"original", "extra"},
		"X-Powered-By": {"app", "extra"},
		"Via":          {"1.0 upstream", "1.1 Caddy"},
	}
	for _, tc := range []struct{ options, server, poweredBy, via string }{
		{"", "Microsoft-IIS/5.0; PHP/5.0.1", "TossP.com", "1.1 Tsnet"},
		{"server edge\npowered_by off", "edge", "", "1.1 Tsnet"},
		{"server off\npowered_by app2\nvia off", "", "app2", ""},
		{`via "1.1 edge"`, "Microsoft-IIS/5.0; PHP/5.0.1", "TossP.com", "1.1 edge"},
		{"hide_server", "", "", ""},
	} {
		for _, original := range []http.Header{nil, upstream} {
			r := httptest.NewRequest("GET", "/", nil)
			got := serve(t, "site_defaults {\n"+tc.options+"\n}", r, 200, original)
			for name, want := range map[string]string{"Server": tc.server, "X-Powered-By": tc.poweredBy, "Via": tc.via} {
				values := got.Values(name)
				if got.Get(name) != want || len(values) > 1 || (want == "" && len(values) != 0) {
					t.Errorf("%q with upstream %v: %s = %q, want %q", tc.options, original, name, values, want)
				}
			}
		}
	}
}

func TestSecurityDefaults(t *testing.T) {
	upstream := http.Header{"X-Frame-Options": {"DENY"}, "Server": {"example"}}
	r := httptest.NewRequest("GET", "/asset.js", nil)
	got := serve(t, "site_defaults", r, 200, upstream)
	if got.Get("X-Frame-Options") != "DENY" || got.Get("X-Content-Type-Options") != "nosniff" || got.Get("Referrer-Policy") != "origin" ||
		got.Get("Strict-Transport-Security") != "" || got.Get("Cache-Control") != "" {
		t.Fatal(got)
	}
	got = serve(t, `site_defaults {
		hide_server
		overwrite
		hsts 180d
		referrer off
		csp "default-src 'self'"
	}`, r, 200, upstream)
	if got.Get("X-Frame-Options") != "DENY" || got.Get("Server") != "" || got.Get("Referrer-Policy") != "" ||
		got.Get("Strict-Transport-Security") != "max-age=15552000" || got.Get("Content-Security-Policy") != "default-src 'self'" {
		t.Fatal(got)
	}
}

func TestStaticCache(t *testing.T) {
	const config = `site_defaults {
		static_cache {
			paths *.mjs
			exclude /private/*
			max_age 1h
		}
	}`
	const policy = "public, max-age=3600, stale-while-revalidate=5184000, stale-if-error=86400"
	for _, tc := range []struct {
		method, path, requestHeader string
		status                      int
		response                    http.Header
		want                        string
	}{
		{"GET", "/a.mjs?v=1", "", 200, nil, policy},
		{"HEAD", "/a.mjs", "", 200, nil, policy},
		{"POST", "/a.mjs", "", 200, nil, ""},
		{"GET", "/a.js", "", 200, nil, ""},
		{"GET", "/private/a.mjs", "", 200, nil, ""},
		{"GET", "/a.mjs", "", 404, nil, ""},
		{"GET", "/a.mjs", "Cookie", 200, nil, ""},
		{"GET", "/a.mjs", "Authorization", 200, nil, ""},
		{"GET", "/a.mjs", "", 200, http.Header{"Set-Cookie": {"test=1"}}, ""},
		{"GET", "/a.mjs", "", 200, http.Header{"Cache-Control": {"private"}}, "private"},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.requestHeader != "" {
			r.Header.Set(tc.requestHeader, "test")
		}
		if got := serve(t, config, r, tc.status, tc.response).Get("Cache-Control"); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func serve(t *testing.T, config string, r *http.Request, status int, upstream http.Header) http.Header {
	t.Helper()
	m, err := parseCaddyfile(httpcaddyfile.Helper{Dispenser: caddyfile.NewTestDispenser(config)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := caddy.NewContext(caddy.Context{Context: t.Context()})
	defer cancel()
	if err := m.(*caddyhttp.Subroute).Provision(ctx); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r = caddyhttp.PrepareRequest(r, caddy.NewReplacer(), w, new(caddyhttp.Server))
	err = m.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
		for k, v := range upstream {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return w.Result().Header
}
