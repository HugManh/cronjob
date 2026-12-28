// Package views embeds the page templates so the binary runs without them on disk.
package views

import "embed"

//go:embed */*.jet branding
var Files embed.FS
