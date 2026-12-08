package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// TestStateKind is the connection test status.
type TestStateKind string

// The four states a test can be in.
const (
	TestIdle    TestStateKind = "idle"
	TestRunning TestStateKind = "running"
	TestPassed  TestStateKind = "passed"
	TestFailed  TestStateKind = "failed"
)

// FormState contains connection fields, focus, and test status.
type FormState struct {
	fieldEditor
	// Editing is the name of the profile the form edits, and empty for a new one or a copy.
	Editing string
	// Copying is the name of the profile the form copies, and empty for any other form.
	Copying string
	// How the last test of the connection went.
	Test    TestStateKind
	Message string
	// BadField is the key of the field the last failure is about, or empty.
	BadField string
	// Offset is the first visible field row when the form overflows the terminal height.
	Offset int
	// The file picker the connection form has open on one of its fields.
	filePicker *formPickerState
}

// NewFormState opens the form of the profiles service.
func NewFormState(view profiles.FormView) *FormState {
	form := &FormState{
		fieldEditor: fieldEditor{
			Fields: view.Fields,
			shown:  cfg.FindShownFields,
			apply:  cfg.ApplyFieldChange,
		},
		Editing: view.Editing, Copying: view.Copying,
		Test: TestIdle,
	}
	form.openField()
	return form
}

// openForm opens the profile form, or shows why it did not open.
func (model *Model) openForm(view profiles.FormView) {
	if view.Error != "" {
		model.picker.problem = view.Error
		return
	}
	model.form = NewFormState(view)
	model.screen = ScreenEditingConnection
}

// reportFailure writes a failed test or save, and moves the caret to the field it is about.
func (form *FormState) reportFailure(problem, field string) {
	form.Test, form.Message, form.BadField = TestFailed, problem, ""
	if field != "" {
		form.focusField(field)
	}
}

// focusField moves the caret to the shown field with that key, and marks the field as the one
// the failure is about.
func (form *FormState) focusField(key string) {
	form.keepField()
	for index, field := range form.Shown() {
		if field.Key == key {
			form.Cursor, form.BadField = index, key
			form.openField()
			return
		}
	}
}

// buildRequest returns the fields of the form for the profiles service.
func (form *FormState) buildRequest() profiles.FormRequest {
	form.keepField()
	return profiles.FormRequest{Fields: form.Fields, Editing: form.Editing, Copying: form.Copying}
}

// runFieldAction moves between the fields or steps the value of a choice. It returns true
// where the action belonged to the fields.
func (form *FormState) runFieldAction(action keymap.ActionID) bool {
	switch action {
	case keymap.ActionNextField, keymap.ActionChooseRow:
		form.StepField(1)
		return true
	case keymap.ActionPreviousField:
		form.StepField(-1)
		return true
	case keymap.ActionPreviousValue:
		return form.StepChoice(-1)
	case keymap.ActionNextValue:
		return form.StepChoice(1)
	}
	return false
}

// typeKey types one press into the field under the caret.
func (form *FormState) typeKey(key tea.Key) {
	if isCtrlKey(key, 'a') {
		form.Draft.MoveToLineStart(false)
		return
	}
	if isCtrlKey(key, 'e') {
		form.Draft.MoveToLineEnd(false)
		return
	}
	switch key.Code {
	case tea.KeyHome:
		form.Draft.MoveToLineStart(false)
		return
	case tea.KeyEnd:
		form.Draft.MoveToLineEnd(false)
		return
	case tea.KeyLeft:
		form.Draft.MoveCaret(-1, false)
		return
	case tea.KeyRight:
		form.Draft.MoveCaret(1, false)
		return
	case tea.KeyBackspace:
		form.Draft.DeleteBackward()
		form.keepField()
		return
	case tea.KeyDelete:
		form.Draft.DeleteForward()
		form.keepField()
		return
	}

	if key.Text != "" && !key.Mod.Contains(uv.ModCtrl) && !key.Mod.Contains(uv.ModAlt) {
		form.Draft.Insert(key.Text)
		form.keepField()
	}
}

