package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/app/objects"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/help"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/palette"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/build"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/theme"
)

// readOverlayKey returns what one press does while an overlay owns the keyboard.
func (model *Model) readOverlayKey(
	connection *app.Connection, key tea.Key,
) (tea.Model, tea.Cmd) {
	overlay := &connection.Overlay
	tab := connection.Active()

	if overlay.JSONTree != nil {
		if command, taken := model.readJSONTreeKey(overlay, key); taken {
			return model, command
		}
	}
	if overlay.Prompt == app.PromptWhere && overlay.Draft != nil &&
		model.readWhereCompletionKey(connection, tab, overlay.Draft, key) {
		return model, nil
	}
	if overlay.Kind != app.OverlayAiChat {
		fields := model.resolveOverlayFields(connection, tab, overlay)
		fields.bindsTab = model.bindsTabOfItsOwn(*overlay, key)
		if taken, next, command := model.readButtonKey(key, fields); taken {
			return next, command
		}
	}

	// The picker of a card reads every key of its own stage, so its own list keys work as
	// they do everywhere else it is used.
	if model.picksPromptFile(connection, model.ActiveID()) {
		picker := model.findFilePicker(model.ActiveID())
		if key.Code == tea.KeyEscape && !picker.filtering && picker.filter == "" {
			model.closePromptFilePicker(model.ActiveID())
			return model, nil
		}
		held, command, path := picker.Update(tea.KeyPressMsg(key))
		*picker = held
		if path != "" {
			overlay.Draft = app.NewEditorBuffer(path, len(path))
			model.closePromptFilePicker(model.ActiveID())
			return model, nil
		}
		return model, command
	}
	if picksFile(*overlay) && key.Code != tea.KeyEscape {
		if held, command, taken := model.readFilePickerKey(*overlay, key); taken {
			return held, command
		}
	}

	if overlay.Kind == app.OverlayActivity ||
		overlay.Kind == app.OverlayValueFilter ||
		(overlay.Kind == app.OverlayColumns && overlay.Prompt != app.PromptGoToColumn) {
		if overlay.Draft == nil && key.Text == "/" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
			overlay.Draft = app.NewEditorBuffer("", 0)
			return model, nil
		}
		if overlay.Draft != nil && key.Code == tea.KeyEscape {
			overlay.Draft = nil
			overlay.List.Cursor, overlay.List.Offset = 0, 0
			return model, nil
		}
	}
	// A card with several returns takes its own letters, before any binding: the letters
	// belong to the answers and not to the registry.
	if overlay.Kind == app.OverlayChoice {
		if chosen, found := findChoiceKey(overlay.Choices, key); found {
			answer := overlay.Answers.ID
			connection.CloseEveryOverlay()
			return model, model.runIDAnswer(answer, chosen)
		}
	}

	if overlay.Kind == app.OverlayParameters && len(overlay.ParamNames) > 0 {
		if key.Code == 'j' && key.Mod.Contains(uv.ModCtrl) {
			toggleParameterMode(overlay)
			return model, nil
		}
		if !overlay.ParamRaw {
			switch key.Code {
			case tea.KeyTab, tea.KeyDown:
				if key.Mod.Contains(uv.ModShift) {
					focusParameterField(overlay, wrap(overlay.Field-1, len(overlay.ParamNames)))
				} else {
					focusParameterField(overlay, wrap(overlay.Field+1, len(overlay.ParamNames)))
				}
				return model, nil
			case tea.KeyUp:
				focusParameterField(overlay, wrap(overlay.Field-1, len(overlay.ParamNames)))
				return model, nil
			case tea.KeyEnter:
				return model, model.answerParameters(connection, overlay)
			}
		}
	}

	// The palette key closes the open palette.
	if overlay.Kind == app.OverlayPalette {
		if _, matched := model.keymap.MatchOnly(
			key, []keymap.ActionID{keymap.ActionShowPalette}, cfg.ScopeGlobal); matched {
			return model, model.cancelOverlay(connection, overlay)
		}
	}

	// The dialog scope binds one chord to more than one action, and each card reads its own
	// set alone. A card that is a field reads no key of a list: the arrows belong to the
	// field.
	scopes := []cfg.KeyScope{cfg.ScopeDialog}
	if takesListKeys(*overlay) {
		scopes = append(scopes, cfg.ScopeList)
	}
	match, matched := model.keymap.MatchOnly(key,
		keymap.FindDialogActions(describeOverlayGroup(*overlay)), scopes...)
	if matched {
		if handled, held, command := model.runOverlayAction(
			connection, tab, overlay, match); handled {
			model.previewTheme(connection)
			return held, command
		}
	}

	// Escape closes a card whatever it is bound to. A rebound close key then leaves no card
	// without a way out.
	if key.Code == tea.KeyEscape {
		return model, model.cancelOverlay(connection, overlay)
	}

	if overlay.JSONTree != nil {
		return model, nil
	}

	// A field of the overlay takes what the registry did not bind.
	if overlay.Draft != nil {
		held, command := model.readOverlayField(connection, tab, overlay, key)
		model.previewTheme(connection)
		if connection.Overlay.Prompt == app.PromptWhere && connection.Overlay.Draft != nil {
			tab.Completion.Dismissed = false
			model.refreshWhereCompletion(connection, tab, connection.Overlay.Draft)
		} else {
			model.closeCompletion(tab)
		}
		return held, command
	}
	return model, nil
}

// stepOverlayField moves the cursor of a form to the row before or after. It reports whether
// the card of the overlay is a form.
func stepOverlayField(model *Model, tab *app.Tab, overlay *app.Overlay, step int) bool {
	switch overlay.Kind {
	case app.OverlayBuilderField:
		overlay.Field = wrap(overlay.Field+step, app.BuilderFieldRows)
	case app.OverlayBuilderJoin:
		overlay.List.Cursor = wrap(overlay.List.Cursor+step, builderJoinRows)
	case app.OverlayImport:
		StepImportField(overlay, step)
	case app.OverlayChart:
		StepChartField(overlay, step)
	case app.OverlayExport:
		StepExportField(overlay, step)
	case app.OverlayDump:
		StepDumpField(overlay, step)
	default:
		return false
	}
	return true
}

// stepOverlayValue steps through the values of the row under the cursor. A row that is a
// field and not a choice keeps the key, which moves the caret in it.
func stepOverlayValue(model *Model, tab *app.Tab, overlay *app.Overlay, step int) bool {
	switch overlay.Kind {
	case app.OverlayBuilderJoin:
		// The condition is a field, so the arrows move its caret rather than the kind.
		if !tab.BuildsQuery() || overlay.List.Cursor != builderJoinKindRow {
			return false
		}
		tab.Builder.StepJoinKind(overlay.Field, step)
	case app.OverlayBuilderField:
		if !tab.BuildsQuery() || overlay.Field == app.BuilderFieldAlias {
			return false
		}
		tab.Builder.StepField(overlay.Field, step)
	case app.OverlayImport:
		if len(app.BuildImportFields(*overlay.Transfer)[overlay.Field].Choices) == 0 {
			return false
		}
		StepImportChoice(overlay, step)
	case app.OverlayChart:
		model.StepChartChoice(tab, overlay, step)
	case app.OverlayExport:
		if len(BuildExportFields(*overlay)[overlay.Field].Choices) == 0 {
			return false
		}
		StepExportChoice(overlay, step)
	case app.OverlayDump:
		fields := app.BuildDumpFields(overlay.Transfer.Dump)
		if overlay.Field >= len(fields) || len(fields[overlay.Field].Choices) == 0 {
			return false
		}
		StepDumpChoice(overlay, step)
	default:
		return false
	}
	return true
}

// The keys the file picker of an import reads, by the action bound to them. The picker is a
// component of its own and reads key presses. A bound key reaches it as the press it runs.
var pickerKeyOfAction = map[keymap.ActionID]rune{
	keymap.ActionOpenDirectory:  tea.KeyRight,
	keymap.ActionLeaveDirectory: tea.KeyLeft,
	keymap.ActionCursorUp:       tea.KeyUp,
	keymap.ActionCursorDown:     tea.KeyDown,
	keymap.ActionCursorPageUp:   tea.KeyPgUp,
	keymap.ActionCursorPageDown: tea.KeyPgDown,
	keymap.ActionCursorFirstRow: tea.KeyHome,
	keymap.ActionCursorLastRow:  tea.KeyEnd,
	keymap.ActionChooseRow:      tea.KeyEnter,
}

