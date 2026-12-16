package sitedefaults_test

import (
	"bytes"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/tossp/caddy-extras"
)

func TestSiteDefaultsOrder(t *testing.T) {
	const site = `http://:8080 {
	bind 127.0.0.1
	proxy 127.0.0.1:9001 {
		header_down Server proxy
		header_down X-Powered-By proxy
	}
	header {
		Server local
		X-Powered-By local
		defer
	}
	vars example value
	site_defaults
	real_ip {
		custom {
			headers X-Real-IP
			trusted_proxies 127.0.0.1
		}
	}
}
`
	adapt := func(options string) []byte {
		t.Helper()
		out, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte(options+site), nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := adapt("")
	want := adapt("{\n\torder site_defaults after real_ip\n}\n")
	if !bytes.Equal(got, want) {
		t.Fatalf("expected site_defaults immediately after real_ip, got %s", got)
	}
}
