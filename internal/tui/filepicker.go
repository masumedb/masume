package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
)

// fileRow is one row of a file picker: the current folder (in folder mode), the parent
// directory, a directory, or a file.
type fileRow struct {
	name      string
	directory bool
	parent    bool
	current   bool
	size      int64
}

// filePicker lists one directory: the parent, the directories, and the files of the allowed
// extensions. Hidden entries are omitted until showHidden is toggled on.
type filePicker struct {
	id int64
	// Directory is the directory the picker lists.
	Directory string
	// Extensions are the file extensions offered. Empty offers every file.
	Extensions []string
	// directoriesOnly hides regular files and lets the user pick a folder.
	directoriesOnly bool
	// showHidden includes dotfiles and dot-directories when true.
	showHidden bool
	// filtering is true while typed text filters the current directory listing.
	filtering bool
	filter    string
	// keymap resolves list and directory actions when set.
	keymap  *Keymap
	rows    []fileRow
	cursor  int
	offset  int
	problem string
	// The name the cursor goes to when the listing arrives.
	lands string
}

// filePickerActions are the list and directory actions a file picker answers to.
var filePickerActions = append(slices.Clone(pickerListActions),
	keymap.ActionOpenDirectory, keymap.ActionLeaveDirectory)

// fileListMsg is the listing of one directory, read away from the loop.
type fileListMsg struct {
	id        int64
	directory string
	rows      []fileRow
	problem   string
}

var lastFilePickerID atomic.Int64

// newFilePicker returns a picker of that directory.
func newFilePicker(directory string, extensions []string) filePicker {
	return filePicker{
		id: lastFilePickerID.Add(1), Directory: directory, Extensions: extensions,
	}
}

// newDirectoryPicker returns a picker that lists only folders and returns a chosen folder.
func newDirectoryPicker(directory string) filePicker {
	return filePicker{
		id: lastFilePickerID.Add(1), Directory: directory, directoriesOnly: true,
	}
}

// Init returns the command that reads the directory.
func (picker filePicker) Init() tea.Cmd {
	return picker.readDirectory()
}

// readDirectory returns the command that lists the directory of the picker.
func (picker filePicker) readDirectory() tea.Cmd {
	id, directory, extensions := picker.id, picker.Directory, picker.Extensions
	showHidden, dirsOnly := picker.showHidden, picker.directoriesOnly
	return func() tea.Msg {
		rows, err := listFileRows(directory, extensions, showHidden, dirsOnly)
		listed := fileListMsg{id: id, directory: directory, rows: rows}
		if err != nil {
			listed.problem = err.Error()
		}
		return listed
	}
}

// listFileRows returns the rows of a directory: the parent first, then the directories, then
// the files, each group by name. When directoriesOnly is true, files are omitted and a
// "use this folder" entry is placed at the top.
func listFileRows(directory string, extensions []string, showHidden, directoriesOnly bool) ([]fileRow, error) {
	entries, err := os.ReadDir(directory)
	rows := []fileRow{}
	if directoriesOnly {
		rows = append(rows, fileRow{name: "✓ use this folder", directory: true, current: true})
	}
	if filepath.Dir(directory) != directory {
		rows = append(rows, fileRow{name: "..", directory: true, parent: true})
	}
	if err != nil {
		return rows, err
	}
	directories, files := []fileRow{}, []fileRow{}
	for _, entry := range entries {
		name := entry.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			// A link is listed as what it points at.
			info, statErr := os.Stat(filepath.Join(directory, name))
			if statErr != nil {
				continue
			}
			if info.IsDir() {
				directories = append(directories, fileRow{name: name, directory: true})
				continue
			}
			if !directoriesOnly && matchesFileExtension(name, extensions) {
				files = append(files, fileRow{name: name, size: info.Size()})
			}
			continue
		}
		if entry.IsDir() {
			directories = append(directories, fileRow{name: name, directory: true})
			continue
		}
		if !directoriesOnly && matchesFileExtension(name, extensions) {
			info, infoErr := entry.Info()
			if infoErr != nil {
				continue
			}
			files = append(files, fileRow{name: name, size: info.Size()})
		}
	}
	return append(append(rows, directories...), files...), nil
}

