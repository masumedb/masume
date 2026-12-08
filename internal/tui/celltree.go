package tui

import (
	"image/color"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
)

// The keys of the JSON tree of a cell card, read from the document scope.
var jsonTreeKeys = []keymap.ActionID{
	keymap.ActionCursorUp, keymap.ActionCursorDown, keymap.ActionCursorPageUp,
	keymap.ActionCursorPageDown, keymap.ActionCursorFirstRow, keymap.ActionCursorLastRow,
	keymap.ActionFoldRow, keymap.ActionUnfoldRow, keymap.ActionOpenNode,
	keymap.ActionCopyValue, keymap.ActionCopyPath,
}

// The keys of the JSON tree of the cell editor that change the value, read from the grid
// scope.
var jsonTreeEditKeys = []keymap.ActionID{
	keymap.ActionEditCell, keymap.ActionInsertRow, keymap.ActionToggleDelete,
}

// jsonTreePage is the rows a page key moves the cursor of the tree.
const jsonTreePage = 10

// readCellJSON returns the text of the value a cell card holds: the text being written in the
// cell editor, and the stored value in the viewer.
func readCellJSON(overlay app.Overlay) string {
	if overlay.Kind == app.OverlayCellEdit && overlay.Draft != nil {
		return overlay.Draft.Text
	}
	return format.FormatForViewer(overlay.Cell.Value, overlay.Cell.Column.DataType)
}

// readJSONContainer returns the object or the array a cell card holds, or the note that says
// why the card draws no tree.
func readJSONContainer(overlay app.Overlay) (core.JSONValue, string) {
	if overlay.Kind == app.OverlayCellEdit && len(overlay.Cell.Choices) > 0 {
		return core.JSONValue{}, "the column takes a value from a list"
	}
	text := strings.TrimSpace(readCellJSON(overlay))
	if text == "" || text == core.NullText {
		return core.JSONValue{}, "no JSON value"
	}
	value, isJSON := core.ReadJSON(text)
	switch {
	case !isJSON:
		return core.JSONValue{}, "not valid JSON"
	case !value.IsObject && !value.IsArray:
		return core.JSONValue{}, "not an object or array"
	}
	return value, ""
}

// toggleJSONTree switches a cell card between the JSON text and the JSON tree. The cards that
// open after it start in the same form.
func (model *Model) toggleJSONTree(overlay *app.Overlay) {
	if overlay.JSONTree != nil {
		overlay.JSONTree, overlay.TreeEdit = nil, nil
		model.jsonTreeMode = false
		return
	}
	value, note := readJSONContainer(*overlay)
	if note != "" {
		overlay.Notice = note
		return
	}
	overlay.JSONTree = present.NewJSONTree(value)
	model.jsonTreeMode = true
}

// openRememberedJSONTree opens a cell card on the JSON tree where the last card was left on
// the tree and the cell holds an object or an array.
func (model *Model) openRememberedJSONTree(overlay *app.Overlay) {
	if !model.jsonTreeMode {
		return
	}
	if value, note := readJSONContainer(*overlay); note == "" {
		overlay.JSONTree = present.NewJSONTree(value)
	}
}

// readJSONTreeKey runs one press on the JSON tree of a cell card, and reports whether the
// tree took it.
func (model *Model) readJSONTreeKey(overlay *app.Overlay, key tea.Key) (tea.Cmd, bool) {
	tree := overlay.JSONTree
	if overlay.TreeEdit != nil {
		model.readTreeEditKey(overlay, key)
		return nil, true
	}
	if match, matched := model.keymap.MatchOnly(key, jsonTreeKeys, cfg.ScopeDocument); matched {
		return model.runJSONTreeAction(overlay, match.Action), true
	}
	if overlay.Kind != app.OverlayCellEdit {
		return nil, false
	}
	match, matched := model.keymap.MatchOnly(key, jsonTreeEditKeys, cfg.ScopeGrid)
	if !matched {
		return nil, false
	}
	switch match.Action {
	case keymap.ActionEditCell:
		model.startTreeEdit(overlay, false)
	case keymap.ActionInsertRow:
		if tree.InsertAfterChosen() {
			syncTreeDraft(overlay)
			row, _ := tree.FindChosenRow()
			model.startTreeEdit(overlay, row.IsMember())
		}
	case keymap.ActionToggleDelete:
		if tree.RemoveChosen() {
			syncTreeDraft(overlay)
		}
	}
	return nil, true
}

