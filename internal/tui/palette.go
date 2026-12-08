package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	settingsservice "github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/palette"
)

// rememberPaletteRow puts a row the palette ran at the top of the recent group, and writes it
// to the history file.
func (model *Model) rememberPaletteRow(id string) tea.Cmd {
	kept := []string{id}
	for _, held := range model.paletteRecent {
		if held != id && len(kept) < palette.RecentLimit {
			kept = append(kept, held)
		}
	}
	model.paletteRecent = kept
	connection, service := model.Active(), model.historyService
	if connection == nil {
		return runService(func() app.Outcome { return service.UseCommand(id) },
			func(app.Outcome) tea.Cmd { return nil })
	}
	return model.runOutcome(connection, func() app.Outcome { return service.UseCommand(id) }, nil)
}

// buildPaletteActions returns every row the command palette offers.
func (model *Model) buildPaletteActions(connection *app.Connection) []app.PaletteAction {
	connectionState := model.readConnectionView(connection)
	return palette.BuildActions(palette.Inputs{
		Scene: palette.Scene{
			Connection: connection, Tab: connection.Active(),
			SplitOpen: model.split.open, SplitStacked: model.split.stacked,
			SidebarVisible: connectionState.sidebarVisible,
			ResultVisible:  connectionState.resultVisible,
		},
		Registry: model.registry, Ai: model.workspace.ReadAiConfig(), Problems: len(model.problems),
		Recent: model.paletteRecent,
	})
}

// runPaletteAction returns a row of the command palette. A row that writes into the result
// pane opens it again first, so nothing is written where it cannot be read.
func (model *Model) runPaletteAction(
	connection *app.Connection, id string,
) (tea.Model, tea.Cmd) {
	connection.CloseEveryOverlay()
	next, command := model.runPaletteRow(connection, id)
	return next, tea.Batch(command, model.rememberPaletteRow(id))
}

// runPaletteRow runs one row of the command palette.
func (model *Model) runPaletteRow(
	connection *app.Connection, id string,
) (tea.Model, tea.Cmd) {
	tab := connection.Active()

	for _, view := range palette.Views {
		if id != "tab-"+string(view) {
			continue
		}
		return model.selectResultView(connection, tab, view)
	}
	if after, ok := strings.CutPrefix(id, palette.KeyPresetPrefix); ok {
		return model.switchKeyPreset(connection, after)
	}
	if after, ok := strings.CutPrefix(id, palette.AiProviderPrefix); ok {
		return model.switchAiProvider(connection, after)
	}
	if after, ok := strings.CutPrefix(id, palette.AiAgentPrefix); ok {
		return model.switchAiAgent(connection, after)
	}

	switch id {
	case "copy-plan":
		if tab.ViewData.Kind != app.DataPlan {
			return model, nil
		}
		connection.Show("plan copied")
		return model, model.keepOnClipboard(tab.ViewData.Plan.Raw)
	case "reload-themes":
		return model.reloadThemeFiles(connection)
	case palette.SettingsAction:
		return model.showSettings(ScreenWorking)
	case "ai-explain-query":
		return model.askAi(connection, connection.Active(),
			"Explain what the query in the editor does, in plain terms.")
	case "ai-build-notebook":
		return model.askAiForNotebook(connection)
	case "ai-optimize-query":
		return model.askAi(connection, connection.Active(),
			"Suggest how to make the query in the editor faster or clearer, and explain why.")
	case palette.ImportThemeAction:
		return model.askThemeImport(connection)
	case palette.ShowLogAction:
		return model.showLog(ScreenWorking)
	case palette.EditInEditorAction:
		return model.openInExternalEditor(connection, tab)
	case palette.ConfigProblemsAction:
		connection.Open(app.Overlay{
			Kind: app.OverlayMessage, Title: " config problems ",
			Body: strings.Join(model.problems, "\n"),
		})
		return model, nil
	case palette.ERDiagramAction:
		if tab.Kind != app.TabTable || tab.Table.Name == "" {
			return model, nil
		}
		return model.showDiagram(connection, tab.Table)
	case string(keymap.ActionChatToNotebook):
		return model.buildNotebookOfChat(connection)
	}

	action, known := keymap.FindActionID(id)
	if !known {
		connection.ShowError("unknown action: \"" + id + "\"")
		return model, nil
	}
	scope := cfg.ScopeGlobal
	if _, isGlobal := keymap.FindAction(cfg.ScopeGlobal, action); !isGlobal {
		for _, held := range []cfg.KeyScope{cfg.ScopeEditor, cfg.ScopeNotebook, cfg.ScopeGrid} {
			if _, found := keymap.FindAction(held, action); found {
				scope = held
				break
			}
		}
	}
	if keymap.AnswersInResult(scope, action) {
		model.readConnectionView(connection).resultVisible = true
	}
	return model.runAction(connection, tab, keymap.Match{Action: action, Scope: scope})
}

