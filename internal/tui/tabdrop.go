package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
)

// dropTint is the weight a drop zone mixes its ground toward the accent with.
const dropTint = 0.18

// planDropZones returns the cells of the two sides a dragged tab can land on: the sides of
// the split view, or the two halves of the panes where the split view is closed. It reports
// whether the panes have room for two sides.
func (model *Model) planDropZones() ([2]sideRect, sideArrangement, bool) {
	hits := model.layout
	if hits.arrangement != arrangeSingle {
		return hits.sideRects, hits.arrangement, true
	}
	area := hits.paneArea
	across := model.width >= 2*narrowestPaneWidth
	stacked := area.height >= 2*sideFloorRows
	arrangement := arrangeSingle
	switch {
	case model.split.stacked && stacked:
		arrangement = arrangeStacked
	case across:
		arrangement = arrangeAcross
	case stacked:
		arrangement = arrangeStacked
	}
	if arrangement == arrangeSingle || area.width < 1 {
		return [2]sideRect{}, arrangeSingle, false
	}
	return model.planSides(arrangement, area.left, area.top, area.width, area.height),
		arrangement, true
}

// findDropSide returns the side a tab dragged to that cell lands on, and whether the cell is
// in a drop zone.
func (model *Model) findDropSide(x, y int) (int, bool) {
	zones, _, room := model.planDropZones()
	if !room {
		return 0, false
	}
	for side, zone := range zones {
		if x >= zone.left && x < zone.left+zone.width && y >= zone.top &&
			y < zone.top+zone.height {
			return side, true
		}
	}
	return 0, false
}

// describeDropSide returns the name of a side: left or right, or top or bottom.
func (model *Model) describeDropSide(side int) string {
	_, arrangement, _ := model.planDropZones()
	names := [2]string{"left", "right"}
	if arrangement == arrangeStacked {
		names = [2]string{"top", "bottom"}
	}
	return names[side]
}

// describeTabDrop returns the bar text while a tab is dragged.
func (model *Model) describeTabDrop() string {
	if !model.pointer.drag.dropping {
		return "release to drop the tab here"
	}
	side := model.describeDropSide(model.pointer.drag.dropSide)
	if model.pointer.drag.splitBefore.open {
		return "release to show the tab on the " + side
	}
	return "release to split, with the tab on the " + side
}

// paintDropZone tints the side a dragged tab would land on.
func (model *Model) paintDropZone(frame string) string {
	if !model.pointer.drag.holds(dragTab) || !model.pointer.drag.dropping {
		return frame
	}
	zones, _, room := model.planDropZones()
	if !room {
		return frame
	}
	zone := zones[model.pointer.drag.dropSide]
	spans := make([]cellSpan, 0, zone.height)
	for row := zone.top; row < zone.top+zone.height; row++ {
		spans = append(spans, cellSpan{row: row, from: zone.left, to: zone.left + zone.width - 1})
	}
	return model.tintSpans(frame, spans, model.styles.Theme.Accent, model.resolveDropTint())
}

// placeTabOnSide shows a tab on one side of the split view, which takes the focus. The other
// side keeps the tab it showed before, or takes the tab of this side where it showed the
// moved tab. A closed split view opens with the partner tab on the other side.
func (model *Model) placeTabOnSide(
	connection *app.Connection, moved tabKey, side int, before splitView, partner tabKey,
	hasPartner bool,
) {
	sides := before.sides
	if before.open {
		if sides[1-side] == moved {
			sides[1-side] = before.sides[side]
		}
	} else {
		if !hasPartner || partner == moved {
			partner = model.findPartnerTab(connection, moved)
		}
		sides[1-side] = partner
	}
	sides[side] = moved
	model.split.open, model.split.sides, model.split.focused = true, sides, side
	model.activateKey(moved)
}

// findPartnerTab returns the tab beside the moved one, or a new query tab where the
// connection holds no other.
func (model *Model) findPartnerTab(connection *app.Connection, moved tabKey) tabKey {
	index := connection.IndexOfTab(moved.tab)
	switch {
	case index+1 < len(connection.Tabs):
		return model.buildTabKey(connection, connection.Tabs[index+1])
	case index > 0:
		return model.buildTabKey(connection, connection.Tabs[index-1])
	}
	opened := connection.OpenQueryTab("")
	model.readTabView(opened).focus = app.PaneEditor
	return model.buildTabKey(connection, opened)
}

// releaseTab ends a press on a tab. A release over a side of the panes places the tab there,
// and any other release activates it, as a click does. A tab that moved flashes where it
// landed.
func (model *Model) releaseTab(held pointerDrag) tea.Cmd {
	connection := model.Active()
	if connection == nil {
		return nil
	}
	if held.dropping {
		model.placeTabOnSide(connection, held.dragged, held.dropSide, held.splitBefore,
			held.previous, held.hasPrevious)
		side := held.dropSide
		return model.startLanding(func() []cellSpan { return model.findSideSpans(side) })
	}
	model.activateKey(held.dragged)
	if !held.lifted {
		return nil
	}
	id := held.dragged.tab
	return model.startLanding(func() []cellSpan {
		if connection := model.Active(); connection != nil {
			return model.findTabSpans(connection, id)
		}
		return nil
	})
}

// moveTabToOtherSide moves the tab with the focus to the other side of the split view.
func (model *Model) moveTabToOtherSide(connection *app.Connection) {
	if !model.split.open {
		connection.Show("no split view")
		return
	}
	moved, found := model.findActiveKey()
	if !found {
		return
	}
	model.placeTabOnSide(connection, moved, model.split.resolveAside(), model.split,
		tabKey{}, false)
}
