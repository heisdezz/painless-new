# Bug Reports

Sequential bug tracker (`BUG-001`, `BUG-002`, ...) for Painless (`painless-new`).

- **Last updated:** 2026-12-26
- **Tracker:** [Implementation Status](../implementation/status.md) · [Features](../features/README.md) · [App Flows](../flows/README.md)

## Bugs Index

No bugs reported yet.

| ID | Title | Severity | Status | Affected Feature | Affected Flow | Reported | Fixed |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| — | — | — | — | — | — | — | — |

## Status & Severity Legend

- **Status:** `Open` · `In Progress` · `Fixed` · `Won't Fix`
- **Severity:** `Critical` · `High` · `Medium` · `Low`

## Bug Report Template (`docs/bugs/BUG-NNN-<slug>.md`)

```markdown
# BUG-NNN: <Short Descriptive Title>

- **Status:** Open | In Progress | Fixed | Won't Fix
- **Severity:** Critical | High | Medium | Low
- **Reported:** YYYY-MM-DD
- **Fixed:** YYYY-MM-DD (or `—`)
- **Fixed in:** `<commit-hash-or-pr>` (or `—`)
- **Tracker:** [Bugs Index](README.md) · [Implementation Status](../implementation/status.md)
- **Affected features:** [<Feature Name>](../features/<feature-slug>.md)
- **Affected flows:** [<Flow Name> — <Step>](../flows/<flow-slug>.md#<step-anchor>)

## Summary

One-to-two sentence description of the problem and user impact.

## Reproduction steps

1. Start from...
2. Perform...
3. Observe...

## Expected vs actual behavior

- **Expected:** ...
- **Actual:** ...

## Root cause

Brief technical explanation once diagnosed.

## Fix summary

What changed and key files touched (`path/to/file`).

## Verification

How the fix was verified (`go tool mygo vet .`, targeted regression test with `ui.NewTester`, `CGO_ENABLED=0 go test ./...`, live check in `go tool mygo dev`).

## Notes

Workarounds, follow-ups, or reason if marked **Won't Fix**.
```
