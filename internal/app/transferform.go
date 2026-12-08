package app

import (
	"path/filepath"
	"time"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/task"
)

// TransferKind is the work of a transfer form.
type TransferKind string

const (
	// TransferImport writes the rows or the documents of a file into a table.
	TransferImport TransferKind = "import"
	// TransferDump writes a dump file, or runs one back into the server.
	TransferDump TransferKind = "dump"
)

// TransferForm is the import, dump or restore form of a connection.
type TransferForm struct {
	Kind   TransferKind
	Import ImportRequest
	Dump   DumpRequest
	// Problem is the problem the last step of the form reported.
	Problem string
}

// IsRunning is true while a step of the form reads or writes.
func (form *TransferForm) IsRunning() bool {
	return form.Import.Running || form.Dump.Running
}

// SetRunning marks a step of the form as running, or as ended.
func (form *TransferForm) SetRunning(running bool) {
	if form.Kind == TransferImport {
		form.Import.Running = running
		return
	}
	form.Dump.Running = running
}

// SetProgress keeps how far the step of the form has come.
func (form *TransferForm) SetProgress(progress Progress) {
	if form.Kind == TransferImport {
		form.Import.Progress = progress
		return
	}
	form.Dump.Progress = progress
}

// IsPicking is true while the form waits for the file it reads.
func (form *TransferForm) IsPicking() bool {
	if form.Kind == TransferImport {
		return form.Import.Stage == ImportPick
	}
	return form.Dump.Stage == DumpPick
}

// IsSaving is true for a form that writes the file it picks.
func (form *TransferForm) IsSaving() bool {
	return form.Kind == TransferDump && form.Dump.Mode == DumpWrite
}

// ListExtensions returns the extensions of the files the form reads or writes.
func (form *TransferForm) ListExtensions() []string {
	if form.Kind == TransferImport {
		return ListImportExtensions(form.Import.Documents)
	}
	return dump.FileExtensions
}

// ReadPath returns the file of the form.
func (form *TransferForm) ReadPath() string {
	if form.Kind == TransferImport {
		return form.Import.Plan.Path
	}
	return form.Dump.Path
}

// WriteValue writes a typed value or a choice into the field with that key.
func (form *TransferForm) WriteValue(key, value string) {
	if form.Kind == TransferDump {
		WriteDumpValue(form, key, value)
		return
	}
	for _, field := range BuildImportFields(*form) {
		if field.Key != key {
			continue
		}
		if len(field.Choices) > 0 {
			ChooseImportValue(form, key, value)
		} else {
			WriteImportValue(form, key, value)
		}
	}
}

// PickFile takes the file the user picked into the form.
func (form *TransferForm) PickFile(path string) {
	if form.Kind == TransferImport {
		PickImportFile(form, path)
		return
	}
	form.Dump.Path, form.Dump.Stage, form.Problem = path, DumpForm, ""
}

// OpenTransfer opens the import, dump or restore form of an entry of the object menu on a row
// of the tree, in place of the form before it. A dump file is offered in the directory. The
// outcome is done once the form is open; a refusal is its problem or its notice.
func (connection *Connection) OpenTransfer(rowID, actionID, directory string, now time.Time) Outcome {
	row, found := connection.FindTreeRow(rowID, now)
	if !found {
		return Outcome{Problem: format.NoSuchRow}
	}
	node := row.Node
	var form TransferForm
	switch actionID {
	case ObjectImportFile, ObjectImportNewTable:
		if connection.Profile().AccessMode == cfg.AccessReadOnly {
			return Outcome{Problem: ImportReadOnlyProblem}
		}
		if connection.Session.ReadTransactionState() != db.TransactionNone {
			return Outcome{Problem: task.ImportTransactionProblem}
		}
		capabilities := connection.Session.Capabilities()
		if !capabilities.WritesDDL && !capabilities.StoresDocuments {
			return Outcome{Notice: ImportUnavailable}
		}
		options := load.DefaultReadOptions()
		if capabilities.StoresDocuments {
			options.Format = load.FileJSON
		}
		table, creating := node.Table.Qualified(), actionID == ObjectImportNewTable
		if creating {
			table = db.TableRef{Schema: node.Schema}.Qualified()
		}
		form = TransferForm{Kind: TransferImport, Import: ImportRequest{
			Stage:     ImportPick,
			Plan:      load.Plan{Options: options, Table: table, CreatesTable: creating},
			Documents: capabilities.StoresDocuments,
		}}
	case ObjectDumpTable, ObjectDumpSchema:
		target, options := node.Schema, dump.Options{Schema: node.Schema, Content: dump.ContentAll}
		if actionID == ObjectDumpTable {
			target, options.Schema, options.Tables = node.Table.Name, node.Table.Schema, []db.TableRef{node.Table}
		}
		form = TransferForm{Kind: TransferDump, Dump: DumpRequest{
			Mode: DumpWrite, Stage: DumpForm, Target: target, Options: options,
			Path: filepath.Join(directory, BuildDumpFilename(target, now)),
		}}
	case ObjectRestoreFile:
		if connection.Profile().AccessMode == cfg.AccessReadOnly {
			return Outcome{Problem: RestoreReadOnlyProblem}
		}
		if connection.Session.ReadTransactionState() != db.TransactionNone {
			return Outcome{Problem: DumpTransactionProblem}
		}
		form = TransferForm{Kind: TransferDump, Dump: DumpRequest{Mode: DumpRestore, Stage: DumpPick}}
	default:
		return Outcome{Problem: format.DescribeUnknownEntry(actionID)}
	}
	connection.CloseTransfer()
	connection.Transfer = &form
	return Outcome{Done: true}
}

// CloseTransfer closes the transfer form and stops the step that runs.
func (connection *Connection) CloseTransfer() {
	connection.StopImport()
	connection.StopDump()
	connection.Transfer = nil
}
