package tui

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db/postgres"
	"github.com/masumedb/masume/internal/query"
)

// readActiveDialect returns how the server on screen writes SQL, or the default dialect
// where no connection is open.
func (model *Model) readActiveDialect() *query.Dialect {
	if connection := model.Active(); connection != nil {
		return connection.Session.Dialect()
	}
	return postgres.Dialect
}

// readImportFieldKey returns the key of the row of the import form the cursor stands on.
func readImportFieldKey(overlay app.Overlay) string {
	fields := app.BuildImportFields(*overlay.Transfer)
	if overlay.Field < 0 || overlay.Field >= len(fields) {
		return ""
	}
	return fields[overlay.Field].Key
}

// StepImportChoice returns the overlay with the next value of the field under the cursor. A
// field that is typed into steps through nothing.
func StepImportChoice(overlay *app.Overlay, step int) {
	fields := app.BuildImportFields(*overlay.Transfer)
	if overlay.Field < 0 || overlay.Field >= len(fields) {
		return
	}
	field := fields[overlay.Field]
	if len(field.Choices) == 0 {
		return
	}

	at := 0
	for index, choice := range field.Choices {
		if choice == field.Value {
			at = index
		}
	}
	app.ChooseImportValue(overlay.Transfer, field.Key, field.Choices[wrap(at+step, len(field.Choices))])
}

// StepImportField moves the cursor to another row of the form and hands it the value of
// that row.
func StepImportField(overlay *app.Overlay, step int) {
	fields := app.BuildImportFields(*overlay.Transfer)
	if len(fields) == 0 {
		return
	}
	focusImportField(overlay, wrap(overlay.Field+step, len(fields)))
}

func focusImportField(overlay *app.Overlay, target int) {
	fields := app.BuildImportFields(*overlay.Transfer)
	if len(fields) == 0 {
		return
	}
	if overlay.Draft != nil {
		app.WriteImportValue(overlay.Transfer, readImportFieldKey(*overlay), overlay.Draft.Text)
	}
	overlay.Field = clamp(target, len(fields))
	value := app.BuildImportFields(*overlay.Transfer)[overlay.Field].Value
	overlay.Draft = app.NewEditorBuffer(value, len(value))
}
