package tui

import (
	"testing"

	"github.com/masumedb/masume/internal/app/profiles"
	"github.com/masumedb/masume/internal/cfg"
)

// A slow server that answers after the user went back and asked for another profile must
// not take the place of the one they asked for.
func TestAnAnswerForAnotherProfileIsNotTakenForTheOneAskedFor(t *testing.T) {
	model := buildOfflineModel(t, 160, 48)
	model.screen = ScreenConnecting
	model.picker.pending = cfg.Profile{Name: "second", Engine: "postgres"}

	model.readConnectView(profiles.ConnectRequest{Name: "first"}, profiles.ConnectView{Problem: "no route to host"})
	if model.picker.problem != "" {
		t.Errorf("the failure of another profile was reported: %q", model.picker.problem)
	}
	if model.screen != ScreenConnecting {
		t.Errorf("the screen reads %v, wanted the wait for the profile asked for", model.screen)
	}

	model.readConnectView(profiles.ConnectRequest{Name: "second"}, profiles.ConnectView{Problem: "no route to host"})
	if model.picker.problem != "no route to host" || model.screen != ScreenPickingProfile {
		t.Errorf("the failure of the profile asked for reads %q on %v", model.picker.problem, model.screen)
	}
}
