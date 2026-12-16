// Package extras registers the Caddy modules bundled in caddy-extras.
package extras

import (
	_ "github.com/tossp/caddy-extras/errorpages"
	_ "github.com/tossp/caddy-extras/proxy"
	_ "github.com/tossp/caddy-extras/realip"
	_ "github.com/tossp/caddy-extras/sitedefaults"
)
