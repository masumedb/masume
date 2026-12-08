package run

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/task"
)

// KeepEditTarget sets the edit target of the result on show of a tab, and reads the columns of
// its table first where the catalog holds none.
func KeepEditTarget(connection *app.Connection, tab *app.Tab) {
	connection.Lock()
	tab.Target = connection.ResolveEditTarget(tab)
	table, session := tab.Target.Table, connection.Session
	state, asked := connection.Catalog.Details[present.BuildTableID(table)]
	connection.Unlock()
	if table.Name == "" || table.Kind != db.RelationTable || (asked && state.Kind != present.DetailLoading) {
		return
	}
	read := task.ReadTableDetail(session, table)
	connection.Lock()
	defer connection.Unlock()
	if connection.IsCurrentSession(session) {
		connection.KeepTableDetail(read.TableID, read.Detail, read.Problem)
	}
	tab.Target = connection.ResolveEditTarget(tab)
}
