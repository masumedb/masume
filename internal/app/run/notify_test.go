package run_test

import (
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/app/run"
)

func TestTheEndOfALongRunIsDescribedForANotification(t *testing.T) {
	workspace, id, _, tab := openWorkspace(t, nil)
	service := run.NewService(workspace)
	notifyAfter := func(after time.Duration) {
		loaded := workspace.ReadConfig()
		loaded.Settings.NotifyAfter = after
		workspace.SetConfig(loaded)
	}
	notifyAfter(time.Nanosecond)
	if described := service.DescribeRunEnd(id, tab.ID, false); described.Title != "" {
		t.Fatalf("a tab that never ran is described as %+v", described)
	}
	writeEditor(tab, "select 1")
	if ran := service.Run(id, tab.ID); !ran.Done {
		t.Fatalf("the run returned %+v", ran)
	}

	described := service.DescribeRunEnd(id, tab.ID, false)

	if described.Title == "" || !strings.Contains(described.Title+described.Body, tab.Label()) {
		t.Errorf("the notification is %+v", described)
	}
	notifyAfter(time.Hour)
	if short := service.DescribeRunEnd(id, tab.ID, false); short.Title != "" {
		t.Errorf("a run shorter than notify_after is described as %+v", short)
	}
	notifyAfter(0)
	if off := service.DescribeRunEnd(id, tab.ID, false); off.Title != "" {
		t.Errorf("a run with no notify_after is described as %+v", off)
	}
}
