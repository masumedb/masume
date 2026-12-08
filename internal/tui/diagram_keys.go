package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/diagram"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/keymap"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/tui/layout"
)

// diagramCard is the drawn diagram of the diagram card of one connection, and the diagrams
// the card showed before it followed a table, the last one on top.
type diagramCard struct {
	drawn layout.ErDiagram
	trail []diagramStep
}

// diagramStep is a diagram the card showed, with its title, its focus and its scroll.
type diagramStep struct {
	title string
	drawn layout.ErDiagram
	field int
	list  app.ListState
}

// readActiveDiagram returns the drawn diagram of the card of the active connection.
func (model *Model) readActiveDiagram() layout.ErDiagram {
	return model.diagramCards[model.ActiveID()].drawn
}

// keepDiagramCard keeps the diagram card of one connection.
func (model *Model) keepDiagramCard(connectionID int, card diagramCard) {
	if model.diagramCards == nil {
		model.diagramCards = map[int]diagramCard{}
	}
	model.diagramCards[connectionID] = card
}

// scrollDiagram moves a diagram by rows and by columns, and stops where the last row and the
// last column come into view. It reports whether the action belonged to the diagram.
func (model *Model) scrollDiagram(overlay *app.Overlay, match keymap.Match) bool {
	rows, columns := model.layout.cardBody, model.layout.cardRoom
	drawn := model.readActiveDiagram()
	lastRow := max(len(drawn.Lines)-rows, 0)
	lastColumn := max(drawn.Width-columns, 0)
	top := min(max(overlay.List.Cursor, 0), lastRow)
	switch match.Action {
	case keymap.ActionCursorUp:
		top--
	case keymap.ActionCursorDown:
		top++
	case keymap.ActionCursorPageUp, keymap.ActionScrollBack:
		top -= max(rows-1, 1)
	case keymap.ActionCursorPageDown, keymap.ActionScrollForward:
		top += max(rows-1, 1)
	case keymap.ActionCursorFirstRow:
		top, overlay.List.Offset = 0, 0
	case keymap.ActionCursorLastRow:
		top = lastRow
	case keymap.ActionCursorLeft, keymap.ActionScrollLeft:
		overlay.List.Offset -= diagramScrollStep
	case keymap.ActionCursorRight, keymap.ActionScrollRight:
		overlay.List.Offset += diagramScrollStep
	default:
		return false
	}
	overlay.List.Cursor = min(max(top, 0), lastRow)
	overlay.List.Offset = min(max(overlay.List.Offset, 0), lastColumn)
	return true
}

// diagramScrollStep is how many columns one press moves a diagram.
const diagramScrollStep = 8

// showDiagram draws the relation and the relations a foreign key joins to it. Every read
// happens off the frame, so the card opens with a line that says it is being read.
func (model *Model) showDiagram(
	connection *app.Connection, table db.TableRef,
) (tea.Model, tea.Cmd) {
	connection.Open(app.Overlay{
		Kind: app.OverlayMessage, Title: " diagram ", Body: "reading the catalog…",
	})
	return model, model.readDiagram(connection, table)
}

// readDiagram reads the diagram of a table, and draws it on the card.
func (model *Model) readDiagram(connection *app.Connection, table db.TableRef) tea.Cmd {
	id, service := model.workspace.FindConnectionID(connection), model.diagramService
	return runService(func() diagram.DiagramView { return service.ReadDiagram(id, table.Schema, table.Name) },
		func(answered diagram.DiagramView) tea.Cmd {
			model.readDiagramAnswer(id, connection, answered)
			return nil
		})
}

// readDiagramAnswer draws the diagram the reads answered, over the line that reports the
// reading, or over the diagram that follows a table.
func (model *Model) readDiagramAnswer(connectionID int, connection *app.Connection, answered diagram.DiagramView) {
	if _, _, found := model.findConnection(connectionID); !found {
		return
	}
	held := &connection.Overlay
	opening := held.Kind == app.OverlayMessage && held.Title == " diagram "
	following := held.Kind == app.OverlayDiagram && held.Following == answered.Title
	// A user who closed the card while the reads ran is not shown it again.
	if !opening && !following {
		return
	}
	if answered.Problem != "" {
		if following {
			held.Following, held.Notice = "", answered.Problem
			return
		}
		connection.Open(app.Overlay{
			Kind: app.OverlayMessage, Title: " diagram failed ", Body: answered.Problem,
		})
		return
	}
	card := model.diagramCards[connectionID]
	trail := []diagramStep{}
	if following {
		trail = append(card.trail, diagramStep{
			title: held.Title, drawn: card.drawn, field: held.Field, list: held.List,
		})
	}
	root, related := answered.BuildDrawnTables()
	drawn := layout.RenderErDiagram(root, related, layout.DiagramMarks{
		Primary: model.icons.Icon(cfg.IconPrimaryKey),
		Foreign: model.icons.Icon(cfg.IconForeignKey),
	})
	model.keepDiagramCard(connectionID, diagramCard{drawn: drawn, trail: trail})
	connection.Open(app.Overlay{
		Kind: app.OverlayDiagram, Title: " diagram · " + answered.Title + " ",
		Field: drawn.Root, Notice: describeDiagramLinks(drawn),
	})
}

