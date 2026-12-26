# AGENTS.md

`painless-new` is a clean remake and upgrade of **Painless** (native desktop media organizer for external drives) in Go 1.27.3 (`go.mod`), built with `github.com/egoist/mygo` (`v0.11.1`) and **Onevra** (`github.com/oneo-me/onevra/source`) native UI components—not a web/TypeScript frontend.

## Workspace Layout

- `main.go` / `main_test.go`: app entrypoint and headless UI tests (`ui.NewTester`).
- `mygo.json`: app metadata and build output directory (`build/`).
- `resources/icon.png`: application icon.
- `docs/`: living documentation tree—read `docs/implementation/status.md`, `docs/architecture.md`, and `docs/components/README.md` before starting a slice.
- `.agents/skills/mygo-maintenance/SKILL.md`: repo-local MyGo UI maintenance rules; read before changing `ui` code or upgrading `github.com/egoist/mygo`.
- `painless/` (gitignored): separate nested Git repo of the older Painless app (MyGo `v0.9.2` + `lobe-mygo`). Treat it as a **read-only reference** for product and domain behavior—never modify files inside `painless/`, and do not copy its `lobe-mygo` or `v0.9.2` UI APIs.
- `.mygo/` and `build/` (gitignored): generated dev/build artifacts.

## Development Workflow

- **Vertical slices (logic + UI in sync):** Always wire real backend logic and Onevra UI together in each slice so the app stays live-previewable via `go tool mygo dev`. Do not build disconnected backend-only phases or fake unwired UI screens.
- **Reuse first:** Before writing new code or widgets, check `docs/components/README.md`, `go.mod`, and Onevra's built-in catalog (`shells/`, `components/`, `icons/lucide`). Keep domain, storage, logic, state, and UI in separate focused files with one-way imports (`docs/architecture.md`).
- **Update living docs in the same commit:** Move slice status in `docs/implementation/status.md`, add `docs/features/<slug>.md`, register any new reusable custom widget in `docs/components/README.md`, and update affected steps in `docs/flows/`.

## Commands (MyGo Tooling First)

`mygo` is declared as a Go `tool` in `go.mod`—prefer `go tool mygo ...` over raw `go` commands wherever MyGo provides a subcommand:

- Environment check:
  ```sh
  go tool mygo doctor
  ```
- Live-reload dev preview:
  ```sh
  go tool mygo dev
  ```
- Vet (preferred over plain `go vet`; checks MyGo UI build lifetimes and goroutine captures):
  ```sh
  go tool mygo vet .
  ```
- Production build (outputs to `build/`):
  ```sh
  go tool mygo build
  ```
- Headless tests (no window or cgo required; use `-run TestName` for a single test):
  ```sh
  CGO_ENABLED=0 go test ./...
  ```
- Race check (when changing shared/async state or SQLite sessions):
  ```sh
  go test -race ./...
  ```
- Inspect pinned MyGo / Onevra source instead of guessing APIs:
  ```sh
  go list -m -f '{{.Dir}}' github.com/egoist/mygo
  go list -m -f '{{.Dir}}' github.com/oneo-me/onevra/source
  ```

Run `gofmt -l .`, `go tool mygo vet .`, and `CGO_ENABLED=0 go test ./...` after changes (plus `go test -race ./...` for concurrent state changes).

## MyGo UI Gotchas

- Never store `*ui.Context`, `ui.Element`, or custom parts in app state or goroutines; elements expire every build pass. Persist app data and `ui.Handle` (`.Bind(&h)`), and capture `c.Services()` for persistent callbacks/background redraws.
- Give stateful controls and containers stable identity before construction (`c.Key(key)` / `.Key(key)`).
- Views can rebuild multiple times per event: keep side effects in handled actions/guarded jobs, keep slow I/O off the UI thread, and publish results asynchronously via `Window.Update`.
- Write regression tests for UI behavior with `ui.NewTester` (see `main_test.go`).

## Git Conventions

- Write commit messages using Conventional Commits (`feat:`, `fix:`, `refactor:`, `test:`, `docs:`, `chore:`).
