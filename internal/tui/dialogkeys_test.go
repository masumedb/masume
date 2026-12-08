package tui

import (
	"maps"
	"slices"
	"testing"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

func TestTheKeyLinesOfEveryCardReadTheActionsOfTheCard(t *testing.T) {
	if names := slices.Sorted(maps.Keys(keyGroups)); !slices.Equal(names, keymap.ListDialogNames()) {
		t.Fatalf("the key lines are for %v, and keymap lists %v", names, keymap.ListDialogNames())
	}
	for name, specs := range keyGroups {
		read := map[keymap.ActionID]bool{}
		for _, action := range keymap.CollectScopeActions(cfg.ScopeList) {
			read[action] = true
		}
		for _, spec := range specs {
			for _, action := range spec.listActions() {
				if action != "" {
					read[action] = true
				}
			}
		}
		listed := map[keymap.ActionID]bool{}
		for _, action := range keymap.FindDialogActions(name) {
			listed[action] = true
		}
		if !maps.Equal(read, listed) {
			t.Errorf("the key line of %q reads %v, and keymap lists %v",
				name, slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(listed)))
		}
	}
}
