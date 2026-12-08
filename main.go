// Command masume is a terminal database client for PostgreSQL, MySQL, SQLite, MongoDB, and protocol-compatible servers.
package main

import (
	"os"

	"github.com/charmbracelet/x/term"

	"github.com/masumedb/masume/internal/cli"
	"github.com/masumedb/masume/internal/tui"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.App{
		Name: "masume", Description: "a database client for the terminal",
		ClientHelp: "A command-line connection remains temporary until saved.\n" +
			"Press Ctrl+N, then e, then Ctrl+S to save the selected profile.",
		OpenClient: tui.Open, IsTerminal: term.IsTerminal,
	}))
}
