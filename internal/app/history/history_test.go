package history_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/history"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/hist"
)

func openWorkspace(t *testing.T) (*app.Workspace, *hist.Store, int) {
	t.Helper()
	database := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := engines.CreateAdapters().Open(context.Background(), cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: database, AccessMode: cfg.AccessWrite, PageSize: 100,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	store, err := hist.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	workspace := app.NewClientWorkspace(cli.Client{History: store})
	return workspace, store, workspace.AddConnection(app.NewConnection(session, nil, false))
}

func TestSaveQueryWritesTheStatementAndDeleteRemovesIt(t *testing.T) {
	workspace, _, id := openWorkspace(t)
	service := history.NewService(workspace)

	if saved := service.SaveQuery(id, " nightly ", "select 1"); !saved.Done || saved.Notice != "saved as nightly" {
		t.Fatalf("the save returned %+v", saved)
	}
	if rows := service.ListSavedQueries(id); len(rows) != 1 || rows[0].Name != "nightly" || rows[0].SavedAt == "" {
		t.Fatalf("the saved queries are %+v", rows)
	}
	if deleted := service.DeleteSavedQuery(id, "nightly"); !deleted.Done || deleted.Notice != "deleted nightly" {
		t.Fatalf("the delete returned %+v", deleted)
	}
	if rows := service.ListSavedRows(id); len(rows) != 0 {
		t.Errorf("the saved queries are %+v", rows)
	}
}

func TestSaveQueryRefusesAnEmptyNameOrStatement(t *testing.T) {
	workspace, _, id := openWorkspace(t)
	service := history.NewService(workspace)
	if refused := service.SaveQuery(id, " ", "select 1"); refused.Problem != "a saved query needs a name" {
		t.Errorf("the save returned %+v", refused)
	}
	if refused := service.SaveQuery(id, "empty", "  "); refused.Problem != "the editor holds no statement" {
		t.Errorf("the save returned %+v", refused)
	}
}

func TestDeleteSavedQueryRefusesAQueryOfTheProjectFile(t *testing.T) {
	workspace, _, id := openWorkspace(t)
	config := workspace.ReadConfig()
	config.Project = cfg.ProjectConfig{Path: "/work/.masume.toml", Queries: []cfg.ProjectQuery{{Name: "team", SQL: "select 1"}}}
	workspace.SetConfig(config)
	refused := history.NewService(workspace).DeleteSavedQuery(id, "team")
	if refused.Done || refused.Problem != "team comes from /work/.masume.toml" {
		t.Errorf("the delete returned %+v", refused)
	}
}

func TestListSessionHistoryLeavesOutTheStatementsOfEarlierSessions(t *testing.T) {
	workspace, store, id := openWorkspace(t)
	for _, entry := range []hist.HistoryEntry{
		{ProfileName: "shop", SQL: "select 1", RanAt: workspace.ReadStartTime().Add(-time.Hour)},
		{ProfileName: "shop", SQL: "select 2", RanAt: time.Now(), RowCount: 3, HasRowCount: true},
	} {
		if err := store.Record(entry); err != nil {
			t.Fatal(err)
		}
	}
	service := history.NewService(workspace)
	if entries := service.ListHistory(id, 10); len(entries) != 2 {
		t.Errorf("the history holds %+v", entries)
	}
	if listed := service.ListSessionHistory(id); len(listed) != 1 || listed[0].SQL != "select 2" || listed[0].Rows == "" {
		t.Errorf("the session history is %+v", listed)
	}
}

func TestStoreTabsWritesTheTabsOfTheProfile(t *testing.T) {
	workspace, store, id := openWorkspace(t)
	connection, _, _ := workspace.FindConnection(id)
	connection.Lock()
	connection.Tabs[0].Editor.SetText("select 42")
	connection.Unlock()
	if stored := history.NewService(workspace).StoreTabs(id); !stored.Done {
		t.Fatalf("the store returned %+v", stored)
	}
	saved, found, err := store.FindWorkspace("shop")
	if err != nil || !found || len(saved.Tabs) != 1 || saved.Tabs[0].SQL != "select 42" {
		t.Errorf("the stored tabs are %+v, %v, %v", saved, found, err)
	}
}

func TestStoreChangedTabsWritesAgainAfterAWriteThatFailed(t *testing.T) {
	workspace, store, id := openWorkspace(t)
	service := history.NewService(workspace)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if stored := service.StoreChangedTabs(id); stored.Problem == "" {
		t.Fatalf("a write to a closed store returned %+v", stored)
	}

	if stored := service.StoreChangedTabs(id); stored.Problem == "" {
		t.Errorf("the tabs of a failed write count as stored: %+v", stored)
	}
}

func TestUseCommandPutsTheRowFirst(t *testing.T) {
	workspace, _, _ := openWorkspace(t)
	service := history.NewService(workspace)
	service.UseCommand("first")
	service.UseCommand("second")
	if recent := service.ListRecentCommands(); len(recent) != 2 || recent[0] != "second" {
		t.Errorf("the recent rows are %v", recent)
	}
}
