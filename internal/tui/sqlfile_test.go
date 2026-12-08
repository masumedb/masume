package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

// answerLivePrompt types a path into the prompt on show and answers it.
func (held liveWorkspace) answerLivePrompt(t *testing.T, prompt app.PromptKind, path string) {
	t.Helper()
	if held.connection.Overlay.Prompt != prompt {
		t.Fatalf("the prompt on show is %q, wanted %q", held.connection.Overlay.Prompt, prompt)
	}
	held.connection.Overlay.Draft = app.NewEditorBuffer(path, len(path))
	held.press(t, tea.KeyPressMsg{Code: tea.KeyEnter})
}

// readLiveFile returns the text of one file of the test.
func readLiveFile(t *testing.T, path string) string {
	t.Helper()
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the file cannot be read: %v", err)
	}
	return string(written)
}

// An SQL file opens in a query tab bound to it, saves back to it, saves to a new file, and
// asks before its tab closes with unsaved changes.
func TestSQLFileOpensSavesAndAsksBeforeCloseEndToEnd(t *testing.T) {
	held := buildLiveWorkspace(t, cfg.AccessWrite)
	path := filepath.Join(held.directory, "report.sql")
	if err := os.WriteFile(path, []byte("select 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	altO := tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt}

	held.press(t, altO)
	held.press(t, tea.KeyPressMsg{Code: 'o', Text: "o"})
	held.answerLivePrompt(t, app.PromptOpenSQLFile, path)
	tab := held.connection.Active()
	if tab.File != path || tab.Editor.Text != "select 1" || tab.Label() != "report.sql" {
		t.Fatalf("the tab holds %q bound to %q with the label %q", tab.Editor.Text, tab.File, tab.Label())
	}
	if focus := held.model.readTabView(tab).focus; focus != app.PaneEditor {
		t.Errorf("the opened file has the focus on %q, wanted the editor", focus)
	}

	tab.Editor.SetText("select 2")
	if !tab.HasUnsavedFile() || held.model.buildStagedMark(tab) == "" {
		t.Errorf("an edited file tab draws no mark")
	}
	held.press(t, altO)
	held.press(t, tea.KeyPressMsg{Code: 's', Text: "s"})
	if text := readLiveFile(t, path); text != "select 2" || tab.HasUnsavedFile() {
		t.Errorf("the save wrote %q", text)
	}

	copied := filepath.Join(held.directory, "copy.sql")
	held.press(t, altO)
	held.press(t, tea.KeyPressMsg{Code: 'S', Text: "S"})
	held.answerLivePrompt(t, app.PromptQuestion, copied)
	if tab.File != copied || readLiveFile(t, copied) != "select 2" {
		t.Errorf("the save as bound the tab to %q", tab.File)
	}

	held.connection.OpenQueryTab("select 9")
	held.connection.ActiveIndex = held.connection.IndexOfTab(tab.ID)
	tab.Editor.SetText("select 3")
	held.press(t, tea.KeyPressMsg{Code: 'w', Mod: tea.ModAlt})
	overlay := held.connection.Overlay
	if overlay.Kind != app.OverlayChoice || overlay.Body != "copy.sql has unsaved changes." {
		t.Fatalf("closing the tab asked %q %q", overlay.Kind, overlay.Body)
	}
	held.press(t, tea.KeyPressMsg{Code: 's', Text: "s"})
	if text := readLiveFile(t, copied); text != "select 3" {
		t.Errorf("the save before the close wrote %q", text)
	}
	if held.connection.IndexOfTab(tab.ID) >= 0 {
		t.Errorf("the saved tab stayed open")
	}
}
