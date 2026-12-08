package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/secret"
)

type pickerState struct {
	// The row of the picker the cursor is on, the scroll offset, and why the last attempt failed.
	cursor  int
	offset  int
	problem string
	// The profile a password is being typed for, or a connection is being opened on, and
	// the target the password card draws.
	pending cfg.Profile
	target  string
	// The field a password is typed into.
	password *app.EditorBuffer
	// True where the user asked to keep the typed password in the keyring of the
	// operating system.
	keepInKeyring bool
	// True while the keyring box has the focus.
	keyringFocused bool
	// True where the typed password tests the connection form instead of opening a
	// connection.
	testsForm bool
	// Filter field. The card always draws it, and filtering is true while it has the
	// focus.
	filter    *app.EditorBuffer
	filtering bool
	// Group paths folded in the list.
	folded map[string]bool
}

func (picker *pickerState) setFolded(group string, folded bool) {
	if picker.folded == nil {
		picker.folded = map[string]bool{}
	}
	if folded {
		picker.folded[group] = true
		return
	}
	delete(picker.folded, group)
}

// unfoldPath unfolds every group from the top level down to group.
func (picker *pickerState) unfoldPath(group string) {
	for path := group; path != ""; path = present.FindParentGroup(path) {
		picker.setFolded(path, false)
	}
}

// filtersList is true while the filter field has the focus.
func (picker *pickerState) filtersList() bool { return picker.filtering }

// startFilter focuses the field and selects the first row.
func (picker *pickerState) startFilter() {
	picker.filtering, picker.cursor = true, 0
}

// stopFilter unfocuses the field and keeps the filter.
func (picker *pickerState) stopFilter() {
	picker.filtering = false
}

// clearFilter empties the field and unfocuses it.
func (picker *pickerState) clearFilter() {
	picker.filtering, picker.cursor = false, 0
	if picker.filter != nil {
		picker.filter.SetText("")
	}
}

// readFilterTerm returns the filter text.
func (picker *pickerState) readFilterTerm() string {
	if picker.filter == nil {
		return ""
	}
	return strings.TrimSpace(picker.filter.Text)
}

// keepFilteredProfiles returns the profiles that match the filter. An empty filter keeps
// every profile.
func (picker *pickerState) keepFilteredProfiles(profiles []cfg.Profile) []cfg.Profile {
	return present.KeepMatchingRows(profiles, picker.readFilterTerm(), present.DescribeProfileRow)
}

func (picker *pickerState) step(by, count int) {
	picker.cursor = wrap(picker.cursor+by, count)
}

func (picker *pickerState) page(by, count int) {
	picker.cursor = clamp(picker.cursor+by, count)
}

func (picker *pickerState) focus(index, count int) {
	picker.cursor = clamp(index, count)
}

// askPassword opens the field for a profile. A profile that already reads the keyring keeps
// the box ticked, because the keyring is where its password belongs.
func (picker *pickerState) askPassword(profile cfg.Profile) {
	picker.pending, picker.password = profile, app.NewEditorBuffer("", 0)
	picker.target = cfg.DescribeProfileTarget(profile)
	picker.keepInKeyring = profile.Auth == cfg.AuthKeyring && secret.IsAvailable()
	picker.keyringFocused = false
	picker.testsForm = false
}

// askPasswordForFormTest opens the field for the profile the form describes. A test uses
// the typed password and stores nothing.
func (picker *pickerState) askPasswordForFormTest(profile profiles.ProfileRowView) {
	picker.askPassword(cfg.Profile{Name: profile.Name, Environment: cfg.Environment(profile.Environment)})
	picker.target = profile.Target
	picker.testsForm = true
}

// offersKeyring is true where the card draws the box that keeps the password. A test of the
// form keeps no password.
func (picker *pickerState) offersKeyring() bool {
	return secret.IsAvailable() && !picker.testsForm
}

func (picker *pickerState) waitsFor(name string) bool {
	return picker.pending.Name == name
}