// readFilePickerKey hands a press to the file picker of a card. A press bound to one of the
// keys of the picker reaches it as that key.
func (model *Model) readFilePickerKey(
	overlay app.Overlay, key tea.Key,
) (tea.Model, tea.Cmd, bool) {
	held := key
	if match, matched := model.keymap.MatchOnly(key,
		keymap.FindDialogActions(describeOverlayGroup(overlay)), cfg.ScopeDialog,
		cfg.ScopeList); matched {
		if code, known := pickerKeyOfAction[match.Action]; known {
			held = tea.Key{Code: code}
		}
	}
	return model.readPickerMessage(tea.KeyPressMsg(held))
}

// takesListKeys is true for a card whose rows the keys of a list move. A card that is a
// field takes those keys into the field instead: only a card that draws a list binds them
// at all.
func takesListKeys(overlay app.Overlay) bool {
	switch overlay.Kind {
	case app.OverlayCellEdit:
		// A cell picked from a list is a list; a cell written into is a field.
		return len(overlay.Cell.Choices) > 0
	case app.OverlayParameters, app.OverlayExport, app.OverlayImport, app.OverlayDump,
		app.OverlayPrompt,
		app.OverlayChart, app.OverlayConfirm,
		app.OverlayAiChat,
		app.OverlayBuilderJoin, app.OverlayBuilderField:
		return false
	}
	return true
}

// cancelOverlay closes what is open without an answer, and puts back what a preview changed.
func (model *Model) cancelOverlay(connection *app.Connection, overlay *app.Overlay) tea.Cmd {
	// An import that writes now is ended with the card that started it, and so is a dump
	// or a restore.
	if overlay.Kind == app.OverlayImport || overlay.Kind == app.OverlayDump {
		connection.CloseTransfer()
	}
	if tab := connection.Active(); overlay.Kind == app.OverlayChart && tab != nil {
		tab.CloseChartForm()
	}
	if overlay.Kind == app.OverlayThemePicker && overlay.Body != "" &&
		overlay.Body != model.styles.Theme.Name {
		model.styles.ApplyThemeByName(overlay.Body)
	}
	cancelled := model.answerNothing(overlay)
	// The card returns to the one it was opened over, so a card raised from another closes
	// alone and the key that closed it closes the next one.
	connection.CloseOverlay()
	return cancelled
}

// previewTheme applies the theme the cursor of the picker stands on, so the app itself is
// the preview. A cancel puts the theme it opened on back.
func (model *Model) previewTheme(connection *app.Connection) {
	overlay := &connection.Overlay
	if overlay.Kind != app.OverlayThemePicker {
		return
	}
	choices := model.filterThemes(*overlay)
	if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(choices) {
		return
	}
	if choices[overlay.List.Cursor].Name == model.styles.Theme.Name {
		return
	}
	model.styles.ApplyThemeByName(choices[overlay.List.Cursor].Name)
}

// answerNothing tells a question its caller that it was cancelled, so nothing is left waiting.
func (model *Model) answerNothing(overlay *app.Overlay) tea.Cmd {
	return tea.Batch(model.runAnswer(overlay.Answers.Answer, false),
		model.runIDAnswer(overlay.Answers.ID, ""))
}

// answerParameters reads the values the card holds and hands them to what asked for them.
// The form is read as JSON, so a null stays a null and a number stays a number.
func (model *Model) answerParameters(
	connection *app.Connection, overlay *app.Overlay,
) tea.Cmd {
	written := overlay.Draft.Text
	if !overlay.ParamRaw && len(overlay.ParamNames) > 0 &&
		!strings.HasPrefix(strings.TrimSpace(written), "{") {
		if overlay.Field >= 0 && overlay.Field < len(overlay.ParamValues) {
			overlay.ParamValues[overlay.Field] = written
		}
		written = formatParameterJSON(overlay.ParamNames, overlay.ParamValues)
	}
	if _, err := statement.ReadParameterForm(written); err != nil {
		overlay.Notice = db.DescribeError(err)
		return nil
	}
	answer := overlay.Answers.Text
	connection.CloseEveryOverlay()
	if answer == nil {
		return nil
	}
	return runAnswerCommand(answer(written))
}

// findChoiceKey returns the id of the answer this press picks, and whether it picks one.
func findChoiceKey(choices []app.Choice, key tea.Key) (string, bool) {
	if key.Mod.Contains(uv.ModCtrl) || key.Mod.Contains(uv.ModAlt) {
		return "", false
	}
	for _, choice := range choices {
		if choice.Key != "" && key.Text == choice.Key {
			return choice.ID, true
		}
	}
	return "", false
}

// runIDAnswer calls what the answer of a card of several returns runs, and hands back the
// command it started.
func (model *Model) runIDAnswer(answer func(string) app.AnswerCommand, chosen string) tea.Cmd {
	if answer == nil {
		return nil
	}
	return runAnswerCommand(answer(chosen))
}

// runAnswer calls what the answer of a card runs, and hands back the command it started.
func (model *Model) runAnswer(answer func(bool) app.AnswerCommand, confirmed bool) tea.Cmd {
	if answer == nil {
		return nil
	}
	return runAnswerCommand(answer(confirmed))
}

// runAnswerCommand gives the draw loop the work an answer handed back.
func runAnswerCommand(command app.AnswerCommand) tea.Cmd {
	if command == nil {
		return nil
	}
	return func() tea.Msg { return command() }
}

// carryAnswer hands a command back through an answer, which names it without the draw loop.
func carryAnswer(command tea.Cmd) app.AnswerCommand {
	if command == nil {
		return nil
	}
	return func() any { return command() }
}

// overlayRowCount returns how many rows the list of an overlay holds.
func (model *Model) countOverlayRows(connection *app.Connection, overlay app.Overlay) int {
	switch overlay.Kind {
	case app.OverlayHistory:
		return len(overlay.FilterHistory(model.readOverlayTerm(overlay)))
	case app.OverlaySaved:
		return len(model.filterSaved(overlay))
	case app.OverlayNotebooks:
		return len(model.filterNotebooks(overlay))
	case app.OverlayPalette:
		return len(model.filterPalette(overlay))
	case app.OverlayBuilderTables:
		return len(model.filterBuilderTables(overlay))
	case app.OverlayObjectMenu, app.OverlayCopyMenu, app.OverlayActionMenu:
		return len(model.filterMenu(overlay))
	case app.OverlayChoice:
		return len(overlay.Choices)
	case app.OverlayValueFilter, app.OverlayColumns:
		return len(model.filterValueListIndices(overlay))
	case app.OverlayActivity:
		return len(filterActivitySessions(overlay))
	case app.OverlayThemePicker:
		return len(model.filterThemes(overlay))
	case app.OverlayHelp:
		return model.countHelpRows(overlay)
	case app.OverlayAiChats:
		return len(connection.Chat.FilterConversations(overlay.Draft.Text))
	case app.OverlayCellEdit:
		return len(overlay.Cell.Choices)
	}
	return 0
}

// countHelpRows returns how many rows the help draws, headings and gaps included, which is
// how far it can scroll.
func (model *Model) countHelpRows(overlay app.Overlay) int {
	if term := model.readOverlayTerm(overlay); term != "" {
		return len(model.paletteService.ReadHelp(term))
	}
	rows := 0
	for _, section := range help.ListSections(model.offersAi()) {
		rows += 2 + len(section.Entries)
	}
	return rows
}

// findHelpSectionRow returns the row of the heading of one help section, or 0 for an unknown title.
func (model *Model) findHelpSectionRow(title string) int {
	row := 0
	for _, section := range help.ListSections(model.offersAi()) {
		if section.Title == title {
			return row
		}
		row += 2
		for _, entry := range section.Entries {
			if help.DescribeKeys(model.registry, entry) != "" {
				row++
			}
		}
	}
	return 0
}

// helpPageRows is how many rows a page key moves the help.
const helpPageRows = 10

// scrollHelp moves the help by rows rather than by a cursor, because it highlights no row.
// It reports whether the action belonged to the help.
func (model *Model) scrollHelp(overlay *app.Overlay, match keymap.Match, count int) bool {
	switch match.Action {
	case keymap.ActionCursorUp:
		overlay.List.Cursor = clamp(overlay.List.Cursor-1, count)
	case keymap.ActionCursorDown:
		overlay.List.Cursor = clamp(overlay.List.Cursor+1, count)
	case keymap.ActionCursorPageUp, keymap.ActionScrollBack:
		overlay.List.Cursor = clamp(overlay.List.Cursor-helpPageRows, count)
	case keymap.ActionCursorPageDown, keymap.ActionScrollForward:
		overlay.List.Cursor = clamp(overlay.List.Cursor+helpPageRows, count)
	case keymap.ActionCursorFirstRow:
		overlay.List.Cursor = 0
	case keymap.ActionCursorLastRow:
		overlay.List.Cursor = clamp(count-1, count)
	default:
		return false
	}
	return true
}

