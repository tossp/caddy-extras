package proxy

import (
	"bytes"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig"
)

func TestProxyExpansion(t *testing.T) {
	for _, tc := range []struct{ short, native string }{
		{"proxy h2c://localhost:9000", "reverse_proxy h2c://localhost:9000"},
		{`proxy /api/* https://localhost:9000 {
			real_ip
			transport http {
				tls_server_name example.com
			}
			forwarded_for
			host example.com
			proto https
			strip Via X-CDN-*
			streaming
			error_pages
		}`, `error_pages /api/* {
			source response
		}
		reverse_proxy /api/* https://localhost:9000 {
			transport http {
				tls_server_name example.com
			}
			header_up X-Real-Ip {client_ip}
			header_up X-Forwarded-For {client_ip}
			header_up Host example.com
			header_up X-Forwarded-Host example.com
			header_up X-Forwarded-Proto https
			header_up -Via
			header_up -X-CDN-*
			flush_interval -1
		}`},
	} {
		got, err := adapt(tc.short)
		if err != nil {
			t.Fatal(err)
		}
		want, err := adapt(tc.native)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("got %s\nwant %s", got, want)
		}
	}
}

func TestInvalidProxyOptions(t *testing.T) {
	for _, option := range []string{"host", "proto ftp", "strip", "real_ip yes", "streaming\nstreaming", "streaming\nflush_interval 1s", "real_ip\nheader_up X-Test test", "error_pages {\nreal_ip\n}"} {
		if _, err := adapt("proxy localhost:9000 {\n" + option + "\n}"); err == nil {
			t.Errorf("accepted %q", option)
		}
	}
}

func adapt(body string) ([]byte, error) {
	out, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte("http://:8080 {\n"+body+"\n}\n"), nil)
	return out, err
}
