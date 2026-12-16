# caddy-extras 项目规则

适用于本仓库。用中文沟通和维护使用说明，保留命令、模块 ID、配置键及 HTTP 头原名。

## 模块与配置

- 仓库是可由 `xcaddy` 加载的 Caddy v2 插件集。根包 `extras` 在 `extras.go` 中匿名导入各插件包。每个插件独立维护注册、配置解析、运行逻辑和测试。
- Go 模块路径、最低 Go 版本和 Caddy 依赖版本以 `go.mod` 为准。核对目标版本的源码和实际行为后再决定扩展方式，优先复用 Caddy 原生机制。
- 保持现有 Caddyfile 和 JSON 配置兼容。新增或改变指令时，在本文件同步说明默认值、作用域、最小配置和限制。`README.md` 只保留项目简介、最小示例和详细说明入口。讨论中的语法草案不作为已实现接口。
- 只修改当前任务涉及的模块。并行开发时先检查 `git status`，编辑共享的 `extras.go`、`README.md`、`go.mod` 前重读当前内容，保留其他会话及用户的修改，包括未跟踪文件。

## HTTP 行为

- `error_pages` 区分后续处理器写出的响应与 Caddy 返回的错误。保留原状态码和配置指定的路由范围，验证 API、未命中响应和正常流式传输不受影响。页面资源在 `errorpages/assets/` 独立维护，更改后重新构建。
- `real_ip` 区分连接对端和从请求头解析的客户端地址。保留原始对端用于审计，按可信来源选择请求头。只有显式 `trust_all` 才能跳过来源校验。网段更新失败不得自动扩大信任范围。
- 修改真实 IP 逻辑时，分别验证原生 `client_ip`、占位符、访问日志和反代实际发送的头。说明多级代理、IPv4/IPv6、无效值和未匹配来源的处理方式。

## 本地验证

- Go 改动先运行 `gofmt`，再运行 `go test ./...` 和 `go vet ./...`。涉及共享状态、后台刷新或并发请求时追加 `go test -race ./...`。
- 改动模块注册、配置或运行行为时，按下文「本地构建」的本地替换方式构建，确认使用当前工作区源码。用 `list-modules` 检查模块，用 `adapt --validate` 验证配置及实际处理顺序。
- HTTP 行为用临时回环实例和模拟上游验证，显式绑定 `127.0.0.1` 并关闭临时实例的管理接口。使用独立临时目录和端口，结束后停止本次启动的进程。云 API 测试默认用虚构数据和本地模拟服务。
- 汇报实际改动路径、执行过的验证、结果与未验证项。区分本地检查和远程 CI，远程结果应对应具体提交及运行记录。

## 数据与发布

- 示例、测试、日志和构建产物不得包含真实凭据、私有域名或生产配置。不要提交本地二进制文件。使用云账号和访问生产环境须有对应授权。
- Go 模块路径仅用于标识模块。远程仓库、远程绑定和 CI 状态分别核实。创建仓库、配置远程、提交、推送、触发远程工作流、发布和部署均按用户明确授权的范围执行。

## 本地构建

在仓库根目录执行。需要 Go 1.26+ 和 `xcaddy`，本地验证使用 Caddy v2.11.7、xcaddy v0.4.7。

```sh
go test ./...
mkdir -p dist
xcaddy build v2.11.7 --with "github.com/tossp/caddy-extras@v0.0.0=$PWD" --output ./dist/caddy
./dist/caddy list-modules | grep -Fx http.handlers.error_pages
./dist/caddy list-modules | grep -Fx http.handlers.real_ip
```

本地构建产物统一放在仓库根目录的 `dist/`，该目录已由 Git 忽略。`v0.0.0` 是本地占位版本，`=$PWD` 指向当前源码。更改 `errorpages/assets/` 下的 HTML、CSS 或 JS 后需重新构建。

## site_defaults 配置

