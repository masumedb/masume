package tui

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/postgres"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/language"
)

// offlineSession answers only the parts of a session a frame reads, so a frame can be drawn
// with no server behind it.
type offlineSession struct {
	db.Session
	profile      cfg.Profile
	capabilities core.Capabilities
	// The dialect of the server, so a test can stand this session in for one that has no
	// SQL. The PostgreSQL dialect answers where none is named.
	dialect *query.Dialect
	// The answer of every read, its error, and the columns of the tables the session
	// describes.
	answer    db.QueryResult
	readError error
	details   map[string]db.TableDetail
}

func (session *offlineSession) ReadPage(context.Context, db.ComposedRead, db.ReadWindow) (db.QueryResult, error) {
	return session.answer, session.readError
}

func (session *offlineSession) DescribeTable(_ context.Context, table db.TableRef) (db.TableDetail, error) {
	detail, found := session.details[table.Name]
	if !found {
		return db.TableDetail{}, errors.New("permission denied")
	}
	return detail, nil
}

func (session *offlineSession) Close() error { return nil }

func (session *offlineSession) ApplyChanges(context.Context, []db.Change) error { return nil }

func (session *offlineSession) Describe() db.SessionDescriptor {
	return db.SessionDescriptor{Profile: session.profile}
}

func (session *offlineSession) Dialect() *query.Dialect {
	if session.dialect != nil {
		return session.dialect
	}
	return postgres.Dialect
}

func (session *offlineSession) Language() language.Language {
	return language.SQL
}

func (session *offlineSession) Capabilities() core.Capabilities {
	return session.capabilities
}

func (session *offlineSession) Composer() db.Composer {
	return db.NewSQLComposer(session.Dialect())
}

func (session *offlineSession) ReadTransactionState() db.TransactionState {
	return db.TransactionNone
}

// buildOfflineModel answers a model on one connection with one tab, drawn at this size.
func buildOfflineModel(t *testing.T, width, height int) *Model {
	t.Helper()
	return buildOfflineModelFor(t, width, height)
}

// buildOfflineModelFor answers the same model for a benchmark as for a test.
func buildOfflineModelFor(reporter testing.TB, width, height int) *Model {
	reporter.Helper()
	return buildOfflineModelOf(reporter, cli.Client{Config: loadedConfigForTest("tokyonight")}, width, height)
}

// buildOfflineModelWithHistory answers the model of buildOfflineModel with a history store.
func buildOfflineModelWithHistory(t *testing.T, width, height int) *Model {
	t.Helper()
	store, err := hist.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return buildOfflineModelOf(t, cli.Client{Config: loadedConfigForTest("tokyonight"), History: store}, width, height)
}

// buildOfflineModelOf answers the model of a client with one connection to an offline session.
func buildOfflineModelOf(reporter testing.TB, client cli.Client, width, height int) *Model {
	reporter.Helper()
	model := NewModel(client, nil)
	held, _ := model.Update(tea.WindowSizeMsg{Width: width, Height: height})
	model = held.(*Model)

	session := &offlineSession{
		profile: cfg.Profile{Name: "offline", Engine: "postgres"},
		// A real server of this engine can order a read, so the header reads the sort
		// the statement itself writes and the frame pays for that read.
		capabilities: core.Capabilities{SortsRead: true},
	}
	connection := app.NewConnection(session, nil, true)
	model.workspace.AddConnection(connection)
	model.screen = ScreenWorking
	return model
}