// scrollCardLines moves the lines a card shows, for a card that scrolls without a cursor. The
// rows come from the frame drawn before, because only the draw knows how many rows the value
// takes at that width. It reports whether the action belonged to the card.
func (model *Model) scrollCardLines(overlay *app.Overlay, match keymap.Match) bool {
	switch match.Action {
	case keymap.ActionCursorUp:
		overlay.List.Offset--
	case keymap.ActionCursorDown:
		overlay.List.Offset++
	case keymap.ActionCursorPageUp, keymap.ActionScrollBack:
		overlay.List.Offset -= listPage
	case keymap.ActionCursorPageDown, keymap.ActionScrollForward:
		overlay.List.Offset += listPage
	case keymap.ActionCursorFirstRow:
		overlay.List.Offset = 0
	case keymap.ActionCursorLastRow:
		overlay.List.Offset = model.layout.cardLines
	default:
		return false
	}
	overlay.List.Offset = clampOffset(
		overlay.List.Offset, model.layout.cardBody, model.layout.cardLines)
	return true
}

// runOverlayAction returns an action while an overlay is open. It reports whether the action
// belonged to this overlay.
func (model *Model) runOverlayAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	count := model.countOverlayRows(connection, *overlay)

	// The help scrolls rather than moving a cursor, so it takes the list keys first.
	if overlay.Kind == app.OverlayHelp && model.scrollHelp(overlay, match, count) {
		return true, model, nil
	}
	if overlay.Kind == app.OverlayRowDetail && model.moveRowDetailCursor(overlay, match) {
		return true, model, nil
	}
	// The viewer of a cell holds no cursor: what is taller than the card scrolls inside it.
	if (overlay.Kind == app.OverlayCell ||
		overlay.Kind == app.OverlayChanges || overlay.Kind == app.OverlayMessage) &&
		model.scrollCardLines(overlay, match) {
		return true, model, nil
	}
	// A diagram scrolls both ways, because a box is as wide as it is.
	if overlay.Kind == app.OverlayDiagram {
		if model.scrollDiagram(overlay, match) {
			return true, model, nil
		}
		if handled, held, command := model.runDiagramAction(
			connection, overlay, match); handled {
			return true, held, command
		}
	}

	// The field that searches marks whole words only, or every match of the term. The
	// hint under it names the key and says which way it stands.
	if (overlay.Prompt == app.PromptFind || overlay.Prompt == app.PromptReplace) &&
		match.Action == keymap.ActionToggleWholeWord {
		tab.Find.WholeWord = !tab.Find.WholeWord
		return true, model, nil
	}

	// The find field turns into the replace field, carrying the term with it, so finding
	// and replacing takes one key and the second half is offered where it is needed.
	if overlay.Prompt == app.PromptFind && match.Action == keymap.ActionReplaceInStatement {
		held, command := model.turnFindIntoReplace(connection, tab, *overlay)
		return true, held, command
	}

	// A cell that is picked returns the keys of a list itself: its cursor stops at the
	// first row and at the last one, and Enter saves what it stands on.
	if overlay.Kind == app.OverlayCellEdit && len(overlay.Cell.Choices) > 0 {
		if handled, held, command := model.runCellPickAction(
			connection, tab, overlay, match); handled {
			return handled, held, command
		}
	}

	// The panel of the chat returns the keys of a list itself, because its rows are a
	// conversation and not a list.
	if overlay.Kind == app.OverlayAiChat {
		return model.runChatAction(connection, tab, match)
	}

	// A move of the cursor brings it back into view, whatever the wheel rolled to.
	switch match.Action {
	case keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown,
		keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow, keymap.ActionScrollBack, keymap.ActionScrollForward:
		overlay.List.Rolled = false
	}

	if handled, held, command := model.runOverlayListAction(
		connection, tab, overlay, match, count); handled {
		return true, held, command
	}
	return model.runOverlayKindAction(connection, tab, overlay, match)
}

// runOverlayListAction runs an action every list card shares: a move of the cursor, a
// choice of the row and a step between fields. It reports whether the action was one.
func (model *Model) runOverlayListAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match, count int,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionClose:
		return true, model, model.cancelOverlay(connection, overlay)
	case keymap.ActionStepBack:
		if overlay.Kind == app.OverlayImport {
			app.LeaveImportReview(overlay.Transfer)
		}
		return true, model, nil

	case keymap.ActionPreviousField:
		return stepOverlayField(model, tab, overlay, -1), model, nil
	case keymap.ActionNextField:
		return stepOverlayField(model, tab, overlay, 1), model, nil
	case keymap.ActionPreviousValue:
		return stepOverlayValue(model, tab, overlay, -1), model, nil
	case keymap.ActionNextValue:
		return stepOverlayValue(model, tab, overlay, 1), model, nil
	case keymap.ActionApplyStep:
		held, command := model.chooseOverlayRow(connection, tab, overlay, chooseInSameTab)
		return true, held, command
	case keymap.ActionPreviousRow, keymap.ActionNextRow:
		step := 1
		if match.Action == keymap.ActionPreviousRow {
			step = -1
		}
		overlay.Window.Index = wrap(overlay.Window.Index+step, len(overlay.Window.Rows))
		// A row of its own starts at its first column.
		overlay.List.Offset, overlay.List.Rolled = 0, false
		return true, model, nil

	case keymap.ActionCursorUp:
		overlay.List.Cursor = wrap(overlay.List.Cursor-1, count)
		model.skipMenuDivider(overlay, -1)
		return true, model, nil
	case keymap.ActionCursorDown:
		overlay.List.Cursor = wrap(overlay.List.Cursor+1, count)
		model.skipMenuDivider(overlay, 1)
		return true, model, nil
	case keymap.ActionCursorPageUp, keymap.ActionScrollBack:
		overlay.List.Cursor = clamp(overlay.List.Cursor-listPage, count)
		overlay.List.Offset = clamp(overlay.List.Offset-listPage, count)
		model.skipMenuDivider(overlay, -1)
		return true, model, nil
	case keymap.ActionCursorPageDown, keymap.ActionScrollForward:
		overlay.List.Cursor = clamp(overlay.List.Cursor+listPage, count)
		overlay.List.Offset = clamp(overlay.List.Offset+listPage, count)
		model.skipMenuDivider(overlay, 1)
		return true, model, nil
	case keymap.ActionCursorFirstRow:
		overlay.List.Cursor, overlay.List.Offset = 0, 0
		return true, model, nil
	case keymap.ActionCursorLastRow:
		overlay.List.Cursor = clamp(count-1, count)
		return true, model, nil

	case keymap.ActionChooseRow:
		if overlay.Kind == app.OverlayAiChats {
			held, command := model.chooseConversation(connection)
			return true, held, command
		}
		held, command := model.chooseOverlayRow(connection, tab, overlay, chooseInSameTab)
		return true, held, command
	case keymap.ActionListSecondary:
		if overlay.Kind == app.OverlayAiChats {
			held, command := model.askDeleteConversation(connection)
			return true, held, command
		}
	case keymap.ActionOpenInNewTab:
		held, command := model.chooseOverlayRow(connection, tab, overlay, chooseInNewTab)
		return true, held, command
	}
	return false, model, nil
}

