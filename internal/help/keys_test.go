package help

import (
	"testing"

	"github.com/masumedb/masume/internal/cfg"
)

func TestTheKeysOfAJoinedPairBelongToTheirCard(t *testing.T) {
	for _, id := range []string{"scroll-left", "scroll-right"} {
		if owner := FindDialogOwner(cfg.ScopeDialog, id); owner != "diagram" {
			t.Errorf("dialog:%s belongs to %q, wanted diagram", id, owner)
		}
	}
}
