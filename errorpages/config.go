package errorpages

import (
	"bytes"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"regexp"
	"strconv"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

// Page defines the copy and button action for one status code.
type Page struct {
	Title   string
	Message string
	Action  string
}

var defaults = map[int]Page{
	418: {"访问被拒绝", "您的请求已被内置WAF安全防护拦截。\n检测到可疑行为，访问被阻止。", "back"},
	444: {"访问被拦截", "您的请求已被社区情报规则安全防护拦截。\n如果您认为这是误报，请联系网站管理员。", "back"},
	502: {"网关错误", "上游服务器失效，请稍后重试。\n我们正在努力解决这个问题。", "reload"},
	504: {"网关超时", "上游服务器响应超时，请稍后重试。\n我们正在努力解决这个问题。", "reload"},
}

//go:embed assets/*.html assets/*.css assets/*.js
var assets embed.FS

//go:embed assets/error.ico
var favicon []byte

var iconBase64 = base64.StdEncoding.EncodeToString(favicon)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Provision validates the configuration and renders immutable pages once at load time.
func (h *Handler) Provision(caddy.Context) error {
	switch h.Source {
	case "", "both", "response", "caddy":
	default:
		return fmt.Errorf("invalid source %q (want both, response or caddy)", h.Source)
	}
	switch h.Theme {
	case "":
		h.Theme = "enter-data"
	case "enter-data", "midnight":
	default:
		return fmt.Errorf("unknown theme %q", h.Theme)
	}
	if h.Accent != "" && !hexColor.MatchString(h.Accent) {
		return fmt.Errorf("accent must use #RRGGBB")
	}
	if h.Brand == "" {
		h.Brand, h.English = "樱桃数据", "Enter Data"
	}
	if h.Subtitle == "" {
		h.Subtitle = "实时威胁检测 | 智能安全防护"
		if h.Theme == "enter-data" && h.Brand == "樱桃数据" {
			h.Subtitle = "晨云防护引擎 | " + h.Subtitle
		}
	}
	if h.Codes == nil {
		h.Codes = []int{418, 444, 502, 504}
	}
	if len(h.Codes) == 0 {
		return fmt.Errorf("codes must not be empty")
	}
	t, err := template.ParseFS(assets, "assets/"+h.Theme+".*", "assets/page.js")
	if err != nil {
		return err
	}
	h.bodies = make(map[int][]byte, len(h.Codes))
	for _, code := range h.Codes {
		if code < 400 || code > 599 || h.bodies[code] != nil {
			return fmt.Errorf("invalid or duplicate error code %d", code)
		}
		page, ok := h.Pages[code]
		if !ok {
			page = defaults[code]
		}
		if page.Title == "" || page.Message == "" || (page.Action != "back" && page.Action != "reload") {
			return fmt.Errorf("code %d requires a page with title, message and back or reload", code)
		}
		var buf bytes.Buffer
		err := t.ExecuteTemplate(&buf, h.Theme+".html", struct {
			*Handler
			Page
			Code int
			Icon string
		}{h, page, code, iconBase64})
		if err != nil {
			return err
		}
		h.bodies[code] = buf.Bytes()
	}
	for code := range h.Pages {
		if h.bodies[code] == nil {
			return fmt.Errorf("page %d is not enabled in codes", code)
		}
	}
	return nil
}

func parseCaddyfile(d httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	d.Next()
	if d.NextArg() {
		return nil, d.ArgErr()
	}
	h := new(Handler)
	for d.NextBlock(0) {
		switch d.Val() {
		case "source":
			if !d.AllArgs(&h.Source) {
				return nil, d.ArgErr()
			}
		case "theme":
			if !d.AllArgs(&h.Theme) {
				return nil, d.ArgErr()
			}
		case "accent":
			if !d.AllArgs(&h.Accent) {
				return nil, d.ArgErr()
			}
		case "brand":
			if !d.AllArgs(&h.Brand, &h.English) {
				return nil, d.ArgErr()
			}
		case "subtitle":
			if !d.AllArgs(&h.Subtitle) {
				return nil, d.ArgErr()
			}
		case "codes":
			args := d.RemainingArgs()
			if len(args) == 0 {
				return nil, d.ArgErr()
			}
			for _, arg := range args {
				code, err := strconv.Atoi(arg)
				if err != nil {
					return nil, d.Errf("invalid status code %q", arg)
				}
				h.Codes = append(h.Codes, code)
			}
		case "page":
			var raw string
			var page Page
			if !d.AllArgs(&raw, &page.Title, &page.Message, &page.Action) {
				return nil, d.ArgErr()
			}
			code, err := strconv.Atoi(raw)
			if err != nil {
				return nil, d.Errf("invalid status code %q", raw)
			}
			if h.Pages == nil {
				h.Pages = make(map[int]Page)
			}
			if _, ok := h.Pages[code]; ok {
				return nil, d.Errf("duplicate page %d", code)
			}
			h.Pages[code] = page
		default:
			return nil, d.Errf("unknown error_pages option %q", d.Val())
		}
	}
	return h, nil
}