// runOverlayKindAction runs an action that belongs to one kind of card. It reports whether
// the action belonged to this card.
func (model *Model) runOverlayKindAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch overlay.Kind {
	case app.OverlayConnectionInfo:
		if match.Action == keymap.ActionSwitchConnection {
			connection.CloseEveryOverlay()
			model.screen = ScreenPickingProfile
			model.picker.problem = ""
			model.picker.clearFilter()
			return true, model, nil
		}
		return false, model, nil
	case app.OverlayConfirm, app.OverlayWritePlan:
		return model.runQuestionCardAction(connection, overlay, match)
	case app.OverlayChanges:
		return model.runChangesCardAction(connection, tab, overlay, match)
	case app.OverlayRowDetail:
		return model.runRowDetailCardAction(connection, tab, overlay, match)
	case app.OverlayCell:
		return model.runCellViewerAction(overlay, match)
	case app.OverlayCellEdit:
		return model.runCellEditorAction(connection, tab, overlay, match)
	case app.OverlayParameters:
		return model.runParametersCardAction(connection, overlay, match)
	case app.OverlayValueFilter, app.OverlayColumns:
		return model.runValueListCardAction(overlay, match)
	case app.OverlayImport:
		if match.Action == keymap.ActionSaveForm {
			return true, model, model.stepTransfer(connection, overlay)
		}
	case app.OverlayChart:
		if match.Action == keymap.ActionSaveForm {
			held, command := model.applyChartForm(connection, tab)
			return true, held, command
		}
	case app.OverlayExport:
		if match.Action == keymap.ActionWriteExport {
			held, command := model.writeExport(connection, tab, *overlay)
			return true, held, command
		}
	case app.OverlayHistory:
		if match.Action == keymap.ActionRunWithValues {
			held, command := model.runOverlayQuery(connection, tab, overlay)
			return true, held, command
		}
	case app.OverlaySaved:
		if match.Action == keymap.ActionRunWithValues {
			held, command := model.runOverlayQuery(connection, tab, overlay)
			return true, held, command
		}
		if match.Action == keymap.ActionListSecondary {
			held, command := model.askDeleteSavedQuery(connection, overlay)
			return true, held, command
		}
	case app.OverlayNotebooks:
		return model.runNotebookListCardAction(connection, overlay, match)
	case app.OverlayActivity:
		return model.runActivityCardAction(connection, overlay, match)
	}
	return false, model, nil
}

// runQuestionCardAction runs an action of a question or of the write plan. It reports whether
// the action belonged to the card.
func (model *Model) runQuestionCardAction(
	connection *app.Connection, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionAnswerYes:
		answer := overlay.Answers.Answer
		// The question closes and the card it was asked over returns.
		connection.CloseOverlay()
		return true, model, model.runAnswer(answer, true)
	case keymap.ActionAnswerNo:
		cancelled := model.answerNothing(overlay)
		connection.CloseOverlay()
		return true, model, cancelled
	}
	return false, model, nil
}

// runChangesCardAction runs an action of the card of staged changes. It reports whether the
// action belonged to the card.
func (model *Model) runChangesCardAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionToggleStatements:
		overlay.ShowsStatements = !overlay.ShowsStatements
		overlay.List.Offset = 0
		return true, model, nil
	case keymap.ActionApplyChanges:
		connection.CloseEveryOverlay()
		held, command := model.applyStagedChanges(connection, tab)
		return true, held, command
	case keymap.ActionDiscardChanges:
		connection.CloseEveryOverlay()
		held, command := model.requestDiscardChanges(connection, tab)
		return true, held, command
	}
	return false, model, nil
}

// runRowDetailCardAction runs an action of the row detail card. It reports whether the action
// belonged to the card.
func (model *Model) runRowDetailCardAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionCopyValue:
		value, column, found := readRowDetailField(*overlay)
		if !found {
			return true, model, nil
		}
		overlay.Notice = "copied"
		return true, model, model.keepOnClipboard(
			format.FormatForViewer(value, column.DataType))
	case keymap.ActionFollowForeignKey:
		_, column, found := readRowDetailField(*overlay)
		if !found {
			return true, model, nil
		}
		if _, points := build.FindForeignKeyTarget(tab.Target.ForeignKeys, column.Name); !points {
			overlay.Notice = format.DescribeNoForeignKey(column.Name)
			return true, model, nil
		}
		row, at := overlay.Window.Index, clamp(overlay.List.Cursor, len(overlay.Window.Columns))
		connection.CloseEveryOverlay()
		held, command := model.followForeignKey(connection, tab, row, at)
		return true, held, command
	case keymap.ActionEditCell:
		shape := model.buildGridShape(connection, tab)
		at := slices.Index(shape.RowIndexes, overlay.Window.Index)
		if at < 0 {
			return true, model, nil
		}
		paneState := model.readPaneView(tab)
		paneState.gridRow, paneState.gridColumn = at, clamp(overlay.List.Cursor, len(shape.Columns))
		connection.CloseEveryOverlay()
		held, command := model.editCell(connection, tab, shape)
		return true, held, command
	}
	return false, model, nil
}

// runCellViewerAction runs an action of the cell viewer. It reports whether the action
// belonged to the card.
func (model *Model) runCellViewerAction(
	overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	// The viewer only reads, so the key that selects all means "copy this value".
	// The card stays open and says what it did.
	if match.Action == keymap.ActionToggleJSONTree {
		model.toggleJSONTree(overlay)
		return true, model, nil
	}
	if match.Action == keymap.ActionCopyValue {
		written := format.FormatForViewer(overlay.Cell.Value, overlay.Cell.Column.DataType)
		overlay.Notice = "copied"
		return true, model, model.keepOnClipboard(written)
	}
	return false, model, nil
}

// runCellEditorAction runs an action of the cell editor. It reports whether the action
// belonged to the card.
func (model *Model) runCellEditorAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionToggleJSONTree:
		model.toggleJSONTree(overlay)
		return true, model, nil
	case keymap.ActionSaveCell:
		held, command := model.saveCell(connection, tab, *overlay)
		return true, held, command
	case keymap.ActionPrettifyJSON:
		if overlay.JSONTree != nil || len(overlay.Cell.Choices) > 0 ||
			!format.IsJSONType(overlay.Cell.Column.DataType) {
			return true, model, nil
		}
		written, isJSON := format.PrettifyJSON(overlay.Draft.Text)
		if !isJSON {
			overlay.Notice = "not valid JSON"
			return true, model, nil
		}
		overlay.Draft.SetText(written)
		overlay.Notice = "JSON formatted"
		return true, model, nil
	case keymap.ActionSetNull:
		held, command := model.stageCellValue(
			connection, tab, *overlay, edits.CellInput{Kind: core.CellNull})
		return true, held, command
	case keymap.ActionSetEmpty:
		held, command := model.stageCellValue(
			connection, tab, *overlay, edits.CellInput{Kind: core.CellEmpty})
		return true, held, command
	case keymap.ActionSetDefault:
		held, command := model.stageCellValue(
			connection, tab, *overlay, edits.CellInput{Kind: core.CellDefault})
		return true, held, command
	}
	return false, model, nil
}

// runParametersCardAction runs an action of the parameters card. It reports whether the action
// belonged to the card.
func (model *Model) runParametersCardAction(
	connection *app.Connection, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionRunWithValues:
		return true, model, model.answerParameters(connection, overlay)
	case keymap.ActionPrettifyJSON:
		written, isJSON := format.PrettifyJSON(overlay.Draft.Text)
		if !isJSON {
			overlay.Notice = "not valid JSON"
			return true, model, nil
		}
		overlay.Draft.SetText(written)
		overlay.Notice = "JSON formatted"
		return true, model, nil
	}
	return false, model, nil
}

// runValueListCardAction runs an action of the value filter or of the column list. It reports
// whether the action belonged to the card.
func (model *Model) runValueListCardAction(
	overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	if overlay.Kind == app.OverlayColumns && overlay.Prompt == app.PromptGoToColumn {
		return false, model, nil
	}
	indices := model.filterValueListIndices(*overlay)
	switch match.Action {
	case keymap.ActionToggleValue:
		if overlay.List.Cursor < len(indices) {
			value := overlay.Values[indices[overlay.List.Cursor]].Value
			if overlay.Kept[value] {
				delete(overlay.Kept, value)
			} else {
				overlay.Kept[value] = true
			}
		}
		return true, model, nil
	case keymap.ActionKeepAllValues:
		for _, at := range indices {
			overlay.Kept[overlay.Values[at].Value] = true
		}
		return true, model, nil
	case keymap.ActionKeepOnlyValue:
		if overlay.List.Cursor < len(indices) {
			overlay.Kept = map[string]bool{overlay.Values[indices[overlay.List.Cursor]].Value: true}
		}
		return true, model, nil
	}
	return false, model, nil
}

// runNotebookListCardAction runs an action of the notebook list. It reports whether the action
// belonged to the card.
func (model *Model) runNotebookListCardAction(
	connection *app.Connection, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionEditConnection:
		held, command := model.renameNotebookRow(connection, overlay)
		return true, held, command
	case keymap.ActionNewConnection:
		connection.CloseEveryOverlay()
		held, command := model.openNewNotebook(connection)
		return true, held, command
	case keymap.ActionDeleteConnection:
		held, command := model.deleteNotebookRow(connection, overlay)
		return true, held, command
	}
	return false, model, nil
}