// runJSONTreeAction runs one key of the document scope on the JSON tree.
func (model *Model) runJSONTreeAction(overlay *app.Overlay, action keymap.ActionID) tea.Cmd {
	tree := overlay.JSONTree
	switch action {
	case keymap.ActionCursorUp:
		tree.MoveCursor(-1)
	case keymap.ActionCursorDown:
		tree.MoveCursor(1)
	case keymap.ActionCursorPageUp:
		tree.MoveCursor(-jsonTreePage)
	case keymap.ActionCursorPageDown:
		tree.MoveCursor(jsonTreePage)
	case keymap.ActionCursorFirstRow:
		tree.Cursor = 0
	case keymap.ActionCursorLastRow:
		tree.MoveCursor(len(tree.ListRows()))
	case keymap.ActionFoldRow:
		tree.SetOpen(false)
	case keymap.ActionUnfoldRow:
		tree.SetOpen(true)
	case keymap.ActionOpenNode:
		row, found := tree.FindChosenRow()
		switch {
		case found && row.IsContainer():
			tree.ToggleOpen()
		case found && overlay.Kind == app.OverlayCellEdit:
			model.startTreeEdit(overlay, false)
		}
	case keymap.ActionCopyValue, keymap.ActionCopyPath:
		row, found := tree.FindChosenRow()
		if !found {
			return nil
		}
		written := present.WriteJSONPath(row.Path)
		if action == keymap.ActionCopyValue {
			written = describeTreeValue(row.Value)
		}
		overlay.Notice = "copied"
		return model.keepOnClipboard(written)
	}
	return nil
}

// describeTreeValue returns what a copy of a tree value writes: a string without its quotes,
// and any other value as JSON on one line.
func describeTreeValue(value core.JSONValue) string {
	if strings.HasPrefix(value.Scalar, `"`) {
		if unquoted, err := strconv.Unquote(value.Scalar); err == nil {
			return unquoted
		}
	}
	return value.Write()
}

// startTreeEdit opens the field of the row under the cursor of the tree, on its name or on its
// value.
func (model *Model) startTreeEdit(overlay *app.Overlay, name bool) {
	row, found := overlay.JSONTree.FindChosenRow()
	if !found || (name && !row.IsMember()) {
		return
	}
	written := row.Value.Write()
	if name {
		written = row.Key
	}
	overlay.TreeEdit = app.NewEditorBuffer(written, len(written))
	overlay.TreeEdit.SelectAll()
	overlay.TreeEditsName = name
	overlay.Notice = ""
}

// readTreeEditKey runs one press in the field of a tree row: Enter keeps it, Escape drops it,
// and Tab keeps it and moves between the name and the value.
func (model *Model) readTreeEditKey(overlay *app.Overlay, key tea.Key) {
	field := overlay.TreeEdit
	switch key.Code {
	case tea.KeyEnter:
		model.acceptTreeEdit(overlay, false)
	case tea.KeyEscape:
		overlay.TreeEdit = nil
	case tea.KeyTab:
		model.acceptTreeEdit(overlay, true)
	case tea.KeyLeft:
		field.MoveCaret(-1, false)
	case tea.KeyRight:
		field.MoveCaret(1, false)
	case tea.KeyHome:
		field.MoveToLineStart(false)
	case tea.KeyEnd:
		field.MoveToLineEnd(false)
	case tea.KeyBackspace:
		field.DeleteBackward()
	case tea.KeyDelete:
		field.DeleteForward()
	default:
		if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
			field.Insert(key.Text)
		}
	}
}

