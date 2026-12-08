package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	builderservice "github.com/masumedb/masume/internal/app/builder"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
)

// The keys of a query builder tab. The diagram takes no typed text, so every key runs an
// action and the cards take what has to be typed.

// runBuilderAction runs one action of the builder pane, and opens the card it follows to.
func (model *Model) runBuilderAction(
	connection *app.Connection, tab *app.Tab, match keymap.Match,
) (tea.Model, tea.Cmd) {
	if !tab.BuildsQuery() {
		return model, nil
	}
	return model.followBuilderAction(connection, tab, connection.RunBuilderAction(tab, match.Action))
}

// followBuilderAction opens the card an action of the builder pane follows to, or shows its
// problem.
func (model *Model) followBuilderAction(
	connection *app.Connection, tab *app.Tab, done app.BuilderActionResult,
) (tea.Model, tea.Cmd) {
	if done.Problem != "" {
		connection.ShowError(done.Problem)
		return model, nil
	}
	switch done.Follow {
	case app.BuilderFollowTables:
		return model.askBuilderTable(connection, tab.Builder)
	case app.BuilderFollowFilter:
		connection.Open(app.Overlay{
			Kind: app.OverlayPrompt, Prompt: app.PromptBuilderFilter, Title: "where",
			Hint: "one condition of the where clause", Field: done.Row,
			Draft: app.NewEditorBuffer(done.Filter, len(done.Filter)),
		})
	case app.BuilderFollowField:
		column, _ := tab.Builder.ActiveColumn()
		connection.Open(app.Overlay{
			Kind: app.OverlayBuilderField, Title: " " + model.describeFieldTitle(tab.Builder) + " ",
			Field: 0, Draft: app.NewEditorBuffer(column.As, len(column.As)),
		})
	case app.BuilderFollowEditor:
		opened := connection.OpenQueryTab(done.SQL)
		model.readTabView(opened).focus = app.PaneEditor
		connection.Show(done.Notice)
		return model, model.saveWorkspace(connection)
	}
	return model, nil
}

// askBuilderTable opens the picker of the tables of the server. The first table of a
// builder stands alone, and every table after it is joined to one already there.
func (model *Model) askBuilderTable(
	connection *app.Connection, builder *app.Builder,
) (tea.Model, tea.Cmd) {
	title := " add a table "
	if builder != nil && !builder.IsEmpty() {
		title = " join a table "
	}
	choices := builderservice.BuildTableChoices(connection)
	rows := make([]app.PaletteAction, 0, len(choices))
	for _, choice := range choices {
		rows = append(rows, app.PaletteAction{
			ID: present.BuildTableID(db.TableRef{Schema: choice.Schema, Name: choice.Name}), Label: choice.Label,
			Detail: choice.Detail, Icon: present.TableIcons[db.RelationKind(choice.Kind)],
		})
	}
	connection.Open(app.Overlay{
		Kind: app.OverlayBuilderTables, Title: title, Palette: rows,
		Draft: app.NewEditorBuffer("", 0),
	})
	return model, nil
}

// addBuilderTable puts the table the picker chose into the builder and reads its columns.
// Every table after the first is joined to one already there.
func (model *Model) addBuilderTable(
	connection *app.Connection, tab *app.Tab, table db.TableRef,
) (tea.Model, tea.Cmd) {
	at, joins := tab.Builder.AddTable(table)
	connection.CloseEveryOverlay()
	return model, model.readBuilderTable(connection, tab, at, joins)
}

// readBuilderTable reads the columns of one table of a builder, and opens the card of the
// join the read adds.
func (model *Model) readBuilderTable(connection *app.Connection, tab *app.Tab, at int, joins bool) tea.Cmd {
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.builderService
	return runService(func() builderservice.ActionView {
		return service.ReadTable(id, tabID, at, joins)
	}, func(read builderservice.ActionView) tea.Cmd {
		if read.Join != nil {
			model.openJoinCard(connection, *read.Join)
		}
		return nil
	})
}

// openBuilderRow opens the card of the row the cursor stands on: the field card of a picked
// column, or the filter of a where row.
func (model *Model) openBuilderRow(
	connection *app.Connection, tab *app.Tab,
) (tea.Model, tea.Cmd) {
	return model.followBuilderAction(connection, tab, tab.Builder.EditActiveRow())
}

// describeFieldTitle returns the name of the column the field card edits.
func (model *Model) describeFieldTitle(builder *app.Builder) string {
	table, found := builder.ActiveTable()
	if !found {
		return "field"
	}
	column, holds := builder.ActiveColumn()
	if !holds {
		return table.Alias
	}
	return table.Alias + "." + column.Name
}

