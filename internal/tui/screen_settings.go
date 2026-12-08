package tui

import (
	"image/color"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	settingsservice "github.com/masumedb/masume/internal/app/settings"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/theme"
	"github.com/masumedb/masume/internal/tui/layout"
)

// The settings screen: the sections on the left, the rows of the section under the caret on
// the right. A change is written to the config file as it is made, and the rows are built
// again from what the file now holds.

// settingsPane is the side of the screen that has the keyboard.
type settingsPane int

// The panes of the screen: the sections, the rows, and the search field over the sections.
const (
	paneSections settingsPane = iota
	paneItems
	paneSearch
)

// SettingsState is the settings screen: the settings it reads and writes, the section on
// show, and the row being typed into.
type SettingsState struct {
	Sources  cfg.SettingsSources
	Sections []cfg.SettingSection
	// Section is the section under the caret of the left pane.
	Section int
	// Path is the pages that are open under the section, the innermost last, and Trail is
	// what each one is called.
	Path  []string
	Trail []string
	Items []cfg.SettingItem
	// Item is the row under the caret of the right pane.
	Item int
	Pane settingsPane
	// Offset is the first row the right pane draws.
	Offset int
	// Draft is the text typed into the row under the caret, and nil where no row is open.
	Draft *app.EditorBuffer
	// Models is the models the agent last answered with, which the model row steps through.
	Models []string
	// Reading is true while an agent is being asked what models it offers.
	Reading bool
	// Saved is true after a change that wrote the file, and Message says what happened.
	Saved   bool
	Message string
	// CameFrom is the screen the settings screen was opened from.
	CameFrom ScreenKind
	// Search is the search field, and nil while it is closed. Found is the rows the term
	// matches, in the order of Items, and index is every row the search reads.
	Search *app.EditorBuffer
	Found  []foundSetting
	index  []foundSetting
	// LogLevel, LogFilter and LogPath are the rows of the log page, and readLog reads the
	// entries of the app log.
	LogLevel  string
	LogFilter string
	LogPath   string
	readLog   func(level, text string) []activity.LogEntryView
	// Expanded is the provider or agent whose rows the AI section draws, as `kind:name`.
	// ItemPaths and ItemDepths are the page path and the indent of each row of Items, and
	// nil on a page whose rows all stand on Path.
	Expanded   string
	ItemPaths  [][]string
	ItemDepths []int
	// Dropdown is the open choice dropdown menu, and nil while closed.
	Dropdown *settingsDropdown
	// DirPicker is the folder picker opened for adding a notebook directory.
	DirPicker *filePicker
}

// PickingDir is true while the settings screen has a folder picker open.
func (state *SettingsState) PickingDir() bool { return state.DirPicker != nil }

// settingsDropdown holds the open dropdown list for a SettingChoice row.
type settingsDropdown struct {
	ItemKey string
	Title   string
	Choices []string
	Active  string
	Cursor  int
	Offset  int
}

// DropdownOpen is true while a choice dropdown menu is open over the settings card.
func (state *SettingsState) DropdownOpen() bool { return state.Dropdown != nil }

// openDropdown opens the dropdown menu for a choice item, positioned on its current value.
func (state *SettingsState) openDropdown(item cfg.SettingItem) {
	cursor := 0
	for at, choice := range item.Choices {
		if choice == item.Value {
			cursor = at
			break
		}
	}
	state.Dropdown = &settingsDropdown{
		ItemKey: item.Key,
		Title:   describeSettingLabel(item),
		Choices: append([]string{}, item.Choices...),
		Active:  item.Value,
		Cursor:  cursor,
	}
}

// closeDropdown dismisses the open dropdown menu.
func (state *SettingsState) closeDropdown() { state.Dropdown = nil }

// NewSettingsState opens the settings screen on the first section.
func NewSettingsState(sources cfg.SettingsSources, cameFrom ScreenKind) *SettingsState {
	state := &SettingsState{
		Sources: sources, Sections: append(cfg.ListSettingSections(), buildLogSection()),
		CameFrom: cameFrom, LogLevel: logLevelNames[0], LogPath: "~/masume.log",
	}
	state.readItems()
	return state
}

// SectionKey returns the section on show.
func (state *SettingsState) SectionKey() string {
	if state.Section < 0 || state.Section >= len(state.Sections) {
		return ""
	}
	return state.Sections[state.Section].Key
}

// readItems builds the rows of the page on show again, so a change shows at once.
func (state *SettingsState) readItems() {
	state.ItemPaths, state.ItemDepths = nil, nil
	switch {
	case state.isAiRoot():
		state.Items, state.ItemPaths, state.ItemDepths = state.buildAiPage()
	case state.IsSearching():
		state.Items = state.listFound()
	case state.SectionKey() == settingsLogSection:
		state.Items = state.buildLogItems()
	default:
		state.Found = nil
		state.Items = state.offerAgentModels(
			cfg.BuildSettingItems(state.Sources, state.SectionKey(), state.Path))
	}
	state.Item = clamp(state.Item, len(state.Items))
	state.skipHeading(1)
}

// skipHeading moves the caret off a heading row, in the direction of the step.
func (state *SettingsState) skipHeading(step int) {
	for range len(state.Items) {
		if state.Item < 0 || state.Item >= len(state.Items) || !isSettingHeading(state.Items[state.Item]) {
			return
		}
		state.Item = wrap(state.Item+step, len(state.Items))
	}
}

// openPage opens the page one row leads to.
func (state *SettingsState) openPage(item cfg.SettingItem) {
	state.closeDraft()
	state.closeDropdown()
	state.DirPicker = nil
	state.Path = append(state.Path, item.Page)
	state.Trail = append(state.Trail, item.Label)
	state.Item, state.Offset = 0, 0
	state.readItems()
}

// renamePage puts the page on show under another name, which is what a row that renames
// what the page holds needs.
func (state *SettingsState) renamePage(name string) {
	name = strings.TrimSpace(name)
	if len(state.Path) == 0 || name == "" {
		return
	}
	state.Path[len(state.Path)-1] = name
	state.Trail[len(state.Trail)-1] = name
	state.readItems()
}

// closePage closes the page on show, and reports whether a page was closed.
func (state *SettingsState) closePage() bool {
	if len(state.Path) == 0 {
		return false
	}
	name := state.Path[len(state.Path)-1]
	state.closeDraft()
	state.closeDropdown()
	state.DirPicker = nil
	state.Path = state.Path[:len(state.Path)-1]
	state.Trail = state.Trail[:len(state.Trail)-1]
	state.Offset = 0
	state.readItems()
	state.focusItem(name)
	return true
}

