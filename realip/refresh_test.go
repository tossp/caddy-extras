package realip

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
)

func TestSignatures(t *testing.T) {
	// Fixed test vectors calculated independently with Node.js crypto.
	now := time.Unix(1767323045, 0).UTC()
	edge, err := edgeRequest(t.Context(), "zone-test", "fake-id", "fake-secret", now)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(edge.Body)
	if err != nil || string(payload) != `{"ZoneId":"zone-test"}` || edge.Method != "POST" || edge.Header.Get("X-TC-Version") != "2022-09-01" {
		t.Fatalf("unexpected EdgeOne payload: %s, %v", payload, err)
	}
	if got := edge.Header.Get("Authorization"); got != "TC3-HMAC-SHA256 Credential=fake-id/2026-01-02/teo/tc3_request, SignedHeaders=content-type;host;x-tc-action, Signature=ad32ff2bda78e5a50607d8d191f835a0072607250c1832e2a1d9cdc5ed66a9c1" {
		t.Fatalf("TC3 signature mismatch: %s", got)
	}
	esa, err := esaRequest(t.Context(), 123, "fake-id", "fake-secret", now, "n-123")
	if err != nil {
		t.Fatal(err)
	}
	if esa.Method != "GET" || esa.URL.RawQuery != "SiteId=123" || esa.Header.Get("X-Acs-Action") != "GetOriginProtection" {
		t.Fatal("unexpected ESA request")
	}
	if got := esa.Header.Get("Authorization"); got != "ACS3-HMAC-SHA256 Credential=fake-id,SignedHeaders=host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version,Signature=55e239ec203a995b9a95cdf1f349c197091e40c270d4d9f243045c0ceaa28c19" {
		t.Fatalf("ACS3 signature mismatch: %s", got)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRefresh(t *testing.T) {
	for _, name := range []string{"TENCENTCLOUD_SECRET_ID", "TENCENTCLOUD_SECRET_KEY", "ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET"} {
		t.Setenv(name, "fake")
	}
	for _, tc := range []struct {
		source                Source
		host, valid, disabled string
	}{
		{Source{Provider: "cloudflare"}, "api.cloudflare.com",
			`{"success":true,"result":{"ipv4_cidrs":["192.0.2.0/24"],"ipv6_cidrs":["2001:db8::/32"]}}`, ""},
		{Source{Provider: "edgeone", ZoneID: "zone-test"}, "teo.tencentcloudapi.com",
			`{"Response":{"OriginACLInfo":{"Status":"online","CurrentOriginACL":{"EntireAddresses":{"IPv4":["192.0.2.0/24"],"IPv6":["2001:db8::/32"]}},"NextOriginACL":{"EntireAddresses":{"IPv4":["198.51.100.0/24"]}}}}}`,
			`{"Response":{"OriginACLInfo":{"Status":"offline"}}}`},
		{Source{Provider: "esa", SiteID: 123}, "esa.cn-hangzhou.aliyuncs.com",
			`{"OriginProtection":"on","CurrentIPWhitelist":{"IPv4":["192.0.2.0/24"],"IPv6":["2001:db8::/32"]},"LatestIPWhitelist":{"IPv4":["198.51.100.0/24"]}}`,
			`{"OriginProtection":"off"}`},
	} {
		t.Run(tc.source.Provider, func(t *testing.T) {
			r, err := tc.source.compile()
			if err != nil {
				t.Fatal(err)
			}
			status, body := 503, "unavailable"
			client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if req.Host != tc.host || req.URL.Scheme != "https" || (req.Header.Get("Authorization") == "") != (tc.source.Provider == "cloudflare") {
					t.Fatal("unexpected host or authorization")
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			fallback, err := (Source{Provider: "custom", Headers: []string{"X-IP"}, TrustAll: true}).compile()
			if err != nil {
				t.Fatal(err)
			}
			h := Handler{rules: []*rule{r, fallback}}
			peer := netip.MustParseAddr("192.0.2.1")
			headers := make(http.Header)
			headers.Set("X-IP", "203.0.113.1")
			headers.Set(r.Headers[0], "203.0.113.2")
			if r.update(t.Context(), client) == nil || h.resolve(peer, headers) != peer {
				t.Fatal("initial failure widened trust")
			}
			status, body = 200, tc.valid
			if err := r.update(t.Context(), client); err != nil {
				t.Fatal(err)
			}
			before := r.current.Load()
			if h.resolve(peer, headers).String() != "203.0.113.2" || !before.contains(netip.MustParseAddr("2001:db8::1")) || before.contains(netip.MustParseAddr("198.51.100.1")) {
				t.Fatal("unexpected current ranges")
			}
			for _, invalid := range []string{`{}`, `bad`, strings.Replace(tc.valid, "2001:db8::/32", "::/0", 1)} {
				body = invalid
				if r.update(t.Context(), client) == nil || r.current.Load() != before {
					t.Fatal("bad response replaced valid snapshot")
				}
			}
			r.current.Store(&allowlist{prefixes: before.prefixes, expires: time.Now().Add(-time.Minute)})
			if h.resolve(peer, headers) != peer {
				t.Fatal("expired ranges allowed trust_all fallback")
			}
			body = strings.Replace(tc.valid, "192.0.2.0/24", "198.51.100.0/24", 1)
			if err := r.update(t.Context(), client); err != nil || r.current.Load().contains(peer) || !r.current.Load().contains(netip.MustParseAddr("198.51.100.1")) {
				t.Fatalf("replacement failed: %v", err)
			}
			if tc.disabled != "" {
				body = tc.disabled
				if !errors.Is(r.update(t.Context(), client), errDisabled) || r.current.Load() != nil {
					t.Fatal("disabled source retained trust")
				}
			}
		})
	}
}

func TestWatchCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r := &rule{Source: Source{Provider: "cloudflare", Refresh: caddy.Duration(time.Millisecond)}}
	started := make(chan struct{})
	done := make(chan struct{})
	calls := 0
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			const body = `{"success":true,"result":{"ipv4_cidrs":["192.0.2.0/24"]}}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		close(started)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	go func() {
		defer close(done)
		r.watch(ctx, slog.Default(), client)
	}()
	select {
	case <-started:
		if r.current.Load() == nil {
			t.Fatal("missing initial list")
		}
	case <-ctx.Done():
		t.Fatal("no automatic refresh")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watcher did not cancel in-flight request")
	}
}