最小写法为站点内的 `site_defaults`。可带请求匹配器。在响应写出时逐项补齐 `X-Frame-Options: SAMEORIGIN`、`X-Content-Type-Options: nosniff` 和 `Referrer-Policy: origin`。适配结果使用原生 `subroute` 和 `headers` 模块。

```caddyfile
http://:8084 {
    bind 127.0.0.1
    site_defaults {
        server "Microsoft-IIS/5.0; PHP/5.0.1"
        powered_by "TossP.com"
        via "1.1 Tsnet"
        frame SAMEORIGIN
        referrer origin
        static_cache {
            paths *.css *.js *.woff2
            exclude /private/* /api/*
            max_age 7d
            stale_while_revalidate 60d
            stale_if_error 1d
        }
    }
    encode zstd gzip
    proxy 127.0.0.1:9001
}
```

- 普通站点默认先执行 `real_ip`，再执行 `site_defaults`，随后才是 `tracing` 等原生指令。响应写出顺序相反，`site_defaults` 在 `header_down` 和延迟执行的 `header` 之后处理。匹配器求值早于 `map`、`vars` 和路径改写，依赖这些结果时请用 `route` 显式排序。
- `route` 内按书写顺序执行。要让 `site_defaults` 最后处理响应头，请把它写在需要包住的处理器前面。全局 `order`、外层中间件和更早注册的第三方指令可能改变最终结果。
- 响应写出时强制覆盖 `Server`、`X-Powered-By` 和 `Via`，默认值如上，省略三项也会生效。可分别指定自定义值或用 `off` 删除对应头。`hide_server` 等同于三项均设为 `off`，不能与 `server`、`powered_by`、`via` 混用。
- `via` 会替换整条响应代理链，包括上游已有的值和 Caddy 自动追加的值。没有 `Via` 时同样写入。发往上游的请求头不受影响，需删除时在 `proxy` 内使用 `strip Via`。
- 安全头只在缺失时逐项补充。旧配置中的 `overwrite` 仍可解析，但不再覆盖上游安全头，可移除该行。
- `frame` 可取 `SAMEORIGIN`、`DENY` 或 `off`。`referrer` 传策略值或 `off`。`nosniff off` 关闭 MIME 类型保护头的补齐。这些安全头设为 `off` 时保留上游值。
- HTTPS 站点可用 `hsts 180d` 设置 `Strict-Transport-Security` 的 `max-age`。`csp` 和 `csp_report_only` 接受带引号的策略字符串。三者默认关闭。启用 CSP 前确认页面脚本和样式可用。
- 公共缓存默认关闭。单行 `static_cache` 匹配 `ico css js gif webp avif jpg jpeg png svg woff woff2` 扩展名，三个时长默认如上，均可使用非负整秒时长。`paths` 替换默认列表，`exclude` 排除指定路径，两者使用 Caddy 的 `path` 语法。
- 仅对不带 `Cookie`、`Authorization` 的 GET 或 HEAD 请求，在 200 响应没有 `Cache-Control` 和 `Set-Cookie` 时补充 `Cache-Control: public, …`。仅在明确可公开的资源上启用，避免个性化接口、带签名 URL 或回退到 HTML 的路径。该选项只设置响应头，不在本机存储内容。
- 压缩仍用原生 `encode`。有 Brotli 编码模块时可按需使用 `encode br zstd gzip`。普通路由中的规则不自动应用于独立的 `handle_errors` 错误链。

## proxy 配置

最小写法为站点内的 `proxy 127.0.0.1:9001`。可带请求匹配器及多个上游地址。此指令在 Caddyfile 适配时展开为原生 `reverse_proxy`，按默认顺序排在它之前。`list-modules` 中没有独立的 `proxy` 模块。所有简写默认关闭。

```caddyfile
http://:8083 {
    bind 127.0.0.1
    proxy /app/* 127.0.0.1:9001 {
        real_ip
        forwarded_for
        host app.example.com
        proto https
        strip X-Client-IP X-CDN-*
        streaming
        error_pages
    }
    handle_errors {
        error_pages
    }
}
```

