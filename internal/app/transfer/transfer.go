// Package transfer runs the import, dump and restore forms of the connections: the file, the
// settings, the column mapping and the review of an import, and the runs with their progress.
package transfer

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/task"
)

// progressGap is the shortest time between two TransferStep events of one step.
const progressGap = 100 * time.Millisecond

// Service runs the transfer forms.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the transfer service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// FieldView is one row of the form. Mapping is true for a row that maps a column of the file.
type FieldView struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Choices []string `json:"choices"`
	Mapping bool     `json:"mapping"`
}

// ProgressView is how far a step of the form has come.
type ProgressView struct {
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Text  string `json:"text"`
}

// TransferView is the form of a connection: import, dump or restore. An empty Kind is a closed
// form. Path is the file of the form, Extensions are the extensions of the files the form
// takes, and Saves is true for a form that writes its file.
type TransferView struct {
	Kind       string       `json:"kind"`
	Title      string       `json:"title"`
	Stage      string       `json:"stage"`
	Fields     []FieldView  `json:"fields"`
	Note       string       `json:"note"`
	Problem    string       `json:"problem"`
	Advance    string       `json:"advance"`
	Running    bool         `json:"running"`
	Progress   ProgressView `json:"progress"`
	Summary    string       `json:"summary"`
	Route      string       `json:"route"`
	Refused    string       `json:"refused"`
	Problems   []string     `json:"problems"`
	Statements []string     `json:"statements"`
	Path       string       `json:"path"`
	Extensions []string     `json:"extensions"`
	Saves      bool         `json:"saves"`
}

// StepView is the outcome of a command of the form, and the form after it.
type StepView struct {
	app.Outcome
	Form TransferView `json:"form"`
}

// ReadTransfer returns the form of a connection.
func (service *Service) ReadTransfer(connectionID int) TransferView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return buildTransferView(nil, nil)
	}
	connection.Lock()
	defer connection.Unlock()
	return buildTransferView(connection.Transfer, connection.Session)
}

// OpenTransfer opens the import, dump or restore form of an entry of the object menu on a row
// of the tree. A dump file is offered in the directory.
func (service *Service) OpenTransfer(connectionID int, rowID, actionID, directory string) StepView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return StepView{Outcome: app.Outcome{Problem: format.NoConnectionOpen}, Form: buildTransferView(nil, nil)}
	}
	connection.Lock()
	defer connection.Unlock()
	outcome := connection.OpenTransfer(rowID, actionID, directory, time.Now())
	return StepView{Outcome: outcome, Form: buildTransferView(connection.Transfer, connection.Session)}
}

// ChooseFile takes a file into the form: the file to import or to restore, or the file of a
// dump. A file to import is read at once.
func (service *Service) ChooseFile(connectionID int, path string) StepView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return StepView{Form: buildTransferView(nil, nil)}
	}
	connection.Lock()
	form := connection.Transfer
	if form == nil || form.IsRunning() {
		defer connection.Unlock()
		return StepView{Form: buildTransferView(form, connection.Session)}
	}
	form.PickFile(path)
	if form.Kind != app.TransferImport {
		defer connection.Unlock()
		return StepView{Form: buildTransferView(form, connection.Session)}
	}
	return service.stepImport(connectionID, connection, form)
}

// SetField writes a typed value or a choice into the field with that key.
func (service *Service) SetField(connectionID int, key, value string) TransferView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return buildTransferView(nil, nil)
	}
	connection.Lock()
	defer connection.Unlock()
	form := connection.Transfer
	if form != nil && !form.IsRunning() {
		form.Problem = ""
		form.WriteValue(key, value)
	}
	return buildTransferView(form, connection.Session)
}

// LeaveReview takes the review of an import back to the form.
func (service *Service) LeaveReview(connectionID int) TransferView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return buildTransferView(nil, nil)
	}
	connection.Lock()
	defer connection.Unlock()
	form := connection.Transfer
	if form != nil && !form.IsRunning() {
		app.LeaveImportReview(form)
	}
	return buildTransferView(form, connection.Session)
}

// CloseTransfer closes the form of a connection and stops the step that runs.
func (service *Service) CloseTransfer(connectionID int) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return
	}
	connection.Lock()
	defer connection.Unlock()
	connection.CloseTransfer()
}

