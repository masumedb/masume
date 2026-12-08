package present

import (
	"testing"

	"github.com/masumedb/masume/internal/core"
)

func readTree(t *testing.T, text string) *JSONTree {
	t.Helper()
	value, isJSON := core.ReadJSON(text)
	if !isJSON {
		t.Fatalf("%q is not JSON", text)
	}
	return NewJSONTree(value)
}

func listKeys(tree *JSONTree) []string {
	keys := []string{}
	for _, row := range tree.ListRows() {
		keys = append(keys, row.Key)
	}
	return keys
}

func TestANewTreeOpensTheRootAndItsFirstLevel(t *testing.T) {
	tree := readTree(t, `{"name":"Ada","tags":["a","b"],"address":{"city":"Riga","zip":{"code":1}}}`)

	keys := listKeys(tree)
	want := []string{"", "name", "tags", "[0]", "[1]", "address", "city", "zip"}
	if len(keys) != len(want) {
		t.Fatalf("the tree draws %v", keys)
	}
	for at := range want {
		if keys[at] != want[at] {
			t.Fatalf("the tree draws %v", keys)
		}
	}
}

func TestFoldingTheChosenContainerHidesItsValues(t *testing.T) {
	tree := readTree(t, `{"tags":["a","b"],"n":1}`)
	tree.Cursor = 1

	tree.SetOpen(false)
	if keys := listKeys(tree); len(keys) != 3 {
		t.Fatalf("the folded tree draws %v", keys)
	}
	tree.Cursor = 2
	tree.SetOpen(false)
	if tree.Cursor != 0 {
		t.Errorf("closing a scalar left the cursor on row %d", tree.Cursor)
	}
}

func TestTheChosenValueIsReplacedRenamedInsertedAndRemoved(t *testing.T) {
	tree := readTree(t, `{"a":1,"b":[true]}`)
	tree.Cursor = 1

	if !tree.ReplaceChosen(`"one"`) || tree.Root.Write() != `{"a":"one","b":[true]}` {
		t.Fatalf("the replace wrote %s", tree.Root.Write())
	}
	if tree.RenameChosen("b") {
		t.Errorf("a rename to the name of another member was kept")
	}
	if !tree.RenameChosen("first") || tree.Root.Write() != `{"first":"one","b":[true]}` {
		t.Fatalf("the rename wrote %s", tree.Root.Write())
	}
	if !tree.InsertAfterChosen() || tree.Root.Write() != `{"first":"one","key":null,"b":[true]}` {
		t.Fatalf("the insert wrote %s", tree.Root.Write())
	}
	if row, _ := tree.FindChosenRow(); row.Key != "key" {
		t.Errorf("the cursor stands on %q after the insert", row.Key)
	}
	tree.Cursor = 4
	if !tree.InsertAfterChosen() || tree.Root.Write() != `{"first":"one","key":null,"b":[true,null]}` {
		t.Fatalf("the item insert wrote %s", tree.Root.Write())
	}
	if !tree.RemoveChosen() || tree.Root.Write() != `{"first":"one","key":null,"b":[true]}` {
		t.Fatalf("the remove wrote %s", tree.Root.Write())
	}
	if WriteJSONPath([]JSONStep{{Name: "b"}, {Index: 0, IsItem: true}}) != "$.b[0]" {
		t.Errorf("the path is written as %s", WriteJSONPath([]JSONStep{{Name: "b"}, {Index: 0, IsItem: true}}))
	}
}
