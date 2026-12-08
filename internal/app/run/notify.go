package run

import (
	"time"

	"github.com/masumedb/masume/internal/format"
)

// NotificationView is the title and the body of a desktop notification, and empty where
// there is nothing to notify.
type NotificationView struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// DescribeRunEnd returns the notification of the end of the last run of a tab, and nothing
// where the run took less than notify_after of the settings. Failed is true for a run that
// failed.
func (service *Service) DescribeRunEnd(connectionID, tabID int, failed bool) NotificationView {
	after := service.workspace.ReadConfig().Settings.NotifyAfter
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found || after <= 0 {
		return NotificationView{}
	}
	connection.Lock()
	results, name, label := tab.Results.Results(), connection.Profile().Name, tab.Label()
	connection.Unlock()
	if len(results) == 0 || results[0].StartedAt.IsZero() {
		return NotificationView{}
	}
	elapsed := time.Since(results[0].StartedAt)
	if elapsed < after {
		return NotificationView{}
	}
	title, body := format.DescribeRunEnd(name, label, elapsed, failed)
	return NotificationView{Title: title, Body: body}
}
