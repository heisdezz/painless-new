# BUG-002: Multi-select move in album detail only moved the right-clicked item

- **Status:** Fixed
- **Severity:** Medium
- **Reported:** 2026-12-28
- **Fixed:** 2026-12-28
- **Fixed in:** Working tree (pending commit)
- **Tracker:** [Bugs Index](README.md) · [Implementation Status](../implementation/status.md)
- **Affected features:** [Albums Gallery, Consolidation & First-Class Tags](../features/albums-and-tags.md)
- **Affected flows:** [Browse & Organize](../flows/browse-and-organize.md)

## Summary

In album detail view, selecting multiple media cards and choosing **Move to…** from a card's right-click menu moved only the right-clicked card into the destination album; the rest of the selection stayed behind (still selected) in the source album.

## Reproduction steps

1. Open an album with several members in **Albums** detail view.
2. Select multiple cards (click one, Ctrl+click others).
3. Right-click one of the selected cards and choose **Move to…**, pick a destination album, and confirm **Move**.

## Expected vs actual behavior

- **Expected:** All selected items move to the destination album; the detail grid refreshes showing only unselected members.
- **Actual:** Only the right-clicked item moved; the remaining selected items stayed in the source album.

## Root cause

The card context menu always called `OpenMoveDialog(member.ID)` with the single right-clicked ID — the detail grid's multi-selection (`detailSelection`) was never consulted, and the move pipeline (`SubmitMoveMember`/`MoveToAlbum`) handled exactly one media ID.

## Fix summary

- `internal/features/albums/detail_view.go` — when the right-clicked card is part of a multi-selection, the menu targets the whole selection and labels it `Move to… (N items)`; otherwise it targets the single card.
- `internal/features/albums/controller.go` — `OpenMoveDialog` now takes `[]int64`; new `MoveMediaBatch` moves all IDs sequentially in SQLite, then does one `RefreshSync`, one notification, and one `EventMediaChanged`. Moved IDs leave the selection via the existing grid pruning on reload.
- `internal/features/albums/dialogs.go` — move modal subtitle shows `<first> and N more` for batches.

## Verification

- New headless test `TestUIDetailBatchMoveSelectedItems`: selects two of three members (click + Ctrl+click), right-clicks one, asserts the `Move to… (2 items)` label and batch subtitle, moves to Beta, and verifies both selected items are in Beta while the unselected item remains in Alpha and the detail refreshes to it.
- `CGO_ENABLED=0 go test ./internal/features/albums/`, `go vet`, and `-race` on the albums package pass.

## Notes

Batch semantics currently apply to Move only; Delete and Set tags from the same menu still act on the right-clicked card.
