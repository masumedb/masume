package activity_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
)

// openWorkspace returns a workspace with one connection to an SQLite database.
func openWorkspace(t *testing.T) (*app.Workspace, int) {
	t.Helper()
	database := filepath.Join(t.TempDir(), "shop.db")
	if err := os.WriteFile(database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := engines.CreateAdapters().Open(context.Background(), cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: database, PageSize: 100,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	return workspace, workspace.AddConnection(app.NewConnection(session, nil, false))
}

func TestTheDashboardOfAServerWithoutSessionsSaysSo(t *testing.T) {
	workspace, id := openWorkspace(t)

	view := activity.NewService(workspace).ReadActivityView(id)
	if view.Error != "this server reports no sessions" || view.Title != "server activity · shop · dev · refresh every 2s" {
		t.Errorf("the dashboard is %+v", view)
	}
}

func TestAStopOfASessionAsksFirst(t *testing.T) {
	workspace, id := openWorkspace(t)
	service := activity.NewService(workspace)
	for _, test := range []struct {
		choice    string
		terminate bool
		body      string
	}{
		{app.AnswerNo, false, "Stop the statement in session 42?"},
		{"", true, "End session 42? Its statement stops and its connection closes."},
		{app.AnswerYes, false, "Stop the statement in session 42?"},
	} {
		asked := service.StopSession(id, 42, test.terminate)
		if asked.Question == nil || !strings.HasPrefix(asked.Question.Body, test.body) || asked.Question.Topic != activity.StopTopic {
			t.Fatalf("the stop asked %+v", asked)
		}

		answered := workspace.Answer(asked.Question.ID, app.Answer{Choice: test.choice})

		stopped := answered.Problem != "" || answered.Notice != ""
		if stopped != (test.choice == app.AnswerYes) {
			t.Errorf("the answer %q returned %+v", test.choice, answered)
		}
	}
}