// paste inserts pasted text into the field under the caret.
func (form *FormState) paste(pasted string) {
	// A pasted connection string fills the whole form, so it takes the place of the field
	// rather than joining what the field already holds.
	if _, isURL := cfg.ParseConnectionURL(strings.TrimSpace(pasted)); isURL {
		form.Draft = app.NewEditorBuffer(
			strings.TrimSpace(pasted), len(strings.TrimSpace(pasted)))
		form.keepField()
		form.openField()
		return
	}
	form.Draft.Insert(pasted)
	form.keepField()
}

// testFormWithTypedPassword runs the test of the form with the password the user typed, and
// returns to the form.
func (model *Model) testFormWithTypedPassword() (tea.Model, tea.Cmd) {
	password := model.picker.password.Text
	model.picker.testsForm = false
	if model.form == nil {
		model.screen = ScreenPickingProfile
		return model, nil
	}
	model.screen = ScreenEditingConnection
	model.form.Test, model.form.Message = TestRunning, ""
	return model, model.testForm(password, true)
}

// testForm opens the profile the form describes and closes it again, with the profiles
// service. A profile that asks the user for its password opens the password card.
func (model *Model) testForm(password string, typed bool) tea.Cmd {
	form, service := model.form, model.profileService
	request := form.buildRequest()
	return runService(func() profiles.TestView {
		return service.TestProfile(request, password, typed)
	}, func(view profiles.TestView) tea.Cmd {
		if model.form != form {
			return nil
		}
		switch {
		case view.NeedsPassword:
			form.Test, form.Message = TestIdle, ""
			if model.screen == ScreenEditingConnection {
				model.picker.askPasswordForFormTest(*view.Profile)
				model.screen = ScreenPromptingPassword
			}
		case view.Problem != "":
			form.reportFailure(view.Problem, view.Field)
		default:
			form.Test, form.Message = TestPassed, view.ServerVersion
		}
		return nil
	})
}

// readFormKey returns what one press does in the connection form.
func (model *Model) readFormKey(key tea.Key) (tea.Model, tea.Cmd) {
	form := model.form
	if form == nil {
		model.screen = ScreenPickingProfile
		return model, nil
	}

	if form.filePicker != nil {
		return model.readFormPickerKey(key)
	}
	if taken, next, command := model.readButtonKey(key, cardFields{
		cursor: form.Cursor, count: len(form.Shown()), step: form.StepField, typesText: true,
	}); taken {
		return next, command
	}

	// Escape belongs to no action. It closes the form.
	if key.Code == tea.KeyEscape {
		model.screen = ScreenPickingProfile
		return model, nil
	}

	match, matched := model.keymap.MatchOnly(key,
		keymap.FindDialogActions("form"), cfg.ScopeDialog, cfg.ScopeList)
	if matched {
		if held, command, ran := model.runFormAction(match); ran {
			return held, command
		}
		// A field that holds a file path opens the picker instead of stepping on.
		if match.Action == keymap.ActionChooseRow {
			if field, focused := form.findFocusedField(); focused &&
				cfg.TakesFilePath(form.Fields, field.Key) {
				form.keepField()
				return model, model.openFormFilePicker(field)
			}
		}
		if form.runFieldAction(match.Action) {
			return model, nil
		}
	}
	form.typeKey(key)
	return model, nil
}

// pasteIntoForm inserts pasted text or fills the form from a connection URL.
func (model *Model) pasteIntoForm(written string) (tea.Model, tea.Cmd) {
	form := model.form
	if form == nil || model.confirm != nil {
		return model, nil
	}
	form.paste(flattenPaste(written))
	return model, nil
}

// runFormAction runs one action of the connection form, whether a key or a press asked for
// it. It reports whether the action belonged to the form.
func (model *Model) runFormAction(match keymap.Match) (tea.Model, tea.Cmd, bool) {
	form := model.form
	if form == nil {
		return model, nil, false
	}
	switch match.Action {
	case keymap.ActionSaveForm:
		held, command := model.saveForm()
		return held, command, true
	case keymap.ActionClose:
		model.screen = ScreenPickingProfile
		return model, nil, true
	case keymap.ActionTestConnection:
		form.Test, form.Message, form.BadField = TestRunning, "", ""
		return model, model.testForm("", false), true
	}
	return model, nil, false
}