// EditedAgent returns the agent whose page is on show.
func (state *SettingsState) EditedAgent() string {
	return cfg.ReadEditedAgent(state.resolveItemPath(state.Item))
}

// offerAgentModels puts the models an agent answered with on its model row, so the row steps
// through them.
func (state *SettingsState) offerAgentModels(items []cfg.SettingItem) []cfg.SettingItem {
	if cfg.ReadEditedAgent(state.Path) == "" {
		return items
	}
	return cfg.OfferAgentModels(items, state.Models)
}

// FocusedItem returns the row under the caret of the right pane.
func (state *SettingsState) FocusedItem() (cfg.SettingItem, bool) {
	if state.Item < 0 || state.Item >= len(state.Items) {
		return cfg.SettingItem{}, false
	}
	return state.Items[state.Item], true
}

// TypesIntoRow is true while a row is open for typing.
func (state *SettingsState) TypesIntoRow() bool { return state.Draft != nil }

// openDraft opens the row under the caret for typing.
func (state *SettingsState) openDraft(written string) {
	state.Draft = app.NewEditorBuffer(written, len(written))
	state.Saved, state.Message = false, ""
}

// closeDraft drops the text being typed.
func (state *SettingsState) closeDraft() { state.Draft = nil }

// stepSection moves the caret of the left pane and builds the rows of the section it lands on.
func (state *SettingsState) stepSection(step int) {
	state.closeDraft()
	state.closeDropdown()
	state.DirPicker = nil
	state.Search, state.Found = nil, nil
	state.Section = wrap(state.Section+step, len(state.Sections))
	state.Path, state.Trail = nil, nil
	state.Item, state.Offset = 0, 0
	state.readItems()
}

// focusItem puts the caret of the right pane on the row of this key.
func (state *SettingsState) focusItem(key string) {
	for at, item := range state.Items {
		if item.Key == key {
			state.Pane, state.Item = paneItems, at
			return
		}
	}
}

// stepItem moves the caret of the right pane.
func (state *SettingsState) stepItem(step int) {
	state.closeDraft()
	state.Item = wrap(state.Item+step, len(state.Items))
	state.skipHeading(step)
}

// readDraftKey runs one press while a row is open for typing. It returns true for a press
// that keeps the typed text.
func (state *SettingsState) readDraftKey(key tea.Key) bool {
	switch key.Code {
	case tea.KeyEscape:
		state.closeDraft()
		return false
	case tea.KeyEnter:
		return true
	case tea.KeyTab:
		return true
	case tea.KeyLeft:
		state.Draft.MoveCaret(-1, false)
		return false
	case tea.KeyRight:
		state.Draft.MoveCaret(1, false)
		return false
	case tea.KeyHome:
		state.Draft.MoveToLineStart(false)
		return false
	case tea.KeyEnd:
		state.Draft.MoveToLineEnd(false)
		return false
	case tea.KeyBackspace:
		state.Draft.DeleteBackward()
		return false
	case tea.KeyDelete:
		state.Draft.DeleteForward()
		return false
	}
	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		state.Draft.Insert(key.Text)
	}
	return false
}

// goBack goes back one step: the page on show closes, then the sections take the keyboard.
// It returns false where no step is left and the screen closes.
func (state *SettingsState) goBack() bool {
	switch {
	case state.TypesIntoRow():
		state.closeDraft()
	case state.Pane == paneSearch:
		state.closeSearch()
	case state.IsSearching():
		state.Pane = paneSearch
	case state.Pane == paneItems && state.isAiRoot() && state.Expanded != "" &&
		state.closeExpandedSource():
	case state.closePage():
	case state.Pane == paneItems:
		state.Pane = paneSections
	default:
		return false
	}
	return true
}

// focusPane gives the keyboard to one pane.
func (state *SettingsState) focusPane(pane settingsPane) {
	state.closeDraft()
	state.Pane = pane
}

// countRows returns how many rows the pane with the keyboard holds.
func (state *SettingsState) countRows() int {
	if state.Pane != paneItems {
		return len(state.Sections)
	}
	return len(state.Items)
}

// stepCaret moves the caret of the pane with the keyboard.
func (state *SettingsState) stepCaret(step int) {
	if state.Pane != paneItems {
		state.stepSection(step)
		return
	}
	state.stepItem(step)
}

// holdCaret puts the caret of the pane with the keyboard on one row.
func (state *SettingsState) holdCaret(row int) {
	if state.Pane != paneItems {
		state.stepSection(clamp(row, len(state.Sections)) - state.Section)
		return
	}
	state.closeDraft()
	state.Item = clamp(row, len(state.Items))
	state.skipHeading(1)
}

// stepsChoice is true where the row under the caret steps through a list of values.
// A row that is on or off is not one: the arrow that steps a value back always goes back,
// so no page can hold the reader.
func (state *SettingsState) stepsChoice() bool {
	item, found := state.FocusedItem()
	return found && item.Kind == cfg.SettingChoice
}

// showSettings opens the settings screen.
func (model *Model) showSettings(cameFrom ScreenKind) (tea.Model, tea.Cmd) {
	model.settingsForm = NewSettingsState(model.buildSettingsSources(), cameFrom)
	model.settingsForm.readLog = model.listLogEntries
	model.screen = ScreenSettings
	return model, scheduleLogRefresh()
}

// showLog opens the settings screen on the log page.
func (model *Model) showLog(cameFrom ScreenKind) (tea.Model, tea.Cmd) {
	held, command := model.showSettings(cameFrom)
	state := model.settingsForm
	state.stepSection(len(state.Sections) - 1 - state.Section)
	return held, command
}

// buildSettingsSources returns everything the settings screen reads.
func (model *Model) buildSettingsSources() cfg.SettingsSources {
	themes := []string{}
	for _, choice := range model.styles.registry.ListThemeChoices() {
		themes = append(themes, choice.Name)
	}
	config := model.workspace.ReadConfig()
	return cfg.SettingsSources{
		Ai: config.Ai, UI: model.settings, Keys: model.keys, Mcp: config.Mcp,
		Notebooks: config.Notebooks, Themes: themes,
		Profiles: append([]cfg.Profile{}, model.workspace.ListProfiles()...),
		Actions:  help.BuildKeyActions(model.registry, model.offersAi()),
	}
}

