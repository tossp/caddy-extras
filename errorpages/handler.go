// Package errorpages serves embedded HTTP error pages in Caddy.
package errorpages

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func init() {
	caddy.RegisterModule(Handler{})
	httpcaddyfile.RegisterHandlerDirective("error_pages", parseCaddyfile)
	httpcaddyfile.RegisterDirectiveOrder("error_pages", httpcaddyfile.Before, "intercept")
}

// Handler replaces selected responses, returned Caddy errors, or both.
type Handler struct {
	Source   string       `json:",omitzero"`
	Codes    []int        `json:",omitzero"`
	Theme    string       `json:",omitzero"`
	Accent   string       `json:",omitzero"`
	Brand    string       `json:",omitzero"`
	English  string       `json:",omitzero"`
	Subtitle string       `json:",omitzero"`
	Pages    map[int]Page `json:",omitzero"`

	bodies map[int][]byte
}

// CaddyModule describes the error_pages HTTP handler.
func (Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.error_pages",
		New: func() caddy.Module { return new(Handler) },
	}
}

// ServeHTTP handles both the ordinary middleware chain and handle_errors routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	if !wantsHTML(r) {
		return next.ServeHTTP(w, r)
	}
	if cause, ok := r.Context().Value(caddyhttp.ErrorCtxKey).(error); ok {
		if code := h.errorCode(cause); code != 0 {
			return writePage(w, r, code, h.bodies[code])
		}
		return next.ServeHTTP(w, r)
	}

	rw := &pageWriter{ResponseWriterWrapper: &caddyhttp.ResponseWriterWrapper{ResponseWriter: w}}
	if h.Source != "caddy" {
		rw.pages = h.bodies
	}
	err := next.ServeHTTP(rw, r)
	if err == nil && rw.replace != 0 {
		return writePage(w, r, rw.replace, h.bodies[rw.replace])
	}
	if err != nil && !rw.committed {
		if code := h.errorCode(err); code != 0 {
			return writePage(w, r, code, h.bodies[code])
		}
	}
	return err
}

func (h *Handler) errorCode(err error) int {
	he, ok := errors.AsType[caddyhttp.HandlerError](err)
	if !ok || h.Source == "response" || h.bodies[he.StatusCode] == nil {
		return 0
	}
	return he.StatusCode
}

func wantsHTML(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" && mode != "navigate" {
		return false
	}
	if r.Header.Get("X-Requested-With") != "" {
		return false
	}
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		kind, _, err := mime.ParseMediaType(contentType)
		if err != nil || isJSON(kind) {
			return false
		}
	}
	return prefersHTML(r.Header.Values("Accept"))
}

func prefersHTML(accept []string) bool {
	var html, json float64
	for _, line := range accept {
		for item := range strings.SplitSeq(line, ",") {
			kind, params, err := mime.ParseMediaType(item)
			if err != nil {
				continue
			}
			q := 1.0
			if raw, ok := params["q"]; ok {
				q, err = strconv.ParseFloat(raw, 64)
				if err != nil || !(q > 0 && q <= 1) {
					continue
				}
			}
			switch {
			case kind == "text/html":
				html = max(html, q)
			case isJSON(kind):
				json = max(json, q)
			}
		}
	}
	return html > json
}

func isJSON(kind string) bool {
	return kind == "application/json" || strings.HasSuffix(kind, "+json")
}

// Only the selected status is held back. Discard its original body as it arrives.
type pageWriter struct {
	*caddyhttp.ResponseWriterWrapper
	pages     map[int][]byte
	committed bool
	replace   int
}

func (w *pageWriter) WriteHeader(code int) {
	if w.committed {
		return
	}
	if code < 200 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.committed = true
	if w.pages[code] != nil && replaceable(w.Header()) {
		w.replace = code
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func replaceable(header http.Header) bool {
	if header.Get("Content-Disposition") != "" {
		return false
	}
	kind, _, _ := strings.Cut(header.Get("Content-Type"), ";")
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "text/html", "text/plain":
		return true
	}
	return false
}

func (w *pageWriter) Write(p []byte) (int, error) {
	w.committed = true
	if w.replace != 0 {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}

func (w *pageWriter) ReadFrom(r io.Reader) (int64, error) {
	w.committed = true
	if w.replace != 0 {
		return io.Copy(io.Discard, r)
	}
	return w.ResponseWriterWrapper.ReadFrom(r)
}

func (w *pageWriter) FlushError() error {
	if w.replace != 0 {
		return nil
	}
	w.committed = true
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func writePage(w http.ResponseWriter, r *http.Request, code int, body []byte) error {
	header := w.Header()
	for _, name := range []string{"Content-Encoding", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Digest", "Content-Digest", "Content-MD5", "Trailer"} {
		header.Del(name)
	}
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	if r.Method == http.MethodHead {
		return nil
	}
	_, err := w.Write(body)
	return err
}
