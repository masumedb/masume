package tui

import (
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/notebook"
	"github.com/masumedb/masume/internal/query/build"
)

// keyScene is the state a key spec reads.
type keyScene struct {
	model      *Model
	connection *app.Connection
	tab        *app.Tab
	overlay    app.Overlay
	// cellKind is the kind of the focused cell of a notebook.
	cellKind notebook.CellKind
	// chat is the conversation of the panel, where the keys are the ones of the chat.
	chat *app.Chat
	// text is a readout the caller measured, such as the count of the statements.
	text string
	// hasFault is true while the scanner marked the statement in the editor.
	hasFault bool
	// scrolls is true where the body of the card is taller than the card.
	scrolls bool
	// resultVisible is true while the result pane is shown.
	resultVisible bool
}

// keySpec is one part of a key line: a key of the registry, a key a widget reads itself, or
// a readout with no key.
type keySpec struct {
	scope  cfg.KeyScope
	action keymap.ActionID
	// second is the other half of a pair, such as the step on beside the step back.
	second keymap.ActionID
	// joined is a second pair drawn in the same chord, such as the side arrows beside the
	// up and down arrows.
	joined    *keySpec
	separator string
	icon      cfg.IconKind
	// chord holds the key of a widget the registry does not hold.
	chord string
	// aside is true for a widget key that only the full mode shows.
	aside bool
	// firstChord is true for a key drawn with its first chord alone.
	firstChord bool
	label      string
	// labelOf returns the label where it follows the state.
	labelOf func(keyScene) string
	// textOf returns a readout with no key.
	textOf func(keyScene) string
	// when returns false where the state leaves this part out.
	when func(keyScene) bool
	// silent is true for a key the card reads and does not show.
	silent bool
}

// keyOf is a key of the registry, drawn with every chord bound to it.
func keyOf(scope cfg.KeyScope, action keymap.ActionID, label string) keySpec {
	return keySpec{scope: scope, action: action, label: label}
}

// firstChordOf is a key of the registry, drawn with the first chord alone.
func firstChordOf(scope cfg.KeyScope, action keymap.ActionID, label string) keySpec {
	return keySpec{scope: scope, action: action, label: label, firstChord: true}
}

// iconKeyOf is a key of the registry with the glyph of what it acts on before it.
func iconKeyOf(
	scope cfg.KeyScope, action keymap.ActionID, icon cfg.IconKind, label string,
) keySpec {
	return keySpec{scope: scope, action: action, icon: icon, label: label}
}

// pairOf is one key for two actions, such as the step back and the step on.
func pairOf(
	scope cfg.KeyScope, previous, next keymap.ActionID, label, separator string,
) keySpec {
	return keySpec{
		scope: scope, action: previous, second: next, label: label, separator: separator,
	}
}

// joinPairs is one key for two pairs of actions, such as the four arrows that pan a view.
func joinPairs(first, second keySpec, label string) keySpec {
	first.label = label
	first.joined = &second
	return first
}

// listActions returns every action the spec reads.
func (spec keySpec) listActions() []keymap.ActionID {
	actions := []keymap.ActionID{spec.action, spec.second}
	if spec.joined != nil {
		actions = append(actions, spec.joined.action, spec.joined.second)
	}
	return actions
}

// takesKey is a key the card reads and does not show, such as a second chord for the same
// answer.
func takesKey(scope cfg.KeyScope, action keymap.ActionID) keySpec {
	return keySpec{scope: scope, action: action, silent: true}
}

// readout is a word of the card with no key.
func readout(text string) keySpec {
	return keySpec{textOf: func(keyScene) string { return text }}
}

// readoutOf is a word of the card that follows the state.
func readoutOf(text func(keyScene) string) keySpec {
	return keySpec{textOf: text}
}

// withLabel returns the spec with a label that follows the state.
func (spec keySpec) withLabel(label func(keyScene) string) keySpec {
	spec.labelOf = label
	return spec
}

// onlyWhen returns the spec with the state it is drawn in.
func (spec keySpec) onlyWhen(when func(keyScene) bool) keySpec {
	spec.when = when
	return spec
}

// addTo puts the spec on the line, in the form its kind asks for.
func (spec keySpec) addTo(line *KeyLine, scene keyScene) {
	if spec.silent || (spec.when != nil && !spec.when(scene)) {
		return
	}
	label := spec.label
	if spec.labelOf != nil {
		label = spec.labelOf(scene)
	}
	switch {
	case spec.textOf != nil:
		line.addText(spec.textOf(scene))
	case spec.chord != "" && spec.aside:
		line.addAsideKey(spec.chord, label)
	case spec.chord != "":
		line.addAnswerKey(spec.chord, label)
	case spec.joined != nil:
		line.bindJoinedPairs(spec, *spec.joined, label)
	case spec.second != "":
		line.bindPair(spec.scope, spec.action, spec.second, label, spec.separator)
	case spec.icon != "":
		line.bindIcon(spec.scope, spec.action, spec.icon, label)
	case spec.firstChord:
		line.bindFirstChord(spec.scope, spec.action, label)
	default:
		line.bind(spec.scope, spec.action, label)
	}
}

// keepServerHints drops a hint the server cannot run. The status bar leaves such a key out
// rather than drawing it and refusing the press.
func keepServerHints(hints []Hint, capabilities core.Capabilities) []Hint {
	kept := make([]Hint, 0, len(hints))
	for _, hint := range hints {
		if keymap.AnswersFor(capabilities, keymap.FindActionCapability(hint.Scope, hint.Action)) {
			kept = append(kept, hint)
		}
	}
	return kept
}