// acceptTreeEdit writes the field of a tree row into the value. A name another member has and
// text that is not JSON keep the field open with a notice. With next, the field moves to the
// other part of a member row.
func (model *Model) acceptTreeEdit(overlay *app.Overlay, next bool) {
	tree, written, name := overlay.JSONTree, overlay.TreeEdit.Text, overlay.TreeEditsName
	switch {
	case name && !tree.RenameChosen(written):
		overlay.Notice = "another member has that name"
		return
	case !name && !tree.ReplaceChosen(written):
		overlay.Notice = "not valid JSON"
		return
	}
	overlay.TreeEdit = nil
	syncTreeDraft(overlay)
	if row, found := tree.FindChosenRow(); next && found && row.IsMember() {
		model.startTreeEdit(overlay, !name)
	}
}

// syncTreeDraft writes the tree into the field of the cell editor, indented where the text was
// written on several lines.
func syncTreeDraft(overlay *app.Overlay) {
	if overlay.Draft == nil {
		return
	}
	step := ""
	if strings.Contains(overlay.Draft.Text, "\n") {
		step = "  "
	}
	overlay.Draft.SetText(overlay.JSONTree.Root.WriteIndented(step))
}

// renderJSONTreeRows draws the rows of the JSON tree of a cell card, scrolled to the cursor.
func (model *Model) renderJSONTreeRows(overlay app.Overlay, width, height int) []string {
	theme := model.styles.Theme
	tree := overlay.JSONTree
	rows := tree.ListRows()
	tree.Offset = scrollTo(tree.Cursor, tree.Offset, height, len(rows))
	lines := make([]string, 0, height)
	for at := tree.Offset; at < len(rows) && len(lines) < height; at++ {
		row := rows[at]
		chosen := at == tree.Cursor
		ground := theme.Panel
		if chosen {
			ground = theme.Header
		}
		mark := "  "
		if row.IsContainer() {
			kind := cfg.IconFoldClosed
			if row.Open {
				kind = cfg.IconFoldOpen
			}
			mark = model.icons.Icon(kind) + " "
		}
		line := paintText(theme.Faint, ground, " "+strings.Repeat("  ", row.Depth)+mark)
		editing := chosen && overlay.TreeEdit != nil
		if row.Key != "" {
			if editing && overlay.TreeEditsName {
				line += model.renderField(overlay.TreeEdit, max(width-measureStyledWidth(line)-1, 1),
					FieldLook{Ground: theme.Accent, Ink: theme.OnAccent, Focused: true})
				lines = append(lines, padStyledOn(line, width, ground))
				continue
			}
			line += paintText(theme.Accent, ground, row.Key) + paintText(theme.Faint, ground, ": ")
		}
		if editing {
			line += model.renderField(overlay.TreeEdit, max(width-measureStyledWidth(line)-1, 1),
				FieldLook{Ground: theme.Accent, Ink: theme.OnAccent, Focused: true})
			lines = append(lines, padStyledOn(line, width, ground))
			continue
		}
		written := present.TruncateText(present.DescribeJSONShape(row.Value),
			max(width-measureStyledWidth(line)-1, 1))
		line += paintText(model.findJSONValueInk(row.Value), ground, written)
		lines = append(lines, padStyledOn(line, width, ground))
	}
	return lines
}

// findJSONValueInk returns the colour of a value of the tree by its kind.
func (model *Model) findJSONValueInk(value core.JSONValue) color.Color {
	theme := model.styles.Theme
	switch {
	case value.IsObject || value.IsArray:
		return theme.Faint
	case strings.HasPrefix(value.Scalar, `"`):
		return theme.Success
	case value.Scalar == "null":
		return theme.Muted
	case value.Scalar == "true" || value.Scalar == "false":
		return theme.Warning
	}
	return theme.Info
}
