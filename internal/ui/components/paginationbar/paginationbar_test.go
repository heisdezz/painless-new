package paginationbar

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"painless-new/internal/ui/theme"
)

func TestPaginationMath(t *testing.T) {
	if got := TotalPages(0, 60); got != 1 {
		t.Fatalf("TotalPages(0, 60) = %d, want 1", got)
	}
	if got := TotalPages(60, 60); got != 1 {
		t.Fatalf("TotalPages(60, 60) = %d, want 1", got)
	}
	if got := TotalPages(61, 60); got != 2 {
		t.Fatalf("TotalPages(61, 60) = %d, want 2", got)
	}
	if got := TotalPages(10000, 60); got != 167 {
		t.Fatalf("TotalPages(10000, 60) = %d, want 167", got)
	}
	if got := ClampPage(0, 130, 60); got != 1 {
		t.Fatalf("ClampPage(0, 130, 60) = %d, want 1", got)
	}
	if got := ClampPage(9, 130, 60); got != 3 {
		t.Fatalf("ClampPage(9, 130, 60) = %d, want 3", got)
	}
	if got := Offset(1, 60); got != 0 {
		t.Fatalf("Offset(1, 60) = %d, want 0", got)
	}
	if got := Offset(3, 60); got != 120 {
		t.Fatalf("Offset(3, 60) = %d, want 120", got)
	}
	if start, end := ItemRange(0, 60, 0); start != 0 || end != 0 {
		t.Fatalf("ItemRange empty = (%d, %d), want (0, 0)", start, end)
	}
	if start, end := ItemRange(3, 60, 130); start != 121 || end != 130 {
		t.Fatalf("ItemRange last = (%d, %d), want (121, 130)", start, end)
	}
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{42, "42"},
		{999, "999"},
		{1000, "1,000"},
		{10000, "10,000"},
		{1234567, "1,234,567"},
		{-1000, "-1,000"},
	} {
		if got := FormatCount(tc.in); got != tc.want {
			t.Fatalf("FormatCount(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPaginationBarNavigation(t *testing.T) {
	page := 1
	pageSize := 60
	var requested []int

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c)
		PaginationBar(c, Options{
			Page:           page,
			PageSize:       pageSize,
			PageSizeChoice: &pageSize,
			Total:          10000,
			OnPage: func(next int) {
				requested = append(requested, next)
				page = next
			},
		})
	}, 760, 80)

	if !tt.HasText("1–60 of 10,000") || !tt.HasText("Page 1 of 167") {
		t.Fatalf("missing initial pagination labels, texts: %q", tt.Texts())
	}
	if err := tt.Click("Next page"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("61–120 of 10,000") || !tt.HasText("Page 2 of 167") {
		t.Fatalf("expected page 2 labels, texts: %q", tt.Texts())
	}
	if err := tt.Click("Last page"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("9,961–10,000 of 10,000") || !tt.HasText("Page 167 of 167") {
		t.Fatalf("expected last page labels, texts: %q", tt.Texts())
	}
	if err := tt.Click("Previous page"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("First page"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("1–60 of 10,000") {
		t.Fatalf("expected return to page 1, texts: %q", tt.Texts())
	}
	want := []int{2, 167, 166, 1}
	if len(requested) != len(want) {
		t.Fatalf("requested = %v, want %v", requested, want)
	}
	for i := range want {
		if requested[i] != want[i] {
			t.Fatalf("requested[%d] = %d, want %d (all=%v)", i, requested[i], want[i], requested)
		}
	}
}