// buildKeyLineOf returns the line these specs draw in this scene.
func (model *Model) buildKeyLineOf(specs []keySpec, scene keyScene) *KeyLine {
	scene.model = model
	line := model.buildKeyLine()
	for _, spec := range specs {
		spec.addTo(line, scene)
	}
	return line
}

// buildCardKeys returns the key line of a card. A card of no keys returns an empty line.
func (model *Model) buildCardKeys(kind app.OverlayKind, scene keyScene) *KeyLine {
	return model.buildKeyLineOf(listCardSpecs(kind, scene), scene)
}

// listCardSpecs returns the specs of a card. The import card and the dump card read a set of
// their own at each stage.
func listCardSpecs(kind app.OverlayKind, scene keyScene) []keySpec {
	if kind == app.OverlayImport || kind == app.OverlayDump {
		return keyGroups[describeOverlayGroup(scene.overlay)]
	}
	return cardKeySpecs[kind]
}

// describeStatementsToggle returns the label of the key that shows or hides the statements.
func describeStatementsToggle(scene keyScene) string {
	if scene.overlay.ShowsStatements {
		return "hide SQL"
	}
	return "show SQL"
}

// The keys of every card, in the order the card draws them. A card that follows its state
// holds every key of every state, and each one carries the state it is drawn in.
var cardKeySpecs = map[app.OverlayKind][]keySpec{
	app.OverlayHelp: {
		readoutOf(describeHelpMatches).onlyWhen(filtersHelp),
		readout("type to filter").onlyWhen(notFilters(filtersHelp)),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayBuilderTables: {
		readout("type to filter"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "add"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayBuilderJoin: {
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "row", ""),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionApplyStep, "join"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayBuilderField: {
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "row", ""),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionApplyStep, "apply"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayPalette: {
		readout("type to filter"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "run"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayHistory: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "load in this tab"),
		keyOf(cfg.ScopeDialog, keymap.ActionRunWithValues, "run"),
		keyOf(cfg.ScopeDialog, keymap.ActionOpenInNewTab, "load in a new tab"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlaySaved: {
		takesKey(cfg.ScopeDialog, keymap.ActionOpenInNewTab),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "load"),
		keyOf(cfg.ScopeDialog, keymap.ActionRunWithValues, "run"),
		keyOf(cfg.ScopeDialog, keymap.ActionListSecondary, "delete"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayNotebooks: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "open"),
		keyOf(cfg.ScopeDialog, keymap.ActionOpenInNewTab, "open in a new tab"),
		keyOf(cfg.ScopeDialog, keymap.ActionNewConnection, "new"),
		keyOf(cfg.ScopeDialog, keymap.ActionEditConnection, "rename"),
		keyOf(cfg.ScopeDialog, keymap.ActionDeleteConnection, "delete"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayActionMenu: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "run"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayCopyMenu: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "copy"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayObjectMenu: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "run the action"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayConfirm: {
		takesKey(cfg.ScopeList, keymap.ActionChooseRow),
		keyOf(cfg.ScopeDialog, keymap.ActionAnswerYes, "run").withLabel(describeConfirmYes),
		keyOf(cfg.ScopeDialog, keymap.ActionAnswerNo, "cancel").withLabel(describeConfirmNo),
		takesKey(cfg.ScopeDialog, keymap.ActionClose),
	},
	app.OverlayWritePlan: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "show the blocking rows").
			onlyWhen(opensBlockingRows),
		keyOf(cfg.ScopeDialog, keymap.ActionAnswerYes, "run").withLabel(describeWritePlanRun),
		takesKey(cfg.ScopeDialog, keymap.ActionAnswerNo),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayChoice: {
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "stay here"),
	},
	app.OverlayConnectionInfo: {
		keyOf(cfg.ScopeDialog, keymap.ActionSwitchConnection, "switch connection"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayMessage: {
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "scroll", "").
			onlyWhen(scrollsCard),
		takesKey(cfg.ScopeList, keymap.ActionCursorPageUp), takesKey(cfg.ScopeList, keymap.ActionCursorPageDown),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayDiagram: {
		readoutOf(readOverlayNotice),
		joinPairs(pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "", ""),
			pairOf(cfg.ScopeDialog, keymap.ActionScrollLeft, keymap.ActionScrollRight, "", ""), "pan"),
		takesKey(cfg.ScopeDialog, keymap.ActionPreviousTable),
		keyOf(cfg.ScopeDialog, keymap.ActionNextTable, "next table"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "open"),
		keyOf(cfg.ScopeDialog, keymap.ActionFollowTable, "follow"),
		keyOf(cfg.ScopeDialog, keymap.ActionCopyValue, "copy"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeDiagramClose),
	},
	app.OverlayCell: {
		readoutOf(readOverlayNotice),
		takesKey(cfg.ScopeList, keymap.ActionCursorUp),
		keyOf(cfg.ScopeDialog, keymap.ActionCopyValue, "copy"),
		keyOf(cfg.ScopeDialog, keymap.ActionToggleJSONTree, "").
			withLabel(describeJSONTreeToggle).onlyWhen(offersJSONTree),
		keyOf(cfg.ScopeDocument, keymap.ActionCopyPath, "copy path").onlyWhen(showsJSONTree),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayParameters: {
		readoutOf(readOverlayNotice),
		keyOf(cfg.ScopeDialog, keymap.ActionRunWithValues, "run"),
		keyOf(cfg.ScopeDialog, keymap.ActionPrettifyJSON, "format JSON"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayCellEdit: {
		readoutOf(readOverlayNotice),
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "pick", "").
			onlyWhen(picksCellValue),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "stage").onlyWhen(picksCellValue),
		keyOf(cfg.ScopeDialog, keymap.ActionSaveCell, "stage").
			onlyWhen(notFilters(picksCellValue)),
		keyOf(cfg.ScopeDialog, keymap.ActionPrettifyJSON, "format JSON").
			onlyWhen(editsJSONText),
		keyOf(cfg.ScopeDialog, keymap.ActionToggleJSONTree, "").
			withLabel(describeJSONTreeToggle).onlyWhen(offersJSONTree),
		keyOf(cfg.ScopeGrid, keymap.ActionEditCell, "edit").onlyWhen(showsJSONTree),
		keyOf(cfg.ScopeGrid, keymap.ActionInsertRow, "add").onlyWhen(showsJSONTree),
		keyOf(cfg.ScopeGrid, keymap.ActionToggleDelete, "remove").onlyWhen(showsJSONTree),
		keyOf(cfg.ScopeDialog, keymap.ActionSetNull, "NULL"),
		keyOf(cfg.ScopeDialog, keymap.ActionSetEmpty, "empty"),
		keyOf(cfg.ScopeDialog, keymap.ActionSetDefault, "default"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayRowDetail: {
		readoutOf(readOverlayNotice),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousRow, keymap.ActionNextRow, "another row", ""),
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "field", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionEditCell, "edit"),
		keyOf(cfg.ScopeDialog, keymap.ActionFollowForeignKey, "follow key").onlyWhen(pointsAtRow),
		keyOf(cfg.ScopeDialog, keymap.ActionCopyValue, "copy"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayChanges: {
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "scroll", "").
			onlyWhen(scrollsCard),
		takesKey(cfg.ScopeList, keymap.ActionCursorPageUp), takesKey(cfg.ScopeList, keymap.ActionCursorPageDown),
		keyOf(cfg.ScopeDialog, keymap.ActionApplyChanges, "apply"),
		keyOf(cfg.ScopeDialog, keymap.ActionDiscardChanges, "discard"),
		keyOf(cfg.ScopeDialog, keymap.ActionToggleStatements, "").withLabel(describeStatementsToggle),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayColumns: {
		keyOf(cfg.ScopeDialog, keymap.ActionToggleValue, "show"),
		keyOf(cfg.ScopeDialog, keymap.ActionKeepOnlyValue, "only this"),
		keyOf(cfg.ScopeDialog, keymap.ActionKeepAllValues, "all"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "apply"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayValueFilter: {
		keyOf(cfg.ScopeDialog, keymap.ActionToggleValue, "pick"),
		keyOf(cfg.ScopeDialog, keymap.ActionKeepOnlyValue, "only this"),
		keyOf(cfg.ScopeDialog, keymap.ActionKeepAllValues, "all"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "apply"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayThemePicker: {
		readout("preview the selected theme"),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "select"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayActivity: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "open statement"),
		keyOf(cfg.ScopeDialog, keymap.ActionStopSession, "stop statement"),
		keyOf(cfg.ScopeDialog, keymap.ActionListSecondary, "end session"),
		keyOf(cfg.ScopeDialog, keymap.ActionSortSessions, "sort"),
		keyOf(cfg.ScopeDialog, keymap.ActionReverseSort, "reverse").onlyWhen(sortsSessions),
		keyOf(cfg.ScopeDialog, keymap.ActionToggleIdle, "").withLabel(describeIdleToggle),
		keyOf(cfg.ScopeDialog, keymap.ActionFoldRow, "fold").onlyWhen(showsLocks),
		keyOf(cfg.ScopeDialog, keymap.ActionUnfoldRow, "unfold").onlyWhen(showsLocks),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
	app.OverlayExport: {
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "field", ""),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionWriteExport, "export"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayChart: {
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "field", ""),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionSaveForm, "apply"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayPrompt: {
		takesKey(cfg.ScopeDialog, keymap.ActionReplaceInStatement),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "").withLabel(describePromptAnswer),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	},
	app.OverlayAiChat: {
		keyOf(cfg.ScopeDialog, keymap.ActionAnswerYes, "run").onlyWhen(asksToRun),
		keyOf(cfg.ScopeDialog, keymap.ActionAnswerNo, "do not run").onlyWhen(asksToRun),
		firstChordOf(cfg.ScopeDialog, keymap.ActionSendQuestion, "open AI settings").
			onlyWhen(blocksChat),
		firstChordOf(cfg.ScopeDialog, keymap.ActionSendQuestion, "ask").
			onlyWhen(takesQuestion),
		firstChordOf(cfg.ScopeDialog, keymap.ActionWriteNewline, "newline").
			onlyWhen(takesQuestion),
		keyOf(cfg.ScopeDialog, keymap.ActionStopAiReply, "stop").onlyWhen(writesReply),
		keyOf(cfg.ScopeDialog, keymap.ActionAskAiAgain, "ask again").onlyWhen(asksAgain),
		keyOf(cfg.ScopeDialog, keymap.ActionCopyAiReply, "copy reply").onlyWhen(holdsChatText),
		// The panel keeps one row of keys. The rest of them are in the help, under the
		// group of the chat, and the status bar carries them as well.
		keyOf(cfg.ScopeDialog, keymap.ActionInsertAiSQL, "to editor").
			onlyWhen(holdsChatQuery),
		keyOf(cfg.ScopeDialog, keymap.ActionNewAiChat, "new").onlyWhen(takesQuestion),
		keyOf(cfg.ScopeDialog, keymap.ActionShowAiChats, "chats").onlyWhen(takesQuestion),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "close").onlyWhen(notFilters(asksToRun)),
		takesKey(cfg.ScopeDialog, keymap.ActionScrollBack),
		takesKey(cfg.ScopeDialog, keymap.ActionScrollForward),
		takesKey(cfg.ScopeDialog, keymap.ActionPreviousTurn),
		takesKey(cfg.ScopeDialog, keymap.ActionNextTurn),
		takesKey(cfg.ScopeDialog, keymap.ActionChatToNotebook),
	},
	app.OverlayAiChats: {
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "open"),
		keyOf(cfg.ScopeDialog, keymap.ActionListSecondary, "delete"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	},
}

// The names of the key groups of the import card. Each stage reads a set of its own.
const (
	importPickGroup   = "import-pick"
	importFormGroup   = "import"
	importReviewGroup = "import-review"
)

// The names of the key groups of the dump card: the file picker of a restore, and the form.
const (
	dumpPickGroup = "dump-pick"
	dumpFormGroup = "dump"
)

// settingsGroup is the name of the key group of the settings screen.
const settingsGroup = "settings"

// The keys of the three stages of an import: the file picker, the form, and the review.
var (
	importPickKeySpecs = []keySpec{
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "file", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionOpenDirectory, "open the directory"),
		keyOf(cfg.ScopeDialog, keymap.ActionLeaveDirectory, "go up"),
		{chord: ".", label: "hidden"},
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "choose"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}
	importFormKeySpecs = []keySpec{
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "field", ""),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionApplyStep, "").withLabel(describeImportStepOf),
		keyOf(cfg.ScopeDialog, keymap.ActionSaveForm, "").withLabel(describeImportAdvanceOf),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}
	importReviewKeySpecs = []keySpec{
		keyOf(cfg.ScopeDialog, keymap.ActionApplyStep, "").withLabel(describeImportRunOf),
		keyOf(cfg.ScopeDialog, keymap.ActionSaveForm, "").withLabel(describeImportRunOf),
		keyOf(cfg.ScopeDialog, keymap.ActionStepBack, "back to the form"),
	}
)

// The keys of the form of a dump and of a restore. The picker of a restore reads the keys of
// the picker of an import.
var dumpFormKeySpecs = []keySpec{
	pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "field", "").
		onlyWhen(dumpsTables),
	pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", "").
		onlyWhen(dumpsTables),
	keyOf(cfg.ScopeDialog, keymap.ActionApplyStep, "").withLabel(describeDumpStepOf),
	keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
}

// The keys of a query builder tab: the ones on the border of the pane, and the ones an
// empty builder names in its body.
var (
	builderBorderKeySpecs = []keySpec{
		keyOf(cfg.ScopeBuilder, keymap.ActionPickColumn, "pick"),
		keyOf(cfg.ScopeBuilder, keymap.ActionEditBuilderRow, "aggregate and sort"),
		keyOf(cfg.ScopeBuilder, keymap.ActionAddBuilderTable, "table or join"),
		keyOf(cfg.ScopeBuilder, keymap.ActionAddBuilderFilter, "where"),
		keyOf(cfg.ScopeBuilder, keymap.ActionDropBuilderRow, "drop"),
		keyOf(cfg.ScopeBuilder, keymap.ActionSendToEditor, "to editor"),
	}
	builderEmptyKeySpecs = []keySpec{
		keyOf(cfg.ScopeBuilder, keymap.ActionAddBuilderTable, "add a table"),
	}
)

// The keys of the two screens that have no connection: the picker of the profiles, and the
// field the password is typed into.
var (
	pickerKeySpecs = []keySpec{
		takesKey(cfg.ScopeDialog, keymap.ActionClose),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "").withLabel(describePickerChoice).
			onlyWhen(choosesPickerRow),
		keyOf(cfg.ScopeDialog, keymap.ActionNewConnection, "new").onlyWhen(listsConnections),
		keyOf(cfg.ScopeDialog, keymap.ActionEditConnection, "edit").onlyWhen(picksConnection),
		keyOf(cfg.ScopeDialog, keymap.ActionDeleteConnection, "delete").onlyWhen(picksConnection),
		keyOf(cfg.ScopeDialog, keymap.ActionDuplicateConnection, "duplicate").onlyWhen(picksConnection),
		keyOf(cfg.ScopeDialog, keymap.ActionFilterConnections, "filter").
			onlyWhen(offersPickerFilter),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "keep the filter").
			onlyWhen(filtersConnections),
	}
	passwordKeySpecs = []keySpec{
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "").withLabel(describePasswordUse),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
		takesKey(cfg.ScopeDialog, keymap.ActionPreviousField),
		takesKey(cfg.ScopeDialog, keymap.ActionNextField),
		takesKey(cfg.ScopeDialog, keymap.ActionToggleValue),
	}
	settingsKeySpecs = []keySpec{
		pairOf(cfg.ScopeList, keymap.ActionCursorUp, keymap.ActionCursorDown, "move", ""),
		keyOf(cfg.ScopeDialog, keymap.ActionNextValue, "rows").onlyWhen(showsSections),
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousValue, keymap.ActionNextValue, "change", "").
			onlyWhen(stepsSettingValue),
		keyOf(cfg.ScopeDialog, keymap.ActionPreviousValue, "back").
			onlyWhen(leavesSettingPage),
		keyOf(cfg.ScopeDialog, keymap.ActionPreviousValue, "sections").
			onlyWhen(leavesSettingRows),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "").
			withLabel(describeSettingsChoose).onlyWhen(opensSettingRow),
		takesKey(cfg.ScopeDialog, keymap.ActionNextField),
		takesKey(cfg.ScopeDialog, keymap.ActionPreviousField),
		takesKey(cfg.ScopeDialog, keymap.ActionToggleValue),
		takesKey(cfg.ScopeList, keymap.ActionCursorFirstRow),
		takesKey(cfg.ScopeList, keymap.ActionCursorLastRow),
		keyOf(cfg.ScopeDialog, keymap.ActionListModels, "models").onlyWhen(picksAgentModel),
		keyOf(cfg.ScopeDialog, keymap.ActionSearchSettings, "search").onlyWhen(opensSettingsSearch),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "").withLabel(describeSettingsClose),
	}
	connectionFormKeySpecs = []keySpec{
		pairOf(cfg.ScopeDialog, keymap.ActionPreviousField, keymap.ActionNextField, "field", ""),
		takesKey(cfg.ScopeDialog, keymap.ActionPreviousValue),
		takesKey(cfg.ScopeDialog, keymap.ActionNextValue),
		takesKey(cfg.ScopeList, keymap.ActionChooseRow),
		keyOf(cfg.ScopeList, keymap.ActionChooseRow, "pick the file").onlyWhen(picksFormFile),
		keyOf(cfg.ScopeDialog, keymap.ActionTestConnection, "test"),
		keyOf(cfg.ScopeDialog, keymap.ActionSaveForm, "save"),
		keyOf(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}
)

// The keys of the strips and the borders of a pane.
var (
	tabRowKeySpecs = []keySpec{
		keyOf(cfg.ScopeGlobal, keymap.ActionNewQueryTab, "new"),
		pairOf(cfg.ScopeGlobal, keymap.ActionPreviousTab, keymap.ActionNextTab, "tab", " ").
			onlyWhen(showsManyTabs),
		keyOf(cfg.ScopeGlobal, keymap.ActionActivateTab, "go").onlyWhen(showsManyTabs),
		keyOf(cfg.ScopeGlobal, keymap.ActionNameTab, "name").onlyWhen(namesTab),
		keyOf(cfg.ScopeGlobal, keymap.ActionCloseTab, "close").onlyWhen(showsManyTabs),
		keyOf(cfg.ScopeGlobal, keymap.ActionToggleSplitView, "split").withLabel(describeSplitKey),
	}
	statementStripKeySpecs = []keySpec{
		readoutOf(readSceneText),
		pairOf(cfg.ScopeGlobal, keymap.ActionPreviousStatement, keymap.ActionNextStatement, "result", " "),
	}
	viewStripKeySpecs = []keySpec{
		pairOf(cfg.ScopeGlobal, keymap.ActionPreviousView, keymap.ActionNextView, "view", " "),
	}
	planStripKeySpecs = []keySpec{
		firstChordOf(cfg.ScopePlan, keymap.ActionToggleRawPlan, "").withLabel(describePlanForm),
		firstChordOf(cfg.ScopePlan, keymap.ActionCopyPlan, "copy"),
		firstChordOf(cfg.ScopePlan, keymap.ActionAiCheckPlan, "ask AI"),
	}
	planCostKeySpecs = []keySpec{
		firstChordOf(cfg.ScopeGlobal, keymap.ActionExplainAnalyze, "actual times"),
	}
	runningKeySpecs = []keySpec{
		firstChordOf(cfg.ScopeGlobal, keymap.ActionCancelQuery, "stop").onlyWhen(stopsRunning),
	}
	editorAiKeySpecs = []keySpec{
		iconKeyOf(cfg.ScopeGlobal, keymap.ActionAiFixError, cfg.IconAi, "explain the failure").
			onlyWhen(failedLastRun),
		iconKeyOf(cfg.ScopeGlobal, keymap.ActionAiFixError, cfg.IconAi, "explain the error").
			onlyWhen(showsFault),
		iconKeyOf(cfg.ScopeGlobal, keymap.ActionShowAiChat, cfg.IconAi, "ask for a query").
			onlyWhen(editsNothing),
		iconKeyOf(cfg.ScopeGlobal, keymap.ActionSendToAi, cfg.IconAi, "ask about the statement").
			onlyWhen(asksAboutStatement),
	}
)

// notFilters returns the opposite of a state.
func notFilters(when func(keyScene) bool) func(keyScene) bool {
	return func(scene keyScene) bool { return !when(scene) }
}

func filtersHelp(scene keyScene) bool {
	return scene.model.readOverlayTerm(scene.overlay) != ""
}

func describeHelpMatches(scene keyScene) string {
	found := scene.model.paletteService.ReadHelp(scene.model.readOverlayTerm(scene.overlay))
	return format.FormatCountOf(int64(len(found)), "match", "matches")
}

func readOverlayNotice(scene keyScene) string {
	return scene.overlay.Notice
}

// readSceneText returns the readout the caller measured.
func readSceneText(scene keyScene) string {
	return scene.text
}

func picksCellValue(scene keyScene) bool {
	return len(scene.overlay.Cell.Choices) > 0
}

func editsJSONCell(scene keyScene) bool {
	return !picksCellValue(scene) && format.IsJSONType(scene.overlay.Cell.Column.DataType)
}

func showsLocks(scene keyScene) bool {
	return len(scene.overlay.Server.Locks) > 0
}

func describeImportStepOf(scene keyScene) string {
	return describeImportStep(scene.overlay)
}

func describeImportAdvanceOf(scene keyScene) string {
	return app.DescribeImportAdvance(scene.overlay.Transfer.Import)
}

func describeImportRunOf(scene keyScene) string {
	return app.DescribeImportRun(scene.overlay.Transfer.Import)
}

func describeDumpStepOf(scene keyScene) string {
	return app.DescribeDumpStep(scene.overlay.Transfer.Dump)
}

// dumpsTables is true for the card of a dump, which has rows a restore has not.
func dumpsTables(scene keyScene) bool {
	return scene.overlay.Transfer.Dump.Mode == app.DumpWrite
}

func scrollsCard(scene keyScene) bool { return scene.scrolls }

// pointsAtRow is true while the field under the cursor of the row card is a foreign key.
func pointsAtRow(scene keyScene) bool {
	if scene.model == nil || scene.model.Active() == nil {
		return false
	}
	_, column, found := readRowDetailField(scene.overlay)
	if !found {
		return false
	}
	_, points := build.FindForeignKeyTarget(
		scene.model.Active().Active().Target.ForeignKeys, column.Name)
	return points
}

// blocksChat is true where the chat cannot answer and has no conversation yet.
func blocksChat(scene keyScene) bool {
	return scene.model != nil && scene.model.blocksChat(readSceneChat(scene))
}

// takesQuestion is true where the field of the chat takes a question.
func takesQuestion(scene keyScene) bool {
	return !asksToRun(scene) && !blocksChat(scene)
}

func asksToRun(scene keyScene) bool {
	chat := readSceneChat(scene)
	return chat != nil && chat.Pending != nil
}

func writesReply(scene keyScene) bool {
	chat := readSceneChat(scene)
	return chat != nil && chat.IsStreaming()
}

// readSceneChat returns the conversation of the scene, from the panel or the connection.
func readSceneChat(scene keyScene) *app.Chat {
	if scene.chat != nil {
		return scene.chat
	}
	if scene.connection != nil {
		return scene.connection.Chat
	}
	return nil
}

// describePasswordUse returns what the typed password does: it tests the connection form,
// or it opens the connection.
func describePasswordUse(scene keyScene) string {
	if scene.model.picker.testsForm {
		return "test"
	}
	return "connect"
}

// listsConnections is true while the filter field has no focus, so the letter keys run the
// actions of the card.
func listsConnections(scene keyScene) bool {
	return !scene.model.picker.filtersList()
}

// offersPickerFilter is true while the list holds connections or an active filter term.
func offersPickerFilter(scene keyScene) bool {
	return listsConnections(scene) &&
		(len(scene.model.workspace.ListProfiles()) > 0 || scene.model.picker.readFilterTerm() != "")
}

// picksConnection is true while the letter keys run the actions of the card and the cursor
// is on a profile.
func picksConnection(scene keyScene) bool {
	row, found := scene.model.pickedRow()
	return listsConnections(scene) && found && !row.IsGroup()
}

// choosesPickerRow is false on an empty list, or on a group header under a filter.
func choosesPickerRow(scene keyScene) bool {
	row, found := scene.model.pickedRow()
	return found && (!row.IsGroup() || scene.model.picker.readFilterTerm() == "")
}

// describePickerChoice returns the Enter label for the row under the cursor.
func describePickerChoice(scene keyScene) string {
	row, found := scene.model.pickedRow()
	if !found || !row.IsGroup() {
		return "connect"
	}
	if scene.model.picker.folded[row.Group] {
		return "unfold"
	}
	return "fold"
}

func filtersConnections(scene keyScene) bool {
	return scene.model.picker.filtersList()
}

// asksAgain is true where the chat has a question to ask again, which is one that failed or
// one that was stopped.
func asksAgain(scene keyScene) bool {
	if scene.chat == nil || asksToRun(scene) || scene.chat.IsStreaming() {
		return false
	}
	_, held := scene.chat.FindLastQuestion()
	return held
}

// holdsChatText is true where the chat has a reply to copy.
func holdsChatText(scene keyScene) bool {
	if scene.chat == nil || asksToRun(scene) {
		return false
	}
	_, held := scene.chat.FindLastReply()
	return held
}

// holdsChatQuery is true where the chat has written a statement, which is what the key that
// fills the editor needs.
func holdsChatQuery(scene keyScene) bool {
	if scene.chat == nil || asksToRun(scene) {
		return false
	}
	_, held := scene.chat.FindLastQuery()
	return held
}

// picksAgentModel is true while the chat of the settings screen sends to an agent, which is
// the only source with a model list to read.
func picksAgentModel(scene keyScene) bool {
	held := scene.model.settingsForm
	return held != nil && held.EditedAgent() != ""
}

// showsSections is true while the sections have the keyboard.
func showsSections(scene keyScene) bool {
	held := scene.model.settingsForm
	return held != nil && held.Pane == paneSections
}

// stepsSettingValue is true where the row under the caret steps through a list of values.
func stepsSettingValue(scene keyScene) bool {
	held := scene.model.settingsForm
	if held == nil || held.Pane != paneItems || held.IsSearching() {
		return false
	}
	item, found := held.FocusedItem()
	return found && item.Kind == cfg.SettingChoice
}

// leavesSettingRows is true where the arrow that steps a value gives the keyboard back to
// the sections.
func leavesSettingRows(scene keyScene) bool {
	held := scene.model.settingsForm
	return held != nil && held.Pane == paneItems && len(held.Path) == 0 &&
		!held.IsSearching() && !stepsSettingValue(scene)
}

// editsJSONText is true while the cell editor draws the text of a JSON cell.
func editsJSONText(scene keyScene) bool {
	return editsJSONCell(scene) && scene.overlay.JSONTree == nil
}

// showsJSONTree is true while a cell card draws its JSON as a tree.
func showsJSONTree(scene keyScene) bool {
	return scene.overlay.JSONTree != nil
}

// offersJSONTree is true while a cell card draws the tree, or holds an object or an array it
// can draw as one.
func offersJSONTree(scene keyScene) bool {
	if scene.overlay.JSONTree != nil {
		return true
	}
	_, note := readJSONContainer(scene.overlay)
	return note == ""
}

// describeJSONTreeToggle returns the form the toggle of a cell card switches to.
func describeJSONTreeToggle(scene keyScene) string {
	if scene.overlay.JSONTree != nil {
		return "text"
	}
	return "tree"
}

// opensSettingsSearch is true while the search field is closed.
func opensSettingsSearch(scene keyScene) bool {
	held := scene.model.settingsForm
	return held != nil && held.Pane != paneSearch
}

// opensSettingRow is true where Enter has something to do: a section to open, or a row to
// change, to type into or to run.
func opensSettingRow(scene keyScene) bool {
	held := scene.model.settingsForm
	switch {
	case held == nil:
		return false
	case held.Pane == paneSections:
		return true
	case held.Pane == paneSearch:
		return len(held.Found) > 0
	}
	if item, found := held.FocusedItem(); found && item.Key == logEntryKey {
		return false
	}
	return !stepsSettingValue(scene)
}

// describeSettingsChoose returns what Enter does to the row under the caret.
func describeSettingsChoose(scene keyScene) string {
	held := scene.model.settingsForm
	switch {
	case held == nil || held.Pane == paneSections:
		return "open the section"
	case held.Pane == paneSearch:
		return "results"
	case held.IsSearching():
		return "go to"
	}
	item, found := held.FocusedItem()
	if !found {
		return "open"
	}
	switch item.Kind {
	case cfg.SettingToggle, cfg.SettingChoice:
		return "change"
	case cfg.SettingAction:
		return "run"
	case cfg.SettingGroup:
		return "open"
	}
	return "type"
}

// describeSettingsClose returns what Escape does from the page on show.
// promptAnswers are the labels of the key that takes a prompt, by the kind of the prompt.
var promptAnswers = map[app.PromptKind]string{
	app.PromptTabName: "rename", app.PromptCellName: "rename",
	app.PromptNotebookRename: "rename", app.PromptNotebookName: "create",
	app.PromptWhere: "apply", app.PromptBuilderFilter: "apply",
	app.PromptSearch: "search", app.PromptFind: "find", app.PromptReplace: "replace",
	app.PromptGoToColumn: "go", app.PromptAiNotebook: "build",
	app.PromptNotebookReport: "write", app.PromptNotebookExport: "write",
	app.PromptOpenSQLFile: "open",
	app.PromptDataSearch:  "search", app.PromptTableCopyName: "to editor",
	app.PromptThemeImport: "import",
}

func describePromptAnswer(scene keyScene) string {
	if scene.overlay.Prompt == app.PromptQuestion {
		return scene.overlay.Yes
	}
	if label, found := promptAnswers[scene.overlay.Prompt]; found {
		return label
	}
	return "save"
}

// describeDiagramClose returns "back" while the diagram has followed a table.
func describeDiagramClose(scene keyScene) string {
	if len(scene.model.diagramCards[scene.model.ActiveID()].trail) > 0 {
		return "back"
	}
	return "close"
}

func describeSettingsClose(scene keyScene) string {
	held := scene.model.settingsForm
	if held != nil && (len(held.Path) > 0 || held.Pane == paneItems || held.Search != nil) {
		return "back"
	}
	return "close"
}

// leavesSettingPage is true where the arrow that steps a value back closes a page instead.
func leavesSettingPage(scene keyScene) bool {
	held := scene.model.settingsForm
	return held != nil && len(held.Path) > 0 && !stepsSettingValue(scene)
}

func splitsView(scene keyScene) bool {
	return scene.model != nil && scene.model.split.open
}

func describeSplitKey(scene keyScene) string {
	if splitsView(scene) {
		return "close split"
	}
	return "split"
}

func showsManyTabs(scene keyScene) bool {
	return scene.connection != nil && len(scene.connection.Tabs) > 1
}

func namesTab(scene keyScene) bool {
	return scene.tab != nil &&
		(scene.tab.Kind == app.TabQuery || scene.tab.Kind == app.TabNotebook)
}

// describeResultToggle returns the label of the key that shows or hides the result pane.
func describeResultToggle(visible bool) string {
	if visible {
		return "hide the result"
	}
	return "show the result"
}

func describePlanForm(scene keyScene) string {
	return describePlanToggle(scene.tab.RawPlan)
}

// describePlanToggle returns the label of the key that switches the form of the plan.
func describePlanToggle(rawPlan bool) string {
	if rawPlan {
		return "the plan tree"
	}
	return "the raw plan"
}

func stopsRunning(scene keyScene) bool {
	return keymap.AnswersFor(scene.connection.Session.Capabilities(), keymap.NeedsCancelsRunning)
}

func failedLastRun(scene keyScene) bool {
	return scene.tab.ReadLastRunError() != ""
}

func showsFault(scene keyScene) bool {
	return !failedLastRun(scene) && scene.hasFault
}

func editsNothing(scene keyScene) bool {
	return !failedLastRun(scene) && !showsFault(scene) &&
		strings.TrimSpace(scene.tab.Editor.Text) == ""
}

func asksAboutStatement(scene keyScene) bool {
	return !failedLastRun(scene) && !showsFault(scene) &&
		strings.TrimSpace(scene.tab.Editor.Text) != ""
}

// The keys of a notebook, which the status bar draws while the cell list or one cell holds
// the keyboard.
var (
	notebookListHintSpecs = []keySpec{
		pairOf(cfg.ScopeNotebook, keymap.ActionCursorUp, keymap.ActionCursorDown, "move", ""),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionEditCellSource, "").withLabel(describeCellEdit),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionRunCell, "run"),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionRunFromCell, "run below"),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionRunBatch, "run all"),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionAddCellBelow, "add a cell"),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionSetCellKind, "kind"),
		firstChordOf(cfg.ScopeNotebook, keymap.ActionToggleCellOutput, "fold"),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionSaveQuery, "save"),
	}
	cellEditorHintSpecs = []keySpec{
		firstChordOf(cfg.ScopeEditor, keymap.ActionLeaveCell, "back to the cells"),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run this cell").onlyWhen(editsSQLCell),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionRunBatch, "run all cells"),
		firstChordOf(cfg.ScopeEditor, keymap.ActionFindInStatement, "find or replace").
			onlyWhen(editsSQLCell),
		firstChordOf(cfg.ScopeDialog, keymap.ActionAcceptCompletion, "complete").onlyWhen(editsSQLCell),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionSaveQuery, "save"),
		firstChordOf(cfg.ScopeGlobal, keymap.ActionToggleResult, "").
			withLabel(func(scene keyScene) string { return describeResultToggle(scene.resultVisible) }),
	}
)

