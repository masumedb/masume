package app_test

import (
	"testing"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cfg"
)

func TestWorkspaceShowsTheConnectionAddedLast(t *testing.T) {
	workspace := app.NewWorkspace()
	first, second := &app.Connection{}, &app.Connection{}
	firstID := workspace.AddConnection(first)
	secondID := workspace.AddConnection(second)
	if firstID == secondID || firstID == 0 || secondID == 0 {
		t.Fatalf("the IDs are %d and %d, wanted two different IDs above 0", firstID, secondID)
	}
	if workspace.FindShownConnection() != second || workspace.FindShownConnectionID() != secondID {
		t.Fatal("the connection added last is not on show")
	}
	if workspace.CountConnections() != 2 || workspace.ReadShownIndex() != 1 {
		t.Fatalf("count %d, shown index %d", workspace.CountConnections(), workspace.ReadShownIndex())
	}
	listed := workspace.ListConnections()
	if len(listed) != 2 || listed[0] != first || listed[1] != second {
		t.Fatalf("the list is %v, wanted the connections in the order they opened", listed)
	}
}

func TestWorkspaceFindsAConnectionByIDAndByPosition(t *testing.T) {
	workspace := app.NewWorkspace()
	first, second := &app.Connection{}, &app.Connection{}
	firstID := workspace.AddConnection(first)
	secondID := workspace.AddConnection(second)

	found, at, open := workspace.FindConnection(firstID)
	if !open || found != first || at != 0 {
		t.Fatalf("FindConnection(%d) returned %v at %d, open %v", firstID, found, at, open)
	}
	if workspace.FindConnectionAt(1) != second || workspace.FindConnectionIDAt(1) != secondID {
		t.Fatal("position 1 does not return the second connection")
	}
	if ids := workspace.ListConnectionIDs(); len(ids) != 2 || ids[0] != firstID || ids[1] != secondID {
		t.Fatalf("the IDs are %v, wanted [%d %d]", ids, firstID, secondID)
	}
	if workspace.FindConnectionID(second) != secondID {
		t.Fatal("FindConnectionID does not return the ID of the second connection")
	}
	if _, _, open := workspace.FindConnection(secondID + 1); open {
		t.Error("an unknown ID was found")
	}
	if workspace.FindConnectionAt(2) != nil || workspace.FindConnectionIDAt(-1) != 0 {
		t.Error("a position off the list returned a connection")
	}
	if workspace.FindConnectionID(&app.Connection{}) != 0 {
		t.Error("a connection that is not open returned an ID")
	}
}

func TestWorkspaceStepsRoundTheList(t *testing.T) {
	workspace := app.NewWorkspace()
	first, second := &app.Connection{}, &app.Connection{}
	workspace.AddConnection(first)
	workspace.AddConnection(second)

	workspace.StepShownConnection(1)
	if workspace.FindShownConnection() != first {
		t.Error("a step past the last connection did not show the first")
	}
	workspace.StepShownConnection(-1)
	if workspace.FindShownConnection() != second {
		t.Error("a step before the first connection did not show the last")
	}
	empty := app.NewWorkspace()
	empty.StepShownConnection(1)
	if empty.ReadShownIndex() != 0 || empty.FindShownConnection() != nil {
		t.Error("a step on an empty workspace showed a connection")
	}
}

func TestWorkspaceShowsAConnectionByID(t *testing.T) {
	workspace := app.NewWorkspace()
	first := &app.Connection{}
	firstID := workspace.AddConnection(first)
	workspace.AddConnection(&app.Connection{})

	if !workspace.ShowConnection(firstID) || workspace.FindShownConnection() != first {
		t.Fatal("ShowConnection did not show the first connection")
	}
	if workspace.ShowConnection(firstID + 10) {
		t.Error("ShowConnection accepted an unknown ID")
	}
	workspace.ShowConnectionAt(1)
	if workspace.ReadShownIndex() != 1 {
		t.Error("ShowConnectionAt did not move the shown index")
	}
}

