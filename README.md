# caddy-extras

Caddy v2 插件集。`error_pages` 为浏览器请求显示内嵌错误页，保留原 HTTP 状态码。

在已加载插件的 Caddy 中，可用以下配置预览 504 错误页。

```caddyfile
http://:8080 {
    bind 127.0.0.1
    error_pages
    error 504
}
```

[本地构建](AGENTS.md#本地构建) · [配置与限制](AGENTS.md#error_pages-配置)