// leaveSettings closes the screen and goes back to the screen it was opened from.
func (model *Model) leaveSettings() (tea.Model, tea.Cmd) {
	model.screen = ScreenWorking
	if model.settingsForm != nil {
		model.screen = model.settingsForm.CameFrom
	}
	model.settingsForm = nil
	return model, nil
}

// readSettingsKey returns what one press does on the settings screen.
func (model *Model) readSettingsKey(key tea.Key) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	if state == nil {
		return model.leaveSettings()
	}
	if state.PickingDir() {
		return model.readSettingsDirPickerKey(key)
	}
	if state.DropdownOpen() {
		return model.readSettingsDropdownKey(key)
	}
	if state.TypesIntoRow() {
		if state.readDraftKey(key) {
			return model.keepDraft(state)
		}
		return model, nil
	}
	if state.Pane == paneSearch {
		state.readSearchKey(key)
		return model, nil
	}
	// Escape belongs to an action of the registry as well, and here it goes back one step.
	if key.Code == tea.KeyEscape {
		return model.goSettingsBack()
	}

	// The list scope is read first, so an arrow moves the caret rather than stepping a value.
	match, matched := model.keymap.MatchOnly(key,
		keymap.FindDialogActions(settingsGroup), cfg.ScopeList, cfg.ScopeDialog)
	if matched {
		if held, command, ran := model.runSettingsAction(match); ran {
			return held, command
		}
		return model, nil
	}
	// A printable character opens the row under the caret and types into it.
	if item, found := state.FocusedItem(); found && state.Pane == paneItems &&
		item.Kind == cfg.SettingText && key.Text != "" &&
		!key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		state.openDraft(describeOpenedValue(item))
		state.Draft.Insert(key.Text)
	}
	return model, nil
}

// keepDraft writes the text that was typed into the row it was typed in.
func (model *Model) keepDraft(state *SettingsState) (tea.Model, tea.Cmd) {
	item, found := state.FocusedItem()
	if !found {
		state.closeDraft()
		return model, nil
	}
	written := state.Draft.Text
	state.closeDraft()
	return model.applySetting(item.Key, written)
}

// pasteIntoSettings inserts pasted text into the row open for typing.
func (model *Model) pasteIntoSettings(written string) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	if state == nil || !state.TypesIntoRow() {
		return model, nil
	}
	state.Draft.Insert(flattenPaste(written))
	return model, nil
}

// runSettingsAction runs one action of the settings screen, whether a key or a press asked
// for it. It reports whether the action belonged to the screen.
func (model *Model) runSettingsAction(match keymap.Match) (tea.Model, tea.Cmd, bool) {
	state := model.settingsForm
	if state == nil {
		return model, nil, false
	}
	onItems := state.Pane == paneItems
	if onItems && state.IsSearching() {
		switch match.Action {
		case keymap.ActionNextValue, keymap.ActionChooseRow, keymap.ActionToggleValue:
			state.openFound()
			return model, nil, true
		case keymap.ActionPreviousValue:
			state.Pane = paneSearch
			return model, nil, true
		}
	}

	switch match.Action {
	case keymap.ActionSearchSettings:
		state.openSearch()
		return model, nil, true
	case keymap.ActionClose:
		held, command := model.goSettingsBack()
		return held, command, true
	case keymap.ActionCursorUp:
		state.stepCaret(-1)
		return model, nil, true
	case keymap.ActionCursorDown:
		state.stepCaret(1)
		return model, nil, true
	case keymap.ActionCursorFirstRow:
		state.holdCaret(0)
		return model, nil, true
	case keymap.ActionCursorLastRow:
		state.holdCaret(state.countRows() - 1)
		return model, nil, true
	case keymap.ActionNextField:
		state.focusPane(paneItems)
		return model, nil, true
	case keymap.ActionPreviousField:
		state.focusPane(paneSections)
		return model, nil, true
	case keymap.ActionNextValue:
		if !onItems {
			state.focusPane(paneItems)
			return model, nil, true
		}
		if state.setSourceOpen(true) {
			return model, nil, true
		}
		if item, found := state.FocusedItem(); found && item.Kind == cfg.SettingGroup {
			state.openPage(item)
			return model, nil, true
		}
		held, command := model.stepSettingsValue(1)
		return held, command, true
	case keymap.ActionPreviousValue:
		if onItems && !state.stepsChoice() && state.setSourceOpen(false) {
			return model, nil, true
		}
		if !onItems || !state.stepsChoice() {
			held, command := model.goSettingsBack()
			return held, command, true
		}
		held, command := model.stepSettingsValue(-1)
		return held, command, true
	case keymap.ActionChooseRow, keymap.ActionToggleValue:
		if !onItems {
			state.focusPane(paneItems)
			return model, nil, true
		}
		held, command := model.openSettingsRow()
		return held, command, true
	case keymap.ActionListModels:
		if state.EditedAgent() != "" {
			held, command := model.listAgentModels()
			return held, command, true
		}
	}
	return model, nil, false
}

// goSettingsBack goes back one step, and closes the screen where no step is left.
func (model *Model) goSettingsBack() (tea.Model, tea.Cmd) {
	if model.settingsForm.goBack() {
		return model, nil
	}
	return model.leaveSettings()
}

// stepSettingsValue steps the row under the caret to the value before or after the one it
// holds, and writes it.
func (model *Model) stepSettingsValue(step int) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	item, found := state.FocusedItem()
	if !found {
		return model, nil
	}
	switch item.Kind {
	case cfg.SettingToggle:
		return model.applySetting(item.Key, cfg.FlipSettingValue(item.Value))
	case cfg.SettingChoice:
		if len(item.Choices) == 0 {
			return model, nil
		}
		at := 0
		for index, choice := range item.Choices {
			if choice == item.Value {
				at = index
				break
			}
		}
		return model.applySetting(item.Key, item.Choices[wrap(at+step, len(item.Choices))])
	}
	return model, nil
}

