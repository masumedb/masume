package keymap

import (
	"maps"
	"slices"

	"github.com/masumedb/masume/internal/cfg"
)

// dialogKeys is the actions each card and screen reads, by the name of the card or the screen.
// A card is named by its overlay kind.
var dialogKeys = map[string][]ActionID{
	"action-menu": {ActionClose},
	"activity": {
		ActionStopSession, ActionListSecondary, ActionSortSessions, ActionReverseSort,
		ActionToggleIdle, ActionFoldRow, ActionUnfoldRow, ActionClose,
	},
	"ai-chat": {
		ActionAnswerYes, ActionAnswerNo, ActionSendQuestion, ActionWriteNewline, ActionStopAiReply,
		ActionAskAiAgain, ActionCopyAiReply, ActionInsertAiSQL, ActionNewAiChat, ActionShowAiChats,
		ActionClose, ActionScrollBack, ActionScrollForward, ActionPreviousTurn, ActionNextTurn,
		ActionChatToNotebook,
	},
	"ai-chats": {ActionListSecondary, ActionClose},
	"builder-field": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionApplyStep, ActionClose,
	},
	"builder-join": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionApplyStep, ActionClose,
	},
	"builder-tables": {ActionClose},
	"cell":           {ActionCopyValue, ActionToggleJSONTree, ActionCopyPath, ActionClose},
	"cell-edit": {
		ActionSaveCell, ActionPrettifyJSON, ActionSetNull, ActionSetEmpty, ActionSetDefault,
		ActionToggleJSONTree, ActionEditCell, ActionInsertRow, ActionToggleDelete, ActionClose,
	},
	"changes": {ActionApplyChanges, ActionDiscardChanges, ActionToggleStatements, ActionClose},
	"chart": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue, ActionSaveForm,
		ActionClose,
	},
	"choice":          {ActionClose},
	"columns":         {ActionToggleValue, ActionKeepOnlyValue, ActionKeepAllValues, ActionClose},
	"confirm":         {ActionAnswerYes, ActionAnswerNo, ActionClose},
	"connection-info": {ActionSwitchConnection, ActionClose},
	"copy-menu":       {ActionClose},
	"diagram": {
		ActionScrollLeft, ActionScrollRight, ActionPreviousTable, ActionNextTable,
		ActionFollowTable, ActionCopyValue, ActionClose,
	},
	"dump": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionApplyStep, ActionClose,
	},
	"dump-pick": {ActionOpenDirectory, ActionLeaveDirectory, ActionClose},
	"export": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionWriteExport, ActionClose,
	},
	"form": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionTestConnection, ActionSaveForm, ActionClose,
	},
	"help":    {ActionClose},
	"history": {ActionRunWithValues, ActionOpenInNewTab, ActionClose},
	"import": {
		ActionPreviousField, ActionNextField, ActionPreviousValue, ActionNextValue,
		ActionApplyStep, ActionSaveForm, ActionClose,
	},
	"import-pick":   {ActionOpenDirectory, ActionLeaveDirectory, ActionClose},
	"import-review": {ActionApplyStep, ActionSaveForm, ActionStepBack},
	"message":       {ActionClose},
	"notebooks": {
		ActionOpenInNewTab, ActionNewConnection, ActionEditConnection, ActionDeleteConnection,
		ActionClose,
	},
	"object-menu": {ActionClose},
	"palette":     {ActionClose},
	"parameters":  {ActionRunWithValues, ActionPrettifyJSON, ActionClose},
	"password":    {ActionClose, ActionPreviousField, ActionNextField, ActionToggleValue},
	"picker": {
		ActionClose, ActionNewConnection, ActionEditConnection, ActionDeleteConnection,
		ActionDuplicateConnection, ActionFilterConnections,
	},
	"prompt": {ActionReplaceInStatement, ActionClose},
	"row-detail": {
		ActionPreviousRow, ActionNextRow, ActionEditCell, ActionFollowForeignKey, ActionCopyValue,
		ActionClose,
	},
	"saved": {ActionRunWithValues, ActionOpenInNewTab, ActionListSecondary, ActionClose},
	"settings": {
		ActionNextValue, ActionPreviousValue, ActionNextField, ActionPreviousField,
		ActionToggleValue, ActionListModels, ActionSearchSettings, ActionClose,
	},
	"theme-picker": {ActionClose},
	"value-filter": {ActionToggleValue, ActionKeepOnlyValue, ActionKeepAllValues, ActionClose},
	"write-plan":   {ActionAnswerYes, ActionAnswerNo, ActionClose},
}

// actionsByDialog is the actions each card and screen reads, for the key matching and the
// conflict check. Every card also reads the keys of a list, which reach it only while it draws
// rows: the matching searches the list scope for such a card alone.
var actionsByDialog = func() map[string][]ActionID {
	listActions := CollectScopeActions(cfg.ScopeList)
	actions := map[string][]ActionID{}
	for name, own := range dialogKeys {
		held := slices.Clone(listActions)
		for _, action := range own {
			if !slices.Contains(held, action) {
				held = append(held, action)
			}
		}
		actions[name] = held
	}
	return actions
}()

// FindDialogActions returns the actions the card or the screen of this name reads.
func FindDialogActions(name string) []ActionID {
	return actionsByDialog[name]
}

// ListDialogNames returns every card and screen name, sorted.
func ListDialogNames() []string {
	return slices.Sorted(maps.Keys(actionsByDialog))
}

// NamesDialogAction is true where the card or the screen of this name reads the action as a
// key of its own, apart from the keys of a list.
func NamesDialogAction(name string, id ActionID) bool {
	return slices.Contains(dialogKeys[name], id)
}
