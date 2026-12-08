package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
)

func TestThePickerStepsRoundTheEndsOfTheList(t *testing.T) {
	picker := pickerState{cursor: 2}
	picker.step(1, 3)
	if picker.cursor != 0 {
		t.Errorf("a step past the last row left the cursor on %d", picker.cursor)
	}
	picker.step(-1, 3)
	if picker.cursor != 2 {
		t.Errorf("a step before the first row left the cursor on %d", picker.cursor)
	}
}

func TestThePickerPagesStopAtTheEnds(t *testing.T) {
	picker := pickerState{cursor: 1}
	picker.page(10, 3)
	if picker.cursor != 2 {
		t.Errorf("a page past the last row left the cursor on %d", picker.cursor)
	}
	picker.page(-10, 3)
	if picker.cursor != 0 {
		t.Errorf("a page before the first row left the cursor on %d", picker.cursor)
	}
}

func TestThePickerStaysPutOnAnEmptyList(t *testing.T) {
	picker := pickerState{cursor: 4}
	picker.step(1, 0)
	if picker.cursor != 0 {
		t.Errorf("a step on no rows left the cursor on %d", picker.cursor)
	}
	picker.page(10, 0)
	if picker.cursor != 0 {
		t.Errorf("a page on no rows left the cursor on %d", picker.cursor)
	}
	picker.focus(3, 0)
	if picker.cursor != 0 {
		t.Errorf("a focus on no rows left the cursor on %d", picker.cursor)
	}
}

func TestThePickerPicksTheProfileTheCursorStandsOn(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "alpha"}, {Name: "beta"}})
	model.picker.cursor = 1
	held, found := model.pickedProfile()
	if !found || held.Name != "beta" {
		t.Errorf("the cursor on 1 picked %+v, found=%v", held, found)
	}
	model.picker.cursor = 2
	if _, found := model.pickedProfile(); found {
		t.Error("a cursor off the list picked a profile")
	}
}

func TestThePickerAsksForAPasswordOnAFreshField(t *testing.T) {
	picker := pickerState{}
	picker.askPassword(cfg.Profile{Name: "first"})
	picker.password.SetText("secret")
	picker.askPassword(cfg.Profile{Name: "second"})
	if picker.pending.Name != "second" {
		t.Errorf("the pending profile is %q", picker.pending.Name)
	}
	if picker.password == nil || picker.password.Text != "" {
		t.Error("the password of the first profile was left in the field")
	}
	if !picker.waitsFor("second") || picker.waitsFor("first") {
		t.Error("the picker waits for a profile it is not opening")
	}
}

func TestThePickerKeysMoveTheCursor(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}})

	model.runPickerAction(keymap.Match{Action: keymap.ActionCursorDown})
	if model.picker.cursor != 1 {
		t.Errorf("down left the cursor on %d", model.picker.cursor)
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionCursorLastRow})
	if model.picker.cursor != 2 {
		t.Errorf("end left the cursor on %d", model.picker.cursor)
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionCursorFirstRow})
	if model.picker.cursor != 0 {
		t.Errorf("home left the cursor on %d", model.picker.cursor)
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionCursorPageDown})
	if model.picker.cursor != 2 {
		t.Errorf("page down left the cursor on %d", model.picker.cursor)
	}
}

func TestChooseProfileAsksForAPasswordTheClientCannotFind(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	profile := cfg.Profile{
		Name: "shop", Engine: "postgres", User: "ada", Auth: cfg.AuthPrompt,
	}

	model.chooseProfile(profile)
	if model.screen != ScreenPromptingPassword {
		t.Errorf("the screen is %q, wanted the password prompt", model.screen)
	}
	if !model.picker.waitsFor("shop") {
		t.Error("the picker does not wait for the profile it asked a password for")
	}
	if model.picker.password == nil || model.picker.password.Text != "" {
		t.Error("the password field was not opened empty")
	}
}

// The list names the engine of every connection, so two profiles of one server are told
// apart before either one is opened.
func TestThePickerNamesTheEngineOfEveryConnection(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "shop", Engine: core.EngineMysql, Host: "127.0.0.1", Port: 3306, User: "root"},
		{Name: "notes", Engine: core.EngineSqlite, Database: "/tmp/notes.db"},
	})

	drawn := stripEscapes(model.renderPicker())
	for _, wanted := range []string{"mysql", "sqlite"} {
		if !strings.Contains(drawn, wanted) {
			t.Errorf("the list does not name %q:\n%s", wanted, drawn)
		}
	}
}

