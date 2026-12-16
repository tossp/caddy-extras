package realip

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestSources(t *testing.T) {
	h := Handler{Sources: []Source{
		{Provider: "cloudflare", TrustedProxies: []string{"192.0.2.1"}},
		{Provider: "edgeone", TrustedProxies: []string{"192.0.2.2"}},
		{Provider: "esa", TrustedProxies: []string{"2001:db8:1::/48"}},
		{Provider: "custom", TrustedProxies: []string{"10.0.0.0/8", "2001:db8:2::/48"}, Headers: []string{"X-First", "X-Forwarded-For"}},
	}}
	if err := h.Provision(caddy.Context{Context: t.Context()}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, first string
		chain             []string
		want              string
	}{
		{"cloudflare", "192.0.2.1", "", nil, "198.51.100.1"},
		{"edgeone", "192.0.2.2", "", nil, "198.51.100.2"},
		{"esa", "2001:db8:1::1", "", nil, "2001:db8::3"},
		{"spoof", "192.0.2.3", "203.0.113.2", nil, "192.0.2.3"},
		{"wrong provider headers", "10.0.0.1", "", nil, "10.0.0.1"},
		{"priority", "10.0.0.1", "203.0.113.1:443", []string{"198.51.100.7"}, "203.0.113.1"},
		{"repeated headers", "10.0.0.1", "bad", []string{"203.0.113.7, [2001:db8::9]:8080", "10.2.3.4, 2001:db8:2::4"}, "2001:db8::9"},
		{"spoofed prefix", "10.0.0.1", "", []string{"203.0.113.7, 198.51.100.5, 10.0.0.9"}, "198.51.100.5"},
		{"malformed hop", "10.0.0.1", "", []string{"203.0.113.7, bad, 10.0.0.9"}, "10.0.0.1"},
		{"trusted hops only", "10.0.0.1", "", []string{"10.0.0.9"}, "10.0.0.1"},
		{"mapped IPv4", "10.0.0.1", "::ffff:203.0.113.4", nil, "203.0.113.4"},
		{"zone rejected", "10.0.0.1", "fe80::1%eth0", nil, "10.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := make(http.Header)
			headers.Set("CF-Connecting-IP", "198.51.100.1")
			headers.Set("EO-Connecting-IP", "198.51.100.2")
			headers.Set("Ali-Real-Client-IP", "2001:db8::3")
			headers.Set("X-First", tc.first)
			headers["X-Forwarded-For"] = tc.chain
			if got := h.resolve(netip.MustParseAddr(tc.peer), headers); got.String() != tc.want {
				t.Fatalf("got %v, want %s", got, tc.want)
			}
		})
	}
}

func TestCaddyVariables(t *testing.T) {
	h := Handler{Sources: []Source{
		{Provider: "edgeone", TrustedProxies: []string{"192.0.2.1"}},
		{Provider: "custom", TrustAll: true, Headers: []string{"X-Forwarded-For"}},
	}}
	if err := h.Provision(caddy.Context{Context: t.Context()}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ peer, want string }{
		{"192.0.2.1:123", "192.0.2.1"}, // no fallthrough when EO header is missing
		{"[2001:db8::1]:443", "198.51.100.5"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", "203.0.113.5, 198.51.100.5")
		repl := caddy.NewReplacer()
		w := httptest.NewRecorder()
		r = caddyhttp.PrepareRequest(r, repl, w, &caddyhttp.Server{})
		err := h.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			if got := repl.ReplaceAll("{real_ip}|{http.vars.client_ip}", ""); got != tc.want+"|"+tc.want {
				t.Errorf("got %s, want both %s", got, tc.want)
			}
			if r.RemoteAddr != tc.peer || caddyhttp.GetVar(r.Context(), caddyhttp.TrustedProxyVarKey) != false {
				t.Error("peer or forwarded trust changed")
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
		if err != nil || w.Code != http.StatusNoContent {
			t.Fatalf("next handler: %v, status %d", err, w.Code)
		}
	}
}

func TestConfiguration(t *testing.T) {
	for _, name := range []string{"TENCENTCLOUD_SECRET_ID", "TENCENTCLOUD_SECRET_KEY", "ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET"} {
		t.Setenv(name, "")
	}
	parse := func(input string) (*Handler, error) {
		m, err := parseCaddyfile(httpcaddyfile.Helper{Dispenser: caddyfile.NewTestDispenser("real_ip {\n" + input + "\n}")})
		if err != nil {
			return nil, err
		}
		return m.(*Handler), nil
	}
	h, err := parse("cloudflare\nedgeone {\ntrust_all\n}")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(h)
	if err != nil || string(b) != `{"Sources":[{"Provider":"cloudflare"},{"Provider":"edgeone","TrustAll":true}]}` {
		t.Fatalf("JSON %s: %v", b, err)
	}
	r, err := h.Sources[0].compile()
	if err != nil || r.Refresh != caddy.Duration(24*time.Hour) {
		t.Fatalf("cloudflare defaults: %v, %v", r, err)
	}
	for _, input := range []string{
		"", "other", "edgeone", "esa", "custom {\ntrust_all\n}", "custom {\nheaders X-IP\n}",
		"cloudflare {\ntrusted_proxies bad\n}", "edgeone {\ntrusted_proxies 0.0.0.0/0\n}",
		"custom {\nheaders bad:name\ntrust_all\n}", "cloudflare {\nrefresh 1s\n}",
		"esa {\ntrust_all\n}\ncloudflare", "edgeone {\nzone_id zone-test\n}", "esa {\nsite_id 123\n}",
		"esa {\nsite_id 0\n}", "edgeone {\nsite_id 123\n}", "cloudflare {\ntrust_all true\n}",
		"cloudflare {\ntrust_all\ntrusted_proxies ::1\n}", "cloudflare {\nunknown\n}",
		"edgeone {\ntrust_all\ntrust_all\n}", "esa {\nsite_id 123\ntrusted_proxies ::1\n}",
	} {
		bad, err := parse(input)
		if err == nil && bad.Provision(caddy.Context{Context: t.Context()}) == nil {
			t.Errorf("accepted invalid config %q", input)
		}
	}
}
