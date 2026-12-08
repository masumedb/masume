package chatrun

import (
	"sync"
	"testing"

	"github.com/masumedb/masume/internal/writeplan"
)

func TestHeldChatUndoIsSafeUnderConcurrentAccess(t *testing.T) {
	held := &heldChatUndo{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				held.setUndo(writeplan.UndoPlan{Rows: 1})
				_ = held.takeUndo()
				held.setKept(writeplan.Undo{Display: []string{"delete from t"}})
				_ = held.takeKept()
				held.clear()
			}
		}()
	}
	wg.Wait()
}