// sortsSessions is true while the session list of the server activity card is sorted.
func sortsSessions(scene keyScene) bool {
	return scene.overlay.View.SortBy != app.ActivityByServer
}

// describeIdleToggle returns the label of the key that hides or shows the idle sessions.
func describeIdleToggle(scene keyScene) string {
	if scene.overlay.View.HidesIdle {
		return "show idle"
	}
	return "hide idle"
}

func describeCellEdit(scene keyScene) string {
	if scene.cellKind == notebook.CellChart {
		return "chart form"
	}
	return "edit"
}

func editsSQLCell(scene keyScene) bool {
	return scene.cellKind == notebook.CellSQL
}

// buildNotebookHints returns the keys of the status bar while the cell list of a notebook
// holds the keyboard.
func (model *Model) buildNotebookHints(context HintContext) []Hint {
	return keepServerHints(model.buildKeyLineOf(notebookListHintSpecs, keyScene{
		cellKind: context.CellKind,
	}).buildHints(), context.Capabilities)
}

// buildCellEditorHints returns the keys of the status bar while one cell of a notebook holds
// the caret.
// buildBuilderHints returns the bar of a builder tab: the keys of the diagram, and the run.
func (model *Model) buildBuilderHints(capabilities core.Capabilities) []Hint {
	keys := hintList{}
	keys.add(model.buildHint(
		capabilities, cfg.ScopeBuilder, keymap.ActionAddBuilderTable, "table or join"))
	keys.add(model.buildHint(capabilities, cfg.ScopeBuilder, keymap.ActionPickColumn, "pick"))
	keys.add(model.buildHint(
		capabilities, cfg.ScopeBuilder, keymap.ActionEditBuilderRow, "aggregate and sort"))
	keys.add(model.buildHint(capabilities, cfg.ScopeBuilder, keymap.ActionAddBuilderFilter, "where"))
	keys.add(model.buildHint(capabilities, cfg.ScopeBuilder, keymap.ActionDropBuilderRow, "drop"))
	keys.add(model.buildHint(capabilities, cfg.ScopeGlobal, keymap.ActionRunAtCursor, "run"))
	keys.add(model.buildHint(capabilities, cfg.ScopeBuilder, keymap.ActionSendToEditor, "to editor"))
	return keys.build()
}

