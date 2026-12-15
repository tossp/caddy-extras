package errorpages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestHTMLNegotiation(t *testing.T) {
	for _, tc := range []struct {
		accept, key, value string
		want               bool
	}{
		{"text/html,application/xhtml+xml,*/*;q=0.8", "Sec-Fetch-Mode", "navigate", true},
		{"text/html;q=0.9,application/json;q=0.1", "", "", true},
		{"", "", "", false},
		{"*/*", "", "", false},
		{"text/html;q=0,*/*", "", "", false},
		{"text/html;q=bad", "", "", false},
		{"application/json,text/html", "", "", false},
		{"application/problem+json,text/html;q=0.7", "", "", false},
		{"text/html", "Content-Type", "application/json; charset=utf-8", false},
		{"text/html", "X-Requested-With", "XMLHttpRequest", false},
		{"text/html", "Sec-Fetch-Mode", "cors", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept", tc.accept)
		if tc.key != "" {
			r.Header.Set(tc.key, tc.value)
		}
		if wantsHTML(r) != tc.want {
			t.Errorf("headers %v: want HTML %t", r.Header, tc.want)
		}
	}
}

func TestSources(t *testing.T) {
	cause := caddyhttp.Error(504, errors.New("private detail"))
	for _, tc := range []struct {
		source, origin string
		show           bool
	}{
		{"", "response", true}, {"", "returned", true}, {"", "route", true},
		{"response", "returned", false}, {"response", "route", false},
		{"caddy", "response", false}, {"caddy", "returned", true}, {"caddy", "route", true},
	} {
		t.Run(tc.source+"/"+tc.origin, func(t *testing.T) {
			h := Handler{Source: tc.source}
			if err := h.Provision(caddy.Context{}); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Accept", "text/html")
			if tc.origin == "route" {
				r = r.WithContext(context.WithValue(r.Context(), caddyhttp.ErrorCtxKey, cause))
			}
			w := httptest.NewRecorder()
			err := h.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				if tc.origin == "returned" {
					return fmt.Errorf("wrapped: %w", cause)
				}
				w.WriteHeader(504)
				_, err := io.WriteString(w, "original")
				return err
			}))
			if tc.origin == "returned" && !tc.show {
				if !errors.Is(err, cause) || w.Body.Len() != 0 {
					t.Fatalf("lost error: %v", err)
				}
				return
			}
			if err != nil || w.Code != 504 {
				t.Fatalf("status %d, err %v", w.Code, err)
			}
			body := w.Body.String()
			if tc.show {
				if !strings.Contains(body, "网关超时") || strings.Contains(body, "private detail") || strings.Contains(body, "original") {
					t.Fatal("wrong error body")
				}
			} else if body != "original" {
				t.Fatal("replaced out-of-scope body")
			}
		})
	}
}

func TestReplacementAndStreaming(t *testing.T) {
	h := Handler{Codes: []int{502}}
	if err := h.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code         int
		kind, method string
		replace      bool
	}{
		{502, "text/plain", "GET", true}, {502, "text/html", "HEAD", true},
		{502, "text/html", "POST", false}, {502, "application/problem+json", "GET", false},
		{504, "text/html", "GET", false}, {200, "text/event-stream", "GET", false},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, "/", nil)
		r.Header.Set("Accept", "text/html")
		err := h.ServeHTTP(w, r, caddyhttp.HandlerFunc(func(out http.ResponseWriter, r *http.Request) error {
			out.Header().Set("Content-Type", tc.kind)
			out.Header().Set("Content-Length", "8")
			out.Header().Set("Content-Encoding", "gzip")
			out.Header().Set("ETag", "stale")
			out.WriteHeader(tc.code)
			// Hide WriterTo so io.Copy exercises the destination's ReaderFrom path.
			if _, err := io.Copy(out, struct{ io.Reader }{strings.NewReader("original")}); err != nil {
				return err
			}
			if err := http.NewResponseController(out).Flush(); err != nil {
				return err
			}
			if tc.replace && (w.Flushed || w.Body.Len() != 0) {
				t.Fatal("leaked original response")
			}
			if !tc.replace && (!w.Flushed || w.Body.String() != "original") {
				t.Fatal("stream delayed")
			}
			return nil
		}))
		if err != nil || w.Code != tc.code {
			t.Fatalf("%+v: status %d, err %v", tc, w.Code, err)
		}
		if !tc.replace {
			if w.Header().Get("ETag") != "stale" {
				t.Fatal("changed original headers")
			}
			continue
		}
		if w.Header().Get("Content-Encoding") != "" || w.Header().Get("ETag") != "" || w.Header().Get("Content-Length") != strconv.Itoa(len(h.bodies[502])) {
			t.Fatal(w.Header())
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 || tc.method == "GET" && !strings.Contains(w.Body.String(), "网关错误") {
			t.Fatal("unexpected body")
		}
	}
}

func TestConfiguration(t *testing.T) {
	for _, h := range []Handler{
		{Theme: "unknown"}, {Source: "unknown"}, {Codes: []int{}}, {Codes: []int{200}},
		{Codes: []int{418, 418}}, {Codes: []int{503}}, {Accent: "red; display:none"},
		{Pages: map[int]Page{502: {"title", "message", "redirect"}}},
	} {
		if err := h.Provision(caddy.Context{}); err == nil {
			t.Errorf("invalid config accepted: %v", h.Codes)
		}
	}
	h := Handler{Codes: []int{503}, Brand: "<b>Test</b>", Pages: map[int]Page{503: {"Service", "<script>alert(1)</script>", "reload"}}}
	data, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"Pages":{"503":{"Title":"Service"`) || strings.Contains(string(data), `"Theme"`) {
		t.Fatal(string(data))
	}
	if err := h.Provision(caddy.Context{}); err != nil {
		t.Fatal(err)
	}
	body := string(h.bodies[503])
	if !strings.Contains(body, "&lt;b&gt;Test") || !strings.Contains(body, "&lt;script&gt;alert(1)") || strings.Contains(body, "<script>alert") {
		t.Fatal("unsafe template expansion")
	}
}