- 块内 `real_ip` 将 `{client_ip}` 写入上游 `X-Real-IP`。它不解析请求头，可信来源请在站点级 `real_ip` 中配置。`forwarded_for` 用同一个值覆盖 `X-Forwarded-For`，会丢弃原代理链。
- `host` 同时设置 `Host` 和 `X-Forwarded-Host`，`proto` 设置 `X-Forwarded-Proto`（`http` 或 `https`）。两者均不改变回源协议或 TLS 证书验证。回源使用原生 `https://`、`h2c://` 或 `transport` 配置。
- `strip` 按原生请求头删除规则清理发往上游的头，可重复。以上请求头简写不能与 `header_up` 混用，需要单独指定两个 Host 时直接用原生写法。
- `streaming` 等同于 `flush_interval -1`，立即刷新，也会改变客户端断开后的取消行为。`error_pages` 只在此代理前加 `source response` 的默认错误页。自定义主题或状态码请在外层直接使用 `error_pages`。
- 其他子指令由原生反代解析。仅用 `to` 或 `dynamic` 指定上游时直接使用 `reverse_proxy`。

## real_ip 配置

`http.handlers.real_ip` 在 HTTP 请求进入后续处理器前，按连接对端选取一条规则，写入 `{real_ip}` 和 Caddy 的 `{client_ip}`。保留 `RemoteAddr` 和 `{remote_host}` 供审计。仅适用于能解析出 IP 的 HTTP 连接，Unix 套接字不参与解析。

### 本机最小示例

```caddyfile
{
    admin off
}
http://:8081 {
    bind 127.0.0.1
    real_ip {
        custom {
            headers X-Real-IP X-Forwarded-For
            trusted_proxies 127.0.0.1
        }
    }
    respond "client={client_ip} real={real_ip} peer={remote_host}"
}
```

执行 `curl -H 'X-Real-IP: 203.0.113.7' http://127.0.0.1:8081/`，应得到 `client=203.0.113.7 real=203.0.113.7 peer=127.0.0.1`。此例信任本机所有能连接此端口的进程，实际使用时应替换为受控代理的回源 IP 或 CIDR。

### 混用 CDN 和自定义代理

下列站点内指令无需云账号。示例中的文档网段须替换为真实回源网段。`cloudflare` 单行写法启用官方公开网段的自动更新。

```caddyfile
real_ip {
    custom {
        headers X-Client-IP X-Forwarded-For
        trusted_proxies 192.0.2.10 2001:db8:1::/48
    }
    edgeone {
        trusted_proxies 198.51.100.0/24
    }
    esa {
        trusted_proxies 203.0.113.0/24
    }
    cloudflare
}
```

