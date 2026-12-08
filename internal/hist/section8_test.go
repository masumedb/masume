package hist

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenHandlesSpecialURICharsAndRoundTripsNotebookState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hist#1?%20.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", path, err)
	}
	defer func() { _ = store.Close() }()

	ws := SavedWorkspace{
		Change: 1,
		Tabs: []SavedTab{{
			Kind: "notebook",
			State: SavedTabState{
				Cell:   3,
				Folded: []string{"c1", "c4"},
			},
		}},
	}
	if err := store.SaveWorkspace("shop", ws); err != nil {
		t.Fatalf("SaveWorkspace failed: %v", err)
	}
	loaded, found, err := store.FindWorkspace("shop")
	if err != nil || !found {
		t.Fatalf("FindWorkspace failed: found=%v err=%v", found, err)
	}
	if len(loaded.Tabs) != 1 || loaded.Tabs[0].State.Cell != 3 || !slices.Equal(loaded.Tabs[0].State.Folded, []string{"c1", "c4"}) {
		t.Errorf("loaded notebook state = %+v, want Cell=3 Folded=[c1 c4]", loaded.Tabs)
	}
}