// openSettingsRow runs the row under the caret: a toggle flips, a choice steps on, a row of
// text opens for typing, and an action runs.
func (model *Model) openSettingsRow() (tea.Model, tea.Cmd) {
	state := model.settingsForm
	item, found := state.FocusedItem()
	if !found {
		return model, nil
	}
	if key, isSource := readSourceKey(item); isSource {
		state.setSourceOpen(state.Expanded != key)
		return model, nil
	}
	switch item.Key {
	case aiModelsKey:
		return model.listAgentModels()
	case cfg.ItemNotebookAdd:
		return model, model.openSettingsDirPicker()
	case settingsHeadingKey:
		return model, nil
	}
	switch item.Kind {
	case cfg.SettingGroup:
		state.openPage(item)
		return model, nil
	case cfg.SettingToggle:
		return model.stepSettingsValue(1)
	case cfg.SettingChoice:
		if len(item.Choices) > 1 && !isSegmentedChoices(item.Choices) {
			state.openDropdown(item)
			return model, nil
		}
		return model.stepSettingsValue(1)
	case cfg.SettingText:
		state.openDraft(describeOpenedValue(item))
		return model, nil
	}
	if item.Key == logEntryKey {
		return model, nil
	}
	return model.runSettingsRowAction(item)
}

// describeOpenedValue returns what a row of text holds when it opens for typing. A row of a
// chord opens empty: the chord typed takes the place of the one the row has, and a row left
// empty takes back the chord of the preset.
func describeOpenedValue(item cfg.SettingItem) string {
	if strings.HasPrefix(item.Key, cfg.ItemChordPrefix) {
		return ""
	}
	return item.Value
}

// runSettingsRowAction runs an action row after the question of the settings service.
func (model *Model) runSettingsRowAction(item cfg.SettingItem) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	asked := model.settingService.AskSettingAction(state.resolveItemPath(state.Item), item.Key)
	if asked.Question == nil {
		if asked.Done {
			return model.applySetting(item.Key, "")
		}
		return model, nil
	}
	question, workspace := *asked.Question, model.workspace
	answer := func(choice string) tea.Cmd {
		model.confirm = nil
		if workspace.Answer(question.ID, app.Answer{Choice: choice}).Done {
			_, command := model.applySetting(item.Key, "")
			return command
		}
		return nil
	}
	model.confirm = &confirmState{
		Title: " " + question.Title + " ", Body: question.Body, Destructive: question.Destructive,
		Answer: func(confirmed bool) tea.Cmd {
			if confirmed {
				return answer(app.AnswerYes)
			}
			return answer(app.AnswerNo)
		},
		Cancel: func() tea.Cmd { return answer("") },
	}
	return model, nil
}

// applySetting writes one row into the settings and into the config file, and applies it to
// the running client.
func (model *Model) applySetting(key, value string) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	if handled, command := model.applyLogSetting(key, value); handled {
		return model, command
	}
	state.index = nil
	changed := model.settingService.ChangeSetting(
		state.Sources, state.resolveItemPath(state.Item), key, value)
	if changed.Problem != "" {
		state.Saved, state.Message = false, changed.Problem
		return model, nil
	}
	if !changed.Written {
		return model, nil
	}
	built := changed.Sources

	was := state.Sources
	state.Sources = built
	// The bindings are built again before the rows are, so a row of a key shows the chord
	// the client now answers.
	problems := model.applySettingsSources(was, built)
	state.Sources.Actions = help.BuildKeyActions(model.registry, model.offersAi())
	state.readItems()

	if state.isAiRoot() {
		state.keepAiRootChange(key, value, cfg.FindAddedAgent(was.Ai, built.Ai))
	} else {
		state.keepPageChange(key, value, was, built)
	}

	if len(problems) > 0 {
		state.Saved = false
		if len(problems) == 1 {
			state.Message = problems[0]
		} else {
			state.Message = problems[0] + " (+" + strconv.Itoa(len(problems)-1) + " more)"
		}
		return model, nil
	}
	state.Saved, state.Message = true, "Saved"
	return model, nil
}

// keepAiRootChange keeps the AI section on the agent a change named: a renamed agent stays
// open under its new name, an added agent opens on its name, and a removed agent closes.
func (state *SettingsState) keepAiRootChange(key, value, added string) {
	switch key {
	case cfg.ItemAgentName:
		state.Expanded = "agent:" + strings.TrimSpace(value)
	case cfg.ItemAddAgent:
		state.Expanded = "agent:" + added
	case cfg.ItemRemoveAgent:
		state.Expanded = ""
	default:
		return
	}
	state.readItems()
	if state.Expanded != "" {
		state.focusItem(cfg.ItemAgentName)
	}
}

// keepPageChange keeps the page on show on the agent a change named.
func (state *SettingsState) keepPageChange(key, value string, was, built cfg.SettingsSources) {
	// The page of an agent that was just added opens, because it is renamed first. A
	// removed agent leaves no page to stand on, so its list comes back.
	switch key {
	case cfg.ItemAgentName:
		// The page of the agent is the page of its name, so a rename carries the page
		// with it.
		state.renamePage(value)
	case cfg.ItemAddAgent:
		state.openPage(cfg.SettingItem{
			Page: cfg.FindAddedAgent(was.Ai, built.Ai), Label: "agent",
		})
		state.Trail[len(state.Trail)-1] = state.Path[len(state.Path)-1]
		state.readItems()
	case cfg.ItemRemoveAgent:
		state.closePage()
	}
}

// applySettingsSources applies saved settings to the running client in place of the settings
// it had, and returns what the keys of those settings clash with.
func (model *Model) applySettingsSources(was, sources cfg.SettingsSources) []string {
	if was.Ai.Enabled != sources.Ai.Enabled {
		model.applyKeySettings()
	}
	model.applyInterfaceSettings(sources.UI)
	if model.keys.Preset == sources.Keys.Preset &&
		sameChordChoices(model.keys.Choices, sources.Keys.Choices) {
		return nil
	}
	model.keys = sources.Keys
	return model.applyKeySettings()
}

// sameChordChoices is true where two sets of chosen chords bind the same actions the same
// way.
func sameChordChoices(held, other cfg.ChordChoices) bool {
	if len(held) != len(other) {
		return false
	}
	for actionKey, sequences := range held {
		taken, bound := other[actionKey]
		if !bound || cfg.DescribeChordChoice(sequences) !=
			cfg.DescribeChordChoice(taken) {
			return false
		}
	}
	return true
}

// applyInterfaceSettings applies the theme, the icons and the key hints at once.
func (model *Model) applyInterfaceSettings(settings cfg.UISettings) {
	changesTheme := model.settings.Theme != settings.Theme
	model.settings = settings
	model.icons = theme.BuildIconSet(settings.IconSet, settings.IconGlyphs)
	if !changesTheme || settings.Theme == "" {
		return
	}
	if _, applied := model.styles.ApplyThemeByName(settings.Theme); !applied {
		model.problems = append(model.problems,
			format.DescribeUnknownTheme(settings.Theme))
	}
}