func TestWorkspaceClosesEveryConnection(t *testing.T) {
	workspace := app.NewWorkspace()
	first, second := &app.Connection{}, &app.Connection{}
	workspace.AddConnection(first)
	workspace.AddConnection(second)

	closed := workspace.CloseAllConnections()
	if len(closed) != 2 || closed[0] != first || closed[1] != second {
		t.Fatalf("closed %v, wanted both connections in order", closed)
	}
	if workspace.CountConnections() != 0 || workspace.FindShownConnection() != nil {
		t.Error("a connection is still open")
	}
}

func TestWorkspaceNeverGivesAnIDTwice(t *testing.T) {
	workspace := app.NewWorkspace()
	firstID := workspace.AddConnection(&app.Connection{})
	workspace.RemoveConnection(firstID)
	if secondID := workspace.AddConnection(&app.Connection{}); secondID == firstID {
		t.Errorf("the ID %d was given twice", firstID)
	}
}

func TestWorkspaceRemovesAConnectionAndKeepsTheOneOnShow(t *testing.T) {
	workspace := app.NewWorkspace()
	first := workspace.AddConnection(&app.Connection{})
	second := workspace.AddConnection(&app.Connection{})
	third := workspace.AddConnection(&app.Connection{})

	if _, removed := workspace.RemoveConnection(first); !removed {
		t.Fatal("the connection was not removed")
	}
	if shown := workspace.FindShownConnectionID(); shown != third {
		t.Errorf("connection %d is on show, wanted %d", shown, third)
	}
	workspace.RemoveConnection(third)
	if shown := workspace.FindShownConnectionID(); shown != second {
		t.Errorf("connection %d is on show, wanted %d", shown, second)
	}
	if _, removed := workspace.RemoveConnection(third); removed {
		t.Error("a connection was removed twice")
	}
}

func TestWorkspaceKeepsTheUnsavedProfiles(t *testing.T) {
	workspace := app.NewWorkspace()
	workspace.KeepUnsavedProfile(cfg.Profile{Name: "shop"})
	workspace.KeepUnsavedProfile(cfg.Profile{Name: "ledger"})
	workspace.ReplaceUnsavedProfile("shop", cfg.Profile{Name: "orders"})
	workspace.DropUnsavedProfile("ledger")

	unsaved := workspace.ListUnsavedProfiles()
	if len(unsaved) != 1 || unsaved[0].Name != "orders" {
		t.Errorf("the unsaved profiles are %v", unsaved)
	}
}

func TestWorkspaceAsksAQuestionOfItsOwn(t *testing.T) {
	workspace := app.NewWorkspace()
	answered := ""
	asked := workspace.Ask(0, app.Question{Kind: app.ConfirmQuestion, Title: "quit"},
		func(answer app.Answer) app.Outcome {
			answered = answer.Choice
			return app.Outcome{Done: true}
		})
	if asked.Question == nil || asked.Question.Connection != 0 {
		t.Fatalf("the question is %+v", asked.Question)
	}
	if pending, found := workspace.FindPendingQuestion(0); !found || pending.ID != asked.Question.ID {
		t.Error("the question of the workspace is not pending")
	}
	if done := workspace.Answer(asked.Question.ID, app.Answer{Choice: app.AnswerYes}); !done.Done || answered != app.AnswerYes {
		t.Errorf("the answer returned %+v", done)
	}
}

func TestWorkspaceShownSelectionIsRaceFree(t *testing.T) {
	workspace := app.NewWorkspace()
	first := workspace.AddConnection(&app.Connection{})
	second := workspace.AddConnection(&app.Connection{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			workspace.ShowConnection(first)
			workspace.StepShownConnection(1)
			workspace.ShowConnection(second)
		}
	}()
	for range 200 {
		_ = workspace.FindShownConnection()
		_ = workspace.FindShownConnectionID()
	}
	<-done
}
