package help

import (
	"strings"

	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
)

// Row is one row of the help: a key and what it does, under the name of a section.
type Row struct {
	Section string
	Chord   string
	Label   string
}

// BuildRows returns every row of the help, in the order of the groups.
func BuildRows(registry *keymap.Registry, offersAi bool) []Row {
	rows := []Row{}
	for _, section := range ListSections(offersAi) {
		for _, entry := range section.Entries {
			chord := DescribeKeys(registry, entry)
			if chord == "" {
				continue
			}
			rows = append(rows, Row{
				Section: section.Title, Chord: chord, Label: ReadText(entry),
			})
		}
	}
	return rows
}

// FindRows returns the rows whose keys, text or group name hold the term.
func FindRows(rows []Row, term string) []Row {
	kept := []Row{}
	for _, row := range rows {
		if present.MatchesText(row.Chord+" "+row.Label+" "+row.Section, term) {
			kept = append(kept, row)
		}
	}
	return kept
}

// DescribeKeys writes the keys of one help row. The help is the reference for the keys,
// so it writes a chord in full where the rest of the interface draws a glyph. A row of
// actions carries the chord each one is bound to now, so a rebound key moves the help with it.
func DescribeKeys(registry *keymap.Registry, entry Entry) string {
	if len(entry.Actions) == 0 {
		return entry.Keys
	}
	written := []string{}
	for _, action := range entry.Actions {
		if chord := registry.FormatFirstActionChordName(
			entry.Scope, action); chord != "" {
			written = append(written, chord)
		}
	}
	return strings.Join(written, "  ")
}