// applyKeySettings builds the bindings again from the preset and the chords of the file,
// and returns what those chords clash with.
func (model *Model) applyKeySettings() []string {
	problems := model.registry.ApplyKeySettings(
		keymap.FindPreset(model.keys.Preset), model.keys.Choices, model.offersAi())
	for _, problem := range problems {
		model.problems = append(model.problems, "keys: "+problem)
	}
	return problems
}

// listAgentModels asks the agent whose page is on show what models it offers.
func (model *Model) listAgentModels() (tea.Model, tea.Cmd) {
	state := model.settingsForm
	name := state.EditedAgent()
	if _, held := state.Sources.Ai.Agents[name]; !held {
		return model, nil
	}
	state.Reading = true
	state.Saved, state.Message = false, "reading the models of "+name+"…"
	service := model.settingService
	return model, runService(func() settingsservice.AgentModelsView {
		return service.ListAgentModels(name)
	}, func(read settingsservice.AgentModelsView) tea.Cmd {
		return model.keepAgentModels(read)
	})
}

// keepAgentModels puts the models the agent answered with on the model row.
func (model *Model) keepAgentModels(read settingsservice.AgentModelsView) tea.Cmd {
	state := model.settingsForm
	if state == nil || !state.Reading {
		return nil
	}
	state.Reading = false
	if read.Problem != "" {
		state.Saved, state.Message = false, read.Problem
		return nil
	}
	state.Models = read.Models
	state.readItems()
	state.Saved, state.Message = false, read.Notice
	return nil
}

// The shape of the settings card.
const (
	widestSettingsCard    = 120
	narrowestSettingsCard = 46
	// widestSettingsSidebar and narrowestSettingsSidebar bound the column of the search
	// field and the sections.
	widestSettingsSidebar    = 26
	narrowestSettingsSidebar = 14
	// widestSettingsField is the field a row of text is typed into.
	widestSettingsField = 40
	// settingsDividerWidth is the line between the two panes, with a blank on each side.
	settingsDividerWidth = 3
	// settingsHeadRows is the row of the search field and the page heading, and the blank
	// row under it.
	settingsHeadRows = 2
	// settingsFrameRows is the two borders of the card and the blank row inside each, and
	// settingsFootRows the blank row and the row of keys under the lists.
	settingsFrameRows = 4
	settingsFootRows  = 2
	// tallestSettingsBody is the most rows the card draws inside its frame.
	tallestSettingsBody = 32
	// fewestSettingsRows is the rows the lists keep while the card draws its foot.
	fewestSettingsRows = 3
	// settingsIndent is the indent of the rows of an opened provider or agent.
	settingsIndent = 2
	// widestSegmentedChoice is the longest value a choice row draws side by side with the
	// other values, and mostSegmentedChoices the most values it draws that way.
	widestSegmentedChoice = 12
	mostSegmentedChoices  = 4
)

// resolveSidebarWidth returns the column of the left pane in a card of this inner width.
func resolveSidebarWidth(inner int) int {
	return min(max(inner*24/100, narrowestSettingsSidebar), widestSettingsSidebar)
}

// resolveBodyRows returns the rows of the card inside its frame, and whether the card has
// room for the foot. The card leaves a row free over it and under it.
func resolveBodyRows(height int) (int, bool) {
	room := height - 6 - settingsFrameRows
	if room-settingsFootRows-settingsHeadRows >= fewestSettingsRows {
		return min(room-settingsFootRows, tallestSettingsBody), true
	}
	return max(room, settingsHeadRows+1), false
}

// renderSettings draws the search field and the sections beside the heading and the rows of
// the page on show.
func (model *Model) renderSettings() string {
	state := model.settingsForm
	if state.PickingDir() {
		return model.renderSettingsDirPicker()
	}
	theme := model.styles.Theme
	cardWidth := layout.ResolveCardWidth(
		widestSettingsCard, narrowestSettingsCard, model.width)
	inner := max(cardWidth-4, 1)
	sidebar := resolveSidebarWidth(inner)
	itemWidth := max(inner-sidebar-settingsDividerWidth, 8)

	body, drawsFoot := resolveBodyRows(model.height)
	rows := max(body-settingsHeadRows, 1)
	state.Offset = scrollTo(state.Item, state.Offset, rows, len(state.Items))
	foot := 0
	if drawsFoot {
		foot = settingsFootRows
	}
	left := roundHalfUp(model.width - cardWidth)
	cardTop := titleBarRows + roundHalfUp(model.height-2-(body+foot+settingsFrameRows))
	divider := paintText(theme.Faint, theme.Panel, " │ ")

	lines := make([]string, 0, body+foot)
	lines = append(lines,
		model.renderSearchCell(sidebar)+divider+model.renderSettingsHeading(itemWidth),
		paintText(theme.Faint, theme.Panel,
			strings.Repeat("─", sidebar)+"─┼─"+strings.Repeat("─", itemWidth)))
	thumb := buildScrollThumb(state.Offset, rows, len(state.Items))
	cellWidth := itemWidth
	if len(thumb) > 0 {
		cellWidth = max(itemWidth-2, 8)
	}
	for at := range rows {
		item := model.renderItemCell(state.Offset+at, cellWidth)
		if at < len(thumb) {
			item = model.styles.paintThumbColumn(item, thumb[at], itemWidth-1, theme.Panel)
		}
		lines = append(lines, model.renderSectionCell(at, sidebar)+divider+item)
	}
	if drawsFoot {
		lines = append(lines, paintText(theme.Faint, theme.Panel,
			strings.Repeat("─", sidebar)+"─┴─"+strings.Repeat("─", itemWidth)))
		keys := model.buildKeyLineOf(settingsKeySpecs, keyScene{})
		if keys.hasButtons() {
			lines = append(lines, model.renderKeyButtons(keys, inner, 1,
				cardTop+cardBodyRow+len(lines), left+cardBodyColumn)[0])
		}
	}

	bodyTop := cardTop + cardBodyRow + settingsHeadRows
	model.layout.settingsSearch = rowsHit{
		top: cardTop + cardBodyRow, count: 1,
		from: left + cardBodyColumn, to: left + cardBodyColumn + sidebar,
	}
	model.layout.settingsSections = rowsHit{
		top: bodyTop, count: min(rows, len(state.Sections)),
		from: left + cardBodyColumn, to: left + cardBodyColumn + sidebar,
	}
	model.layout.settingsRows = rowsHit{
		top: bodyTop, offset: state.Offset,
		count: min(rows, len(state.Items)-state.Offset),
		from:  left + cardBodyColumn + sidebar + settingsDividerWidth,
		to:    left + cardWidth - 2,
	}
	model.layout.settingsDropdown = rowsHit{}
	card := model.renderCard(" settings ", cardWidth, lines, plainCard)
	if state.DropdownOpen() {
		card = model.renderSettingsDropdownOver(card, cardWidth, left, cardTop, sidebar, bodyTop)
	}
	return card
}

