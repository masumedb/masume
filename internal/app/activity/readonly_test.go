package activity_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/activity"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
)

func TestStopSessionRefusesOnReadOnlyConnection(t *testing.T) {
	database := filepath.Join(t.TempDir(), "readonly.db")
	if err := os.WriteFile(database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := engines.CreateAdapters().Open(context.Background(), cfg.Profile{
		Name: "shop", Engine: core.EngineSqlite, Database: database,
		AccessMode: cfg.AccessReadOnly, PageSize: 100,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	workspace := app.NewWorkspace()
	id := workspace.AddConnection(app.NewConnection(session, nil, false))

	asked := activity.NewService(workspace).StopSession(id, 42, true)
	if asked.Question == nil {
		t.Fatalf("StopSession returned %+v, want confirmation question", asked)
	}
	outcome := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes})
	if outcome.Problem != format.ReadOnlyRefusal {
		t.Errorf("StopSession answer on read-only returned %+v, want Problem=%q", outcome, format.ReadOnlyRefusal)
	}
}