// The two places a row of a list opens in.
const (
	chooseInSameTab = false
	chooseInNewTab  = true
)

// chooseOverlayRow returns what the row under the cursor of a list opens.
func (model *Model) chooseOverlayRow(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, inNewTab bool,
) (tea.Model, tea.Cmd) {
	switch overlay.Kind {
	case app.OverlayImport:
		return model.stepImport(connection, overlay)

	case app.OverlayDump:
		return model.stepDump(connection, overlay)

	case app.OverlayHistory:
		entries := overlay.FilterHistory(model.readOverlayTerm(*overlay))
		if overlay.List.Cursor >= len(entries) {
			return model, nil
		}
		statement := entries[overlay.List.Cursor].SQL
		connection.CloseEveryOverlay()
		return model.loadSQL(connection, tab, statement, inNewTab)

	case app.OverlayChart:
		return model.applyChartForm(connection, tab)

	case app.OverlayBuilderJoin:
		if tab.BuildsQuery() {
			model.applyJoinCard(connection, tab, overlay.Field, overlay.Draft.Text)
		}
		return model, nil

	case app.OverlayBuilderField:
		if tab.BuildsQuery() {
			model.applyBuilderField(connection, tab, overlay.Draft.Text)
		}
		return model, nil

	case app.OverlayBuilderTables:
		return model.chooseBuilderTableRow(connection, tab, overlay)

	case app.OverlayNotebooks:
		return model.openNotebookRow(connection, overlay, inNewTab)

	case app.OverlayDiagram:
		return model.openDiagramBox(connection, overlay)

	case app.OverlayWritePlan:
		return model.openWritePlanBlocker(connection, overlay)

	case app.OverlaySaved:
		queries := model.filterSaved(*overlay)
		if overlay.List.Cursor >= len(queries) {
			return model, nil
		}
		statement := queries[overlay.List.Cursor].SQL
		connection.CloseEveryOverlay()
		return model.loadSQL(connection, tab, statement, inNewTab)

	case app.OverlayPalette:
		actions := model.filterPalette(*overlay)
		if overlay.List.Cursor >= len(actions) {
			return model, nil
		}
		return model.runPaletteAction(connection, actions[overlay.List.Cursor].ID)

	case app.OverlayObjectMenu:
		actions := model.filterMenu(*overlay)
		if overlay.List.Cursor >= len(actions) {
			return model, nil
		}
		chosen := actions[overlay.List.Cursor]
		connection.CloseEveryOverlay()
		return model.runObjectAction(connection, tab, chosen)

	case app.OverlayCopyMenu:
		actions := model.filterMenu(*overlay)
		if overlay.List.Cursor >= len(actions) {
			return model, nil
		}
		chosen := actions[overlay.List.Cursor].ID
		connection.CloseEveryOverlay()
		return model.runCopy(connection, tab, chosen)

	case app.OverlayActionMenu:
		return model.chooseActionMenuRow(connection, tab, overlay)

	case app.OverlayColumns:
		if overlay.Prompt == app.PromptGoToColumn {
			indices := model.filterValueListIndices(*overlay)
			if overlay.List.Cursor < len(indices) {
				target := indices[overlay.List.Cursor]
				if target < len(overlay.Lines) {
					name := overlay.Lines[target]
					connection.CloseEveryOverlay()
					model.goToColumn(connection, tab, name)
					return model, nil
				}
			}
			connection.CloseEveryOverlay()
			return model, nil
		}
		model.applyColumns(connection, tab, *overlay)
		return model, nil

	case app.OverlayValueFilter:
		return model.applyValueFilterCard(connection, tab, overlay)

	case app.OverlayThemePicker:
		choices := model.filterThemes(*overlay)
		if overlay.List.Cursor >= len(choices) {
			return model, nil
		}
		name := choices[overlay.List.Cursor].Name
		connection.CloseEveryOverlay()
		return model.keepTheme(connection, name)

	case app.OverlayActivity:
		return model.loadSessionStatement(connection, tab, overlay, inNewTab)

	case app.OverlayPrompt:
		return model.answerPrompt(connection, tab, *overlay)

	case app.OverlayConfirm:
		return model.answerConfirmCard(connection, overlay)

	case app.OverlayChoice:
		if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(overlay.Choices) {
			return model, nil
		}
		answer, chosen := overlay.Answers.ID, overlay.Choices[overlay.List.Cursor].ID
		connection.CloseEveryOverlay()
		return model, model.runIDAnswer(answer, chosen)

	case app.OverlayAiChats:
		return model.chooseConversation(connection)

	case app.OverlayCellEdit:
		return model.saveCell(connection, tab, *overlay)
	}
	return model, nil
}

// chooseBuilderTableRow adds the table under the cursor to the query builder.
func (model *Model) chooseBuilderTableRow(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	tables := model.filterBuilderTables(*overlay)
	if overlay.List.Cursor >= len(tables) || !tab.BuildsQuery() {
		return model, nil
	}
	picked, found := findBuilderTable(
		connection.Catalog.Tables, tables[overlay.List.Cursor].ID)
	if !found {
		return model, nil
	}
	return model.addBuilderTable(connection, tab, picked)
}

// openWritePlanBlocker opens the blocking table, filtered to the referencing rows.
func (model *Model) openWritePlanBlocker(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	blocker := overlay.Plan.Blocker
	if blocker == nil {
		return model, nil
	}
	cancelled := model.answerNothing(overlay)
	connection.CloseEveryOverlay()
	next, command := model.openFilteredTable(connection, blocker.Schema,
		blocker.Name, core.FilterStep{Kind: core.FilterRaw, Text: blocker.Referencing})
	return next, tea.Batch(cancelled, command)
}

// chooseActionMenuRow runs the row under the cursor of an action menu.
func (model *Model) chooseActionMenuRow(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	actions := model.filterMenu(*overlay)
	if overlay.List.Cursor >= len(actions) {
		return model, nil
	}
	chosen := actions[overlay.List.Cursor].ID
	connection.CloseEveryOverlay()
	if strings.HasPrefix(chosen, dataMatchPrefix) {
		return model.openDataMatch(connection, chosen)
	}
	if strings.HasPrefix(chosen, app.CellKindPrefix) ||
		strings.HasPrefix(chosen, app.NewCellKindPrefix) {
		return model.applyCellKind(connection, tab, chosen)
	}
	if strings.HasPrefix(chosen, app.DatabasePrefix) {
		return model.chooseDatabase(connection, chosen)
	}
	if strings.HasPrefix(chosen, app.PolicyTransactionPrefix) ||
		strings.HasPrefix(chosen, app.PolicyErrorPrefix) {
		return model.applyNotebookPolicy(connection, tab, chosen)
	}
	action, known := keymap.FindActionID(chosen)
	if !known {
		return model, nil
	}
	scope := overlay.Scope
	if scope == "" {
		scope = cfg.ScopeGrid
	}
	if _, held := keymap.FindAction(scope, action); !held {
		scope = cfg.ScopeGlobal
	}
	return model.runAction(connection, tab, keymap.Match{Action: action, Scope: scope})
}

// applyValueFilterCard keeps the rows of the values the card has ticked.
func (model *Model) applyValueFilterCard(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	kept := overlay.Kept
	columnIndex := overlay.Cell.ColumnIndex
	available := len(overlay.Values)
	connection.CloseEveryOverlay()
	tab.Screen = present.ApplyValueFilter(tab.Screen, columnIndex, kept, available)
	model.readPaneView(tab).gridRow = 0
	return model, nil
}

// loadSessionStatement writes the statement of the session under the cursor into a tab.
func (model *Model) loadSessionStatement(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, inNewTab bool,
) (tea.Model, tea.Cmd) {
	sessions := filterActivitySessions(*overlay)
	if overlay.List.Cursor >= len(sessions) {
		return model, nil
	}
	statement := sessions[overlay.List.Cursor].Query
	if strings.TrimSpace(statement) == "" {
		connection.Show("no statement is available for this session")
		return model, nil
	}
	connection.CloseEveryOverlay()
	return model.loadSQL(connection, tab, statement, inNewTab)
}

// answerConfirmCard answers a question with Enter.
func (model *Model) answerConfirmCard(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	// Enter cancels a destructive question. Only the key of the yes button confirms it.
	if overlay.Destructive {
		cancelled := model.answerNothing(overlay)
		connection.CloseOverlay()
		return model, cancelled
	}
	answer := overlay.Answers.Answer
	connection.CloseOverlay()
	return model, model.runAnswer(answer, true)
}

