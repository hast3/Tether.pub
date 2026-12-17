# For people changing Tether's code

You do not need this page to install or use Tether.

## Layout
`cmd/server` (server program), `cmd/agent` (agent), `internal/server` (everything the server does, plus the dashboard files in `internal/server/web/` and the install scripts in `internal/server/scripts/`), `internal/proto` (messages between them), `internal/version/VERSION` (the one place the version number lives). Design notes: [design.md](design.md).

## Build and test
Go (version in `go.mod`) is the only requirement.

    go vet ./cmd/... ./internal/...
    go test ./cmd/... ./internal/...
    sh tools/build.sh          # server and both agents into dist/

## Release
1. Raise the number in `internal/version/VERSION` and add a note to `CHANGELOG.md`.
2. Ship it to your server with [upgrade-server.md](install/upgrade-server.md). Connected agents update themselves.

Follow [upgrade-server.md](install/upgrade-server.md) on your own server.
