package present

import (
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/core"
)

// JSONStep is one step from a container to a value inside it: a member name, or an item index.
type JSONStep struct {
	Name   string
	Index  int
	IsItem bool
}

// JSONTreeRow is one drawn row of a JSON tree.
type JSONTreeRow struct {
	Path  []JSONStep
	Depth int
	// Key is the member name, the item index in brackets, or empty for the root.
	Key   string
	Value core.JSONValue
	Open  bool
}

// IsMember is true for a row of an object member.
func (row JSONTreeRow) IsMember() bool {
	return len(row.Path) > 0 && !row.Path[len(row.Path)-1].IsItem
}

// IsContainer is true for an object or an array.
func (row JSONTreeRow) IsContainer() bool {
	return row.Value.IsObject || row.Value.IsArray
}

// JSONTree is a JSON value drawn as a tree: the value, the open containers, and the row under
// the cursor.
type JSONTree struct {
	Root   core.JSONValue
	Opened map[string]bool
	Cursor int
	Offset int
}

// NewJSONTree returns the tree of a value with the root and its first level open.
func NewJSONTree(root core.JSONValue) *JSONTree {
	tree := &JSONTree{Root: root, Opened: map[string]bool{"": true}}
	for _, row := range tree.ListRows() {
		if row.Depth == 1 && row.IsContainer() {
			tree.Opened[BuildJSONPathKey(row.Path)] = true
		}
	}
	return tree
}

// BuildJSONPathKey writes a path as one string, the key of the open containers.
func BuildJSONPathKey(path []JSONStep) string {
	written := strings.Builder{}
	for _, step := range path {
		if step.IsItem {
			written.WriteString("[" + strconv.Itoa(step.Index) + "]")
			continue
		}
		written.WriteString("." + strconv.Quote(step.Name))
	}
	return written.String()
}

// WriteJSONPath writes a path the way a JSON path expression writes it, such as
// `$.items[0].name`.
func WriteJSONPath(path []JSONStep) string {
	written := strings.Builder{}
	written.WriteString("$")
	for _, step := range path {
		if step.IsItem {
			written.WriteString("[" + strconv.Itoa(step.Index) + "]")
			continue
		}
		written.WriteString("." + step.Name)
	}
	return written.String()
}

// DescribeJSONShape returns the size of a container, such as `{3}` or `[2]`, and the written
// form of a scalar.
func DescribeJSONShape(value core.JSONValue) string {
	switch {
	case value.IsObject:
		return "{" + strconv.Itoa(len(value.Members)) + "}"
	case value.IsArray:
		return "[" + strconv.Itoa(len(value.Items)) + "]"
	}
	return value.Scalar
}

// ListRows returns the rows the tree draws: every value whose containers are all open.
func (tree *JSONTree) ListRows() []JSONTreeRow {
	rows := []JSONTreeRow{}
	var walk func(value core.JSONValue, path []JSONStep, key string)
	walk = func(value core.JSONValue, path []JSONStep, key string) {
		open := tree.Opened[BuildJSONPathKey(path)]
		rows = append(rows, JSONTreeRow{Path: path, Depth: len(path), Key: key, Value: value, Open: open})
		if !open {
			return
		}
		for _, member := range value.Members {
			walk(member.Value, appendStep(path, JSONStep{Name: member.Name}), member.Name)
		}
		for at, item := range value.Items {
			walk(item, appendStep(path, JSONStep{Index: at, IsItem: true}), "["+strconv.Itoa(at)+"]")
		}
	}
	walk(tree.Root, nil, "")
	return rows
}

// appendStep returns a new path of the path and one more step.
func appendStep(path []JSONStep, step JSONStep) []JSONStep {
	return append(append(make([]JSONStep, 0, len(path)+1), path...), step)
}

// FindChosenRow returns the row under the cursor.
func (tree *JSONTree) FindChosenRow() (JSONTreeRow, bool) {
	rows := tree.ListRows()
	if tree.Cursor < 0 || tree.Cursor >= len(rows) {
		return JSONTreeRow{}, false
	}
	return rows[tree.Cursor], true
}

// MoveCursor moves the cursor by a number of rows, and keeps it on the tree.
func (tree *JSONTree) MoveCursor(step int) {
	tree.Cursor = min(max(tree.Cursor+step, 0), max(len(tree.ListRows())-1, 0))
}

// SetOpen opens or closes the container under the cursor. Closing a value that is no open
// container moves the cursor to its container.
func (tree *JSONTree) SetOpen(open bool) {
	row, found := tree.FindChosenRow()
	if !found {
		return
	}
	key := BuildJSONPathKey(row.Path)
	if row.IsContainer() && row.Open != open {
		tree.Opened[key] = open
		return
	}
	if open || len(row.Path) == 0 {
		return
	}
	tree.moveTo(row.Path[:len(row.Path)-1])
}

// ToggleOpen opens a closed container under the cursor, and closes an open one.
func (tree *JSONTree) ToggleOpen() {
	if row, found := tree.FindChosenRow(); found && row.IsContainer() {
		tree.Opened[BuildJSONPathKey(row.Path)] = !row.Open
	}
}

