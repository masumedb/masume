package tui

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

// openTransferCard puts a transfer form on a connection and opens its card, as the object menu
// opens it.
func openTransferCard(connection *app.Connection, form app.TransferForm) *app.Overlay {
	connection.Transfer = &form
	kind := app.OverlayImport
	if form.Kind == app.TransferDump {
		kind = app.OverlayDump
	}
	path := form.ReadPath()
	connection.Open(app.Overlay{Kind: kind, Transfer: connection.Transfer, Draft: app.NewEditorBuffer(path, len(path))})
	return &connection.Overlay
}

// buildTestForm returns the form of a profile as the edit key opens it, or the form of a new
// profile.
func buildTestForm(model *Model, profile cfg.Profile, editing bool) *FormState {
	if !editing {
		return NewFormState(model.profileService.NewProfileForm())
	}
	model.workspace.KeepProfile("", profile)
	return NewFormState(model.profileService.EditProfileForm(profile.Name))
}
