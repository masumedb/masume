// Package app manages client state, connections, tabs, and results without rendering.
package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query"
)

// ResultView is one display mode of a result.
type ResultView string

// The views a tab can have.
const (
	ViewData ResultView = "data"
	// ViewTree displays expandable document fields and array elements.
	ViewTree        ResultView = "tree"
	ViewFields      ResultView = "fields"
	ViewStatistics  ResultView = "statistics"
	ViewColumns     ResultView = "columns"
	ViewIndexes     ResultView = "indexes"
	ViewConstraints ResultView = "constraints"
	ViewDDL         ResultView = "ddl"
	ViewPlan        ResultView = "plan"
	ViewDiff        ResultView = "diff"
	ViewCompare     ResultView = "compare"
)

// DefaultView is the view a tab starts with and falls back to.
const DefaultView = ViewData

// TabKind is the binding of a tab.
type TabKind string

// The six kinds of tab.
const (
	// TabTable is bound to one table, so it can describe that table.
	TabTable TabKind = "table"
	// TabObject shows the definition of one schema object. It runs no statement.
	TabObject TabKind = "object"
	// TabQuery is bound to the text in its editor.
	TabQuery TabKind = "query"
	// TabNotebook holds an ordered list of cells that share one connection.
	TabNotebook TabKind = "notebook"
	// TabBuilder holds the tables and the joins of a query the user builds.
	TabBuilder TabKind = "builder"
	// TabCompare shows the schema differences between two schemas. It runs no statement.
	TabCompare TabKind = "compare"
)

// The views of each kind of tab, before the plan is removed.
var (
	tableViews = []ResultView{
		ViewData, ViewTree, ViewColumns, ViewIndexes, ViewConstraints, ViewDDL, ViewPlan,
	}
	queryViews = []ResultView{ViewData, ViewTree, ViewFields, ViewPlan}
	// A schema object has the definition view only.
	objectViews  = []ResultView{ViewDDL}
	compareViews = []ResultView{ViewDiff}
	// The message shown for a statement without a result set.
	outcomeViews = []ResultView{ViewStatistics, ViewPlan}
)

// ListOfferedViews returns the views of this kind of tab, before the plan is removed.
func ListOfferedViews(kind TabKind, hasResultSet bool) []ResultView {
	switch kind {
	case TabTable:
		return tableViews
	case TabObject:
		return objectViews
	case TabCompare:
		return compareViews
	}
	if hasResultSet {
		return queryViews
	}
	return outcomeViews
}

// ViewDataKind is the content the pane draws in place of the grid.
type ViewDataKind string

// The kinds of content a view can draw.
const (
	DataIdle          ViewDataKind = "idle"
	DataTree          ViewDataKind = "tree"
	DataLoading       ViewDataKind = "loading"
	DataFailed        ViewDataKind = "failed"
	DataColumns       ViewDataKind = "columns"
	DataResultColumns ViewDataKind = "resultColumns"
	DataIndexes       ViewDataKind = "indexes"
	DataConstraints   ViewDataKind = "constraints"
	DataDDL           ViewDataKind = "ddl"
	DataStatistics    ViewDataKind = "statistics"
	DataPlan          ViewDataKind = "plan"
	DataGrid          ViewDataKind = "grid"
	DataDiff          ViewDataKind = "diff"
	DataRowDiff       ViewDataKind = "row-diff"
)

// Statistic is one line of the statistics view about the result of a statement.
type Statistic struct {
	Label string
	Value string
	// True for the line that reports the changes of the statement.
	Leading bool
}

// PaneContent is the data one view of the pane draws.
type PaneContent struct {
	Kind          ViewDataKind
	Reason        string
	Message       string
	Columns       []db.ColumnDetail
	ForeignKeys   []db.ForeignKey
	ResultColumns []db.ResultColumn
	Indexes       []db.IndexDetail
	Constraints   []db.ConstraintDetail
	Lines         []string
	DiffLines     []DiffLine
	RowDiff       RowDiffView
	Statistics    []Statistic
	Plan          query.QueryPlan
	// The start time of the read, so the wait indicator can show the elapsed time.
	StartedAt time.Time
}

// BuildStatistics returns what a statement with no result set did. The row count comes first,
// for an UPDATE or a DELETE.
func (tab *Tab) BuildStatistics() []Statistic {
	active := tab.Results.Active()
	if active == nil {
		return nil
	}
	succeeded := active.State.Kind == QuerySucceeded
	result := active.State.Result

	lines := []Statistic{}
	if succeeded && result.HasAffected {
		lines = append(lines, Statistic{
			Label: "affected rows", Value: strconv.FormatInt(result.Affected, 10),
			Leading: true,
		})
	}
	command := "unknown"
	if succeeded && result.Command != "" {
		command = result.Command
	}
	lines = append(lines, Statistic{Label: "command", Value: command})
	if succeeded {
		lines = append(lines, Statistic{
			Label: "execution time", Value: format.FormatDuration(result.Elapsed),
		})
	}
	if !active.StartedAt.IsZero() {
		lines = append(lines, Statistic{
			Label: "start time", Value: core.FormatClockTime(active.StartedAt),
		})
	}
	if !active.FinishedAt.IsZero() {
		lines = append(lines, Statistic{
			Label: "finish time", Value: core.FormatClockTime(active.FinishedAt),
		})
	}
	lines = append(lines, Statistic{
		Label: "query", Value: strings.TrimSpace(core.CollapseWhitespace(active.Source)),
	})
	return lines
}