// writeBuilderFilter takes the answer of the filter prompt.
func (model *Model) writeBuilderFilter(
	connection *app.Connection, tab *app.Tab, row int, written string,
) {
	tab.Builder.WriteFilter(row, written)
}

// openNewBuilder opens an empty builder tab and asks for its first table.
func (model *Model) openNewBuilder(connection *app.Connection) (tea.Model, tea.Cmd) {
	tab := connection.OpenBuilder()
	model.readTabView(tab).focus = app.PaneEditor
	return model.followBuilderAction(connection, tab, connection.RunBuilderAction(tab, keymap.ActionAddBuilderTable))
}

// openJoinCard opens the card of the join of a table.
func (model *Model) openJoinCard(connection *app.Connection, card builderservice.JoinCardView) {
	connection.Open(app.Overlay{
		Kind: app.OverlayBuilderJoin, Field: card.Table, Body: card.Note,
		Title: " " + card.Title + " ",
		Draft: app.NewEditorBuffer(card.Condition, len(card.Condition)),
	})
}

// applyJoinCard takes the condition the join card holds.
func (model *Model) applyJoinCard(
	connection *app.Connection, tab *app.Tab, table int, written string,
) {
	tab.Builder.WriteJoinCondition(table, written)
	connection.CloseEveryOverlay()
}

// applyBuilderField takes the name the field card holds and closes it.
func (model *Model) applyBuilderField(
	connection *app.Connection, tab *app.Tab, written string,
) {
	if column, found := tab.Builder.ActiveColumn(); found {
		column.As = strings.TrimSpace(written)
	}
	connection.CloseEveryOverlay()
}

// findBuilderTable returns the table of that row id.
func findBuilderTable(tables []db.TableRef, id string) (db.TableRef, bool) {
	for _, table := range tables {
		if present.BuildTableID(table) == id {
			return table, true
		}
	}
	return db.TableRef{}, false
}

// pressBuilderRow takes a press on the builder pane: a column of the diagram picks it, a
// title marks its table, and a join, a field or a filter row opens its card.
func (model *Model) pressBuilderRow(
	connection *app.Connection, tab *app.Tab, mouse tea.Mouse, row int,
) (tea.Model, tea.Cmd) {
	if !tab.BuildsQuery() || row < 0 || row >= len(model.builderRows) {
		return model, nil
	}
	held := model.builderRows[row]
	builder := tab.Builder

	// A row of the diagram holds one cell per table, so the column of the press decides
	// which table it landed in.
	left := model.layout.builderRows.from + 1
	for _, cell := range held.cells {
		if mouse.X < left+cell.X || mouse.X >= left+cell.X+cell.Width {
			continue
		}
		builder.Section = app.BuilderTables
		builder.MoveCursor(cell.Box, cell.Column)
		builder.PickActiveColumn()
		return model, nil
	}
	for _, title := range held.titles {
		if mouse.X < left+title.X || mouse.X >= left+title.X+title.Width {
			continue
		}
		builder.Section = app.BuilderTables
		builder.MoveCursor(title.Box, 0)
		return model, nil
	}

	switch held.press {
	case pressesJoin:
		join, found := builder.FindJoinAt(held.row)
		if !found {
			return model, nil
		}
		builder.FocusTable(join.Table)
		if card := builderservice.BuildJoinCard(builder, join.Table); card != nil {
			model.openJoinCard(connection, *card)
		}
		return model, nil
	case pressesField:
		builder.Section = app.BuilderTables
		builder.Table = held.row / builderFieldStride
		builder.Column = held.row % builderFieldStride
		return model.openBuilderRow(connection, tab)
	case pressesFilter:
		builder.Section, builder.Row = app.BuilderFilters, held.row
		return model.openBuilderRow(connection, tab)
	}
	return model, nil
}

// readBuilderTables asks the server for the columns of every table of a restored builder.
func (model *Model) readBuilderTables(
	connection *app.Connection, tab *app.Tab,
) tea.Cmd {
	if !slices.ContainsFunc(tab.Builder.Tables, func(table app.BuilderTable) bool { return table.Reading }) {
		return nil
	}
	id, tabID, service := model.workspace.FindConnectionID(connection), tab.ID, model.builderService
	return runService(func() builderservice.BuilderView {
		return service.ReadBuilder(id, tabID)
	}, func(builderservice.BuilderView) tea.Cmd { return nil })
}
