package results

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/run"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/build"
)

// FollowView is the outcome of a foreign key follow, and the table tab it opened or zero.
type FollowView struct {
	app.Outcome
	Tab int `json:"tab"`
}

// FollowForeignKey opens the table a foreign key of a cell of a loaded row points at, in its
// table tab, filtered to the row of the cell value, and reads it. The table tab is the active
// tab of the connection after the command.
func (service *Service) FollowForeignKey(connectionID, tabID, row, column int) FollowView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return FollowView{}
	}
	connection.Lock()
	value, resultColumn, held := findCell(tab, row, column)
	if !held {
		connection.Unlock()
		return FollowView{Outcome: app.Outcome{Notice: format.NoSuchCell}}
	}
	target, points := build.FindForeignKeyTarget(tab.Target.ForeignKeys, resultColumn.Name)
	if !points {
		connection.Unlock()
		return FollowView{Outcome: app.Outcome{Notice: format.DescribeNoForeignKey(resultColumn.Name)}}
	}
	opened, notice := connection.OpenCatalogRelation(target.Schema, target.Table, false)
	if opened == nil {
		connection.Unlock()
		return FollowView{Outcome: app.Outcome{Notice: notice}}
	}
	filter := []core.FilterStep{core.BuildCellFilter(target.Column, value, false)}
	openedID := opened.ID
	staged := core.CountChanges(opened.Pending)
	if staged > 0 {
		connection.Unlock()
		outcome := run.AskDiscard(service.workspace, connectionID, staged, format.DiscardByFilter, func() app.Outcome {
			connection.Lock()
			opened.Filter = filter
			connection.Unlock()
			service.workspace.PublishTabChanged(connectionID, openedID)
			return service.reads.ReadTab(connectionID, openedID)
		})
		return FollowView{Outcome: outcome, Tab: openedID}
	}
	opened.Filter = filter
	connection.Unlock()
	service.workspace.PublishTabChanged(connectionID, openedID)
	return FollowView{Outcome: service.reads.ReadTab(connectionID, openedID), Tab: openedID}
}
