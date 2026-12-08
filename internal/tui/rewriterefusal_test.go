package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/format"
)

func TestClearAndPopShowTheRefusalOfTheResultsService(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	connection := model.Active()
	tab := connection.Active()

	model.finishStep(model.popFilter(connection, tab))
	if connection.Notice == nil || connection.Notice.Text != format.NoFilterToRemove {
		t.Errorf("the pop showed %+v", connection.Notice)
	}
	model.finishStep(model.clearRewrites(connection, tab))
	if connection.Notice == nil || connection.Notice.Text != format.NoRewriteToClear {
		t.Errorf("the clear showed %+v", connection.Notice)
	}
}
