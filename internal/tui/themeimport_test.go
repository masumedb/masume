package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/palette"
)

func TestTheLogRowOpensTheLogPageWithTheNewestEntryFirst(t *testing.T) {
	model, connection, _ := buildBatchModel(t)
	applog.Info("first entry of the page")
	applog.Warn("last entry of the page")
	model.runPaletteRow(connection, palette.ShowLogAction)

	state := model.settingsForm
	if model.screen != ScreenSettings || state == nil || state.SectionKey() != settingsLogSection {
		t.Fatalf("the log row opened screen %v", model.screen)
	}
	last, first := -1, -1
	for at, item := range state.Items {
		switch item.Detail {
		case "last entry of the page":
			last = at
		case "first entry of the page":
			first = at
		}
	}
	if last < 0 || first < 0 || last > first {
		t.Errorf("the page holds the entries at %d and %d", last, first)
	}
}

func TestTheThemeImportPromptWritesAThemeFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	model, connection, _ := buildBatchModel(t)
	source := filepath.Join(t.TempDir(), "night.json")
	text := `{"name": "Imported Night", "type": "dark", "colors": {"editor.background": "#101010", "editor.foreground": "#e0e0e0",},}`
	if err := os.WriteFile(source, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	model.runPaletteRow(connection, palette.ImportThemeAction)
	if connection.Overlay.Prompt != app.PromptThemeImport {
		t.Fatalf("the import row opened %q", connection.Overlay.Prompt)
	}
	model.finishStep(model.answerThemeImport(connection, source))

	if _, err := os.Stat(filepath.Join(home, "masume", "themes", "imported-night.toml")); err != nil {
		t.Errorf("the import wrote no theme file: %v", err)
	}
}