// matchesFileExtension is true for a name with one of the extensions, and for every name
// where there are none.
func matchesFileExtension(name string, extensions []string) bool {
	if len(extensions) == 0 {
		return true
	}
	lowered := strings.ToLower(name)
	return slices.ContainsFunc(extensions, func(extension string) bool {
		return strings.HasSuffix(lowered, strings.ToLower(extension))
	})
}

// Update applies a listing or a key press. It returns the path of a file the press chose,
// and an empty string where it chose none.
func (picker filePicker) Update(message tea.Msg) (filePicker, tea.Cmd, string) {
	switch held := message.(type) {
	case fileListMsg:
		if held.id != picker.id || held.directory != picker.Directory {
			return picker, nil, ""
		}
		picker.rows, picker.problem = held.rows, held.problem
		picker.cursor, picker.offset = 0, 0
		for at, row := range picker.rows {
			if row.name == picker.lands && !row.parent {
				picker.cursor = at
			}
		}
		picker.lands = ""
		picker.scrollToCursor()
		return picker, nil, ""
	case tea.KeyPressMsg:
		return picker.readKey(tea.Key(held))
	}
	return picker, nil, ""
}

// listVisibleRows returns the rows matching the active filter, or all rows when unfiltered.
func (picker filePicker) listVisibleRows() []fileRow {
	term := strings.ToLower(strings.TrimSpace(picker.filter))
	if term == "" {
		return picker.rows
	}
	matched := make([]fileRow, 0, len(picker.rows))
	for _, row := range picker.rows {
		if row.current || row.parent || strings.Contains(strings.ToLower(row.name), term) {
			matched = append(matched, row)
		}
	}
	return matched
}

// readKey moves the cursor, filters entries, toggles hidden entries, jumps home, opens a
// directory, or chooses a file.
func (picker filePicker) readKey(key tea.Key) (filePicker, tea.Cmd, string) {
	if picker.filtering {
		return picker.readFilterKey(key)
	}
	if key.Text == "/" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		picker.filtering = true
		return picker, nil, ""
	}
	if key.Text == "~" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		if home := core.HomeDirectory(); home != "" && home != picker.Directory {
			picker.Directory = home
			picker.filter, picker.filtering = "", false
			return picker, picker.readDirectory(), ""
		}
		return picker, nil, ""
	}
	if key.Text == "." && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		picker.showHidden = !picker.showHidden
		if row, found := picker.findCursorRow(); found && !row.parent {
			picker.lands = row.name
		}
		return picker, picker.readDirectory(), ""
	}
	if picker.directoriesOnly && key.Code == tea.KeySpace {
		if row, found := picker.findCursorRow(); found && row.directory && !row.parent && !row.current {
			return picker, nil, filepath.Join(picker.Directory, row.name)
		}
		return picker, nil, picker.Directory
	}
	if picker.keymap != nil {
		if match, matched := picker.keymap.MatchOnly(
			key, filePickerActions, cfg.ScopeDialog, cfg.ScopeList); matched {
			return picker.runAction(match.Action)
		}
	}
	last := len(picker.listVisibleRows()) - 1
	switch key.Code {
	case tea.KeyUp:
		picker.cursor--
	case tea.KeyDown:
		picker.cursor++
	case tea.KeyPgUp:
		picker.cursor -= pickerRows
	case tea.KeyPgDown:
		picker.cursor += pickerRows
	case tea.KeyHome:
		picker.cursor = 0
	case tea.KeyEnd:
		picker.cursor = last
	case tea.KeyLeft, tea.KeyBackspace:
		return picker.leaveDirectory()
	case tea.KeyRight:
		if row, found := picker.findCursorRow(); found && row.directory {
			return picker.openRow(row)
		}
	case tea.KeyEnter:
		if row, found := picker.findCursorRow(); found {
			return picker.openRow(row)
		}
	}
	picker.cursor = max(min(picker.cursor, last), 0)
	picker.scrollToCursor()
	return picker, nil, ""
}

