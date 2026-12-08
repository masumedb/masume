package results_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app/results"
	"github.com/masumedb/masume/internal/app/run"
)

func TestTheExplainPlanIsReadAsTheRowsOfATree(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	tab.Editor.SetTextWithCaret("select * from items where id = 1", 0)

	if explained := run.NewService(workspace).Explain(id, tab.ID, false); !explained.Done {
		t.Fatalf("the explain returned %+v", explained)
	}
	plan := results.NewService(workspace).ReadPlan(id, tab.ID)

	if plan.Error != "" || len(plan.Rows) == 0 || plan.Statement != "select * from items where id = 1" {
		t.Errorf("the plan is %+v", plan)
	}
	if views := results.NewService(workspace).ReadViews(id, tab.ID); views.View != "plan" {
		t.Errorf("the explained tab draws %+v", views)
	}
}

func TestTheViewOnShowFollowsTheViewsTheTabOffers(t *testing.T) {
	workspace, id, _, tab := openResult(t)
	service := results.NewService(workspace)

	if read := service.ReadResult(id, tab.ID); read.Views.View != "data" || len(read.Views.Views) == 0 {
		t.Fatalf("the result offers %+v", read.Views)
	}
	if fields := service.SetView(id, tab.ID, "fields"); fields.View != "fields" {
		t.Errorf("the fields view drew %+v", fields)
	}
	if missing := service.SetView(id, tab.ID, "ddl"); missing.View != "data" {
		t.Errorf("a view the tab does not offer drew %+v", missing)
	}
}