func (model *Model) buildCellEditorHints(context HintContext) []Hint {
	return keepServerHints(model.buildKeyLineOf(cellEditorHintSpecs, keyScene{
		cellKind: context.CellKind, resultVisible: context.ResultVisible,
	}).buildHints(), context.Capabilities)
}

// keyGroups is the specs of every card and every screen, by the name the key matching and
// the conflict check use. A name that is a card is the kind of the card.
var keyGroups = func() map[string][]keySpec {
	groups := map[string][]keySpec{
		"picker":          pickerKeySpecs,
		"form":            connectionFormKeySpecs,
		settingsGroup:     settingsKeySpecs,
		"password":        passwordKeySpecs,
		importPickGroup:   importPickKeySpecs,
		importFormGroup:   importFormKeySpecs,
		importReviewGroup: importReviewKeySpecs,
		dumpPickGroup:     importPickKeySpecs,
		dumpFormGroup:     dumpFormKeySpecs,
	}
	for kind, specs := range cardKeySpecs {
		groups[string(kind)] = specs
	}
	return groups
}()

// describeOverlayGroup returns the name of the key group of this card. The import card and
// the dump card read a set of their own at each stage, so each stage is a group.
func describeOverlayGroup(overlay app.Overlay) string {
	if overlay.Kind == app.OverlayDump {
		if overlay.Transfer.Dump.Stage == app.DumpPick {
			return dumpPickGroup
		}
		return dumpFormGroup
	}
	if overlay.Kind != app.OverlayImport {
		return string(overlay.Kind)
	}
	switch overlay.Transfer.Import.Stage {
	case app.ImportPick:
		return importPickGroup
	case app.ImportReview:
		return importReviewGroup
	}
	return importFormGroup
}