// readFilterKey edits the directory filter and moves through the filtered rows.
func (picker filePicker) readFilterKey(key tea.Key) (filePicker, tea.Cmd, string) {
	last := len(picker.listVisibleRows()) - 1
	switch key.Code {
	case tea.KeyEscape:
		picker.filter, picker.filtering = "", false
		picker.cursor, picker.offset = 0, 0
		return picker, nil, ""
	case tea.KeyEnter:
		picker.filtering = false
		if row, found := picker.findCursorRow(); found {
			return picker.openRow(row)
		}
		return picker, nil, ""
	case tea.KeyBackspace:
		runes := []rune(picker.filter)
		if len(runes) > 0 {
			picker.filter = string(runes[:len(runes)-1])
		} else {
			picker.filtering = false
		}
		picker.cursor, picker.offset = 0, 0
		return picker, nil, ""
	case tea.KeyUp:
		picker.cursor--
	case tea.KeyDown:
		picker.cursor++
	default:
		if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
			picker.filter += key.Text
			picker.cursor, picker.offset = 0, 0
			return picker, nil, ""
		}
	}
	picker.cursor = max(min(picker.cursor, last), 0)
	picker.scrollToCursor()
	return picker, nil, ""
}

// runAction executes one keymap action for the file picker.
func (picker filePicker) runAction(action keymap.ActionID) (filePicker, tea.Cmd, string) {
	last := len(picker.listVisibleRows()) - 1
	switch action {
	case keymap.ActionCursorUp:
		picker.cursor--
	case keymap.ActionCursorDown:
		picker.cursor++
	case keymap.ActionCursorPageUp:
		picker.cursor -= pickerRows
	case keymap.ActionCursorPageDown:
		picker.cursor += pickerRows
	case keymap.ActionCursorFirstRow:
		picker.cursor = 0
	case keymap.ActionCursorLastRow:
		picker.cursor = last
	case keymap.ActionLeaveDirectory:
		return picker.leaveDirectory()
	case keymap.ActionOpenDirectory:
		if row, found := picker.findCursorRow(); found && row.directory {
			return picker.openRow(row)
		}
	case keymap.ActionChooseRow:
		if row, found := picker.findCursorRow(); found {
			return picker.openRow(row)
		}
	}
	picker.cursor = max(min(picker.cursor, last), 0)
	picker.scrollToCursor()
	return picker, nil, ""
}

// isCtrlKey is true for the press of that letter with Ctrl alone.
func isCtrlKey(key tea.Key, letter rune) bool {
	return key.Code == letter && key.Mod == uv.ModCtrl
}

// findCursorRow returns the row under the cursor.
func (picker filePicker) findCursorRow() (fileRow, bool) {
	rows := picker.listVisibleRows()
	if picker.cursor < 0 || picker.cursor >= len(rows) {
		return fileRow{}, false
	}
	return rows[picker.cursor], true
}

// openRow enters a directory, chooses the current directory in folder mode, or returns the
// path of a file.
func (picker filePicker) openRow(row fileRow) (filePicker, tea.Cmd, string) {
	if row.current {
		return picker, nil, picker.Directory
	}
	if row.parent {
		return picker.leaveDirectory()
	}
	path := filepath.Join(picker.Directory, row.name)
	if !row.directory {
		return picker, nil, path
	}
	picker.Directory = path
	picker.filter, picker.filtering = "", false
	return picker, picker.readDirectory(), ""
}

// leaveDirectory lists the parent directory, with the cursor on the directory it left.
func (picker filePicker) leaveDirectory() (filePicker, tea.Cmd, string) {
	parent := filepath.Dir(picker.Directory)
	if parent == picker.Directory {
		return picker, nil, ""
	}
	picker.lands = filepath.Base(picker.Directory)
	picker.Directory = parent
	picker.filter, picker.filtering = "", false
	return picker, picker.readDirectory(), ""
}

// scrollToCursor keeps the cursor inside the rows the picker draws.
func (picker *filePicker) scrollToCursor() {
	if picker.cursor < picker.offset {
		picker.offset = picker.cursor
	}
	if picker.cursor >= picker.offset+pickerRows {
		picker.offset = picker.cursor - pickerRows + 1
	}
	picker.offset = max(picker.offset, 0)
}
