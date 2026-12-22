package web

import "embed"

// Include a marker alongside the build so a fresh checkout supports Go tests
// before npm has generated dist/. Only the dist subtree is served.
//
//go:embed dist*
var DistFS embed.FS