// loadSQL writes a statement into this tab, or into a new one.
func (model *Model) loadSQL(
	connection *app.Connection, tab *app.Tab, statement string, inNewTab bool,
) (tea.Model, tea.Cmd) {
	if inNewTab || tab.Kind != app.TabQuery {
		opened := connection.OpenQueryTab(statement)
		model.readTabView(opened).focus = app.PaneEditor
		return model, nil
	}
	tab.ShowEditor()
	tab.Editor.SetText(statement)
	model.readTabView(tab).focus = app.PaneEditor
	return model, nil
}

// keepTheme applies the theme and writes it under `[ui] theme`.
func (model *Model) keepTheme(
	connection *app.Connection, name string,
) (tea.Model, tea.Cmd) {
	problems, applied := model.styles.ApplyThemeByName(name)
	if !applied {
		connection.ShowError("unknown theme: " + name)
		return model, nil
	}
	model.problems = append(model.problems, problems...)

	if err := cfg.SaveTheme(name, cfg.ResolveConfigPath()); err != nil {
		connection.ShowError(err.Error())
		return model, nil
	}
	connection.Show("the theme is now " + name)
	return model, nil
}

func (model *Model) runOverlayQuery(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	statement := ""
	switch overlay.Kind {
	case app.OverlaySaved:
		queries := model.filterSaved(*overlay)
		if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(queries) {
			return model, nil
		}
		statement = queries[overlay.List.Cursor].SQL
	case app.OverlayHistory:
		entries := overlay.FilterHistory(model.readOverlayTerm(*overlay))
		if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(entries) {
			return model, nil
		}
		statement = entries[overlay.List.Cursor].SQL
	default:
		return model, nil
	}
	connection.CloseEveryOverlay()
	_, loadCmd := model.loadSQL(connection, tab, statement, false)
	next, runCmd := model.runStatementAtCursor(connection, connection.Active())
	return next, tea.Batch(loadCmd, runCmd)
}

func (model *Model) askDeleteSavedQuery(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	queries := model.filterSaved(*overlay)
	if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(queries) {
		return model, nil
	}
	chosen := queries[overlay.List.Cursor]
	if chosen.IsFromProject() {
		return model.deleteSavedQuery(connection, overlay)
	}
	name, id, service := chosen.Name, model.ActiveID(), model.historyService
	connection.OpenOver(app.Overlay{
		Kind: app.OverlayConfirm, Title: " delete saved query ",
		Body: "Delete saved query " + name + "?", Destructive: true,
		Yes: "delete", No: "cancel",
		Answers: app.OverlayAnswers{Answer: func(yes bool) app.AnswerCommand {
			if !yes {
				return nil
			}
			return carryAnswer(model.runOutcome(connection, func() app.Outcome {
				return service.DeleteSavedQuery(id, name)
			}, func(outcome app.Outcome) tea.Cmd {
				if !outcome.Done {
					return nil
				}
				return model.showSaved(connection)
			}))
		}},
	})
	return model, nil
}

// deleteSavedQuery removes the statement under the cursor from the file.
func (model *Model) deleteSavedQuery(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	queries := model.filterSaved(*overlay)
	if overlay.List.Cursor >= len(queries) {
		return model, nil
	}
	name, id, service := queries[overlay.List.Cursor].Name, model.ActiveID(), model.historyService
	return model, model.runOutcome(connection, func() app.Outcome {
		return service.DeleteSavedQuery(id, name)
	}, func(outcome app.Outcome) tea.Cmd {
		if !outcome.Done {
			return nil
		}
		return model.showSaved(connection)
	})
}

// answerPrompt returns the one-line field an action opened.
func (model *Model) answerPrompt(
	connection *app.Connection, tab *app.Tab, overlay app.Overlay,
) (tea.Model, tea.Cmd) {
	written := strings.TrimSpace(overlay.Draft.Text)
	// A search is answered with the text as it was typed: a blank at either end of it is
	// part of what the reader is looking for.
	if overlay.Prompt == app.PromptFind || overlay.Prompt == app.PromptReplace {
		written = overlay.Draft.Text
	}
	// The field closes and the card it was opened over returns.
	connection.CloseOverlay()

	switch overlay.Prompt {
	case app.PromptDataSearch:
		return model.searchData(connection, written)
	case app.PromptTableCopyName:
		statement := connection.BuildTableCopy(overlay.Table, written)
		if statement == "" {
			return model, nil
		}
		model.readTabView(connection.OpenQueryTab(statement)).focus = app.PaneEditor
		return model, nil
	case app.PromptTabName:
		tab.ApplyName(written)
		return model, nil

	case app.PromptWhere:
		return model.runGridRead(connection, tab, func(id, tabID int) app.Outcome {
			return model.resultService.FilterWhere(id, tabID, written)
		})

	case app.PromptSearch:
		tab.Screen = present.ApplySearchTerm(tab.Screen, written)
		model.readPaneView(tab).gridRow = 0
		return model, nil

	case app.PromptGoToColumn:
		return model.goToColumn(connection, tab, written)

	case app.PromptFind:
		tab.Find.Term = written
		if written == "" {
			return model, nil
		}
		return model.stepMatch(connection, tab, 1)

	case app.PromptReplace:
		message, edited := tab.ReplaceEveryMatch(written)
		connection.Show(message)
		if !edited {
			return model, nil
		}
		return model, model.reportEdit(connection, tab)

	case app.PromptCellName:
		tab.NameFocusedCell(written)
		return model, nil

	case app.PromptNotebookName:
		return model.answerNotebookName(connection, tab, written)

	case app.PromptNotebookReport:
		return model.answerNotebookReport(connection, tab, written)

	case app.PromptNotebookExport:
		return model.answerNotebookExport(connection, tab, written)

	case app.PromptOpenSQLFile:
		return model.answerOpenSQLFile(connection, written)

	case app.PromptThemeImport:
		return model.answerThemeImport(connection, written)

	case app.PromptQuestion:
		if overlay.Answers.Text == nil {
			return model, nil
		}
		return model, runAnswerCommand(overlay.Answers.Text(written))

	case app.PromptNotebookRename:
		return model.answerNotebookRename(connection, overlay, written)

	case app.PromptAiNotebook:
		return model.sendNotebookRequest(connection, tab, written)

	case app.PromptBuilderFilter:
		if !tab.BuildsQuery() {
			return model, nil
		}
		model.writeBuilderFilter(connection, tab, overlay.Field, written)
		return model, nil

	case app.PromptSaveName:
		if written == "" {
			return model, nil
		}
		id, service, statement := model.ActiveID(), model.historyService, tab.Editor.Text
		return model, model.runOutcome(connection, func() app.Outcome {
			return service.SaveQuery(id, written, statement)
		}, nil)
	}
	return model, nil
}

// saveCell stages the value the cell editor holds with the edits service.
func (model *Model) saveCell(
	connection *app.Connection, tab *app.Tab, overlay app.Overlay,
) (tea.Model, tea.Cmd) {
	// A whole new row is a JSON object.
	if overlay.Cell.RowIndex == app.WholeRow {
		form := overlay.Draft.Text
		return model.stageFromCard(connection, tab, func(id, tabID int) app.Outcome {
			return model.editService.StageRowForm(id, tabID, form)
		})
	}

	// A cell picked from a list saves the value the cursor stands on.
	if len(overlay.Cell.Choices) > 0 {
		if overlay.List.Cursor < 0 || overlay.List.Cursor >= len(overlay.Cell.Choices) {
			return model, nil
		}
		return model.stageCellValue(connection, tab, overlay, edits.CellInput{
			Kind: core.CellText, Text: overlay.Cell.Choices[overlay.List.Cursor]})
	}
	return model.stageCellValue(connection, tab, overlay,
		edits.CellInput{Kind: core.CellText, Text: overlay.Draft.Text})
}

// runCellPickAction moves the cursor of a cell that is picked, or saves the value it stands
// on. It reports whether the action belonged to the list.
func (model *Model) runCellPickAction(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	count := len(overlay.Cell.Choices)
	switch match.Action {
	case keymap.ActionCursorUp:
		overlay.List.Cursor = clamp(overlay.List.Cursor-1, count)
	case keymap.ActionCursorDown:
		overlay.List.Cursor = clamp(overlay.List.Cursor+1, count)
	case keymap.ActionChooseRow:
		held, command := model.saveCell(connection, tab, *overlay)
		return true, held, command
	default:
		return false, model, nil
	}
	return true, model, nil
}