// A card too narrow for the engine name beside the target drops the engine column, so the
// row still fits the width of the card.
func TestThePickerRowFitsTheNarrowCard(t *testing.T) {
	model := buildOfflineModel(t, 60, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "shop", Engine: core.EngineAuroraMysql, Host: "127.0.0.1", Port: 3306, User: "root"},
	})

	for _, line := range strings.Split(stripEscapes(model.renderPicker()), "\n") {
		if present.MeasureText(line) > 60 {
			t.Errorf("a row of %d columns does not fit the screen: %q",
				present.MeasureText(line), line)
		}
	}
}

// The filter keeps the matching profiles, and the letters reach the field instead of the
// actions of the card.
func TestThePickerFilterKeepsTheMatchingConnections(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "alpha", Engine: core.EngineMysql},
		{Name: "beta", Engine: core.EnginePostgres},
		{Name: "tenant", Engine: core.EnginePostgres},
	})

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})
	if !model.picker.filtersList() {
		t.Fatal("the slash did not open the filter")
	}
	for _, key := range []tea.KeyPressMsg{
		{Code: 'n', Text: "n"}, {Code: 'a', Text: "a"},
	} {
		pressKey(t, model, key)
	}
	if model.screen != ScreenPickingProfile {
		t.Errorf("a typed letter left the screen on %q", model.screen)
	}
	if model.picker.filter.Text != "na" {
		t.Errorf("the field holds %q", model.picker.filter.Text)
	}

	shown := model.listShownProfiles()
	if len(shown) != 1 || shown[0].Name != "tenant" {
		t.Errorf("the filter kept %+v", shown)
	}
	if profile, found := model.pickedProfile(); !found || profile.Name != "tenant" {
		t.Errorf("the cursor stands on %+v, found=%v", profile, found)
	}
}

// Escape unfocuses the field, keeps the filter and leaves the picker open. The letter keys
// run the actions again.
func TestEscapeStopsThePickerFilter(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "alpha"}, {Name: "beta"}})

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})
	pressKey(t, model, tea.KeyPressMsg{Code: 'b', Text: "b"})
	pressKey(t, model, tea.KeyPressMsg{Code: tea.KeyEscape})

	if model.picker.filtersList() {
		t.Error("escape left the keyboard in the field")
	}
	if model.screen != ScreenPickingProfile {
		t.Errorf("escape left the screen on %q", model.screen)
	}
	if model.picker.readFilterTerm() != "b" {
		t.Errorf("escape left the term on %q", model.picker.readFilterTerm())
	}
	if len(model.listShownProfiles()) != 1 {
		t.Errorf("the list holds %d rows", len(model.listShownProfiles()))
	}

	pressKey(t, model, tea.KeyPressMsg{Code: 'n', Text: "n"})
	if model.screen != ScreenEditingConnection {
		t.Errorf("the new connection key left the screen on %q", model.screen)
	}
}

// Ctrl+U clears the filter field and keeps the focus in the field.
func TestCtrlUClearsThePickerFilter(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "alpha"}, {Name: "beta"}})

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})
	pressKey(t, model, tea.KeyPressMsg{Code: 'b', Text: "b"})
	pressKey(t, model, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})

	if model.picker.filter.Text != "" {
		t.Errorf("ctrl+u left %q in the field", model.picker.filter.Text)
	}
	if !model.picker.filtersList() {
		t.Error("ctrl+u moved the keyboard out of the field")
	}
}

// The key line of the filter field labels Escape with what it does.
func TestThePickerFilterLabelsEscape(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "alpha"}})

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})

	if drawn := stripEscapes(model.render()); !strings.Contains(drawn, "keep the filter") {
		t.Errorf("the key line has no label for escape:\n%s", drawn)
	}
}

// The card always draws the field, and the unfocused placeholder names the filter key.
func TestThePickerDrawsTheFilterFieldAtAllTimes(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "shop", Engine: core.EngineMysql}})

	drawn := stripEscapes(model.renderPicker())
	if !strings.Contains(drawn, pickerFilterHint) {
		t.Errorf("the card does not name the filter key:\n%s", drawn)
	}
	if !strings.Contains(drawn, "shop") {
		t.Errorf("the card drops a row of the list:\n%s", drawn)
	}
}

