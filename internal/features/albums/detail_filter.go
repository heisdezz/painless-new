package albums

import (
	"slices"
	"strings"

	"painless-new/internal/domain"
)

const (
	allTagsChoice = "All tags"

	detailKindAll       = 0
	detailKindImages    = 1
	detailKindVideos    = 2
	detailKindFavorites = 3
)

var detailSortChoices = []string{"Date", "Added", "Name", "Size"}

// detailFilterOptions describes the active filter and sort state for the
// album detail grid.
type detailFilterOptions struct {
	Query   string
	KindTab int
	Tag     string
	Sort    string
	Asc     bool
}

func detailSortChoiceFromConfig(sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "date":
		return "Date"
	case "added":
		return "Added"
	case "name":
		return "Name"
	case "size":
		return "Size"
	default:
		return "Date"
	}
}

func hasActiveDetailFilters(opts detailFilterOptions) bool {
	return strings.TrimSpace(opts.Query) != "" ||
		opts.KindTab != detailKindAll ||
		(opts.Tag != "" && opts.Tag != allTagsChoice)
}

func hasActiveKindOrTagFilter(opts detailFilterOptions) bool {
	return opts.KindTab != detailKindAll ||
		(opts.Tag != "" && opts.Tag != allTagsChoice)
}

// availableTags returns distinct tag names present in tagsByMedia, sorted
// case-insensitively with canonical casing preserved from the first occurrence.
func availableTags(tagsByMedia map[int64][]domain.Tag) []string {
	if len(tagsByMedia) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, list := range tagsByMedia {
		for _, tg := range list {
			name := strings.TrimSpace(tg.Name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if cmp := strings.Compare(strings.ToLower(a), strings.ToLower(b)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a, b)
	})
	return out
}

func containsFold(values []string, target string) bool {
	for _, v := range values {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}

// filterAndSortAlbumMedia returns a newly allocated slice of media items
// matching opts, ordered according to opts.Sort and opts.Asc with a
// deterministic ID tie-breaker. The input slice is never mutated.
func filterAndSortAlbumMedia(media []domain.MediaItem, tagsByMedia map[int64][]domain.Tag, opts detailFilterOptions) []domain.MediaItem {
	q := strings.ToLower(strings.TrimSpace(opts.Query))
	tagFilter := strings.TrimSpace(opts.Tag)
	if tagFilter == allTagsChoice {
		tagFilter = ""
	}

	out := make([]domain.MediaItem, 0, len(media))
	for _, m := range media {
		switch opts.KindTab {
		case detailKindImages:
			if m.Kind() != domain.MediaKindImage {
				continue
			}
		case detailKindVideos:
			if m.Kind() != domain.MediaKindVideo {
				continue
			}
		case detailKindFavorites:
			if !m.IsFavorite {
				continue
			}
		}

		if tagFilter != "" && !mediaHasTag(tagsByMedia[m.ID], tagFilter) {
			continue
		}

		if q != "" && !mediaMatchesQuery(m, tagsByMedia[m.ID], q) {
			continue
		}

		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b domain.MediaItem) int {
		return compareDetailMedia(a, b, opts.Sort, opts.Asc)
	})
	return out
}

func mediaHasTag(tags []domain.Tag, target string) bool {
	for _, tg := range tags {
		if strings.EqualFold(tg.Name, target) {
			return true
		}
	}
	return false
}

func mediaMatchesQuery(m domain.MediaItem, tags []domain.Tag, lowerQuery string) bool {
	if strings.Contains(strings.ToLower(m.Name()), lowerQuery) ||
		strings.Contains(strings.ToLower(m.CurrentRelativePath), lowerQuery) ||
		strings.Contains(strings.ToLower(m.MIMEType), lowerQuery) ||
		strings.Contains(strings.ToLower(string(m.Kind())), lowerQuery) ||
		strings.Contains(strings.ToLower(m.MetadataJSON), lowerQuery) {
		return true
	}
	for _, tg := range tags {
		if strings.Contains(strings.ToLower(tg.Name), lowerQuery) {
			return true
		}
	}
	return false
}

func compareDetailMedia(a, b domain.MediaItem, sortChoice string, asc bool) int {
	var cmp int
	switch sortChoice {
	case "Added":
		cmp = compareInt64(a.ID, b.ID)
	case "Name":
		cmp = strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
		if cmp == 0 {
			cmp = strings.Compare(strings.ToLower(a.CurrentRelativePath), strings.ToLower(b.CurrentRelativePath))
		}
	case "Size":
		cmp = compareInt64(a.FileSize, b.FileSize)
	default: // "Date"
		cmp = a.CreatedAt.Compare(b.CreatedAt)
	}
	if cmp == 0 {
		cmp = compareInt64(a.ID, b.ID)
	}
	if !asc {
		cmp = -cmp
	}
	return cmp
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