// stageCellValue stages one chosen value for the cell the editor was opened on.
func (model *Model) stageCellValue(
	connection *app.Connection, tab *app.Tab, overlay app.Overlay, value edits.CellInput,
) (tea.Model, tea.Cmd) {
	rowIndex, columnIndex := overlay.Cell.RowIndex, overlay.Cell.ColumnIndex
	if rowIndex == app.WholeRow {
		connection.ShowError(format.NewRowNeedsObject)
		return model, nil
	}
	return model.stageFromCard(connection, tab, func(id, tabID int) app.Outcome {
		return model.editService.StageCell(id, tabID, rowIndex, columnIndex, value)
	})
}

// stageFromCard runs a command of the edits service from the cell editor, which closes once
// the change is staged.
func (model *Model) stageFromCard(
	connection *app.Connection, tab *app.Tab, command func(connectionID, tabID int) app.Outcome,
) (tea.Model, tea.Cmd) {
	return model.runGridCommand(connection, tab, command, func(outcome app.Outcome) tea.Cmd {
		if outcome.Done {
			connection.CloseEveryOverlay()
		}
		return nil
	})
}

// runObjectAction returns a row of the object menu. Every entry ends in a statement, written
// into the editor or asked about first.
func (model *Model) runObjectAction(
	connection *app.Connection, tab *app.Tab, chosen app.MenuAction,
) (tea.Model, tea.Cmd) {
	rows := model.listTreeRows(connection)
	row, found := model.findTreeRowAt(connection, rows)
	if !found {
		return model, nil
	}

	switch chosen.ID {
	case app.ObjectOpen:
		return model.openTreeNode(connection, row)
	case app.ObjectOpenWithEditor:
		opened := connection.OpenRelationWithEditor(row.Node.Table)
		model.readTabView(opened).focus = app.PaneResult
		return model.runTabRead(connection, opened)
	case app.ObjectOpenInNewTab:
		return model.runTreeAction(connection,
			keymap.Match{Action: keymap.ActionOpenInNewTab, Scope: cfg.ScopeTree})
	case app.ObjectOpenInSplit:
		return model.openTableBeside(connection, row.Node.Table)
	case app.ObjectErDiagram:
		return model.showDiagram(connection, row.Node.Table)
	case app.ObjectImportFile, app.ObjectImportNewTable, app.ObjectDumpTable, app.ObjectDumpSchema,
		app.ObjectRestoreFile:
		return model.openTransfer(connection, row, chosen.ID)
	case app.ObjectCopyDDL:
		id, service, rowID := model.ActiveID(), model.objectService, row.ID
		return model, runService(func() objects.DefinitionView { return service.CopyDefinition(id, rowID) },
			func(copied objects.DefinitionView) tea.Cmd {
				if copied.Problem != "" {
					connection.ShowError(copied.Problem)
					return nil
				}
				connection.Show(copied.Notice)
				return model.keepOnClipboard(copied.Text)
			})
	case app.ObjectShowDDL:
		return model.showRelationDDL(connection, row.Node.Table)
	case app.ObjectCopyName:
		connection.Show("name copied")
		return model, model.keepOnClipboard(row.Node.Table.Name)
	case app.ObjectCountRows:
		id, service, rowID := model.ActiveID(), model.objectService, row.ID
		connection.Show(format.DescribeCounting(row.Node.Table.Name))
		return model, model.runOutcome(connection, func() app.Outcome { return service.CountRelation(id, rowID) }, nil)
	case app.ObjectCompareSchema:
		return model.openCompareChoice(connection, row.Node.Schema)
	case app.ObjectSearchData:
		return model.openDataSearch(connection, row.Node.Schema)
	case app.ObjectCopyTable:
		prompt := app.BuildTableCopyPrompt(row.Node.Table)
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptTableCopyName, Title: prompt.Title,
			Hint: prompt.Hint, Table: row.Node.Table,
			Draft: app.NewEditorBuffer(prompt.Name, len(prompt.Name)),
		})
		return model, nil
	}

	statement := connection.BuildObjectStatement(chosen.ID, row.Node)
	if statement == "" {
		return model, nil
	}
	// A statement that removes something is written into the editor as well, so the user
	// reads it before it runs.
	opened := connection.OpenQueryTab(statement)
	model.readTabView(opened).focus = app.PaneEditor
	if chosen.Destructive {
		connection.Show(format.StatementInEditor)
	}
	return model, nil
}

// showRelationDDL opens the relation in its tab on the DDL view.
func (model *Model) showRelationDDL(
	connection *app.Connection, table db.TableRef,
) (tea.Model, tea.Cmd) {
	tab := connection.OpenRelation(table, false)
	tab.View = app.ViewDDL
	model.readTabView(tab).focus = app.PaneResult
	return model, model.readTabDetail(connection, tab, app.ViewDDL)
}

// readOverlayField returns a press the registry did not bind, which the field of the overlay
// takes.
func (model *Model) readOverlayField(
	connection *app.Connection, tab *app.Tab, overlay *app.Overlay, key tea.Key,
) (tea.Model, tea.Cmd) {
	if overlay.Kind == app.OverlayPrompt && isCtrlKey(key, 'o') {
		if extensions, browsable := findPromptFileExtensions(*overlay); browsable {
			return model, model.openFilePicker(model.ActiveID(), extensions)
		}
	}

	buffer := overlay.Draft
	// A card whose field holds more than one line writes a line on Enter.
	multiline := overlay.Kind == app.OverlayCellEdit || overlay.Kind == app.OverlayAiChat ||
		overlay.Kind == app.OverlayParameters

	switch key.Code {
	case tea.KeyEnter:
		if multiline {
			buffer.Insert("\n")
			return model, nil
		}
		return model.chooseOverlayRow(connection, tab, overlay, chooseInSameTab)
	case tea.KeyBackspace:
		buffer.DeleteBackward()
		model.resetOverlayCursor(connection, overlay)
		readFormField(overlay, buffer.Text)
		return model, nil
	case tea.KeyDelete:
		buffer.DeleteForward()
		model.resetOverlayCursor(connection, overlay)
		readFormField(overlay, buffer.Text)
		return model, nil
	case tea.KeyLeft:
		buffer.MoveCaret(-1, false)
		return model, nil
	case tea.KeyRight:
		buffer.MoveCaret(1, false)
		return model, nil
	case tea.KeyUp:
		if model.scrollChatFromField(connection, overlay, buffer, -1) {
			return model, nil
		}
		if multiline {
			buffer.MoveLine(-1, false)
			return model, nil
		}
	case tea.KeyDown:
		if model.scrollChatFromField(connection, overlay, buffer, 1) {
			return model, nil
		}
		if multiline {
			buffer.MoveLine(1, false)
			return model, nil
		}
	case tea.KeyHome:
		switch {
		case model.jumpChatEnd(connection, overlay, -1):
		case multiline:
			buffer.MoveToLineStart(false)
		default:
			buffer.MoveToStart(false)
		}
		return model, nil
	case tea.KeyEnd:
		switch {
		case model.jumpChatEnd(connection, overlay, 1):
		case multiline:
			buffer.MoveToLineEnd(false)
		default:
			buffer.MoveToEnd(false)
		}
		return model, nil
	}
	if _, selectsAll := model.keymap.MatchOnly(
		key, []keymap.ActionID{keymap.ActionSelectAll}, cfg.ScopeEditor); selectsAll && multiline {
		buffer.SelectAll()
		return model, nil
	}

	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		markTypedCardRow(overlay)
		buffer.Insert(key.Text)
		model.resetOverlayCursor(connection, overlay)
	}
	readFormField(overlay, buffer.Text)
	return model, nil
}

// markTypedCardRow moves the marker of a builder card onto the row that takes text, so a
// typed character lands where the caret is drawn.
func markTypedCardRow(overlay *app.Overlay) {
	switch overlay.Kind {
	case app.OverlayBuilderJoin:
		overlay.List.Cursor = builderJoinOnRow
	case app.OverlayBuilderField:
		overlay.Field = app.BuilderFieldAlias
	}
}

// readFormField writes what the field under the cursor holds back into the card.
func readFormField(overlay *app.Overlay, written string) {
	switch overlay.Kind {
	case app.OverlayExport:
		ReadExportField(overlay, written)
	case app.OverlayImport:
		app.WriteImportValue(overlay.Transfer, readImportFieldKey(*overlay), written)
	case app.OverlayDump:
		writeDumpField(overlay, written)
	}
}