// saveForm writes the profile into the config file with the profiles service, and reports
// what it could not write.
func (model *Model) saveForm() (tea.Model, tea.Cmd) {
	form, service := model.form, model.profileService
	request := form.buildRequest()
	return model, runService(func() profiles.SaveView {
		return service.SaveProfile(request)
	}, func(saved profiles.SaveView) tea.Cmd {
		if model.form != form {
			return nil
		}
		if saved.Error != "" {
			form.reportFailure(saved.Error, saved.Field)
			return nil
		}
		if saved.Notice != "" {
			model.picker.problem = saved.Notice
		}
		model.focusProfile(saved.Name)
		model.screen = ScreenPickingProfile
		model.form = nil
		return nil
	})
}

// findProfileIndex returns where the profile of that name stands, and whether the list holds
// one.
func findProfileIndex(profiles []cfg.Profile, name string) (int, bool) {
	for at, held := range profiles {
		if held.Name == name {
			return at, true
		}
	}
	return 0, false
}

// askDeleteProfile asks before a profile is removed from the config file, with the
// profiles service.
func (model *Model) askDeleteProfile(profile cfg.Profile) (tea.Model, tea.Cmd) {
	asked := model.profileService.DeleteProfile(profile.Name)
	if asked.Problem != "" {
		model.picker.problem = asked.Problem
		return model, nil
	}
	if asked.Question == nil {
		return model, nil
	}
	question, workspace := *asked.Question, model.workspace
	answer := func(choice string) tea.Cmd {
		return runService(func() app.Outcome {
			return workspace.Answer(question.ID, app.Answer{Choice: choice})
		}, func(outcome app.Outcome) tea.Cmd {
			switch {
			case outcome.Problem != "":
				model.picker.problem = outcome.Problem
			case outcome.Done:
				if outcome.Notice != "" {
					model.picker.problem = outcome.Notice
				}
				model.picker.focus(model.picker.cursor, len(model.listShownPickerRows()))
			}
			return nil
		})
	}
	model.confirm = &confirmState{
		Title: " " + question.Title + " ", Body: question.Body, Destructive: question.Destructive,
		Answer: func(confirmed bool) tea.Cmd {
			if confirmed {
				return answer(app.AnswerYes)
			}
			return answer(app.AnswerNo)
		},
		Cancel: func() tea.Cmd { return answer("") },
	}
	return model, nil
}

// confirmState is a question a screen without a connection asks, which holds its own answer.
type confirmState struct {
	Title string
	Body  string
	// The words the card puts on the two answers. Empty gives "yes" and "no".
	Yes string
	No  string
	// True for a question whose answer cannot be taken back, which the card draws in the
	// colour of an error.
	Destructive bool
	// Answer runs for both answers. Escape closes the question without either.
	Answer func(bool) tea.Cmd
	// Commit is a third answer, drawn first with the commit key. Nil draws two answers.
	Commit func() tea.Cmd
	// Cancel runs when Escape closes the question.
	Cancel func() tea.Cmd
}

// The widths of the connection form.
const (
	widestFormCard    = 76
	narrowestFormCard = 40
	formLabelWidth    = 20
)

