package web

import "embed"

//go:embed all:build/client
var Build embed.FS
