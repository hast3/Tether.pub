// Package version holds the one version string; the server, agent and web page all read it from here.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var raw string

// V is the Tether version, e.g. "0.0.2".
var V = strings.TrimSpace(raw)