// List keys still move the cursor while the field has the focus.
func TestThePickerFilterKeepsTheListKeys(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "alpha"}, {Name: "beta"}, {Name: "banana"},
	})

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})
	pressKey(t, model, tea.KeyPressMsg{Code: 'b', Text: "b"})
	pressKey(t, model, tea.KeyPressMsg{Code: tea.KeyDown})

	if model.picker.cursor != 1 {
		t.Errorf("down left the cursor on %d", model.picker.cursor)
	}
	if profile, found := model.pickedProfile(); !found || profile.Name != "banana" {
		t.Errorf("the cursor stands on %+v, found=%v", profile, found)
	}
	pressKey(t, model, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if model.picker.filter.Text != "" || model.picker.cursor != 0 {
		t.Errorf("backspace left %q and the cursor on %d",
			model.picker.filter.Text, model.picker.cursor)
	}
}

// The card draws the filter text and reports an empty result.
func TestThePickerDrawsTheFilterField(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{{Name: "shop", Engine: core.EngineMysql}})

	model.picker.filter.SetText("none")
	drawn := stripEscapes(model.renderPicker())
	if !strings.Contains(drawn, "none") || !strings.Contains(drawn, "no match") {
		t.Errorf("the card does not draw the filter:\n%s", drawn)
	}
	if strings.Contains(drawn, "shop") {
		t.Errorf("the card draws a row the term dropped:\n%s", drawn)
	}
}

func TestThePickerWrapsALongProblem(t *testing.T) {
	model := buildOfflineModel(t, 80, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "shop", Engine: core.EngineMongo, Host: "127.0.0.1", Port: 27017},
	})
	model.picker.problem = "cannot connect to shop: " + strings.Repeat("server selection ", 10) +
		"timeout"

	drawn := stripEscapes(model.renderPicker())
	if !strings.Contains(drawn, "timeout") {
		t.Errorf("the end of the problem is cut:\n%s", drawn)
	}
}

func TestADragOverThePickerCopiesNoBorder(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "shop", Engine: core.EngineMongo, Host: "127.0.0.1", Port: 27017},
	})
	model.picker.problem = "cannot connect to shop: " + strings.Repeat("server selection ", 10) +
		"timeout"
	model.View()

	rows := strings.Split(stripEscapes(model.frame.text), "\n")
	top := slices.IndexFunc(rows, func(row string) bool {
		return strings.Contains(row, "cannot connect")
	})
	if top < 0 {
		t.Fatalf("the problem is not drawn:\n%s", strings.Join(rows, "\n"))
	}
	left := present.MeasureText(rows[top][:strings.Index(rows[top], "cannot connect")])
	model.readMouse(tea.MouseClickMsg{X: left, Y: top, Button: tea.MouseLeft})
	model.readMouseMotion(tea.MouseMotionMsg{X: 119, Y: top + 1, Button: tea.MouseLeft})
	model.readMouseRelease(tea.MouseReleaseMsg{X: 119, Y: top + 1, Button: tea.MouseLeft})

	copied, copies := model.readTextToCopy()
	if !copies || strings.Contains(copied, "│") || !strings.HasPrefix(copied, "cannot connect") {
		t.Errorf("the drag copied %q", copied)
	}
}

// buildGroupedProfiles returns profiles at the top level, in a group and in a subgroup.
func buildGroupedProfiles() []cfg.Profile {
	return []cfg.Profile{
		{Name: "shop-prod", Group: "work/shop"},
		{Name: "local"},
		{Name: "ci", Group: "work"},
		{Name: "blog", Group: "Personal"},
	}
}

// describePickerRows returns each row as its depth and its group path or profile name.
func describePickerRows(rows []present.PickerRow) []string {
	described := []string{}
	for _, row := range rows {
		label := row.Profile.Name
		if row.IsGroup() {
			label = row.Group + "/"
		}
		described = append(described, strings.Repeat(".", row.Depth)+label)
	}
	return described
}

