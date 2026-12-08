package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
)

// listenToCore collects the events the core of a model publishes from now on. The returned
// function feeds them to the model until an event of the topic arrived.
func listenToCore(t *testing.T, model *Model) func(topic string) {
	t.Helper()
	events := make(chan app.Event, 256)
	stop := model.workspace.Subscribe(func(event app.Event) { events <- event })
	t.Cleanup(stop)
	return func(topic string) {
		t.Helper()
		deadline := time.After(time.Second)
		for {
			select {
			case event := <-events:
				_, command := model.Update(coreEventMsg{event: event})
				finishServices(model, command)
				if event.ReadTopic() == topic {
					return
				}
			case <-deadline:
				t.Fatalf("the core published no %s event", topic)
				return
			}
		}
	}
}

// finishServices runs a command, feeds the result of every service command in it back into
// the model, and does the same with the commands those answer with.
func finishServices(model *Model, command tea.Cmd) {
	for _, message := range drainCommand(command) {
		if done, ok := message.(serviceDoneMsg); ok {
			_, next := model.Update(done)
			finishServices(model, next)
		}
	}
}

// pressAndFinish hands one key to the model and finishes the service commands it starts.
func pressAndFinish(model *Model, key tea.Key) {
	_, command := model.readKey(key)
	finishServices(model, command)
}

// finishStep finishes the service commands of what one step of the model answered with.
func (model *Model) finishStep(_ tea.Model, command tea.Cmd) {
	finishServices(model, command)
}

// finishAnswer finishes the service commands of the answer of a card.
func finishAnswer(model *Model, answered app.AnswerCommand) {
	finishServices(model, runAnswerCommand(answered))
}