// renderForm draws the connection form: one row per field, and how the last test went.
func (model *Model) renderForm() string {
	if model.form.filePicker != nil {
		return model.renderFormPicker()
	}
	form := model.form
	cardWidth := layout.ResolveCardWidth(widestFormCard, narrowestFormCard, model.width)
	valueWidth := max(cardWidth-6-formLabelWidth, 8)

	title := " new connection "
	if form.Copying != "" {
		title = " duplicate " + form.Copying + " "
	} else if form.Editing != "" {
		title = " edit " + form.Editing + " "
	}

	// The card stands under the title bar, and its height follows what it holds, clamped to
	// the available terminal height with scrolling around the focused field.
	messageLines := layout.WrapWords(form.Message, cardWidth-4)
	shown := form.Shown()
	chrome := formCardChrome
	if form.Test == TestFailed {
		chrome += len(messageLines) - 1
	}
	maxFields := max(model.height-2-chrome, 1)
	visibleFields := min(len(shown), maxFields)
	if form.Cursor < form.Offset {
		form.Offset = form.Cursor
	}
	if form.Cursor >= form.Offset+visibleFields {
		form.Offset = form.Cursor - visibleFields + 1
	}
	form.Offset = min(max(form.Offset, 0), max(len(shown)-visibleFields, 0))

	thumb := buildScrollThumb(form.Offset, visibleFields, len(shown))
	fieldValueWidth := valueWidth
	if len(thumb) > 0 {
		fieldValueWidth = max(valueWidth-1, 8)
	}

	cardRows := visibleFields + chrome
	left := roundHalfUp(model.width - cardWidth)
	cardTop := titleBarRows + max(roundHalfUp(model.height-2-cardRows), 0)
	model.layout.formChoices = nil

	lines := make([]string, 0, visibleFields+6)
	for at := range visibleFields {
		index := form.Offset + at
		field := shown[index]
		focused := index == form.Cursor
		marker := "  "
		labelStyle := model.styles.Muted()
		if focused {
			marker = present.FitText(model.icons.Icon(cfg.IconField), fieldMarkerWidth)
			labelStyle = model.styles.Accent()
		}
		if field.Key == form.BadField && form.Test == TestFailed {
			labelStyle = model.styles.Error()
			if !focused {
				marker = present.FitText(model.icons.Icon(cfg.IconProblem), fieldMarkerWidth)
			}
		}
		label := marker + present.FitText(field.Label, formLabelWidth)

		value := field.Value
		if focused {
			value = form.Draft.Text
		}
		// Only the field being typed into stands on a ground of its own, so a row of
		// fields does not read as one dark block.
		look := FieldLook{
			Ground: model.styles.Theme.Panel, Ink: model.styles.Theme.Muted,
			Masked: field.Key == "password", Placeholder: cfg.DescribeFormValue(field),
		}
		// An empty path names the key that opens the picker, and it keeps naming it
		// while the caret stands in the field.
		if cfg.TakesFilePath(form.Fields, field.Key) {
			look.Placeholder = model.describeFilePickerKey()
			look.KeepsPlaceholder = true
			if !focused {
				value = present.TruncatePath(value, fieldValueWidth)
			}
		}
		if focused {
			look.Ground, look.Ink, look.Focused =
				model.styles.Theme.Header, model.styles.Theme.Text, true
		}
		buffer := app.NewEditorBuffer(value, len(value))
		if focused && form.Draft != nil {
			buffer = form.Draft
		}
		written := model.renderField(buffer, fieldValueWidth, look)
		if len(field.Choices) > 0 {
			written = model.renderChoiceField(value, fieldValueWidth, index,
				cardTop+cardBodyRow+len(lines),
				left+cardBodyColumn+present.MeasureText(label), focused)
		}
		row := labelStyle.Render(label) + written
		if len(thumb) > 0 {
			row += model.styles.renderThumbCell(thumb[at], model.styles.Theme.Panel)
		}
		lines = append(lines, row)
	}

	lines = append(lines, "")
	switch form.Test {
	case TestRunning:
		lines = append(lines, model.styles.Accent().Render("testing…"))
	case TestPassed:
		passed := "ok"
		if form.Message != "" {
			passed += " · " + format.SafeText(form.Message)
		}
		lines = append(lines, paintText(model.styles.Theme.Success, nil, passed))
	case TestFailed:
		for _, line := range messageLines {
			lines = append(lines, model.styles.Error().Render(line))
		}
	default:
		lines = append(lines, model.styles.Muted().Render("not tested"))
	}

	lines = append(lines, model.styles.Faint().Render(
		present.TruncateText(model.describeFormHint(), cardWidth-4)), "")
	save := model.buildCardButton(cfg.ScopeDialog, keymap.ActionSaveForm, "save")
	save.primary = true
	lines = append(lines, model.renderButtonRow([]cardButton{
		save,
		model.buildCardButton(cfg.ScopeDialog, keymap.ActionTestConnection, "test"),
		model.buildCardButton(cfg.ScopeDialog, keymap.ActionClose, "cancel"),
	}, noButtonFocus, cardTop+cardBodyRow+len(lines), left+cardBodyColumn))

	model.layout.formRows = rowsHit{
		top:    cardTop + cardBodyRow,
		count:  visibleFields,
		offset: form.Offset,
		from:   left + 1, to: left + cardWidth - 2,
	}
	return model.renderCard(title, cardWidth, lines, plainCard)
}

// fieldMarkerWidth is the column the mark of the field being written into keeps: the mark and
// the blank after it. Every field keeps it, so the names of the fields line up.
const fieldMarkerWidth = 2