| 来源 | 默认请求头 | 自动网段来源 | 默认刷新间隔 |
| --- | --- | --- | --- |
| `cloudflare` | `CF-Connecting-IP` | [公开 IP 列表](https://api.cloudflare.com/client/v4/ips)，无需认证 | `24h` |
| `edgeone` | `EO-Connecting-IP` | [DescribeOriginACL](https://cloud.tencent.com/document/api/1552/120408) 的 `CurrentOriginACL.EntireAddresses` | `72h` |
| `esa` | `ali-real-client-ip` | [GetOriginProtection](https://help.aliyun.com/zh/edge-security-acceleration/esa/api-esa-2024-09-10-getoriginprotection) 的 `CurrentIPWhitelist` | `24h` |
| `custom` | 必填 `headers` | 仅手动配置 | 无 |

- 预设也可以用 `headers` 覆盖默认头。ESA 需先在[托管转换](https://help.aliyun.com/zh/edge-security-acceleration/esa/user-guide/managed-conversion)开启添加真实客户端 IP 标头。所有候选头都必须由代理覆盖、清理或按约定追加。透传攻击者可控的备用头会导致 IP 伪造。
- 按声明顺序匹配第一条可信来源，重叠范围应把更具体的放在前面。只在该来源内按 `headers` 从左到右尝试，未匹配或全部无效则使用连接对端。不要把不同供应商的头合并为一个通用列表。
- 同名多行头及逗号分隔的地址链从右向左读取，跳过**本条规则**的可信代理，取首个非可信地址。支持 IPv4、IPv6、`IP:端口` 和 `[IPv6]:端口`。遇到格式错误的中间跳或全是代理时，该头无结果。多层代理须把整条链上的受信任代理列入同一个 `trusted_proxies`。不解析 `Forwarded: for=…`，也不猜测请求头。
- 每条来源只选 `trusted_proxies`、`trust_all`、自动网段之一。禁止 `/0`。`trust_all` 必须位于最后一条来源中，仅取最右侧地址。**任何能直连该站点的请求方都能伪造这个头。** 仅在防火墙、私网等已确保所有请求来自受控代理时使用。例如在 `edgeone` 块中把 `trusted_proxies …` 一行改成 `trust_all`，并把该块移至最后。

### 按站点自动更新

```caddyfile
real_ip {
    edgeone {
        zone_id zone-example
        refresh 72h
    }
    esa {
        site_id 123456789
        refresh 24h
    }
}
```

两家均需站点已开通源站防护，免费版不支持。只给运行 Caddy 的进程注入所需的只读凭据。EdgeOne 使用 `TENCENTCLOUD_SECRET_ID` 和 `TENCENTCLOUD_SECRET_KEY`，ESA 使用 `ALIBABA_CLOUD_ACCESS_KEY_ID` 和 `ALIBABA_CLOUD_ACCESS_KEY_SECRET`，固定访问杭州公网端点。相同厂商的站点共享该进程的凭据。密钥不写进 Caddyfile 或 JSON。未配置 `zone_id` 或 `site_id` 时，两者都可用手动网段或显式 `trust_all`，不会读取账号。

`refresh` 仅适用于自动模式，最短 `1m`。加载配置时检查凭据，后台立即拉取并定时刷新，`adapt --validate` 也会运行模块初始化。只用 `adapt` 可离线查看 JSON。只信任当前生效清单，不合并下一版，不代为确认或修改云端配置。失败后每分钟重试，保留上次成功清单至其获取后的两个刷新周期，明确停用时立即失效。清单仅驻留内存，启动、重载后首次成功前或清单失效时，检查到这条规则时直接回退对端，不继续尝试后面的规则。需独立生效的静态来源放在自动来源之前。

### 访问控制、日志和反代

```caddyfile
http://:8082 {
    bind 127.0.0.1
    log
    real_ip {
        custom {
            headers X-Forwarded-For
            trusted_proxies 127.0.0.1
        }
    }
    @allowed client_ip 203.0.113.0/24
    handle @allowed {
        reverse_proxy 127.0.0.1:9001 {
            header_up X-Real-IP {real_ip}
            header_up X-Forwarded-For {client_ip}
        }
    }
    handle {
        respond 403
    }
}
```

- 在 Caddy v2.11.7 中，普通站点内 `real_ip` 排在 `tracing` 前。`route` 内按书写顺序执行。已求值的匹配器、外层路由和 TLS 阶段不受影响，需按客户端地址控制访问时把 `client_ip` 匹配放在解析之后。避免把代理对端网段加入客户端白名单，以免回退时误放行。
- 后续 `client_ip` 匹配器、`{client_ip}`、读取 `caddyhttp.ClientIPVarKey` 的中间件及默认访问日志 `request.client_ip` 使用解析结果。`remote_ip` 匹配器、`request.remote_ip` 和直接读取 `RemoteAddr` 的模块仍看到对端。读取原始请求头的模块仍需自己处理信任边界。
- 模块不改写入站头和 Caddy 的 `trusted_proxy`。默认反代仍按连接对端和 Caddy 自身的代理信任设置生成 `X-Forwarded-For`。上例显式覆盖两个出站头，上游应仅信任来自 Caddy 的这些头。避免叠加冲突的全局 `trusted_proxies` 或 `client_ip_headers` 设置。

## error_pages 配置

### 最小示例

```caddyfile
{
    admin off
}

http://:8080 {
    bind 127.0.0.1
    error_pages
    error 504
}
```

保存为 `Caddyfile`，用 `./dist/caddy adapt --validate --config Caddyfile` 检查。在独立测试环境运行 `./dist/caddy run --config Caddyfile` 后，浏览器访问 `http://127.0.0.1:8080/`，或用 `curl -i -H 'Accept: text/html' http://127.0.0.1:8080/` 检查 504 网关超时页。

单行指令等效于以下配置块。

```caddyfile
error_pages {
    theme enter-data
    codes 418 444 502 504
}
```

默认 `enter-data` 主题沿用樱桃数据的深色居中卡片、矩阵背景及「晨云防护引擎 | 实时威胁检测 | 智能安全防护」页脚。矩阵使用示例文本，不显示访客请求信息。418 访问被拒绝、444 访问被拦截提供返回上页，502 网关错误、504 网关超时提供重新加载。444 需要实际收到 HTTP 状态码，直接断开连接无法显示页面。

### 只替换指定代理的响应

**迁移已有站点时，建议保留原有代理匹配范围。** 在需要替换响应的 `handle` 内加入 `source response`，在站点的 `handle_errors` 内统一处理 Caddy 错误。以下示例中，第二个代理自行返回的 502 会原样送给客户端，两个代理连接失败产生的 502 都可显示错误页。

```caddyfile
http://:8080 {
    bind 127.0.0.1
    handle /selected/* {
        error_pages {
            source response
        }
        reverse_proxy 127.0.0.1:9001
    }
    handle {
        reverse_proxy 127.0.0.1:9002
    }
    handle_errors {
        error_pages
    }
}
```

| `source` | 作用范围 |
| --- | --- |
| `response` | 后续处理器写出的响应，包括 `reverse_proxy` 和 `respond`。可用 `error_pages @matcher` 进一步限定请求。 |
| `caddy` | 后续处理器返回的 `caddyhttp.HandlerError`，或 `handle_errors` 中的原始错误。 |
| `both`（默认） | 普通路由中同时处理两类，在 `handle_errors` 内只处理原始错误。 |

站点级简写会包住后续所有匹配路由。普通路由直接处理的错误不会再进入 `handle_errors`，也不会触发服务器对该返回错误的日志处理。需要原生错误链时使用上面的分开写法。`route` 内按书写顺序执行，应把 `error_pages` 放在目标处理器前。

### 自定义

```caddyfile
error_pages {
    theme midnight
    accent "#72beff"
    brand "示例站点" "Example"
    subtitle "服务状态"
    codes 418 444 502 503 504
    page 503 "服务维护中" "请稍后再试。" reload
    page 418 "访问受限" "请联系管理员。" back
}
```

- `theme` 可选 `enter-data` 或 `midnight`。后者使用独立的深色双栏布局。`accent` 用引号包住六位十六进制颜色。
- `page` 依次指定状态码、标题、说明、动作（`back` 或 `reload`）。自定义文案按纯文本转义。`codes` 可选 400–599，内置四个状态以外的每个码都需要对应 `page`。
- 页面仅用于明确接受 `text/html` 且 HTML 权重高于 JSON 的 GET 或 HEAD 请求。仅 `*/*`、JSON 请求、XHR、带非 `navigate` 的 `Sec-Fetch-Mode` 会跳过。HEAD 不发送正文。
- 仅替换无 `Content-Disposition` 且类型为 HTML、纯文本或未声明的目标响应。JSON、其他状态和正常流量直接透传。命中的原正文边读边丢弃，等处理器结束后发送预渲染页面。未正确声明类型的 API 建议通过请求匹配器排除。
- 页面使用内联样式和脚本，保留已有的 CSP。严格 CSP 可能限制样式和按钮脚本，脚本不可用时链接分别指向首页和当前页。
