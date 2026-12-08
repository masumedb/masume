// Package compare compares two schemas: the targets of a schema, the compare tab, its
// differences and the ALTER script between them.
package compare

import (
	"context"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/schemadiff"
	"github.com/masumedb/masume/internal/task"
)

// Service compares two schemas.
type Service struct {
	workspace *app.Workspace
}

// NewService returns the compare service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace}
}

// TargetView is one target a schema can be compared with: another schema of the connection,
// or a schema of another open connection.
type TargetView struct {
	app.SchemaCompare
	Title  string `json:"title"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// TargetsView is the targets of one schema and the legend of the compare view.
type TargetsView struct {
	Targets []TargetView `json:"targets"`
	Legend  string       `json:"legend"`
}

// DiffView is the differences of a compare tab, the reason it cannot read them, or the read
// problem.
type DiffView struct {
	Lines   []app.DiffLine `json:"lines"`
	Idle    string         `json:"idle"`
	Problem string         `json:"problem"`
}

// ScriptView is the ALTER script of a compare tab and its notice, or the reason there is none.
type ScriptView struct {
	Text    string `json:"text"`
	Notice  string `json:"notice"`
	Problem string `json:"problem"`
}

// OpenedView is the outcome of opening a compare tab, and the tab.
type OpenedView struct {
	app.Outcome
	Tab int `json:"tab"`
}

// ListTargets returns the targets one schema of a connection can be compared with: its other
// schemas, then the other open connections.
func (service *Service) ListTargets(connectionID int, schema string) TargetsView {
	view := TargetsView{Targets: []TargetView{}, Legend: app.DescribeCompareLegend(schema)}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return view
	}
	others := []app.CompareSide{}
	for _, other := range service.workspace.ListConnections() {
		if other == connection {
			continue
		}
		other.Lock()
		others = append(others, other.DescribeCompareSide())
		other.Unlock()
	}
	connection.Lock()
	targets := connection.ListCompareTargets(schema, others)
	connection.Unlock()
	for _, target := range targets {
		view.Targets = append(view.Targets, BuildTargetView(target))
	}
	return view
}

// BuildTargetView returns the view of the target of a compare.
func BuildTargetView(compare app.SchemaCompare) TargetView {
	label, detail := compare.DescribeTarget()
	return TargetView{SchemaCompare: compare, Title: compare.DescribeTitle(), Label: label, Detail: detail}
}

// OpenCompare opens the compare tab of two schemas, or shows the one that compares them.
// ReadCompare reads the differences.
func (service *Service) OpenCompare(connectionID int, compare app.SchemaCompare) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	openedID := connection.OpenCompare(compare).ID
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, openedID)
	return OpenedView{Outcome: app.Outcome{Done: true}, Tab: openedID}
}

// findSessions returns the compare of a compare tab and the sessions of both of its sides, or
// the profile of the target that is not open.
func (service *Service) findSessions(connectionID, tabID int) (*app.Tab, app.SchemaCompare, db.Session, db.Session, string, bool) {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return nil, app.SchemaCompare{}, nil, nil, "", false
	}
	connection.Lock()
	at := connection.IndexOfTab(tabID)
	if at < 0 || connection.Tabs[at].Compare == nil {
		connection.Unlock()
		return nil, app.SchemaCompare{}, nil, nil, "", false
	}
	tab := connection.Tabs[at]
	compare, source := *tab.Compare, connection.Session
	connection.Unlock()
	if compare.TargetProfile == "" {
		return tab, compare, source, source, "", true
	}
	for _, other := range service.workspace.ListConnections() {
		other.Lock()
		name, session := other.Profile().Name, other.Session
		other.Unlock()
		if name == compare.TargetProfile {
			return tab, compare, source, session, "", true
		}
	}
	return tab, compare, source, nil, compare.TargetProfile, true
}

// ReadCompare reads both schemas of a compare tab and compares them. The tab keeps the
// differences while it is on the compare view. The target connection must be open.
func (service *Service) ReadCompare(connectionID, tabID int) DiffView {
	view := DiffView{Lines: []app.DiffLine{}}
	tab, compare, source, target, missing, found := service.findSessions(connectionID, tabID)
	if !found {
		view.Idle = format.TabComparesNothing
		return view
	}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return view
	}
	keep := func(content app.PaneContent) {
		connection.Lock()
		if connection.IndexOfTab(tabID) >= 0 {
			tab.View, tab.ViewData = app.ViewDiff, content
		}
		connection.Unlock()
		service.workspace.PublishTabChanged(connectionID, tabID)
	}
	if missing != "" {
		view.Idle = format.DescribeCompareMissing(missing)
		keep(app.PaneContent{Kind: app.DataIdle, Reason: view.Idle})
		return view
	}
	connection.Lock()
	tab.View, tab.ViewData = app.ViewDiff, app.PaneContent{Kind: app.DataLoading, StartedAt: time.Now()}
	connection.Unlock()

	ctx, stop := context.WithTimeout(context.Background(), task.ReadTimeout)
	defer stop()
	differences, err := task.CompareSchemas(ctx, source, target, compare.SourceSchema, compare.TargetSchema)
	if err != nil {
		view.Problem = db.DescribeError(err)
		keep(app.PaneContent{Kind: app.DataFailed, Message: view.Problem})
		return view
	}
	for _, line := range schemadiff.BuildDiffLines(differences) {
		view.Lines = append(view.Lines, app.DiffLine{
			Text: line.Text, Change: app.DiffChange(line.Change), Header: line.Header,
		})
	}
	keep(app.PaneContent{Kind: app.DataDiff, DiffLines: view.Lines})
	return view
}

// WriteScript reads both schemas of a compare tab again and writes the ALTER script that
// changes the source schema to the target. The notice is for a script opened in an editor
// with edit, and for a copied script otherwise.
func (service *Service) WriteScript(connectionID, tabID int, edit bool) ScriptView {
	_, compare, source, target, missing, found := service.findSessions(connectionID, tabID)
	if !found {
		return ScriptView{Problem: format.TabComparesNothing}
	}
	if missing != "" {
		return ScriptView{Problem: format.DescribeScriptMissing(missing)}
	}
	ctx, stop := context.WithTimeout(context.Background(), task.ReadTimeout)
	defer stop()
	text, err := task.WriteCompareScript(ctx, source, target, compare.SourceSchema, compare.TargetSchema)
	if err != nil {
		return ScriptView{Problem: db.DescribeError(err)}
	}
	if edit {
		return ScriptView{Text: text, Notice: format.ScriptInEditor}
	}
	return ScriptView{Text: text, Notice: format.ScriptCopied}
}