// readSettingsDropdownKey handles keyboard input while a settings dropdown menu is open.
func (model *Model) readSettingsDropdownKey(key tea.Key) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	dd := state.Dropdown
	if dd == nil || len(dd.Choices) == 0 {
		state.closeDropdown()
		return model, nil
	}
	switch key.Code {
	case tea.KeyEscape:
		state.closeDropdown()
		return model, nil
	case tea.KeyUp:
		dd.Cursor = wrap(dd.Cursor-1, len(dd.Choices))
		return model, nil
	case tea.KeyDown:
		dd.Cursor = wrap(dd.Cursor+1, len(dd.Choices))
		return model, nil
	case tea.KeyPgUp:
		dd.Cursor = max(dd.Cursor-6, 0)
		return model, nil
	case tea.KeyPgDown:
		dd.Cursor = min(dd.Cursor+6, len(dd.Choices)-1)
		return model, nil
	case tea.KeyHome:
		dd.Cursor = 0
		return model, nil
	case tea.KeyEnd:
		dd.Cursor = len(dd.Choices) - 1
		return model, nil
	case tea.KeyEnter, tea.KeySpace:
		chosen := dd.Choices[dd.Cursor]
		itemKey := dd.ItemKey
		state.closeDropdown()
		return model.applySetting(itemKey, chosen)
	}
	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		needle := strings.ToLower(key.Text)
		for step := 1; step <= len(dd.Choices); step++ {
			at := wrap(dd.Cursor+step, len(dd.Choices))
			if strings.HasPrefix(strings.ToLower(dd.Choices[at]), needle) {
				dd.Cursor = at
				break
			}
		}
	}
	return model, nil
}

// renderSettingsDropdownOver composites the open dropdown popup box onto the rendered
// settings card, anchored beside the focused item row.
func (model *Model) renderSettingsDropdownOver(
	card string, cardWidth, cardLeft, cardTop, sidebar, bodyTop int,
) string {
	state := model.settingsForm
	dd := state.Dropdown
	theme := model.styles.Theme
	cardRows := strings.Split(card, "\n")
	cardHeight := len(cardRows)

	widest := present.MeasureText(dd.Title) + 4
	for _, choice := range dd.Choices {
		widest = max(widest, present.MeasureText(choice))
	}
	// Border (2) + gutter (2) + text + check mark (3) + right pad (1)
	popupWidth := min(max(widest+8, 22), max(cardWidth-sidebar-6, 20))
	innerWidth := max(popupWidth-2, 1)

	maxVisible := min(len(dd.Choices), min(10, max(cardHeight-4, 3)))
	dd.Offset = scrollTo(dd.Cursor, dd.Offset, maxVisible, len(dd.Choices))
	popupHeight := maxVisible + 2

	popupLines := make([]string, 0, maxVisible)
	for at := range maxVisible {
		idx := dd.Offset + at
		choice := dd.Choices[idx]
		focused := idx == dd.Cursor
		active := choice == dd.Active

		ground := theme.Header
		textInk := theme.Text
		gutterInk := ground
		if focused {
			ground = theme.Selection
			gutterInk = theme.Accent
		} else if active {
			textInk = theme.Accent
		}
		mark := "   "
		markInk := ground
		if active {
			mark = " ✓ "
			markInk = theme.Success
		}
		gutter := model.buildRowGutter(focused)
		textRoom := max(innerWidth-present.MeasureText(gutter)-present.MeasureText(mark), 1)
		label := present.FitText(present.TruncateText(choice, textRoom), textRoom)
		labelDrawn := paintText(textInk, ground, label)
		if focused {
			labelDrawn = paintBoldText(textInk, ground, label)
		}
		popupLines = append(popupLines,
			paintText(gutterInk, ground, gutter)+labelDrawn+paintText(markInk, ground, mark))
	}

	bottomNote := ""
	if len(dd.Choices) > maxVisible {
		note := " " + strconv.Itoa(dd.Cursor+1) + "/" + strconv.Itoa(len(dd.Choices)) + " "
		bottomNote = paintText(theme.Muted, theme.Header, note)
	}
	popup := model.styles.RenderBox(BoxOptions{
		Width: popupWidth, Height: popupHeight, Lines: popupLines,
		Title: " " + dd.Title + " ", Ground: theme.Header, Focused: true,
		BottomNote: bottomNote,
	})

	// Anchor below the focused row if there is room, otherwise above it.
	focusedRowInCard := (bodyTop - cardTop) + (state.Item - state.Offset)
	popupTop := focusedRowInCard + 1
	if popupTop+popupHeight > cardHeight-1 {
		popupTop = max(focusedRowInCard-popupHeight, 1)
	}
	popupLeft := max(cardWidth-popupWidth-2, sidebar+4)

	model.layout.settingsDropdown = rowsHit{
		top:    cardTop + popupTop + 1,
		count:  maxVisible,
		offset: dd.Offset,
		from:   cardLeft + popupLeft + 1,
		to:     cardLeft + popupLeft + popupWidth - 2,
	}

	return strings.Join(placeOver(cardRows, popup, popupLeft, popupTop, theme.Panel), "\n")
}

// renderSearchCell draws the search field over the sections, as the filter field of every
// list card draws it.
func (model *Model) renderSearchCell(width int) string {
	state := model.settingsForm
	theme := model.styles.Theme
	draft := state.Search
	if draft == nil {
		draft = app.NewEditorBuffer("", 0)
	}
	count := -1
	if state.IsSearching() {
		count = len(state.Found)
	}
	return padStyledOn(model.renderFilterLine(draft, width, "search settings", count, " / ",
		state.Pane == paneSearch), width, theme.Panel)
}

