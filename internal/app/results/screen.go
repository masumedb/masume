package results

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// ValueCount is one distinct value of a column in the loaded rows. Kept is true for a value
// the screen filter shows.
type ValueCount struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
	Kept  bool   `json:"kept"`
}

// screen changes the screen filter of a tab. change returns the notice that refuses the
// change. The caller of change holds the lock of the connection.
func (service *Service) screen(connectionID, tabID int, change func(tab *app.Tab, rows app.GridRows) string) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	rows := tab.ReadGridRows(zone)
	if rows.Columns == nil {
		connection.Unlock()
		return app.Outcome{Notice: format.RunStatementFirst}
	}
	refusal := change(tab, rows)
	connection.Unlock()
	if refusal != "" {
		return app.Outcome{Notice: refusal}
	}
	service.workspace.PublishTabChanged(connectionID, tabID)
	return app.Outcome{Done: true}
}

// SearchRows shows only the loaded rows that contain the term. An empty term clears the
// search.
func (service *Service) SearchRows(connectionID, tabID int, term string) app.Outcome {
	return service.screen(connectionID, tabID, func(tab *app.Tab, _ app.GridRows) string {
		tab.Screen = present.ApplySearchTerm(tab.Screen, term)
		return ""
	})
}

// FilterByValues shows only the loaded rows whose value in the column is one of the kept
// texts.
func (service *Service) FilterByValues(connectionID, tabID, column int, kept []string) app.Outcome {
	return service.screen(connectionID, tabID, func(tab *app.Tab, rows app.GridRows) string {
		if column < 0 || column >= len(rows.Columns) {
			return format.NoSuchColumn
		}
		held := map[string]bool{}
		for _, text := range kept {
			held[text] = true
		}
		available := len(present.CountColumnValues(tab.ReadLoadedText(), column))
		tab.Screen = present.ApplyValueFilter(tab.Screen, column, held, available)
		return ""
	})
}

// ClearScreen removes the search and every value filter of a tab.
func (service *Service) ClearScreen(connectionID, tabID int) app.Outcome {
	return service.screen(connectionID, tabID, func(tab *app.Tab, _ app.GridRows) string {
		tab.Screen = present.NoScreenFilter()
		return ""
	})
}

// ListColumnValues returns the distinct values of a column in the loaded rows, before the
// screen filter hides any of them.
func (service *Service) ListColumnValues(connectionID, tabID, column int) []ValueCount {
	listed := []ValueCount{}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return listed
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	rows := tab.ReadGridRows(zone)
	if column < 0 || column >= len(rows.Columns) {
		return listed
	}
	kept, filtered := tab.Screen.Values[column]
	for _, held := range present.CountColumnValues(tab.ReadLoadedText(), column) {
		listed = append(listed, ValueCount{Text: held.Value, Count: held.Count, Kept: !filtered || kept[held.Value]})
	}
	return listed
}