// focusPane moves the keyboard to one pane, which the palette does by name.
func (model *Model) focusPane(
	connection *app.Connection, tab *app.Tab, pane app.Pane,
) (tea.Model, tea.Cmd) {
	connectionState := model.readConnectionView(connection)
	switch pane {
	case app.PaneSidebar:
		if !connectionState.sidebarVisible {
			return model, nil
		}
	case app.PaneEditor:
		if !tab.EditorVisible() {
			return model, nil
		}
	case app.PaneResult:
		if !tab.ShowsResult(connectionState.resultVisible) {
			return model, nil
		}
	}
	model.readTabView(tab).focus = pane
	return model, nil
}

// selectResultView moves to one view by name, which the palette does.
func (model *Model) selectResultView(
	connection *app.Connection, tab *app.Tab, view app.ResultView,
) (tea.Model, tea.Cmd) {
	for at, offered := range tab.Views(connection.Session) {
		if offered == view {
			return model.selectViewAt(connection, tab, at)
		}
	}
	return model, nil
}

// switchKeyPreset applies a preset without changing the config file.
func (model *Model) switchKeyPreset(
	connection *app.Connection, written string,
) (tea.Model, tea.Cmd) {
	id, known := cfg.FindPresetID(written)
	if !known {
		return model, nil
	}
	model.keys.Preset = id
	model.paletteService.ChooseKeyPreset(string(id))
	for _, problem := range model.registry.ApplyKeySettings(
		keymap.FindPreset(id), cfg.ChordChoices{}, model.offersAi()) {
		model.problems = append(model.problems, "keys: "+problem)
	}
	connection.Show("keys: " + string(id) +
		" · write preset = \"" + string(id) + "\" under [keys] to keep it")
	return model, nil
}

// switchAiProvider changes the provider the chat would send to.
func (model *Model) switchAiProvider(
	connection *app.Connection, written string,
) (tea.Model, tea.Cmd) {
	if model.chatService.ChooseProvider(written) {
		connection.Show("ai provider set to " + written)
	}
	return model, nil
}

// reloadThemeFiles reloads theme files and reapplies the configured theme.
func (model *Model) reloadThemeFiles(connection *app.Connection) (tea.Model, tea.Cmd) {
	_, command, _ := model.reloadThemeFilesWithStatus(connection)
	return model, command
}

// reloadThemeFilesWithStatus reloads theme files, reapplies the configured theme, and reports
// whether the reload succeeded without an error notice.
func (model *Model) reloadThemeFilesWithStatus(
	connection *app.Connection,
) (tea.Model, tea.Cmd, bool) {
	registry, files, found := settingsservice.ReadThemeFiles()
	styles := NewStyles(registry)

	name := model.settings.Theme
	if name == "" {
		name = model.styles.Theme.Name
	}
	reported, applied := styles.ApplyThemeByName(name)
	found = append(found, reported...)
	if !applied {
		connection.ShowError(format.DescribeUnknownTheme(name))
		return model, nil, false
	}
	found = append(found, styles.ApplyColorOverrides(model.settings.Colors)...)
	model.styles = styles
	model.applyTerminalColors()
	model.replaceThemeProblems(found)

	text, fault := format.DescribeThemeReload(files, found)
	if fault {
		connection.ShowError(text)
		return model, nil, false
	}
	connection.Show(text)
	return model, nil, true
}

// replaceThemeProblems swaps out the previous theme problems while keeping all other
// configuration, key, and AI problems intact.
func (model *Model) replaceThemeProblems(found []string) {
	remove := make(map[string]int, len(model.themeProblems))
	for _, problem := range model.themeProblems {
		remove[problem]++
	}
	kept := make([]string, 0, len(model.problems)+len(found))
	for _, problem := range model.problems {
		if remove[problem] > 0 {
			remove[problem]--
			continue
		}
		kept = append(kept, problem)
	}
	kept = append(kept, found...)
	model.problems = kept
	model.themeProblems = append([]string(nil), found...)
}

// themeCursor returns the row of the theme picker the applied theme stands on.
func (model *Model) findThemeCursor() int {
	for at, choice := range model.styles.registry.ListThemeChoices() {
		if choice.Name == model.styles.Theme.Name {
			return at
		}
	}
	return 0
}
