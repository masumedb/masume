package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

// pressCtrl builds the press of one letter with Ctrl held.
func pressCtrl(letter rune) tea.Key {
	return tea.Key{Code: letter, Mod: uv.ModCtrl}
}

func TestMatchFirstTakesTheActionTheCardNames(t *testing.T) {
	matcher := NewKeymap(keymap.NewRegistry())

	// The dialog scope binds `ctrl+l` to both `new-ai-chat` and `set-null`.
	match, matched := matcher.Match(pressCtrl('l'), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionNewAiChat {
		t.Fatalf("the plain match answers %+v", match)
	}

	match, matched = matcher.MatchFirst(
		pressCtrl('l'), keymap.FindDialogActions("cell-edit"), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionSetNull {
		t.Errorf("the cell editor answers %+v, wanted set-null", match)
	}

	match, matched = matcher.MatchFirst(
		pressCtrl('l'), keymap.FindDialogActions("ai-chat"), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionNewAiChat {
		t.Errorf("the chat answers %+v, wanted new-ai-chat", match)
	}
}

func TestMatchFirstLeavesAChordTheCardDoesNotName(t *testing.T) {
	matcher := NewKeymap(keymap.NewRegistry())

	// `ctrl+o` belongs to the chat, and the cell editor names neither action of it,
	// so the press still reaches what the scope binds it to.
	match, matched := matcher.MatchFirst(
		pressCtrl('o'), keymap.FindDialogActions("cell-edit"), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionShowAiChats {
		t.Errorf("answers %+v, wanted show-ai-chats", match)
	}
}

func TestMatchFirstAnswersTheExportForm(t *testing.T) {
	matcher := NewKeymap(keymap.NewRegistry())

	// `ctrl+s` is bound to `save-cell`, `save-form` and `write-export`.
	match, matched := matcher.MatchFirst(
		pressCtrl('s'), keymap.FindDialogActions("export"), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionWriteExport {
		t.Errorf("the export form answers %+v, wanted write-export", match)
	}
	match, matched = matcher.MatchFirst(
		pressCtrl('s'), keymap.FindDialogActions("form"), cfg.ScopeDialog)
	if !matched || match.Action != keymap.ActionSaveForm {
		t.Errorf("the connection form answers %+v, wanted save-form", match)
	}
}