// moveTo puts the cursor on the row of a path.
func (tree *JSONTree) moveTo(path []JSONStep) {
	wanted := BuildJSONPathKey(path)
	for at, row := range tree.ListRows() {
		if BuildJSONPathKey(row.Path) == wanted {
			tree.Cursor = at
			return
		}
	}
}

// changeAt runs a change on the value at a path, and reports whether the path was found.
func changeAt(value *core.JSONValue, path []JSONStep, change func(*core.JSONValue)) bool {
	if len(path) == 0 {
		change(value)
		return true
	}
	step := path[0]
	if step.IsItem {
		if !value.IsArray || step.Index < 0 || step.Index >= len(value.Items) {
			return false
		}
		return changeAt(&value.Items[step.Index], path[1:], change)
	}
	for at := range value.Members {
		if value.Members[at].Name == step.Name {
			return changeAt(&value.Members[at].Value, path[1:], change)
		}
	}
	return false
}

// ReplaceChosen puts the value written as JSON text in place of the value under the cursor.
// It returns false for text that is not one JSON value.
func (tree *JSONTree) ReplaceChosen(written string) bool {
	row, found := tree.FindChosenRow()
	if !found {
		return false
	}
	replacement, isJSON := core.ReadJSON(written)
	if !isJSON {
		return false
	}
	return changeAt(&tree.Root, row.Path, func(held *core.JSONValue) { *held = replacement })
}

// RenameChosen gives the member under the cursor another name. It returns false for a row
// that is not a member and for a name another member of the object has.
func (tree *JSONTree) RenameChosen(name string) bool {
	row, found := tree.FindChosenRow()
	if !found || !row.IsMember() {
		return false
	}
	held := row.Path[len(row.Path)-1].Name
	if name == held {
		return true
	}
	renamed := false
	changeAt(&tree.Root, row.Path[:len(row.Path)-1], func(object *core.JSONValue) {
		for _, member := range object.Members {
			if member.Name == name {
				return
			}
		}
		for at := range object.Members {
			if object.Members[at].Name == held {
				object.Members[at].Name = name
				renamed = true
			}
		}
	})
	if renamed {
		tree.moveTo(appendStep(row.Path[:len(row.Path)-1], JSONStep{Name: name}))
	}
	return renamed
}

// RemoveChosen removes the value under the cursor from its container. The root stays.
func (tree *JSONTree) RemoveChosen() bool {
	row, found := tree.FindChosenRow()
	if !found || len(row.Path) == 0 {
		return false
	}
	last := row.Path[len(row.Path)-1]
	removed := changeAt(&tree.Root, row.Path[:len(row.Path)-1], func(container *core.JSONValue) {
		if last.IsItem {
			container.Items = append(container.Items[:last.Index], container.Items[last.Index+1:]...)
			return
		}
		for at, member := range container.Members {
			if member.Name == last.Name {
				container.Members = append(container.Members[:at], container.Members[at+1:]...)
				return
			}
		}
	})
	tree.MoveCursor(0)
	return removed
}

// InsertAfterChosen adds a null after the value under the cursor, or as the first value of
// an open container under the cursor, and puts the cursor on it. A new member takes a name no
// other member of the object has.
func (tree *JSONTree) InsertAfterChosen() bool {
	row, found := tree.FindChosenRow()
	if !found {
		return false
	}
	into, place := row.Path, 0
	if !row.IsContainer() || !row.Open {
		if len(row.Path) == 0 {
			return false
		}
		into = row.Path[:len(row.Path)-1]
		last := row.Path[len(row.Path)-1]
		place = last.Index + 1
		if !last.IsItem {
			place = -1
		}
	}
	added := core.JSONValue{Scalar: "null"}
	var step JSONStep
	inserted := changeAt(&tree.Root, into, func(container *core.JSONValue) {
		if container.IsArray {
			container.Items = append(container.Items[:place],
				append([]core.JSONValue{added}, container.Items[place:]...)...)
			step = JSONStep{Index: place, IsItem: true}
			return
		}
		at := 0
		if place < 0 {
			for index, member := range container.Members {
				if member.Name == row.Path[len(row.Path)-1].Name {
					at = index + 1
				}
			}
		}
		name := buildFreeMemberName(*container)
		container.Members = append(container.Members[:at],
			append([]core.JSONMember{{Name: name, Value: added}}, container.Members[at:]...)...)
		step = JSONStep{Name: name}
	})
	if inserted {
		tree.Opened[BuildJSONPathKey(into)] = true
		tree.moveTo(appendStep(into, step))
	}
	return inserted
}

// buildFreeMemberName returns `key`, or `key2`, `key3` and on, whichever no member of the
// object has.
func buildFreeMemberName(object core.JSONValue) string {
	taken := map[string]bool{}
	for _, member := range object.Members {
		taken[member.Name] = true
	}
	name := "key"
	for at := 2; taken[name]; at++ {
		name = "key" + strconv.Itoa(at)
	}
	return name
}
