# Bug Reports

Sequential bug tracker (`BUG-001`, `BUG-002`, ...) for Painless (`painless-new`).

- **Last updated:** 2026-12-28
- **Tracker:** [Implementation Status](../implementation/status.md) · [Features](../features/README.md) · [App Flows](../flows/README.md)

## Bugs Index

| ID | Title | Severity | Status | Affected Feature | Affected Flow | Reported | Fixed |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| [BUG-001](BUG-001-album-directory-db-switch.md) | Changing album directory did not reload or create its library DB | High | Fixed | [Portable Library](../features/portable-library-and-dashboard.md), [Discover](../features/discover-scanner-and-staging.md) | [Discover & Staging](../flows/discover-and-staging.md) | 2026-12-28 | 2026-12-28 |

| [BUG-002](BUG-002-album-batch-move-only-moved-right-clicked.md) | Multi-select move in album detail only moved the right-clicked item | Medium | Fixed | [Albums](../features/albums-and-tags.md) | [Browse & Organize](../flows/browse-and-organize.md) | 2026-12-28 | 2026-12-28 |

| [BUG-003](BUG-003-lan-pairing-address-and-token.md) | LAN pairing showed 127.0.0.1 (unreachable) and QR carried no pairing token | High | Fixed | [Mobile Sync](../features/mobile-sync-and-streaming.md) | [Backup, Sync & Exit](../flows/backup-sync-and-exit.md) | 2026-12-28 | 2026-12-28 |

| [BUG-004](BUG-004-pairing-dialog-nil-mobile-server.md) | Pairing QR dialog crashed on nil mobile server (init-order) | High | Fixed | [Mobile Sync](../features/mobile-sync-and-streaming.md) | [Backup, Sync & Exit](../flows/backup-sync-and-exit.md) | 2026-12-28 | 2026-12-28 |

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