// StepTransfer takes the form to its next stage: an import reads the file, checks it and
// writes it; a dump writes its file and asks before it writes over one; a restore runs the
// statements of its file. A step that ended well closes the form, and its notice is the
// outcome. A problem stays on the form while the form is open.
func (service *Service) StepTransfer(connectionID int) StepView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return StepView{Form: buildTransferView(nil, nil)}
	}
	connection.Lock()
	form := connection.Transfer
	if form == nil || form.IsRunning() || form.IsPicking() {
		defer connection.Unlock()
		return StepView{Form: buildTransferView(form, connection.Session)}
	}
	switch {
	case form.Kind == app.TransferImport:
		return service.stepImport(connectionID, connection, form)
	case form.Dump.Mode == app.DumpRestore:
		return service.runRestore(connectionID, connection, form)
	}
	return service.stepDump(connectionID, connection, form)
}

// stepImport takes an import to its next stage. The caller holds the lock, and stepImport
// releases it.
func (service *Service) stepImport(connectionID int, connection *app.Connection, form *app.TransferForm) StepView {
	session := connection.Session
	refuse := func(problem string) StepView {
		defer connection.Unlock()
		form.Problem = problem
		return StepView{Form: buildTransferView(form, session)}
	}
	if connection.Profile().AccessMode == cfg.AccessReadOnly {
		return refuse(app.ImportReadOnlyProblem)
	}
	if session.ReadTransactionState() != db.TransactionNone {
		return refuse(task.ImportTransactionProblem)
	}
	if form.Import.Stage == app.ImportFile {
		app.ApplyImportPath(form)
	}
	if problem := app.FindImportProblem(*form, session.Dialect()); problem != "" {
		return refuse(problem)
	}
	if form.Import.Stage == app.ImportReview {
		return service.runImport(connectionID, connection, form)
	}
	return service.readImport(connectionID, connection, form)
}

// readImport reads the file of an import: the head of the file and the columns of the table,
// or the whole file for the check. The caller holds the lock, and readImport releases it.
func (service *Service) readImport(connectionID int, connection *app.Connection, form *app.TransferForm) StepView {
	session, held := connection.Session, form.Import
	service.startStep(connectionID, form, app.Progress{})
	connection.Unlock()

	var problem string
	var keep func()
	switch {
	case held.Stage == app.ImportFile && held.Documents:
		checked := task.CheckDocumentFile(connectionID, held.Plan)
		problem = checked.Problem
		keep = func() { app.KeepImportCheck(form, checked.Report, checked.Statements) }
	case held.Stage == app.ImportFile:
		read := task.ReadImportFile(connectionID, session, held.Plan)
		problem = read.Problem
		keep = func() { app.KeepImportSample(form, read.Sample, read.Target) }
	default:
		checked := task.CheckImportFile(connectionID, held.Plan, session.Dialect())
		problem = checked.Problem
		keep = func() { app.KeepImportCheck(form, checked.Report, checked.Statements) }
	}

	connection.Lock()
	form.SetRunning(false)
	if connection.Transfer == form && problem == "" {
		keep()
	} else if connection.Transfer == form {
		form.Problem = problem
	}
	view := buildTransferView(connection.Transfer, connection.Session)
	connection.Unlock()
	service.workspace.Publish(app.TransferStep{Connection: connectionID})
	return StepView{Form: view}
}

// runImport writes the rows or the documents of the file, and leaves out the ones the check
// refused. The caller holds the lock, and runImport releases it.
func (service *Service) runImport(connectionID int, connection *app.Connection, form *app.TransferForm) StepView {
	session, held := connection.Session, form.Import
	label := "rows"
	if held.Documents {
		label = "documents"
	}
	writes := int64(held.Report.Rows - held.Report.Refused)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	connection.BeginImport(stop)
	step := service.startStep(connectionID, form, app.Progress{Total: writes, Label: label})
	connection.Unlock()

	onWritten := func(count int) {
		step.report(connection, app.Progress{Done: int64(count), Total: writes, Label: label})
	}
	var ran task.ImportRan
	if held.Documents {
		ran = task.RunDocumentImport(ctx, connectionID, session, held.Plan, onWritten)
	} else {
		ran = task.RunImport(ctx, connectionID, session, held.Plan, session.Dialect(), onWritten)
	}
	changed := ran.Problem == "" && held.Plan.CreatesTable
	return service.finishStep(connectionID, connection, form, ran.Problem, ran.Describe(held.Documents), changed)
}

