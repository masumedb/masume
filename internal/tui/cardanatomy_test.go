package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/keymap"
)

// openImportFormCard opens the first stage of an import of a CSV file on a connection.
func openImportFormCard(connection *app.Connection) {
	form := app.TransferForm{Kind: app.TransferImport, Import: app.ImportRequest{Stage: app.ImportFile}}
	form.Import.Plan.Path = "/tmp/orders.csv"
	form.Import.Plan.Options.Format = "csv"
	form.Import.Plan.Options.Delimiter = ","
	openTransferCard(connection, form)
	connection.Overlay.Draft = app.NewEditorBuffer("", 0)
}

func TestEveryCardLeadsWithItsPrimaryButton(t *testing.T) {
	for _, held := range []struct {
		name    string
		open    func(*testing.T) *Model
		primary keymap.ActionID
		label   string
	}{
		{
			name: "the connection form",
			open: func(t *testing.T) *Model {
				model := buildOfflineModel(t, 120, 40)
				model.screen = ScreenEditingConnection
				model.form = buildTestForm(model, cfg.Profile{Name: "alpha", Engine: "postgres"}, true)
				return model
			},
			primary: keymap.ActionSaveForm, label: "save",
		},
		{
			name: "the password card",
			open: func(t *testing.T) *Model {
				useMockKeyring(t)
				model := buildOfflineModel(t, 120, 40)
				model.screen = ScreenPromptingPassword
				model.picker.askPassword(buildPromptingProfile("shop"))
				return model
			},
			primary: keymap.ActionChooseRow, label: "connect",
		},
		{
			name: "the save connection question",
			open: func(t *testing.T) *Model {
				model := buildOfflineModel(t, 120, 40)
				model.workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))
				pressAndFinish(model, pressCtrlC())
				return model
			},
			primary: keymap.ActionAnswerYes, label: "save and quit",
		},
		{
			name: "the import form",
			open: func(t *testing.T) *Model {
				model, connection, _ := buildBatchModel(t)
				openImportFormCard(connection)
				return model
			},
			primary: keymap.ActionSaveForm, label: "read the file",
		},
		{
			name: "the question over the workspace",
			open: func(t *testing.T) *Model {
				model, connection, _ := buildEditingModel(t, "delete from orders", 0)
				connection.Overlay = app.Overlay{
					Kind: app.OverlayConfirm, Title: " run it ", Body: "this reads no rows back",
				}
				return model
			},
			primary: keymap.ActionAnswerYes, label: "run",
		},
	} {
		t.Run(held.name, func(t *testing.T) {
			model := held.open(t)
			frame := strings.Split(model.render(), "\n")

			button, found := findCardButton(model, held.primary)
			if !found || button.row == model.layout.hintRow || button.row == model.layout.titleRow {
				t.Fatalf("the card has no %q button", held.primary)
			}
			if first := readCardButtons(model, button.row)[0]; first != held.primary {
				t.Errorf("the first button runs %q, wanted %q", first, held.primary)
			}
			if text := cutRowText(frame[button.row], button.from, button.to); !strings.Contains(
				text, held.label) {
				t.Errorf("the primary button reads %q, wanted %q", strings.TrimSpace(text), held.label)
			}
		})
	}
}

func TestAPressOnAnAnswerOfTheSaveQuestionAnswersIt(t *testing.T) {
	model := buildOfflineModel(t, 120, 40)
	model.workspace.KeepUnsavedProfile(buildUnsavedProfile("shop"))
	pressAndFinish(model, pressCtrlC())
	model.render()

	button, found := findCardButton(model, keymap.ActionAnswerNo)
	if !found {
		t.Fatal("the question has no button for no")
	}
	model.finishStep(clickMouse(model, button.from, button.row))
	if model.confirm != nil || !model.quitting {
		t.Error("the press on quit without saving did not answer the question")
	}
}

func TestAPressOnCancelLeavesThePasswordCard(t *testing.T) {
	model := buildOfflineModel(t, 120, 40)
	model.screen = ScreenPromptingPassword
	model.picker.askPassword(buildPromptingProfile("shop"))
	model.render()

	button, found := findCardButton(model, keymap.ActionClose)
	if !found {
		t.Fatal("the password card has no cancel button")
	}
	clickMouse(model, button.from, button.row)
	if model.screen == ScreenPromptingPassword {
		t.Error("the press on cancel left the password card open")
	}
}

func TestTheImportFormGroupsItsFieldsAndMarksProduction(t *testing.T) {
	model, connection, _ := buildBatchModel(t)
	connection.Session.(*offlineSession).profile.Environment = cfg.EnvironmentProd
	openImportFormCard(connection)
	drawn := stripEscapes(model.render())

	for _, said := range []string{"SOURCE", "PRODUCTION", `delimiter                   ","`} {
		if !strings.Contains(drawn, said) {
			t.Errorf("the import card shows nothing of %q:\n%s", said, drawn)
		}
	}
}

func TestCtrlSReadsTheImportFileFromThePathRow(t *testing.T) {
	model, connection, _ := buildBatchModel(t)
	openImportFormCard(connection)
	model.render()

	_, command := model.readOverlayKey(connection, tea.Key{Code: 's', Mod: tea.ModCtrl})
	settleCommand(model, command)
	if connection.Transfer.Import.Stage == app.ImportPick {
		t.Error("Ctrl+S on the path row opened the file picker")
	}
	if connection.Transfer.Import.Stage != app.ImportMapping && connection.Transfer.Problem == "" {
		t.Error("Ctrl+S on the path row did not read the file")
	}
}

func TestAPressOnAHeadingRowMarksNoField(t *testing.T) {
	block := rowsHit{top: 10, count: 5, gap: 2, from: 0, to: 20}
	for y, wanted := range map[int]int{10: 0, 11: 1, 13: 2, 14: 3} {
		if item, found := block.holds(5, y); !found || item != wanted {
			t.Errorf("row %d holds item %d, found %v, wanted %d", y, item, found, wanted)
		}
	}
	if _, found := block.holds(5, 12); found {
		t.Error("the heading row holds a field")
	}
}
