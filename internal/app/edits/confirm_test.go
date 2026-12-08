package edits_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/edits"
	"github.com/masumedb/masume/internal/cfg"
)

func TestApplyChangesHonorsConfirmWritesWhenWritePlanIsOff(t *testing.T) {
	workspace, id, _, tab := openTable(t, func(profile *cfg.Profile) {
		profile.ConfirmWrites = cfg.ConfirmWrite
		profile.WritePlan = cfg.PlanOff
	})

	service := edits.NewService(workspace)
	if staged := service.StageCell(id, tab.ID, 0, 1, edits.CellInput{Text: "renamed"}); staged.Problem != "" {
		t.Fatalf("StageCell failed: %+v", staged)
	}

	outcome := service.ApplyChanges(id, tab.ID)
	if outcome.Question == nil || outcome.Question.Kind != app.ConfirmQuestion {
		t.Fatalf("ApplyChanges with ConfirmWrite and PlanOff returned %+v, want ConfirmQuestion", outcome)
	}
}
