package settings

import (
	"testing"
)

func TestMobileCategoryItems(t *testing.T) {
	ctrl := NewController(Options{})
	snap := ctrl.Snapshot()
	cat := ctrl.mobileCategory(snap)
	if cat.ID != CategoryMobile || cat.Title != "Mobile Sync" {
		t.Fatalf("unexpected category: %+v", cat)
	}
	var ids []string
	for _, g := range cat.Groups {
		for _, item := range g.Items {
			ids = append(ids, item.ID)
		}
	}
	want := []string{"mobile-sync", "mobile-port", "copy-url", "pairing-qr", "regen-token"}
	if len(ids) != len(want) {
		t.Fatalf("item ids: %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("item ids: %v", ids)
		}
	}
}
