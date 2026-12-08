package tui

import (
	"github.com/masumedb/masume/internal/app"
)

// StepDumpField moves the cursor to another row of the form, and wraps at each end.
func StepDumpField(overlay *app.Overlay, step int) {
	fields := app.BuildDumpFields(overlay.Transfer.Dump)
	if len(fields) == 0 {
		return
	}
	focusDumpField(overlay, wrap(overlay.Field+step, len(fields)))
}

func focusDumpField(overlay *app.Overlay, target int) {
	fields := app.BuildDumpFields(overlay.Transfer.Dump)
	if len(fields) == 0 {
		return
	}
	if overlay.Draft != nil {
		writeDumpField(overlay, overlay.Draft.Text)
	}
	overlay.Field = clamp(target, len(fields))
	value := app.BuildDumpFields(overlay.Transfer.Dump)[overlay.Field].Value
	overlay.Draft = app.NewEditorBuffer(value, len(value))
}

// writeDumpField writes what was typed into the field under the cursor. Only the path is
// typed into.
func writeDumpField(overlay *app.Overlay, written string) {
	fields := app.BuildDumpFields(overlay.Transfer.Dump)
	if overlay.Field < 0 || overlay.Field >= len(fields) || fields[overlay.Field].Key != "path" {
		return
	}
	app.WriteDumpValue(overlay.Transfer, "path", written)
}

// StepDumpChoice takes the next value of the field under the cursor. A field that is typed
// into steps through nothing.
func StepDumpChoice(overlay *app.Overlay, step int) {
	fields := app.BuildDumpFields(overlay.Transfer.Dump)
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
	app.WriteDumpValue(overlay.Transfer, field.Key, field.Choices[wrap(at+step, len(field.Choices))])
}
