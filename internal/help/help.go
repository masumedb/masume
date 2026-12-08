// Package help holds the help rows of every action, grouped by task, and the key list of the
// settings screen.
package help

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

// Entry is one help row with an action and its keys.
type Entry struct {
	Scope   cfg.KeyScope
	Actions []keymap.ActionID
	// Keys is the displayed text for keys outside the registry.
	Keys string
	// Text is empty on the first row of one action. That row draws the label of the action.
	Text string
}

// ReadText returns the text of a help row.
func ReadText(entry Entry) string {
	if entry.Text != "" || len(entry.Actions) != 1 {
		return entry.Text
	}
	action, _ := keymap.FindAction(entry.Scope, entry.Actions[0])
	return action.Label
}

// Section is one titled group of help rows.
type Section struct {
	Title   string
	Entries []Entry
}

// Sections are the groups the help draws, in order.
var Sections = []Section{
	{
		Title: "tabs",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNewQueryTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionActivateTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionPreviousTab, keymap.ActionNextTab}, Text: "previous or next tab"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionMoveTabLeft}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionMoveTabRight}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNameTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionCloseTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionReopenTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRevealSQL}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionToggleSidebar}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionToggleResult}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionToggleEditor}},
		},
	},
	{
		Title: "connections",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionOpenPicker}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowConnectionInfo}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionPreviousConnection, keymap.ActionNextConnection}, Text: "switch connection"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionGoToConnection}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSwitchDatabase}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionCloseConnection}},
		},
	},
	{
		Title: "panes",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionFocusNextPane}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionFocusPreviousPane}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionToggleSplitView}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionFocusOtherSide}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionFlipSplitView}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionMoveTabToOtherSide}},
			{Keys: "drag a tab onto a side", Text: "show the tab on that side"},
		},
	},
	{
		Title: "tree",
		Entries: []Entry{
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown}, Text: "move in the tree"},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow}, Text: "go to the first or the last row"},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionFoldRow, keymap.ActionUnfoldRow}, Text: "fold and unfold a row"},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionOpenNode}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionOpenInNewTab}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionDescribeTable}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionObjectMenu}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionFilterTree}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionToggleFavourite}},
			{Scope: cfg.ScopeTree, Actions: []keymap.ActionID{keymap.ActionToggleSystemSchemas}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRefreshObjects}},
		},
	},
	{
		Title: "grid",
		Entries: []Entry{
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown}, Text: "go to another row"},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCursorLeft, keymap.ActionCursorRight}, Text: "go to another column"},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow}, Text: "go to the first or the last row"},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionOpenRow}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionViewCell}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionCopyValue}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionFollowForeignKey}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCopyMenu}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionOpenMenu}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCountRows}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionPinResult}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionCompareResult}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionGoToColumn}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionSearchColumns}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionFreezeColumns}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionHideColumn}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionChooseColumns}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionMoveColumnLeft}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionMoveColumnRight}},
			{Keys: "drag a column name", Text: "move the column"},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionToggleMasking}},
			{Keys: "drag", Text: "select text under the pointer"},
		},
	},
	{
		Title: "sort and filter",
		Entries: []Entry{
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionSortColumn}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionAddSortColumn}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionFilterByCell}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionFilterByValues}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionExcludeCell}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionFilterWhere}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionPopFilter}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionClearRewrites}},
		},
	},
	{
		Title: "query",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRunAtCursor}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRunBatch}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionPreviousStatement, keymap.ActionNextStatement}, Text: "previous or next statement in a batch"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionExplain}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionExplainAnalyze}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionCancelQuery}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNextPage}},
			{Scope: cfg.ScopeDocument, Actions: []keymap.ActionID{keymap.ActionOpenNode}},
			{Scope: cfg.ScopeDocument, Actions: []keymap.ActionID{keymap.ActionUnfoldRow, keymap.ActionFoldRow}, Text: "open a field, or fold it and step out"},
			{Scope: cfg.ScopeDocument, Actions: []keymap.ActionID{keymap.ActionCopyValue}},
			{Scope: cfg.ScopeDocument, Actions: []keymap.ActionID{keymap.ActionCopyPath}},
			{Scope: cfg.ScopePlan, Actions: []keymap.ActionID{keymap.ActionToggleRawPlan}},
			{Scope: cfg.ScopePlan, Actions: []keymap.ActionID{keymap.ActionCopyPlan}},
			{Scope: cfg.ScopeDefinition, Actions: []keymap.ActionID{keymap.ActionCopyDefinition}},
			{Scope: cfg.ScopeDefinition, Actions: []keymap.ActionID{keymap.ActionEditDefinition}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowPalette}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowHistory}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowSaved}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionExportCSV}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionExportJSON}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowHelp}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSelectView}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionPreviousView, keymap.ActionNextView}, Text: "go to the previous or the next view"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSaveQuery}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionOpenSQLFile}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSaveSQLFile}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSaveSQLFileAs}},
		},
	},
	{
		Title: "notebooks",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNewNotebookTab}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowNotebooks}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSaveQuery}, Text: "save this notebook to its file"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNotebookRunPolicy}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionWriteNotebookHTML, keymap.ActionWriteNotebookJSON}, Text: "write this notebook as HTML or JSON"},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionWriteCellCSV}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionCursorUp, keymap.ActionCursorDown}, Text: "move between cells"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionEditCellSource}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionLeaveCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionRunCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionRunFromCell}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRunBatch}, Text: "run every cell"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionMarkCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionRunMarkedCells}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionAddCellBelow, keymap.ActionAddCellAbove}, Text: "add a cell below or above"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionSetCellKind}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionNameCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionDeleteCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionUndoCellChange, keymap.ActionRedoCellChange}, Text: "undo or redo a cell change"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionMoveCellUp, keymap.ActionMoveCellDown}, Text: "move the focused cell"},
			{Keys: "drag a cell", Text: "move the cell"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionCopyCell, keymap.ActionCutCell}, Text: "copy or cut the focused cell"},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionPasteCell}},
			{Scope: cfg.ScopeNotebook, Actions: []keymap.ActionID{keymap.ActionToggleCellOutput, keymap.ActionToggleEveryOutput}, Text: "fold one cell, or every cell"},
		},
	},
	{
		Title: "query builder",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionNewBuilderTab}},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionAddBuilderTable}},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionPreviousTable, keymap.ActionNextTable}, Text: "move between tables"},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionCursorUp, keymap.ActionCursorDown}, Text: "move between columns and filters"},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionPickColumn}},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionEditBuilderRow}},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionAddBuilderFilter}},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionDropBuilderRow}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRunAtCursor}, Text: "run the built statement"},
			{Scope: cfg.ScopeBuilder, Actions: []keymap.ActionID{keymap.ActionSendToEditor}},
		},
	},
	{
		Title: "editing rows",
		Entries: []Entry{
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionEditCell}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionInsertRow}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionToggleDelete}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionDuplicateRow}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionUndoChange}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionRedoChange}},
			{Scope: cfg.ScopeGrid, Actions: []keymap.ActionID{keymap.ActionReviewChanges}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionApplyChanges}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionDiscardChanges}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionUndoWrite}},
		},
	},
	{
		Title: "transaction",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionBeginTransaction}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionCommitTransaction}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionRollbackTransaction}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionToggleAutocommit}},
		},
	},
	{
		Title: "writing a statement",
		Entries: []Entry{
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCaretLineStart}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCaretLineEnd}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCaretTextStart, keymap.ActionCaretTextEnd}, Text: "go to the top or the bottom of the statement"},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCaretWordLeft, keymap.ActionCaretWordRight}, Text: "go one word back or forward"},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCaretPageUp, keymap.ActionCaretPageDown}, Text: "go a page up or down"},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionDeleteWordBack}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionDeleteWordForward}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionUndoEdit}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionRedoEdit}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionPasteText}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionFormatSQL}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionToggleWrap}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionCommentLines}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionIndentLines, keymap.ActionOutdentLines}, Text: "indent or outdent the lines"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionAcceptCompletion}},
		},
	},
	{
		Title: "searching the statement",
		Entries: []Entry{
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionFindInStatement}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionReplaceInStatement}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionNextMatch, keymap.ActionPreviousMatch}, Text: "go to the next or the previous match"},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionReplaceMatch}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionToggleWholeWord}},
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionShowCompletion}},
		},
	},
	{
		Title: "selecting text",
		Entries: []Entry{
			{Scope: cfg.ScopeEditor, Actions: []keymap.ActionID{keymap.ActionSelectAll}},
			{Keys: "Shift+Left", Text: "extend the selection one cell left, in the editor"},
			{Keys: "Shift+Right", Text: "extend it one cell right"},
			{Keys: "Shift+Up", Text: "extend it one line up"},
			{Keys: "Shift+Down", Text: "extend it one line down"},
			{Keys: "Shift+Home", Text: "extend it to the start of the line"},
			{Keys: "Shift+End", Text: "extend it to the end of the line"},
			{Keys: "Ctrl+Shift+Left", Text: "extend it one word back"},
			{Keys: "Ctrl+Shift+Right", Text: "extend it one word forward"},
			{Keys: "double click", Text: "select the word under the pointer"},
			{Keys: "triple click", Text: "select the whole line"},
			{Keys: "Ctrl+C", Text: "copy the selection, or quit when nothing is selected"},
		},
	},
	{
		Title: "lists",
		Entries: []Entry{
			{Scope: cfg.ScopeList, Actions: []keymap.ActionID{keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp, keymap.ActionCursorPageDown}, Text: "move through a dialog list"},
			{Scope: cfg.ScopeList, Actions: []keymap.ActionID{keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow}, Text: "go to the first or the last row"},
			{Scope: cfg.ScopeList, Actions: []keymap.ActionID{keymap.ActionChooseRow}},
		},
	},
	{
		Title: "dialogs and forms",
		Entries: []Entry{
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionClose}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionAnswerYes}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionAnswerNo}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionNewConnection}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionEditConnection}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionDeleteConnection}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionDuplicateConnection}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionListModels}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionTestConnection}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSaveForm}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSaveCell}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSetNull}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSetEmpty}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSetDefault}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionPrettifyJSON}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionRunWithValues}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionWriteExport}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionOpenInNewTab}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionListSecondary}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionStopSession}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSortSessions}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionReverseSort}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionToggleIdle}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionToggleValue}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionKeepOnlyValue}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionKeepAllValues}},
		},
	},
	{
		Title: "cards and forms",
		Entries: []Entry{
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionClose}, Text: "close the card on show"},
			{Scope: cfg.ScopeList, Actions: []keymap.ActionID{keymap.ActionChooseRow}, Text: "take the row under the cursor"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionPreviousField, keymap.ActionNextField}, Text: "the row before or after, in a form"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionPreviousValue, keymap.ActionNextValue}, Text: "the value before or after, in a row of choices"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionApplyStep}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionStepBack}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionOpenDirectory, keymap.ActionLeaveDirectory}, Text: "open a directory or go up, in a file picker"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionPreviousRow, keymap.ActionNextRow}, Text: "the row before or after, in the card of one row"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionScrollLeft, keymap.ActionScrollRight}, Text: "pan a diagram sideways"},
		},
	},
	{
		Title: "AI chat",
		Entries: []Entry{
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionShowAiChat}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionSendToAi}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionSendQuestion}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionWriteNewline}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionInsertAiSQL}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionChatToNotebook}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionAskAiAgain}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionCopyAiReply}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionStopAiReply}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionNewAiChat}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionShowAiChats}},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionPreviousTurn, keymap.ActionNextTurn}, Text: "go to the previous or the next turn"},
			{Scope: cfg.ScopeDialog, Actions: []keymap.ActionID{keymap.ActionScrollBack, keymap.ActionScrollForward}, Text: "scroll a page back or forward"},
			{Scope: cfg.ScopePlan, Actions: []keymap.ActionID{keymap.ActionAiCheckPlan}},
			{Scope: cfg.ScopeGlobal, Actions: []keymap.ActionID{keymap.ActionAiFixError}},
			{Keys: "", Text: "more AI prompts in the command palette"},
		},
	},
}

// ResolveSection returns the title of the help section for the focused pane.
func ResolveSection(tab *app.Tab, focus app.Pane, view app.ResultView) string {
	switch focus {
	case app.PaneSidebar:
		return "tree"
	case app.PaneResult:
		if view == app.ViewPlan || view == app.ViewTree {
			return "query"
		}
		return "grid"
	}
	switch tab.Kind {
	case app.TabNotebook:
		return "notebooks"
	case app.TabBuilder:
		return "query builder"
	}
	return "writing a statement"
}

// AiSection is the title of the help section the AI features own.
const AiSection = "AI chat"

// ListSections returns the help groups to draw. The AI group is left out where the features
// are off.
func ListSections(offersAi bool) []Section {
	if offersAi {
		return Sections
	}
	kept := make([]Section, 0, len(Sections))
	for _, section := range Sections {
		if section.Title == AiSection {
			continue
		}
		kept = append(kept, section)
	}
	return kept
}
