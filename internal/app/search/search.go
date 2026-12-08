// Package search looks for a text in the rows of every table of a schema, and opens the
// tables it matched.
package search

import (
	"context"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/datasearch"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// Service looks for a text in the rows of every table of a schema.
type Service struct {
	workspace *app.Workspace
	reads     *run.Service
}

// NewService returns the search service of a workspace.
func NewService(workspace *app.Workspace) *Service {
	return &Service{workspace: workspace, reads: run.NewService(workspace)}
}

// SearchView is the line that sums up a data search and the tables it matched. ID is the
// search that OpenMatch opens a match of.
type SearchView struct {
	ID      int         `json:"id"`
	Summary string      `json:"summary"`
	Matches []MatchView `json:"matches"`
	Problem string      `json:"problem"`
}

// MatchView is one table a data search matched. Detail is the rows and the columns that
// contain the text.
type MatchView struct {
	Relation app.RelationView `json:"relation"`
	Detail   string           `json:"detail"`
	Icon     string           `json:"icon"`
}

// OpenedView is the outcome of opening a matched table, and the tab it opened or zero.
type OpenedView struct {
	app.Outcome
	Tab int `json:"tab"`
}

// DescribeSearch returns the line a data search shows while it runs.
func (service *Service) DescribeSearch(schema, text string) string {
	return format.DescribeDataSearch(schema, text)
}

// SearchData looks for the text in every column of every table of a schema. The connection
// keeps the matched tables for OpenMatch. A search that a newer search or a database switch
// replaced returns an empty view.
func (service *Service) SearchData(connectionID int, schema, text string) SearchView {
	view := SearchView{Matches: []MatchView{}}
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found || strings.TrimSpace(text) == "" {
		return view
	}
	connection.Lock()
	session, searchID := connection.Session, connection.StartDataSearch()
	connection.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), datasearch.SearchTimeout)
	defer stop()
	report, err := datasearch.Search(ctx, session, schema, text, datasearch.RowLimit)
	if err != nil {
		view.Problem = db.DescribeError(err)
		return view
	}
	matches := make([]app.DataMatch, 0, len(report.Matches))
	for _, match := range report.Matches {
		step, _ := core.BuildRawFilter(match.Filter)
		matches = append(matches, app.DataMatch{Table: match.Table, Filter: step})
	}
	connection.Lock()
	kept := connection.IsCurrentSession(session) && connection.KeepDataSearch(searchID, matches)
	connection.Unlock()
	if !kept {
		return view
	}
	view.ID, view.Summary = searchID, report.Describe(text)
	composer := session.Composer()
	for _, match := range report.Matches {
		view.Matches = append(view.Matches, MatchView{
			Relation: app.BuildRelationView(composer, match.Table), Detail: match.Describe(),
			Icon: string(present.TableIcons[match.Table.Kind]),
		})
	}
	return view
}

// OpenMatch opens the table of one match of a data search in a tab of its own, filtered to
// the rows that contain the text, and reads it. A match of a search that a newer search
// replaced opens nothing.
func (service *Service) OpenMatch(connectionID, searchID, at int) OpenedView {
	connection, _, found := service.workspace.FindConnection(connectionID)
	if !found {
		return OpenedView{}
	}
	connection.Lock()
	tab, opened := connection.OpenDataMatch(searchID, at)
	if !opened {
		connection.Unlock()
		return OpenedView{}
	}
	openedID := tab.ID
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, openedID)
	return OpenedView{Outcome: service.reads.ReadTab(connectionID, openedID), Tab: openedID}
}
