package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/format"
)

// NoFindTerm is the message of a step of the search before a term was written.
const NoFindTerm = "enter search text first"

// BuildFindText returns the text the field of a search opens with: the replacement of a
// replace, otherwise the term, or a selection of one line, which is what the reader looks at.
func (tab *Tab) BuildFindText(replacing bool) string {
	if replacing {
		return tab.Find.Replacement
	}
	if tab.Editor.HasSelection() && !strings.Contains(tab.Editor.Selection(), "\n") {
		return tab.Editor.Selection()
	}
	return tab.Find.Term
}

// StepFindMatch moves the caret to the match before or after it, and takes that match, so
// the next step goes on from there. The search wraps at the ends of the statement. It
// returns the message of the step, and selected is true where a match was taken.
func (tab *Tab) StepFindMatch(step int) (message string, selected bool) {
	term := tab.Find.Term
	if term == "" {
		return NoFindTerm, false
	}
	found := tab.Editor.FindMatches(term, tab.Find.WholeWord)
	if len(found) == 0 {
		return "no match for " + term, false
	}
	at := resolveNextMatch(found, resolveSearchStart(tab.Editor), step)
	tab.Editor.SelectRange(found[at], found[at]+len(term))
	return strconv.Itoa(at+1) + " of " +
		format.FormatCountOf(int64(len(found)), "match", "matches"), true
}

// ReplaceFindMatch writes the replacement over the match the search stands on, and takes the
// next one, so a reader can step through the matches and write over the ones they choose.
// AsksReplacement is true where no replacement was written yet, edited is true where the
// text changed, and selected is true where a match was taken.
func (tab *Tab) ReplaceFindMatch() (message string, asksReplacement, edited, selected bool) {
	if tab.Find.Term == "" {
		return NoFindTerm, false, false, false
	}
	if tab.Find.Replacement == "" {
		return "", true, false, false
	}
	// The key takes the next match where none stands taken, so one press after a find
	// reaches the first match to write over.
	if !tab.Editor.HasSelection() || !MatchesTerm(tab.Editor.Selection(), tab.Find.Term) {
		message, selected = tab.StepFindMatch(1)
		return message, false, false, selected
	}
	tab.Editor.Insert(tab.Find.Replacement)
	message, selected = tab.StepFindMatch(1)
	return message, false, true, selected
}

// ReplaceEveryMatch writes the replacement over every match of the term, and returns the
// message and whether the text changed.
func (tab *Tab) ReplaceEveryMatch(written string) (string, bool) {
	if tab.Find.Term == "" {
		return NoFindTerm, false
	}
	tab.Find.Replacement = written
	count := tab.Editor.ReplaceMatches(tab.Find.Term, written, tab.Find.WholeWord)
	if count == 0 {
		return "no match for " + tab.Find.Term, false
	}
	return format.FormatCountOf(int64(count), "match", "matches") + " replaced", true
}

// resolveSearchStart returns the offset a step of the search counts from: the start of the
// match that stands taken, or the caret where none does.
func resolveSearchStart(buffer *EditorBuffer) int {
	if buffer.HasSelection() {
		start, _ := buffer.SelectionRange()
		return start
	}
	return buffer.Caret
}

// resolveNextMatch returns which match a step reaches, wrapping at either end.
func resolveNextMatch(found []int, from, step int) int {
	if step < 0 {
		for at, f := range slices.Backward(found) {
			if f < from {
				return at
			}
		}
		return len(found) - 1
	}
	for at, start := range found {
		if start > from {
			return at
		}
	}
	return 0
}