// stepDump writes the dump, and asks before it writes over a file. The caller holds the lock,
// and stepDump releases it.
func (service *Service) stepDump(connectionID int, connection *app.Connection, form *app.TransferForm) StepView {
	if problem := app.FindDumpProblem(form.Dump); problem != "" {
		defer connection.Unlock()
		form.Problem = problem
		return StepView{Form: buildTransferView(form, connection.Session)}
	}
	form.Problem = ""
	path := core.ExpandHomePath(strings.TrimSpace(form.Dump.Path))
	connection.Unlock()
	if _, err := os.Stat(path); err != nil {
		return service.writeDump(connectionID, connection, form, path)
	}
	outcome := service.workspace.Ask(connectionID, app.BuildOverwriteQuestion(path), func(answer app.Answer) app.Outcome {
		if answer.Choice != app.AnswerYes {
			return app.Outcome{}
		}
		return service.writeDump(connectionID, connection, form, path).Outcome
	})
	return StepView{Outcome: outcome, Form: service.ReadTransfer(connectionID)}
}

// writeDump writes the tables of the form to the file.
func (service *Service) writeDump(connectionID int, connection *app.Connection, form *app.TransferForm, path string) StepView {
	connection.Lock()
	if connection.Transfer != form || form.IsRunning() {
		defer connection.Unlock()
		return StepView{Form: buildTransferView(connection.Transfer, connection.Session)}
	}
	form.Dump.Path = path
	session, autocommit, options := connection.Session, connection.Autocommit, form.Dump.Options
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	connection.BeginDump(stop)
	step := service.startStep(connectionID, form, app.Progress{Label: "tables"})
	connection.Unlock()

	options.OnProgress = func(held dump.Progress) {
		step.report(connection, app.Progress{
			Done: int64(held.Tables), Total: int64(held.OfTables), Label: "tables",
			Detail: app.DescribeDumpDetail(held),
		})
	}
	written := task.WriteDump(ctx, connectionID, session, autocommit, path, options)
	return service.finishStep(connectionID, connection, form, written.Problem, written.Describe(), false)
}

// runRestore runs the statements of the file of the form. The caller holds the lock, and
// runRestore releases it.
func (service *Service) runRestore(connectionID int, connection *app.Connection, form *app.TransferForm) StepView {
	session := connection.Session
	refuse := func(problem string) StepView {
		defer connection.Unlock()
		form.Problem = problem
		return StepView{Form: buildTransferView(form, session)}
	}
	if session.ReadTransactionState() != db.TransactionNone {
		return refuse(app.DumpTransactionProblem)
	}
	if problem := app.FindDumpProblem(form.Dump); problem != "" {
		return refuse(problem)
	}
	path := core.ExpandHomePath(strings.TrimSpace(form.Dump.Path))
	form.Dump.Path = path
	autocommit := connection.Autocommit
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	connection.BeginDump(stop)
	step := service.startStep(connectionID, form, app.Progress{Label: "statements"})
	connection.Unlock()

	onStatement := func(count int) {
		step.report(connection, app.Progress{Done: int64(count), Label: "statements"})
	}
	ran := task.RunRestore(ctx, connectionID, session, autocommit, path, onStatement)
	problem := ""
	if ran.Problem != "" {
		problem = ran.Describe()
	}
	return service.finishStep(connectionID, connection, form, problem, ran.Describe(), true)
}

// transferStep is one running step of a form: the form it reports into and the time of its
// last event.
type transferStep struct {
	workspace    *app.Workspace
	connectionID int
	form         *app.TransferForm
	mu           sync.Mutex
	lastSent     time.Time
}

// startStep marks the form as running with the first progress, and publishes it. The caller
// holds the lock.
func (service *Service) startStep(connectionID int, form *app.TransferForm, progress app.Progress) *transferStep {
	form.Problem = ""
	form.SetRunning(true)
	form.SetProgress(progress)
	service.workspace.Publish(app.TransferStep{Connection: connectionID})
	return &transferStep{workspace: service.workspace, connectionID: connectionID, form: form, lastSent: time.Now()}
}