// formCardChrome is the rows the card keeps besides its fields: the blank row, the row that
// reports the test, the row of the hint, the blank row over the buttons, the row of buttons,
// the two borders and the blank row inside each one.
const formCardChrome = 9

// describeFormHint returns the faint line under the fields: the password source of the auth
// field, or the paste hint of the form.
func (model *Model) describeFormHint() string {
	field, focused := model.form.findFocusedField()
	if !focused {
		return ""
	}
	return cfg.DescribeFormField(model.form.Fields, field.Key, model.form.Draft.Text)
}

// describeFilePickerKey returns what an empty path field says: the key that opens the file
// picker.
func (model *Model) describeFilePickerKey() string {
	chord := model.registry.FormatFirstActionChord(cfg.ScopeList, keymap.ActionChooseRow)
	if chord == "" {
		return "choose a file"
	}
	return "press " + chord + " to choose a file"
}

// The marks a field that steps through a list of values draws on each side of its value.
const (
	// choiceMarkChrome is the padded left and right step marks inside the select pill.
	choiceMarkChrome = 6
)

// renderChoiceField draws a boxed form select control that steps through a list of values,
// with clickable step chevrons on each side. Both focused and unfocused states sit on a
// recessed pill so selectable fields stand apart from static labels and text inputs.
func (model *Model) renderChoiceField(
	value string, width, field, row, left int, focused bool,
) string {
	theme := model.styles.Theme
	room := max(width-choiceMarkChrome, 1)
	written := present.TruncateText(value, room)
	writtenWidth := present.MeasureText(written)
	pillGround, markInk, textInk := theme.Header, theme.Faint, theme.Text
	if focused {
		pillGround, markInk = theme.Selection, theme.Accent
		model.layout.formChoices = append(model.layout.formChoices, choiceHit{
			field: field, row: row,
			back: left + 1, on: left + writtenWidth + 4,
		})
	}
	valDrawn := paintText(textInk, pillGround, written)
	if focused {
		valDrawn = paintBoldText(textInk, pillGround, written)
	}
	return paintText(markInk, pillGround, " "+model.icons.Icon(cfg.IconStepBack)+" ") +
		valDrawn +
		paintText(markInk, pillGround, " "+model.icons.Icon(cfg.IconStepOn)+" ") +
		paintOn(theme.Panel, strings.Repeat(" ", max(room-writtenWidth, 0)))
}

// readConfirmKey returns a question a screen without a connection asked.
func (model *Model) readConfirmKey(key tea.Key) (tea.Model, tea.Cmd) {
	if key.Code == tea.KeyEscape {
		return model.runConfirmAction(keymap.ActionClose)
	}
	if taken, next, command := model.readButtonKey(key, cardFields{}); taken {
		return next, command
	}

	if model.confirm.Commit != nil {
		match, matched := model.keymap.MatchOnly(key,
			[]keymap.ActionID{keymap.ActionCommitTransaction}, cfg.ScopeGlobal)
		if matched {
			return model.runConfirmAction(match.Action)
		}
		if match.Waiting {
			return model, nil
		}
	}
	match, matched := model.keymap.MatchOnly(key, confirmActions, cfg.ScopeDialog, cfg.ScopeList)
	if !matched {
		return model, nil
	}
	return model.runConfirmAction(match.Action)
}

// confirmActions are the actions a question of the client reads.
var confirmActions = []keymap.ActionID{keymap.ActionAnswerYes, keymap.ActionAnswerNo, keymap.ActionClose}

// runConfirmAction answers the question a screen without a connection asked.
func (model *Model) runConfirmAction(action keymap.ActionID) (tea.Model, tea.Cmd) {
	held := model.confirm
	switch action {
	case keymap.ActionAnswerYes, keymap.ActionChooseRow:
		model.confirm = nil
		return model, held.Answer(true)
	case keymap.ActionAnswerNo:
		model.confirm = nil
		return model, held.Answer(false)
	case keymap.ActionCommitTransaction:
		if held.Commit == nil {
			return model, nil
		}
		model.confirm = nil
		return model, held.Commit()
	case keymap.ActionClose:
		model.confirm = nil
		if held.Cancel == nil {
			return model, nil
		}
		return model, held.Cancel()
	}
	return model, nil
}