// renderSettingsHeading draws the heading of the right pane: the search and its matches, or
// the section and the pages open under it, with the detail of the section.
func (model *Model) renderSettingsHeading(width int) string {
	state := model.settingsForm
	theme := model.styles.Theme
	title, detail := "", ""
	switch {
	case state.IsSearching():
		title, detail = "Search", describeCount(len(state.Found), "match", "matches")
	case state.Section < len(state.Sections):
		section := state.Sections[state.Section]
		title, detail = section.Label, section.Detail
		if len(state.Trail) > 0 {
			title += " › " + strings.Join(state.Trail, " › ")
			detail = ""
		}
	}
	title = " " + present.TruncateText(title, max(width-2, 1))
	drawn := paintBoldText(theme.Text, theme.Panel, title)
	room := width - present.MeasureText(title)
	if detail == "" || room < 6 {
		return drawn + paintBlanks(theme.Panel, max(room, 0))
	}
	return drawn + paintText(theme.Muted, theme.Panel,
		present.FitText("  "+present.TruncateText(detail, room-3), room))
}

// describeCount writes a count with the word for one or for many.
func describeCount(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}

// renderSectionCell draws one row of the left pane: subtle Selection ground with an accent
// gutter when the sections pane has focus, and an accent indicator when the right pane is
// focused.
func (model *Model) renderSectionCell(at, width int) string {
	state := model.settingsForm
	theme := model.styles.Theme
	if at >= len(state.Sections) {
		return paintBlanks(theme.Panel, width)
	}
	chosen := at == state.Section && !state.IsSearching()
	focused := chosen && state.Pane == paneSections
	ground, labelInk, gutterInk := theme.Panel, theme.Muted, theme.Panel
	switch {
	case focused:
		ground, labelInk, gutterInk = theme.Selection, theme.Text, theme.Accent
	case chosen:
		labelInk, gutterInk = theme.Accent, theme.Accent
	}
	gutter := paintText(gutterInk, ground, model.buildRowGutter(chosen))
	text := present.FitText(
		present.TruncateText(state.Sections[at].Label, width-rowPaddingLeft-1),
		width-rowPaddingLeft)
	if focused {
		return gutter + paintBoldText(labelInk, ground, text)
	}
	return gutter + paintText(labelInk, ground, text)
}

// renderItemCell draws one row of the right pane: the name, its detail, and its interactive
// control at the right end. Selected rows use a subtle Selection ground with an accent gutter
// so controls and descriptions retain their own semantic colors.
func (model *Model) renderItemCell(index, width int) string {
	state := model.settingsForm
	theme := model.styles.Theme
	if index >= len(state.Items) {
		return paintBlanks(theme.Panel, width)
	}

	item := state.Items[index]
	if isSettingHeading(item) {
		if item.Label == "" {
			return paintBlanks(theme.Panel, width)
		}
		lead := " ── "
		label := present.TruncateText(item.Label, max(width-present.MeasureText(lead)-2, 1))
		ruleRoom := max(width-present.MeasureText(lead)-present.MeasureText(label)-2, 0)
		rule := ""
		if ruleRoom > 0 {
			rule = " " + strings.Repeat("─", ruleRoom) + " "
		}
		return paintText(theme.Faint, theme.Panel, lead) +
			paintBoldText(theme.Muted, theme.Panel, label) +
			paintText(theme.Faint, theme.Panel, rule)
	}
	selected := index == state.Item && state.Pane == paneItems
	ground, labelInk, quiet := theme.Panel, theme.Text, theme.Muted
	if item.Kind == cfg.SettingAction {
		labelInk = theme.Accent
	}
	if selected {
		ground = theme.Selection
	}
	if item.Key == logEntryKey {
		return model.renderLogEntry(item, width, selected)
	}

	gutterRaw := model.buildRowGutter(selected)
	indent := strings.Repeat(" ", settingsIndent*state.resolveItemDepth(index))
	gutterWidth := present.MeasureText(gutterRaw) + len(indent)
	labelWidth := min(state.resolveLabelWidth()+2, max(width*45/100, 8))
	valueRoom := max(width-gutterWidth-labelWidth-2, 8)
	var value string
	measured := 0
	if item.Kind == cfg.SettingText && selected && state.TypesIntoRow() {
		room := min(max(width/2, 1), widestSettingsField)
		value = model.renderField(state.Draft, room, FieldLook{
			Ground: theme.Panel, Ink: theme.Text, Focused: true,
			Placeholder: item.Value, KeepsPlaceholder: true,
		})
		measured = room + 1
	} else {
		value, measured = model.renderItemValue(item, selected, ground, valueRoom)
	}
	detailRoom := max(width-gutterWidth-labelWidth-measured-1, 0)
	gutterInk := ground
	if selected {
		gutterInk = theme.Accent
	}
	labelText := present.FitText(
		present.TruncateText(describeSettingLabel(item), labelWidth-1), labelWidth)
	labelDrawn := paintText(labelInk, ground, indent+labelText)
	if selected {
		labelDrawn = paintBoldText(labelInk, ground, indent+labelText)
	}
	return paintText(gutterInk, ground, gutterRaw) + labelDrawn +
		paintText(quiet, ground, present.FitText(present.TruncateText(item.Detail, max(detailRoom-1, 0)), detailRoom)) +
		value + paintBlanks(ground, 1)
}

// resolveLabelWidth returns the width of the longest name of the page.
func (state *SettingsState) resolveLabelWidth() int {
	longest := 0
	for index, item := range state.Items {
		if item.Key != logEntryKey && !isSettingHeading(item) {
			longest = max(longest, present.MeasureText(item.Label)+
				settingsIndent*state.resolveItemDepth(index))
		}
	}
	return longest
}

// describeSettingLabel returns the name a row draws: the label with a capital first letter,
// and a name the user chose as written.
func describeSettingLabel(item cfg.SettingItem) string {
	if item.Label == "" || strings.HasPrefix(item.Key, aiSourceKeyPrefix) ||
		strings.HasPrefix(item.Key, cfg.ItemProfilePrefix) || strings.HasPrefix(item.Key, cfg.ItemPathPrefix) {
		return item.Label
	}
	return strings.ToUpper(item.Label[:1]) + item.Label[1:]
}

