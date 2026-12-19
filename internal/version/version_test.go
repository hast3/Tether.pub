package version

import (
	"regexp"
	"testing"
)

// Rule: major.middle.last, last runs 0..99 before the middle number moves.
func TestVersionForm(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.(\d|[1-9]\d)$`).MatchString(V) {
		t.Fatalf("version %q must be major.middle.last with last 0-99", V)
	}
}
