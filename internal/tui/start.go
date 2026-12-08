package tui

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/db/engines"
)

// Open runs the terminal client until it quits.
func Open(client cli.Client) error {
	model := NewModel(client, engines.CreateAdapters())
	defer model.connectionService.CloseAll()
	if client.Start != nil {
		model.OpenAtStart(*client.Start)
	}
	if client.NotebookPath != "" {
		model.OpenNotebookAtStart(client.NotebookPath)
	}
	program := tea.NewProgram(model)
	stop := model.workspace.Subscribe(func(event app.Event) { program.Send(coreEventMsg{event: event}) })
	_, err := program.Run()
	stop()
	_, _ = fmt.Fprint(os.Stdout, ansi.ResetMode(ansi.ModeLightDark)+ResetPointerShape())
	return err
}