// typePassword types one press into the password field. The keyring box takes no text.
func (picker *pickerState) typePassword(key tea.Key) {
	if picker.keyringFocused {
		return
	}
	switch key.Code {
	case tea.KeyBackspace:
		picker.password.DeleteBackward()
		return
	case tea.KeyDelete:
		picker.password.DeleteForward()
		return
	case tea.KeyLeft:
		picker.password.MoveCaret(-1, false)
		return
	case tea.KeyRight:
		picker.password.MoveCaret(1, false)
		return
	}
	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		picker.password.Insert(key.Text)
	}
}

// editFilter types one press into the filter field. It returns true where the filter text
// changed.
func (picker *pickerState) editFilter(key tea.Key) bool {
	if isCtrlKey(key, 'u') {
		picker.filter.SetText("")
		return true
	}
	switch key.Code {
	case tea.KeyBackspace:
		picker.filter.DeleteBackward()
	case tea.KeyDelete:
		picker.filter.DeleteForward()
	case tea.KeyLeft:
		picker.filter.MoveCaret(-1, false)
		return false
	case tea.KeyRight:
		picker.filter.MoveCaret(1, false)
		return false
	default:
		if key.Text == "" || key.Mod.Contains(uv.ModCtrl) || key.Mod.Contains(uv.ModAlt) {
			return false
		}
		picker.filter.Insert(key.Text)
	}
	return true
}

// focusFirstProfile selects the first profile row, or the first row of a list with no
// profile row.
func (picker *pickerState) focusFirstProfile(profiles []cfg.Profile) {
	rows := picker.buildShownRows(profiles)
	for at, row := range rows {
		if !row.IsGroup() {
			picker.focus(at, len(rows))
			return
		}
	}
	picker.cursor = 0
}

// buildShownRows returns the rows the list draws. A filter unfolds every group.
func (picker *pickerState) buildShownRows(profiles []cfg.Profile) []present.PickerRow {
	folded := picker.folded
	if picker.readFilterTerm() != "" {
		folded = nil
	}
	return present.BuildPickerRows(picker.keepFilteredProfiles(profiles), folded)
}

// findPickedRow returns the row under the cursor.
func (picker *pickerState) findPickedRow(profiles []cfg.Profile) (present.PickerRow, bool) {
	rows := picker.buildShownRows(profiles)
	if picker.cursor < 0 || picker.cursor >= len(rows) {
		return present.PickerRow{}, false
	}
	return rows[picker.cursor], true
}

// findPickedProfile returns the profile under the cursor. A group header has none.
func (picker *pickerState) findPickedProfile(profiles []cfg.Profile) (cfg.Profile, bool) {
	row, found := picker.findPickedRow(profiles)
	if !found || row.IsGroup() {
		return cfg.Profile{}, false
	}
	return row.Profile, true
}

// foldPickedGroup folds or unfolds the group under the cursor. Under a filter it does nothing.
func (picker *pickerState) foldPickedGroup(profiles []cfg.Profile, folded bool) {
	row, found := picker.findPickedRow(profiles)
	if !found || !row.IsGroup() || picker.readFilterTerm() != "" {
		return
	}
	picker.setFolded(row.Group, folded)
}

// foldPickedRow folds the group under the cursor. On a profile or a folded group, the
// cursor moves to the parent group.
func (picker *pickerState) foldPickedRow(profiles []cfg.Profile) {
	row, found := picker.findPickedRow(profiles)
	if !found {
		return
	}
	if row.IsGroup() && !picker.folded[row.Group] && picker.readFilterTerm() == "" {
		picker.setFolded(row.Group, true)
		return
	}
	parent := row.Profile.Group
	if row.IsGroup() {
		parent = present.FindParentGroup(row.Group)
	}
	if parent == "" {
		return
	}
	rows := picker.buildShownRows(profiles)
	for at, held := range rows {
		if held.Group == parent {
			picker.focus(at, len(rows))
			return
		}
	}
}

// focusProfile selects the profile of that name and unfolds its groups. An unlisted name
// selects the first row.
func (picker *pickerState) focusProfile(profiles []cfg.Profile, name string) {
	if at, found := findProfileIndex(profiles, name); found {
		picker.unfoldPath(profiles[at].Group)
	}
	rows := picker.buildShownRows(profiles)
	index := 0
	for at, row := range rows {
		if !row.IsGroup() && row.Profile.Name == name {
			index = at
			break
		}
	}
	picker.focus(index, len(rows))
}