// takesLineBreaks is true for a card whose field holds more than one line. A field of one
// line takes a paste with its breaks turned into spaces.
func takesLineBreaks(overlay app.Overlay) bool {
	switch overlay.Kind {
	case app.OverlayCellEdit, app.OverlayAiChat, app.OverlayParameters:
		return true
	}
	return false
}

// pasteIntoOverlay writes what the terminal pasted into the field of the card on show.
func (model *Model) pasteIntoOverlay(
	connection *app.Connection, overlay *app.Overlay, written string,
) (tea.Model, tea.Cmd) {
	if takesLineBreaks(*overlay) {
		written = strings.ReplaceAll(
			strings.ReplaceAll(written, "\r\n", "\n"), "\r", "\n")
	} else {
		written = flattenPaste(written)
	}
	overlay.Draft.Insert(written)
	model.resetOverlayCursor(connection, overlay)
	readFormField(overlay, overlay.Draft.Text)
	return model, nil
}

// jumpChatEnd moves the conversation of the chat to its top or to its bottom. The card of the
// chat shows a conversation over a field, so the keys that reach the ends reach the ends of
// what is read and not of the question being written. It reports whether the panel took the
// key.
func (model *Model) jumpChatEnd(
	connection *app.Connection, overlay *app.Overlay, step int,
) bool {
	if overlay.Kind != app.OverlayAiChat {
		return false
	}
	scroll := &model.readConnectionView(connection).chat
	scroll.hasTurn, connection.Chat.Notice = false, ""
	if step < 0 {
		scroll.offset, scroll.follow = 0, false
		return true
	}
	scroll.offset, scroll.follow = model.findChatLastOffset(connection), true
	return true
}

// scrollChatFromField moves the conversation of the chat where the caret of the field cannot
// move any further: the field holds the keyboard, so an arrow that would leave it scrolls the
// reply instead. It reports whether the conversation took the key.
func (model *Model) scrollChatFromField(
	connection *app.Connection, overlay *app.Overlay, buffer *app.EditorBuffer, step int,
) bool {
	if overlay.Kind != app.OverlayAiChat {
		return false
	}
	line, _ := buffer.CaretPosition()
	if step < 0 && line > 0 {
		return false
	}
	if step > 0 && line < len(buffer.Lines())-1 {
		return false
	}
	model.rollChat(connection, step)
	return true
}

// resetOverlayCursor puts the cursor of a filtered list back on its first row. Every card
// whose term keeps rows is named here: a cursor left where it stood points past the end of
// what the term kept, and a card whose cursor points past its rows takes no answer at all.
func (model *Model) resetOverlayCursor(connection *app.Connection, overlay *app.Overlay) {
	switch overlay.Kind {
	case app.OverlayHistory, app.OverlaySaved, app.OverlayNotebooks,
		app.OverlayPalette, app.OverlayHelp, app.OverlayBuilderTables,
		app.OverlayThemePicker, app.OverlayActionMenu, app.OverlayObjectMenu,
		app.OverlayCopyMenu, app.OverlayAiChats, app.OverlayActivity,
		app.OverlayValueFilter, app.OverlayColumns:
		overlay.List.Cursor, overlay.List.Offset, overlay.List.Rolled = 0, 0, false
	}
}

// filterSaved returns the saved statements the term keeps.
func (model *Model) filterSaved(overlay app.Overlay) []app.SavedRow {
	return present.KeepMatchingRows(overlay.Saved, model.readOverlayTerm(overlay),
		func(saved app.SavedRow) string {
			return saved.Name + " " + saved.Description + " " + present.TruncateText(
				core.CollapseWhitespace(saved.SQL), savedSQLWidth)
		})
}

// filterMenu returns the rows of a menu the term at the top of it keeps.
func (model *Model) filterMenu(overlay app.Overlay) []app.MenuAction {
	return insertMenuDivider(present.KeepMatchingRows(overlay.Actions, model.readOverlayTerm(overlay),
		func(action app.MenuAction) string { return action.Label + " " + action.Detail }))
}

// insertMenuDivider returns the rows with a divider above the destructive rows at the end.
func insertMenuDivider(actions []app.MenuAction) []app.MenuAction {
	at := len(actions)
	for at > 0 && actions[at-1].Destructive {
		at--
	}
	if at == 0 || at == len(actions) {
		return actions
	}
	return slices.Concat(actions[:at], []app.MenuAction{{Divider: true}}, actions[at:])
}

// isMenuDivider is true where the row of a menu is its divider.
func (model *Model) isMenuDivider(overlay app.Overlay, row int) bool {
	switch overlay.Kind {
	case app.OverlayObjectMenu, app.OverlayCopyMenu, app.OverlayActionMenu:
		actions := model.filterMenu(overlay)
		return row >= 0 && row < len(actions) && actions[row].Divider
	}
	return false
}

// skipMenuDivider moves the cursor one more row in the direction of the step where it
// stopped on the divider of a menu.
func (model *Model) skipMenuDivider(overlay *app.Overlay, step int) {
	if model.isMenuDivider(*overlay, overlay.List.Cursor) {
		overlay.List.Cursor += step
	}
}

// filterThemes returns the themes the term at the top of the list keeps.
func (model *Model) filterThemes(overlay app.Overlay) []theme.Choice {
	return present.KeepMatchingRows(model.styles.registry.ListThemeChoices(),
		model.readOverlayTerm(overlay),
		func(choice theme.Choice) string {
			return choice.Title + " " + choice.Name + " " + string(choice.Appearance)
		})
}

// filterPalette returns the actions the term keeps, best match first. The term is matched
// against the label and the detail of a row. The detail of an agent row is its command, and
// is not matched.
func (model *Model) filterPalette(overlay app.Overlay) []app.PaletteAction {
	term := model.readOverlayTerm(overlay)
	if term == "" {
		return overlay.Palette
	}
	type scored struct {
		action app.PaletteAction
		score  int
	}
	kept := []scored{}
	for _, action := range overlay.Palette {
		detail := action.Detail
		if strings.HasPrefix(action.ID, palette.AiAgentPrefix) {
			detail = ""
		}
		if score, matched := present.ScoreCommandMatch(action.Label, detail, term); matched {
			kept = append(kept, scored{action: action, score: score})
		}
	}
	slices.SortStableFunc(kept, func(left, right scored) int { return left.score - right.score })
	// A group stays together under one heading, placed by its best match.
	groupOrder := map[string]int{}
	for _, held := range kept {
		if _, placed := groupOrder[held.action.Group]; !placed {
			groupOrder[held.action.Group] = len(groupOrder)
		}
	}
	slices.SortStableFunc(kept, func(left, right scored) int {
		return groupOrder[left.action.Group] - groupOrder[right.action.Group]
	})
	actions := make([]app.PaletteAction, 0, len(kept))
	for _, held := range kept {
		actions = append(actions, held.action)
	}
	return actions
}

// moveRowDetailCursor moves the cursor of the row card from field to field, and scrolls the
// card to the lines of that field as the last frame drew them.
func (model *Model) moveRowDetailCursor(overlay *app.Overlay, match keymap.Match) bool {
	count := len(overlay.Window.Columns)
	switch match.Action {
	case keymap.ActionCursorUp:
		overlay.List.Cursor--
	case keymap.ActionCursorDown:
		overlay.List.Cursor++
	case keymap.ActionCursorPageUp, keymap.ActionScrollBack:
		overlay.List.Cursor -= listPage
	case keymap.ActionCursorPageDown, keymap.ActionScrollForward:
		overlay.List.Cursor += listPage
	case keymap.ActionCursorFirstRow:
		overlay.List.Cursor = 0
	case keymap.ActionCursorLastRow:
		overlay.List.Cursor = count - 1
	default:
		return false
	}
	overlay.List.Cursor = clamp(overlay.List.Cursor, count)
	overlay.List.Rolled = false
	if fields := model.layout.rowDetailFields; overlay.List.Cursor < len(fields) {
		overlay.List.Offset = followLineSpan(
			fields[overlay.List.Cursor], overlay.List.Offset, model.layout.cardBody)
	}
	overlay.Notice = ""
	return true
}

// readRowDetailField returns the value and the column under the cursor of the row card.
func readRowDetailField(overlay app.Overlay) (any, db.ResultColumn, bool) {
	window := overlay.Window
	if window.Index < 0 || window.Index >= len(window.Rows) || len(window.Columns) == 0 {
		return nil, db.ResultColumn{}, false
	}
	at := clamp(overlay.List.Cursor, len(window.Columns))
	row := window.Rows[window.Index]
	if at >= len(row) {
		return nil, window.Columns[at], true
	}
	return row[at], window.Columns[at], true
}
