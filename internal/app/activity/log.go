package activity

import (
	"os"
	"slices"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
)

// LogEntryView is one entry of the app log.
type LogEntryView struct {
	At    string `json:"at"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// ListLog returns the entries of the app log at or above a level that hold the text, the
// newest first.
func (service *Service) ListLog(level, text string) []LogEntryView {
	kept := applog.FilterEntries(applog.Default.List(), applog.Level(level), text)
	views := make([]LogEntryView, 0, len(kept))
	for _, entry := range slices.Backward(kept) {
		views = append(views, LogEntryView{
			At: entry.At.Format("15:04:05.000"), Level: string(entry.Level), Text: entry.Text,
		})
	}
	return views
}

// WriteLog writes the entries of ListLog to a text file, the oldest first.
func (service *Service) WriteLog(level, text, path string) app.Outcome {
	path = core.ExpandHomePath(path)
	kept := applog.FilterEntries(applog.Default.List(), applog.Level(level), text)
	if err := os.WriteFile(path, []byte(applog.WriteText(kept)), 0o600); err != nil {
		return app.Outcome{Problem: err.Error()}
	}
	return app.Outcome{Notice: format.DescribeLogWritten(len(kept), path), Done: true}
}