// describeDiagramLinks returns the readout of a diagram with no foreign key, or nothing.
func describeDiagramLinks(drawn layout.ErDiagram) string {
	if len(drawn.Links) == 0 {
		return "no foreign keys"
	}
	return ""
}

// runDiagramAction runs a key of the diagram that is not a scroll. It reports whether the
// action belonged to the diagram.
func (model *Model) runDiagramAction(
	connection *app.Connection, overlay *app.Overlay, match keymap.Match,
) (bool, tea.Model, tea.Cmd) {
	switch match.Action {
	case keymap.ActionPreviousTable:
		model.focusDiagramBox(overlay, overlay.Field-1)
	case keymap.ActionNextTable:
		model.focusDiagramBox(overlay, overlay.Field+1)
	case keymap.ActionFollowTable:
		return true, model, model.followDiagramBox(connection, overlay)
	case keymap.ActionCopyValue:
		drawn := model.readActiveDiagram()
		lines := make([]string, 0, len(drawn.Lines))
		for _, line := range drawn.Lines {
			lines = append(lines, strings.TrimRight(line, " "))
		}
		overlay.Notice = "copied"
		return true, model, model.keepOnClipboard(strings.Join(lines, "\n") + "\n")
	case keymap.ActionClose:
		card := model.diagramCards[model.ActiveID()]
		if len(card.trail) == 0 {
			delete(model.diagramCards, model.ActiveID())
			return false, model, nil
		}
		step := card.trail[len(card.trail)-1]
		model.keepDiagramCard(model.ActiveID(), diagramCard{
			drawn: step.drawn, trail: card.trail[:len(card.trail)-1],
		})
		overlay.Title, overlay.Field, overlay.List = step.title, step.field, step.list
		overlay.Following, overlay.Notice = "", describeDiagramLinks(step.drawn)
	default:
		return false, model, nil
	}
	return true, model, nil
}

// focusDiagramBox moves the focus to that table of the diagram, wrapping at both ends, and
// pans the diagram until the whole box is on screen.
func (model *Model) focusDiagramBox(overlay *app.Overlay, index int) {
	drawn := model.readActiveDiagram()
	boxes := drawn.Boxes
	if len(boxes) == 0 {
		return
	}
	overlay.Field = wrap(index, len(boxes))
	box := boxes[overlay.Field]
	rows, columns := model.layout.cardBody, model.layout.cardRoom
	height := len(drawn.Lines)
	width := drawn.Width
	overlay.List.Cursor = scrollTo(box.Y+box.Height-1, overlay.List.Cursor, rows, height)
	overlay.List.Cursor = scrollTo(box.Y, overlay.List.Cursor, rows, height)
	overlay.List.Offset = scrollTo(box.X+box.Width-1, overlay.List.Offset, columns, width)
	overlay.List.Offset = scrollTo(box.X, overlay.List.Offset, columns, width)
}

// followDiagramBox reads the diagram of the focused table. The diagram on show stays until
// the reads answer.
func (model *Model) followDiagramBox(
	connection *app.Connection, overlay *app.Overlay,
) tea.Cmd {
	drawn := model.readActiveDiagram()
	if overlay.Field < 0 || overlay.Field >= len(drawn.Boxes) || overlay.Field == drawn.Root {
		return nil
	}
	box := drawn.Boxes[overlay.Field]
	table, known := connection.Catalog.FindTable(box.Schema, box.Name)
	if !known {
		overlay.Notice = format.TableNotInCatalog + box.Name
		return nil
	}
	overlay.Following = present.QualifyDiagramTable(table.Schema, table.Name)
	overlay.Notice = "reading " + overlay.Following + "…"
	return model.readDiagram(connection, table)
}

// openDiagramBox opens the focused table of the diagram in a tab of its own.
func (model *Model) openDiagramBox(
	connection *app.Connection, overlay *app.Overlay,
) (tea.Model, tea.Cmd) {
	drawn := model.readActiveDiagram()
	if overlay.Field < 0 || overlay.Field >= len(drawn.Boxes) {
		return model, nil
	}
	box := drawn.Boxes[overlay.Field]
	opened, notice := connection.OpenCatalogRelation(box.Schema, box.Name, false)
	if opened == nil {
		connection.Show(notice)
		return model, nil
	}
	connection.CloseEveryOverlay()
	return model.runTabRead(connection, opened)
}
