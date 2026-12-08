package tui

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/transfer"
	"github.com/masumedb/masume/internal/present"
)

// openTransfer opens the import, dump or restore form of an entry of the object menu on a
// row of the tree. A dump file is offered in the directory the client was started in, and a
// form that reads a file opens on the picker.
func (model *Model) openTransfer(
	connection *app.Connection, row present.TreeRow, actionID string,
) (tea.Model, tea.Cmd) {
	directory, _ := os.Getwd()
	outcome := connection.OpenTransfer(row.ID, actionID, directory, time.Now())
	if !outcome.Done {
		if outcome.Problem != "" {
			connection.ShowError(outcome.Problem)
		} else {
			connection.Show(outcome.Notice)
		}
		return model, nil
	}
	form := connection.Transfer
	kind, title := app.OverlayImport, " import "
	if form.Kind == app.TransferDump {
		kind, title = app.OverlayDump, " dump "
		if form.Dump.Mode == app.DumpRestore {
			title = " restore "
		}
	}
	path := form.ReadPath()
	connection.Open(app.Overlay{
		Kind: kind, Title: title, Transfer: form, Draft: app.NewEditorBuffer(path, len(path)),
	})
	model.readConnectionView(connection).importColumnOffset = 0
	if !form.IsPicking() {
		return model, nil
	}
	// The card opens on the picker, and the path can still be typed on the row it fills in.
	return model, model.openFilePicker(model.ActiveID(), form.ListExtensions())
}

// stepImport takes the import to its next stage: the file is read, then what it would do is
// checked, and only then are the rows written. The row that holds the path opens the picker
// again, at whichever stage the form stands.
func (model *Model) stepImport(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	form := overlay.Transfer
	if form.Import.Running || form.Import.Stage == app.ImportPick {
		return model, nil
	}
	if readImportFieldKey(*overlay) == "path" {
		form.Import.Stage = app.ImportPick
		form.Problem = ""
		return model, model.openFilePicker(model.ActiveID(), form.ListExtensions())
	}
	return model, model.stepTransfer(connection, overlay)
}

// stepTransfer runs the next step of the form of the card with the transfer service. A read
// of the file puts the cursor on the first row of the mapping, and a step that ended well
// closes the card.
func (model *Model) stepTransfer(connection *app.Connection, overlay *app.Overlay) tea.Cmd {
	form := overlay.Transfer
	if form.IsRunning() || form.IsPicking() {
		return nil
	}
	id, service := model.workspace.FindConnectionID(connection), model.transferService
	return model.runTransferStep(connection, form, func() transfer.StepView { return service.StepTransfer(id) })
}

// runTransferStep runs a command of the transfer service, and shows its outcome on the card
// of the form.
func (model *Model) runTransferStep(
	connection *app.Connection, form *app.TransferForm, command func() transfer.StepView,
) tea.Cmd {
	stage := form.Import.Stage
	form.Problem = ""
	return runService(command, func(step transfer.StepView) tea.Cmd {
		if overlay := &connection.Overlay; overlay.Transfer == form && stage != app.ImportMapping &&
			form.Import.Stage == app.ImportMapping {
			StepImportField(overlay, 0)
		}
		return model.showOutcome(connection, step.Outcome, func(outcome app.Outcome) tea.Cmd {
			if outcome.Done {
				connection.CloseEveryOverlay()
			}
			return nil
		})
	})
}
