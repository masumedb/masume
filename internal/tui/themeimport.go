package tui

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/settings"
)

// askThemeImport asks for the path of a VS Code colour theme file.
func (model *Model) askThemeImport(connection *app.Connection) (tea.Model, tea.Cmd) {
	directory, err := os.Getwd()
	if err != nil {
		directory = "."
	}
	held := directory + string(filepath.Separator)
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptThemeImport,
		Title: "import a VS Code theme",
		Hint:  "a colour theme JSON file",
		Draft: app.NewEditorBuffer(held, len(held)),
	})
	return model, nil
}

// answerThemeImport writes the theme file and reads the theme files again.
func (model *Model) answerThemeImport(
	connection *app.Connection, written string,
) (tea.Model, tea.Cmd) {
	if written == "" {
		return model, nil
	}
	service := model.settingService
	return model, runService(func() settings.ThemeImportView {
		return service.ImportTheme(written)
	}, func(imported settings.ThemeImportView) tea.Cmd {
		if imported.Error != "" {
			connection.ShowError(imported.Error)
			return nil
		}
		_, command, reloaded := model.reloadThemeFilesWithStatus(connection)
		if reloaded {
			connection.Show(imported.Text)
		}
		return command
	})
}
