#!/bin/sh
# Builds the server and both agents into dist/ (what "Server without Docker" needs). Needs Go (version in go.mod).
set -e
cd "$(dirname "$0")/.."
mkdir -p dist
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/tether-server ./cmd/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/tether-agent-linux-amd64 ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/tether-agent-linux-arm64 ./cmd/agent
CGO_ENABLED=0 GOOS=windows go build -trimpath -ldflags="-s -w" -o dist/tether-agent-windows-amd64.exe ./cmd/agent
CGO_ENABLED=0 GOOS=windows go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/tether-setup-windows-amd64.exe ./cmd/setup
echo "Built: $(ls dist | tr '\n' ' ')"
