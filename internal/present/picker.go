package present

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/cfg"
)

// PickerRow is one row of the picker: a group header, or a profile.
type PickerRow struct {
	Profile cfg.Profile
	// Header path, or empty for a profile row.
	Group string
	Depth int
	// Profiles in the group and in its subgroups.
	Count int
}

// IsGroup is true for a group header.
func (row PickerRow) IsGroup() bool { return row.Group != "" }

// BuildPickerRows returns the tree of the profiles. Each level lists its profiles first, in
// their order, then its subgroups by name.
func BuildPickerRows(profiles []cfg.Profile, folded map[string]bool) []PickerRow {
	return appendPickerLevel(nil, profiles, "", 0, folded)
}

func appendPickerLevel(
	rows []PickerRow, profiles []cfg.Profile, path string, depth int, folded map[string]bool,
) []PickerRow {
	children := []string{}
	for _, profile := range profiles {
		if profile.Group == path {
			rows = append(rows, PickerRow{Profile: profile, Depth: depth})
			continue
		}
		if child, inside := findChildGroup(profile.Group, path); inside &&
			!slices.Contains(children, child) {
			children = append(children, child)
		}
	}
	slices.SortFunc(children, compareGroupNames)
	for _, child := range children {
		count := 0
		for _, profile := range profiles {
			if isInGroup(profile.Group, child) {
				count++
			}
		}
		rows = append(rows, PickerRow{Group: child, Depth: depth, Count: count})
		if !folded[child] {
			rows = appendPickerLevel(rows, profiles, child, depth+1, folded)
		}
	}
	return rows
}

func compareGroupNames(left, right string) int {
	if order := strings.Compare(strings.ToLower(left), strings.ToLower(right)); order != 0 {
		return order
	}
	return strings.Compare(left, right)
}

// findChildGroup returns the path one level below parent on the way to group.
func findChildGroup(group, parent string) (string, bool) {
	rest := group
	if parent != "" {
		var below bool
		if rest, below = strings.CutPrefix(group, parent+"/"); !below {
			return "", false
		}
	}
	if rest == "" {
		return "", false
	}
	level, _, _ := strings.Cut(rest, "/")
	if parent == "" {
		return level, true
	}
	return parent + "/" + level, true
}

// isInGroup is true for a group path equal to path or below it.
func isInGroup(group, path string) bool {
	return group == path || strings.HasPrefix(group, path+"/")
}

// FindParentGroup returns the path one level up, or empty for a top-level group.
func FindParentGroup(group string) string {
	at := strings.LastIndex(group, "/")
	if at < 0 {
		return ""
	}
	return group[:at]
}

// KeepMatchingRows returns the rows the term keeps. `describeRow` writes the text of one row,
// which is what the term is matched against. An empty term keeps every row.
func KeepMatchingRows[T any](rows []T, term string, describeRow func(T) string) []T {
	if term == "" {
		return rows
	}
	kept := make([]T, 0, len(rows))
	for _, row := range rows {
		if MatchesText(describeRow(row), term) {
			kept = append(kept, row)
		}
	}
	return kept
}

// DescribeProfileRow returns the row text the filter matches.
func DescribeProfileRow(profile cfg.Profile) string {
	return profile.Name + " " + profile.Group + " " + string(profile.Environment) + " " +
		string(profile.Engine) + " " + cfg.DescribeProfileTarget(profile)
}
