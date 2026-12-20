package server

import (
	"embed"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
)

// Compose deploy step (slice 5): one command per machine writes the stack, pulls, starts it, checks health and puts the
// previous version back if the check fails. It goes out through dispatch like any script, and is destructive (needs Ask first).

//go:embed stacks
var stackFS embed.FS

var healthURLRe = regexp.MustCompile(`^https?://[A-Za-z0-9._:/?=&%~+-]{1,200}$`)
var stackNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`) // what docker compose accepts as a project name

func init() { flowPorts["action.compose"] = []string{"ok", "fail"} }

// composeText is the stack to deploy: pasted text wins, else a shipped template ("" if neither exists).
func composeText(c map[string]any) string {
	if t, _ := c["compose"].(string); strings.TrimSpace(t) != "" {
		return t
	}
	if !stackNameRe.MatchString(cfgStr(c, "template")) {
		return ""
	}
	b, _ := stackFS.ReadFile("stacks/" + cfgStr(c, "template") + ".yml")
	return string(b)
}

func validateCompose(c map[string]any) string {
	if t := composeText(c); strings.TrimSpace(t) == "" || len(t) > 16000 || strings.ContainsRune(t, 0) {
		return "a Deploy stack step needs a template or a pasted Compose file (up to 16000 characters)"
	}
	if !stackNameRe.MatchString(cfgStr(c, "name")) {
		return "a Deploy stack step needs a stack name (lowercase letters, digits, - or _)"
	}
	if u := cfgStr(c, "health"); u != "" && !healthURLRe.MatchString(u) {
		return "the health check address must be an http:// or https:// link"
	}
	if w := cfgInt(c, "wait"); w < 10 || w > 600 {
		return "wait 10 to 600 seconds for the stack to get healthy"
	}
	return ""
}

// composeCmd builds the Linux shell script. Name and URL are validated to plain characters; the file travels as base64.
func composeCmd(c map[string]any) (string, int) {
	name, wait := cfgStr(c, "name"), cfgInt(c, "wait")
	check := `n=$(dc ps -q | wc -l); r=$(dc ps --status running -q | wc -l); [ "$n" -gt 0 ] && [ "$n" = "$r" ]`
	if u := cfgStr(c, "health"); u != "" {
		check = `curl -fsS -m 5 -o /dev/null '` + u + `'`
	}
	return fmt.Sprintf(`command -v docker >/dev/null && docker compose version >/dev/null 2>&1 || { echo 'Docker with the compose plugin is not installed on this machine'; exit 1; }
d=/var/lib/tether-stacks/%[1]s; mkdir -p "$d" && cd "$d" || exit 1
dc() { docker compose -p %[1]s -f compose.yml "$@"; }
[ -f compose.yml ] && cp compose.yml compose.prev.yml
echo '%[2]s' | base64 -d > compose.yml
dc pull && dc up -d --remove-orphans; rc=$?
ok=1; [ $rc = 0 ] && for i in $(seq 1 %[3]d); do if %[4]s; then ok=0; break; fi; sleep 5; done
[ $ok = 0 ] && { echo 'deployed, health check passed'; exit 0; }
echo 'health check failed'
if [ -f compose.prev.yml ]; then mv compose.prev.yml compose.yml; dc up -d; echo 'rolled back to the previous version'
else dc down; echo 'no previous version: the new stack was stopped'; fi
exit 1`, name, base64.StdEncoding.EncodeToString([]byte(composeText(c))), wait/5+1, check), 900 + wait
}
