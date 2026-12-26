# Implementation Workflow & Status Definitions

Rules for building Painless (`painless-new`) cleanly, keeping logic and UI permanently in sync, and maintaining living documentation without overhead.

- **Last updated:** 2026-12-26
- **Tracker:** [Implementation Status](status.md) · [Documentation](../README.md)

## Core Development Rules

1. **Vertical slices only (Logic + UI in sync):** Never ship backend services without wiring them into a live Onevra UI screen, and never ship placeholder UI disconnected from real data. Every slice must be immediately previewable via `go tool mygo dev`.
2. **Pre-build audit (reuse first):** Before creating a file, helper, or custom widget, inspect `docs/components/README.md`, `go.mod`, and the pinned Onevra module (`go list -m -f '{{.Dir}}' github.com/oneo-me/onevra/source`). Prefer Onevra controls, Go stdlib, and proven pure-Go packages over custom code.
3. **Separation of concerns:** Keep domain types, SQLite storage, feature logic/workers, state/controllers, and Onevra UI views in focused files with one-way imports (see [Architecture](../architecture.md)).
4. **MyGo tooling first:** Use `go tool mygo doctor`, `go tool mygo dev`, `go tool mygo vet .`, and `go tool mygo build` for every operation MyGo wraps.
5. **Reference `painless/` read-only:** Consult `painless/` for domain rules, edge cases, and schema compatibility, but never edit files inside it and never port `lobe-mygo` / MyGo `v0.9.2` UI patterns blindly.

## Status Definitions

### Features (`status.md` & `docs/features/`)

| Status | Meaning |
| :--- | :--- |
| **Pending** | Planned slice, not yet started. |
| **In Progress** | Actively being implemented (logic + UI + tests); not yet verified. |
| **Done** | Implemented end-to-end, verified (`mygo vet`, `go test`, live `mygo dev` check), documented in `docs/features/`, wired into `docs/flows/`, and components registered in `docs/components/README.md`. |

### Bugs (`docs/bugs/`)

| Status | Meaning |
| :--- | :--- |
| **Open** | Reproduced or confirmed; not yet being fixed. |
| **In Progress** | Root cause identified or fix underway. |
| **Fixed** | Fix implemented, regression-tested, verified, and commit hash recorded. |
| **Won't Fix** | Intentionally deferred, duplicate, or out of scope (reason recorded). |

### App Flows (`docs/flows/`)

| Status | Meaning |
| :--- | :--- |
| **Planned** | Journey mapped out, not yet built. |
| **Partial** | Some steps are `Live`; remaining steps are marked `(Planned)`. |
| **Live** | Every step is implemented and verified end to end. |

## Per-Feature Checklist

1. **Audit:** check `docs/components/README.md`, `go.mod`, and Onevra's component catalog before coding.
2. **Start:** move the slice from **Pending** → **In Progress** in `docs/implementation/status.md`.
3. **Build in sync:** implement domain/storage/service logic, state/controller, Onevra UI, and unit + `ui.NewTester` tests together; preview live in `go tool mygo dev`.
4. **Verify:**
   ```sh
   gofmt -l .
   go tool mygo vet .
   CGO_ENABLED=0 go test ./...
   ```
   Run `go test -race ./...` when modifying concurrent workers, `LibrarySession`, or SQLite state.
5. **Document:**
   - Create `docs/features/<slug>.md` (grouping `## Key files` by Logic, State, UI, and linking custom components).
   - Register any new custom reusable widgets in `docs/components/README.md` (plus `docs/components/<component-slug>.md` if non-trivial).
   - Update affected step(s) in `docs/flows/<flow-slug>.md` (`Planned` → `Live`) and flow status in `docs/flows/README.md`.
   - Update `docs/features/README.md` and `docs/implementation/status.md` (**In Progress** → **Done**, update **Last updated**).
6. **Commit:** stage code + docs together in one feature-sized Conventional Commit (`feat(<scope>): <subject>`).

## Bug Fix Checklist

1. Assign the next `BUG-NNN` ID in `docs/bugs/README.md` and create `docs/bugs/BUG-NNN-<slug>.md`.
2. Add to **Active Bugs** in `docs/implementation/status.md` and cross-link from affected feature/flow docs.
3. Reproduce with a failing regression test (`ui.NewTester` or pure Go unit test), apply the smallest clean fix, and verify with `go tool mygo vet .` and `CGO_ENABLED=0 go test ./...`.
4. Mark **Fixed**, record root cause, verification, and commit ref, update all cross-links and **Last updated**, and commit as `fix(<scope>): <subject> (BUG-NNN)`.
