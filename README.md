# caddy-extras

本项目自有代码采用 [MITNC-1.0（MIT + NO CLAUDE）](./LICENSE)，第三方材料保留各自许可。

Caddy v2 插件集。`site_defaults` 统一安全响应头和可选的静态资源缓存策略。`proxy` 简化反代请求头、流式传输和错误页配置。`error_pages` 为浏览器请求显示内嵌错误页，保留原 HTTP 状态码。`real_ip` 按可信代理来源解析客户端 IP，支持 Cloudflare、腾讯云 EdgeOne、阿里云 ESA 和自定义请求头。

在已加载插件的 Caddy 中，可用以下配置预览 504 错误页。

```caddyfile
http://:8080 {
    bind 127.0.0.1
    error_pages
    error 504
}
```

下面的 `real_ip` 示例无需云账号。仅信任指定代理，未匹配或无有效值时返回连接来源 IP。本机演示会信任所有本地进程。实际使用时请替换为受控代理的回源地址，确保代理会覆盖客户端提交的同名头。

```caddyfile
http://:8081 {
    bind 127.0.0.1
    real_ip {
        custom {
            headers X-Real-IP X-Forwarded-For
            trusted_proxies 127.0.0.1
        }
    }
    respond "client={real_ip} peer={remote_host}"
}
```

[本地构建](AGENTS.md#本地构建) · [site_defaults 配置](AGENTS.md#site_defaults-配置) · [proxy 配置](AGENTS.md#proxy-配置) · [error_pages 配置](AGENTS.md#error_pages-配置) · [real_ip 配置、信任边界与反代示例](AGENTS.md#real_ip-配置)
