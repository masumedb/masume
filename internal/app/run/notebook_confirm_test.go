package run_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/cfg"
)

func TestNotebookWriteConfirmCellAlwaysAsksConfirmation(t *testing.T) {
	workspace, id, connection, _ := openWorkspace(t, func(profile *cfg.Profile) {
		profile.AccessMode = cfg.AccessWrite
		profile.ConfirmWrites = cfg.ConfirmOff
		profile.WritePlan = cfg.PlanOff
	})
	tab := openNotebook(connection, "```sql id=w write=confirm\nupdate items set name = 'x' where id = 1\n```\n")

	outcome := run.NewService(workspace).RunNotebook(id, tab.ID, string(app.RunEveryCell))
	if outcome.Question == nil || outcome.Question.Kind != app.ConfirmQuestion {
		t.Fatalf("RunNotebook on write=confirm cell returned %+v, want ConfirmQuestion", outcome)
	}
}
