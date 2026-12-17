FROM golang:alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tether-server ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/tether-agent-linux-amd64 ./cmd/agent \
 && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o /out/tether-agent-linux-arm64 ./cmd/agent \
 && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/tether-agent-windows-amd64.exe ./cmd/agent \
 && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o /out/tether-setup-windows-amd64.exe ./cmd/setup

FROM alpine:3.20
COPY --from=build /out/ /app/
VOLUME /data
ENV PORT=8080
EXPOSE 8080
CMD ["/app/tether-server", "--data", "/data"]
