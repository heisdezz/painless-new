# Getting Started

- **Last updated:** 2026-12-26
- **Docs index:** [Documentation](README.md) · [Implementation Status](implementation/status.md)

## Prerequisites

- **Go 1.27.3+** (pinned in `go.mod`).
- **MyGo CLI** — declared as a Go tool in `go.mod` (`github.com/egoist/mygo/cmd/mygo`); no separate global installation is required.
- **FFmpeg** (`ffmpeg` / `ffprobe` on `PATH`) — required at runtime for video metadata probing, video thumbnail generation, and video frame decoding.
- **Platform desktop libraries** — verified via `go tool mygo doctor` (on Linux: GTK3; pure Go `CGO_ENABLED=0` builds require no C compiler for tests or cross-builds).

## Check Your Environment

Always start with MyGo's own environment check:

```sh
go tool mygo doctor
```

## MyGo Tooling First

Use MyGo's CLI (`go tool mygo ...`) for every workflow it supports rather than invoking raw `go run` / `go build` / `go vet`:

| Task | Command | Notes |
| :--- | :--- | :--- |
| Check environment | `go tool mygo doctor` | Verifies Go, platform libraries, and build tools |
| Live-reload dev preview | `go tool mygo dev` | Builds & runs the native desktop window with live reload (caches in `.mygo/`) |
| Static analysis & UI safety | `go tool mygo vet .` | Runs `go vet` + MyGo native UI build-lifetime & goroutine-capture checks |
| Production build | `go tool mygo build` | Writes packaged app artifacts to `build/` (per `mygo.json`) |
| Check i18n catalogs | `go tool mygo i18n check .` | Validates message catalogs once i18n is enabled |
| Generate bindings/i18n | `go tool mygo generate` | Regenerates typed accessors when catalogs change |

Use plain `go` only for operations MyGo does not wrap:

```sh
# Headless unit & UI tests (no window or cgo required)
CGO_ENABLED=0 go test ./...

# Focused test during iteration
CGO_ENABLED=0 go test -run TestName -v ./internal/features/drives/...

# Data-race verification on concurrent/stateful packages (requires cgo)
go test -race ./...

# Format check (must print nothing)
gofmt -l .

# Inspect pinned dependency source instead of guessing APIs
go list -m -f '{{.Dir}}' github.com/egoist/mygo
go list -m -f '{{.Dir}}' github.com/oneo-me/onevra/source
```

## Live-Preview Vertical-Slice Dev Loop

Painless is built in **vertical slices** so logic and UI stay continuously in sync:

1. Run `go tool mygo dev` to keep the native desktop window open during development.
2. Implement the feature's domain logic, service, state, and Onevra UI view together in one slice—never build disconnected backend stubs or fake UI mocks left unwired.
3. Preview real interactions, dark/light themes, and narrow window widths (`820×740` minimum, `922px` catalog checkpoint) live in the running window.
4. Before committing, verify with:
   ```sh
   gofmt -l .
   go tool mygo vet .
   CGO_ENABLED=0 go test ./...
   ```
   Run `go test -race ./...` whenever concurrent workers, SQLite sessions, or shared state change.
