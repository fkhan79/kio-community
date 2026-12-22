package web

import "embed"

// DistFS embeds the compiled React + Vite SPA from /web/dist.
//
//go:embed all:dist
var DistFS embed.FS