// report keeps the progress of the step on its form, and publishes it at most once per
// progressGap.
func (step *transferStep) report(connection *app.Connection, progress app.Progress) {
	connection.Lock()
	if connection.Transfer != step.form {
		connection.Unlock()
		return
	}
	step.form.SetProgress(progress)
	connection.Unlock()
	step.mu.Lock()
	defer step.mu.Unlock()
	if time.Since(step.lastSent) < progressGap {
		return
	}
	step.lastSent = time.Now()
	step.workspace.Publish(app.TransferStep{Connection: step.connectionID})
}

// finishStep keeps the end of a step that ran. A problem stays on the form while it is open,
// and is the problem of the outcome once it closed. A step that ended well closes the form,
// and its notice is the notice of the outcome.
func (service *Service) finishStep(
	connectionID int, connection *app.Connection, form *app.TransferForm, problem, notice string, catalogChanged bool,
) StepView {
	connection.Lock()
	form.SetRunning(false)
	outcome := app.Outcome{Notice: notice, Done: true}
	switch {
	case problem != "" && connection.Transfer == form:
		form.Problem = problem
		outcome = app.Outcome{}
	case problem != "":
		outcome = app.Outcome{Problem: problem}
	case connection.Transfer == form:
		connection.Transfer = nil
	}
	view := buildTransferView(connection.Transfer, connection.Session)
	connection.Unlock()
	if catalogChanged {
		service.workspace.PublishCatalogChanged(connectionID)
	}
	service.workspace.Publish(app.TransferStep{Connection: connectionID})
	return StepView{Outcome: outcome, Form: view}
}

// buildTransferView returns the view of a form. The caller holds the lock.
func buildTransferView(form *app.TransferForm, session db.Session) TransferView {
	view := TransferView{Fields: []FieldView{}, Problems: []string{}, Statements: []string{}, Extensions: []string{}}
	if form == nil {
		return view
	}
	view.Problem, view.Path = form.Problem, form.ReadPath()
	view.Extensions = append(view.Extensions, form.ListExtensions()...)
	view.Saves = form.IsSaving()
	if form.Kind == app.TransferDump {
		held := form.Dump
		view.Kind, view.Stage = "dump", "form"
		if held.Mode == app.DumpRestore {
			view.Kind = "restore"
		}
		view.Title = strings.TrimSpace(app.BuildDumpTitle(held))
		view.Fields = buildFieldViews(app.BuildDumpFields(held))
		view.Note = app.DescribeDumpRun(held)
		view.Advance = app.DescribeDumpStep(held)
		if problem := app.FindDumpProblem(held); problem != "" {
			view.Problem = problem
		}
		view.Running, view.Progress = held.Running, buildProgressView(held.Progress)
		return view
	}

	held := form.Import
	view.Kind = "import"
	view.Title = strings.TrimSpace(app.BuildImportTitle(held))
	view.Running, view.Progress = held.Running, buildProgressView(held.Progress)
	switch held.Stage {
	case app.ImportReview:
		view.Stage = "review"
		view.Summary = app.DescribeImportSummary(held)
		view.Route = held.Plan.Path + " → " + app.DescribeImportTable(held)
		if held.Report.Refused > 0 {
			view.Refused = app.DescribeImportCount(held, held.Report.Refused) + " will be skipped:"
			for _, problem := range held.Report.Problems {
				view.Problems = append(view.Problems, "line "+strconv.Itoa(problem.Line)+"  "+app.DescribeRowProblem(problem))
			}
		}
		view.Statements = append(view.Statements, held.Statements...)
		view.Advance = app.DescribeImportRun(held)
		return view
	case app.ImportMapping:
		view.Stage = "mapping"
	default:
		view.Stage = "file"
	}
	view.Fields = buildFieldViews(app.BuildImportFields(*form))
	if problem := app.FindImportProblem(*form, session.Dialect()); problem != "" {
		view.Problem = problem
	}
	view.Advance = app.DescribeImportAdvance(held)
	return view
}

func buildFieldViews(fields []app.DialogField) []FieldView {
	views := make([]FieldView, 0, len(fields))
	for _, field := range fields {
		views = append(views, FieldView{
			Key: field.Key, Label: field.Label, Value: field.Value, Choices: field.Choices,
			Mapping: strings.HasPrefix(field.Key, app.MappingKeyPrefix),
		})
	}
	return views
}

func buildProgressView(progress app.Progress) ProgressView {
	if !progress.IsStarted() {
		return ProgressView{}
	}
	return ProgressView{Done: progress.Done, Total: progress.Total, Text: progress.Describe()}
}
