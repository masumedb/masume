package help

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

// BuildKeyActions returns every action a chord can be bound to, with the chords it has now
// and what it does. The dialog scope is ordered by the card each action belongs to, so the
// keys of one card stand together.
func BuildKeyActions(registry *keymap.Registry, offersAi bool) []cfg.KeyAction {
	actions := make([]cfg.KeyAction, 0, len(keymap.ListActionKeys()))
	for _, actionKey := range keymap.ListActionKeys() {
		scope, id := cfg.SplitActionKey(actionKey)
		if !offersAi && keymap.IsAiAction(keymap.ActionID(id)) {
			continue
		}
		actions = append(actions, cfg.KeyAction{
			Scope: scope, ID: id, Owner: FindDialogOwner(scope, id),
			Detail: describeActionHelp(scope, keymap.ActionID(id)),
			Chords: cfg.DescribeChordChoice(
				registry.FindActionChords(scope, keymap.ActionID(id))),
		})
	}
	slices.SortStableFunc(actions, func(one, other cfg.KeyAction) int {
		if one.Scope != other.Scope {
			return 0
		}
		return strings.Compare(one.Owner+" "+one.ID, other.Owner+" "+other.ID)
	})
	return actions
}

// sharedDialogOwner stands for a key several cards read, such as the one that closes them.
const sharedDialogOwner = "any card"

// FindDialogOwner returns the card whose keys hold this action alone. A key of no scope but
// the dialog belongs to whichever card is open, and every other scope is one pane, which
// the scope itself already names.
func FindDialogOwner(scope cfg.KeyScope, id string) string {
	if scope != cfg.ScopeDialog {
		return ""
	}
	// The AI features are one set, and every key of that set reaches the panel alone.
	if keymap.IsAiAction(keymap.ActionID(id)) {
		return AiSection
	}
	found := ""
	for _, name := range keymap.ListDialogNames() {
		if !keymap.NamesDialogAction(name, keymap.ActionID(id)) {
			continue
		}
		if found != "" {
			return sharedDialogOwner
		}
		found = name
	}
	if found == "" {
		return sharedDialogOwner
	}
	return strings.ReplaceAll(found, "-", " ")
}

// describeActionHelp returns what one action does, as the help screen says it.
func describeActionHelp(scope cfg.KeyScope, id keymap.ActionID) string {
	if action, known := keymap.FindAction(scope, id); known && action.Label != "" {
		return action.Label
	}
	for _, section := range Sections {
		for _, entry := range section.Entries {
			if entry.Scope != scope {
				continue
			}
			for _, held := range entry.Actions {
				if held == id {
					return ReadText(entry)
				}
			}
		}
	}
	return ""
}