func TestThePickerListsProfilesBeforeGroupsOnEveryLevel(t *testing.T) {
	rows := present.BuildPickerRows(buildGroupedProfiles(), nil)
	want := []string{"local", "Personal/", ".blog", "work/", ".ci", ".work/shop/", "..shop-prod"}
	if got := describePickerRows(rows); !slices.Equal(got, want) {
		t.Errorf("the rows are %v, wanted %v", got, want)
	}
	if rows[3].Count != 2 {
		t.Errorf("the work group counts %d profiles", rows[3].Count)
	}
}

func TestThePickerFoldsAndUnfoldsAGroup(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())

	model.picker.cursor = 3
	model.runPickerAction(keymap.Match{Action: keymap.ActionFoldRow})
	want := []string{"local", "Personal/", ".blog", "work/"}
	if got := describePickerRows(model.listShownPickerRows()); !slices.Equal(got, want) {
		t.Errorf("fold left the rows %v, wanted %v", got, want)
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionChooseRow})
	if len(model.listShownPickerRows()) != 7 {
		t.Errorf("enter left the rows %v", describePickerRows(model.listShownPickerRows()))
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionChooseRow})
	model.runPickerAction(keymap.Match{Action: keymap.ActionUnfoldRow})
	if len(model.listShownPickerRows()) != 7 {
		t.Errorf("right left the rows %v", describePickerRows(model.listShownPickerRows()))
	}
	if model.screen != ScreenPickingProfile {
		t.Errorf("a group row left the screen on %q", model.screen)
	}
}

func TestLeftOnAProfileMovesToItsGroup(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())

	model.picker.cursor = 6
	model.runPickerAction(keymap.Match{Action: keymap.ActionFoldRow})
	if model.picker.cursor != 5 {
		t.Errorf("left on a profile left the cursor on %d", model.picker.cursor)
	}
	model.runPickerAction(keymap.Match{Action: keymap.ActionFoldRow})
	model.runPickerAction(keymap.Match{Action: keymap.ActionFoldRow})
	if model.picker.cursor != 3 {
		t.Errorf("left on a folded group left the cursor on %d", model.picker.cursor)
	}
}

func TestThePickerFilterMatchesTheGroupAndUnfoldsIt(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())
	model.picker.setFolded("work", true)

	model.picker.filter.SetText("shop")
	want := []string{"work/", ".work/shop/", "..shop-prod"}
	if got := describePickerRows(model.listShownPickerRows()); !slices.Equal(got, want) {
		t.Errorf("the filter left the rows %v, wanted %v", got, want)
	}
}

func TestThePickerFilterSelectsTheFirstMatchingProfile(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())

	pressKey(t, model, tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, letter := range "shop" {
		pressKey(t, model, tea.KeyPressMsg{Code: letter, Text: string(letter)})
	}

	if profile, found := model.pickedProfile(); !found || profile.Name != "shop-prod" {
		t.Errorf("the cursor is on %+v, found=%v", profile, found)
	}
}

func TestFocusProfileUnfoldsItsGroups(t *testing.T) {
	model := NewModel(cli.Client{Config: loadedConfigForTest("tokyonight")}, nil)
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())
	model.picker.setFolded("work", true)
	model.picker.setFolded("work/shop", true)

	model.focusProfile("shop-prod")
	if profile, found := model.pickedProfile(); !found || profile.Name != "shop-prod" {
		t.Errorf("the cursor stands on %+v, found=%v", profile, found)
	}
}

func TestThePickerDrawsGroupHeaders(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, buildGroupedProfiles())
	model.picker.setFolded("Personal", true)

	drawn := stripEscapes(model.renderPicker())
	for _, line := range []string{"▸ Personal 1", "▾ work", "  ▾ shop", "      shop-prod"} {
		if !strings.Contains(drawn, line) {
			t.Errorf("the card does not draw %q:\n%s", line, drawn)
		}
	}
}

func TestThePickerDrawsTheIconOfAProfileBeforeItsName(t *testing.T) {
	model := buildOfflineModel(t, 120, 30)
	model.screen = ScreenPickingProfile
	setWorkspaceProfiles(model.workspace, []cfg.Profile{
		{Name: "shop", Engine: core.EngineSqlite, Database: "/tmp/shop.db", Icon: "★", Color: "accent"},
		{Name: "notes", Engine: core.EngineSqlite, Database: "/tmp/notes.db"},
	})

	drawn := stripEscapes(model.renderPicker())
	if !strings.Contains(drawn, "★ shop") {
		t.Errorf("the shop row draws no icon:\n%s", drawn)
	}
}