// renderLogEntry draws one entry of the app log: its time, its level and its text.
func (model *Model) renderLogEntry(item cfg.SettingItem, width int, selected bool) string {
	theme := model.styles.Theme
	ground, timeInk, textInk, levelInk := theme.Panel, theme.Faint, theme.Text, theme.Muted
	switch applog.Level(item.Value) {
	case applog.LevelWarn:
		levelInk = theme.Warning
	case applog.LevelError:
		levelInk = theme.Error
	}
	gutterInk := ground
	if selected {
		ground, gutterInk = theme.Selection, theme.Accent
	}
	gutter := model.buildRowGutter(selected)
	at := item.Label + "  "
	level := present.FitText(item.Value, 6)
	room := max(width-present.MeasureText(gutter+at)-present.MeasureText(level), 0)
	return paintText(gutterInk, ground, gutter) +
		paintText(timeInk, ground, at) + paintText(levelInk, ground, level) +
		paintText(textInk, ground, present.FitText(" "+present.TruncateText(item.Detail, max(room-2, 1)), room))
}

// renderItemValue draws the value of one row in the form its kind is changed by, and returns
// the cells it takes.
func (model *Model) renderItemValue(
	item cfg.SettingItem, selected bool, ground color.Color, maxWidth int,
) (string, int) {
	theme := model.styles.Theme
	switch item.Kind {
	case cfg.SettingToggle:
		return model.renderToggleSwitch(cfg.IsSettingOn(item.Value), selected)
	case cfg.SettingAction:
		return "", 0
	case cfg.SettingChoice:
		if drawn, measured, fits := model.renderSegmentedControl(
			item.Choices, item.Value, selected, ground, maxWidth); fits {
			return drawn, measured
		}
		return model.renderSelectControl(item.Value, item.Choices, selected, maxWidth)
	case cfg.SettingGroup:
		mark := " " + model.icons.Icon(cfg.IconStepOn)
		if _, isSource := readSourceKey(item); isSource {
			kind := cfg.IconFoldClosed
			if aiSourceKeyPrefix+model.settingsForm.Expanded == item.Key {
				kind = cfg.IconFoldOpen
			}
			mark = " " + model.icons.Icon(kind)
		}
		valueInk, markInk := theme.Muted, theme.Faint
		if item.Faint {
			valueInk = theme.Warning
		}
		if selected {
			markInk = theme.Accent
			if !item.Faint {
				valueInk = theme.Text
			}
		}
		written := present.TruncateText(item.Value, max(maxWidth-present.MeasureText(mark), 1))
		return paintText(valueInk, ground, written) + paintText(markInk, ground, mark),
			present.MeasureText(written + mark)
	}

	written, valueInk := item.Value, theme.Text
	if written == "" {
		written, valueInk = "not set", theme.Faint
	}
	if item.Unit != "" && item.Value != "" {
		written += " " + item.Unit
	}
	written = present.TruncateText(written, max(maxWidth, 1))
	return paintText(valueInk, ground, written), present.MeasureText(written)
}

// openSettingsDirPicker opens the folder picker for adding a notebook directory.
func (model *Model) openSettingsDirPicker() tea.Cmd {
	state := model.settingsForm
	picker := model.buildDirectoryPicker("")
	state.DirPicker = &picker
	return picker.Init()
}

// readSettingsDirPickerKey handles keyboard presses while the settings folder picker is open.
func (model *Model) readSettingsDirPickerKey(key tea.Key) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	if key.Code == tea.KeyEscape {
		if state.DirPicker != nil && state.DirPicker.filtering {
			updated, cmd, _ := model.readSettingsPickerMessage(tea.KeyPressMsg(key))
			return updated, cmd
		}
		state.DirPicker = nil
		return model, nil
	}
	updated, cmd, _ := model.readSettingsPickerMessage(tea.KeyPressMsg(key))
	return updated, cmd
}

// readSettingsPickerMessage forwards directory listings and key events to the settings folder
// picker, and adds the chosen folder to the notebook directories when confirmed.
func (model *Model) readSettingsPickerMessage(message tea.Msg) (tea.Model, tea.Cmd, bool) {
	state := model.settingsForm
	if state == nil || state.DirPicker == nil {
		return model, nil, false
	}
	picker, cmd, path := state.DirPicker.Update(message)
	state.DirPicker = &picker
	if path == "" {
		return model, cmd, true
	}
	state.DirPicker = nil
	held, applyCmd := model.applySetting(cfg.ItemNotebookAdd, core.ShortenHomePath(path))
	return held, applyCmd, true
}

// renderSettingsDirPicker draws the folder picker card over the settings screen.
func (model *Model) renderSettingsDirPicker() string {
	state := model.settingsForm
	cardWidth := layout.ResolveCardWidth(widestFormCard, narrowestFormCard, model.width)
	lines := model.buildPickerLines(state.DirPicker, cardWidth-layout.CardChrome)
	hint := "↵ open/choose · Space choose folder · / filter · . hidden · ~ home · Esc cancel"
	lines = append(lines, "", model.styles.Faint().Render(present.TruncateText(hint, cardWidth-4)))
	return model.renderCard(" choose notebook folder ", cardWidth, lines, plainCard)
}

// describeSettingsNotice returns what the status bar reports of the last change.
func (model *Model) describeSettingsNotice() (string, app.NoticeTone) {
	state := model.settingsForm
	if state == nil || state.Message == "" {
		return "", app.NoticeInfo
	}
	if state.Saved {
		return state.Message, app.NoticeActive
	}
	return model.writeProblemSign() + state.Message, app.NoticeError
}

// pressSettings returns a press on the settings screen.
func (model *Model) pressSettings(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	state := model.settingsForm
	if state == nil {
		return model, nil
	}
	if state.PickingDir() {
		return model, nil
	}
	if state.DropdownOpen() {
		dd := state.Dropdown
		if row, found := model.layout.settingsDropdown.holds(mouse.X, mouse.Y); found &&
			row >= 0 && row < len(dd.Choices) {
			chosen := dd.Choices[row]
			itemKey := dd.ItemKey
			state.closeDropdown()
			return model.applySetting(itemKey, chosen)
		}
		state.closeDropdown()
		return model, nil
	}
	if _, found := model.layout.settingsSearch.holds(mouse.X, mouse.Y); found {
		state.openSearch()
		return model, nil
	}
	if row, found := model.layout.settingsSections.holds(mouse.X, mouse.Y); found {
		state.Pane = paneSections
		state.stepSection(clamp(row, len(state.Sections)) - state.Section)
		return model, nil
	}
	row, found := model.layout.settingsRows.holds(mouse.X, mouse.Y)
	if !found {
		return model, nil
	}
	if state.Pane == paneItems && row == state.Item {
		if state.IsSearching() {
			state.openFound()
			return model, nil
		}
		return model.openSettingsRow()
	}
	state.closeDraft()
	state.Pane, state.Item = paneItems, clamp(row, len(state.Items))
	return model, nil
}
