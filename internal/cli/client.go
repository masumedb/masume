package cli

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"github.com/masumedb/masume/internal/acp"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/mcp"
)

// Dispatch of the process arguments. OpenClient of the App draws the client the arguments select.

// App is one program of masume: the binary name, the line after the name in --help, the
// --help lines about the interactive client, and the start of the interactive client.
type App struct {
	Name        string
	Description string
	ClientHelp  string
	OpenClient  func(Client) error
	IsTerminal  func(fd uintptr) bool
}

// Client is the interactive client the arguments select: the loaded config with the profiles
// to list, the profile to open, the notebook to open, the history file, and the problems found
// at startup.
type Client struct {
	Config       cfg.LoadedConfig
	Start        *cfg.Profile
	NotebookPath string
	History      *hist.Store
	Problems     []string
}

// program is the binary name in the texts the command line writes.
var program = "masume"

// programWord matches masume as a word of its own.
var programWord = regexp.MustCompile(`(^|[\s` + "`" + `])masume([\s:]|$)`)

// nameProgram puts the binary name in place of each word masume of a text.
func nameProgram(text string) string {
	return programWord.ReplaceAllString(text, "${1}"+program+"${2}")
}

// usage is the --help text.
const usage = `masume - %s

usage:
  masume                                   open the client
  masume TARGET                            open a connection, postgres://you@host/shop
  masume --profile NAME                    open a user or project profile
  masume --detect                          open the picker with detected container and pod databases
  masume run [TARGET | -p NAME] STATEMENT  run statements
  masume nb run [TARGET | -p NAME] FILE    run a notebook
  masume dump [TARGET | -p NAME] FILE      dump schema and data
  masume restore [TARGET | -p NAME] FILE   restore a dump
  masume diff SOURCE TARGET                compare the schemas of two connections
  masume FILE.masume.md                    open a notebook file
  masume --mcp                             serve allowed profiles over JSON-RPC on stdio
  masume --mcp --profile NAME              serve one allowed profile
  masume --mcp --check                     check enabled MCP profiles
  masume --version                         print the version
  masume --help                            print this help

Run masume run --help for headless options, and masume nb --help for notebooks.
Run masume dump --help and masume restore --help for the SQL file commands.
Run masume diff --help for schema compare.

%s
With no target or profile, masume opens $DATABASE_URL.

The config file is %s.
The history file is %s.
The nearest .masume.toml in or above the working directory supplies project profiles and queries.`

// Run reads the arguments of the process and returns the exit code.
func Run(argv []string, app App) int {
	program = app.Name
	// An ACP agent requires the version of the client that opens the session.
	acp.ClientVersion = ResolveVersion()

	// Parse subcommand arguments before client flags.
	if len(argv) > 0 && argv[0] == "run" {
		return runHeadless(argv[1:], app.IsTerminal(os.Stdout.Fd()))
	}
	if len(argv) > 0 && argv[0] == "nb" {
		return runNotebookCommand(argv[1:])
	}
	if len(argv) > 0 && argv[0] == "dump" {
		return runDumpCommand(argv[1:])
	}
	if len(argv) > 0 && argv[0] == "restore" {
		return runRestoreCommand(argv[1:])
	}
	if len(argv) > 0 && argv[0] == "diff" {
		return runDiffCommand(argv[1:])
	}
	if slices.Contains(argv, "--help") || slices.Contains(argv, "-h") {
		fmt.Printf(nameProgram(usage)+"\n", app.Description, app.ClientHelp,
			cfg.ResolveConfigPath(), core.ResolveStatePath("history.sqlite"))
		return 0
	}
	if slices.Contains(argv, "--version") || slices.Contains(argv, "-v") {
		fmt.Println(program + " " + ResolveVersion())
		return 0
	}
	if slices.Contains(argv, "--mcp") {
		return mcp.RunServer(argv, ResolveVersion())
	}
	held, err := parseArguments(argv)
	if err == nil {
		err = openClient(held, app.OpenClient)
	}
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, program+": "+err.Error())
	if _, isArgument := errors.AsType[argumentError](err); isArgument {
		fmt.Fprintln(os.Stderr, "run "+program+" --help for usage")
		return 2
	}
	return 1
}

// openClient reads the config, the start profile and the history file, then starts the
// interactive client of the program.
func openClient(held invocation, open func(Client) error) error {
	configPath := cfg.ResolveConfigPath()

	// Keep startup problems for display after the renderer enters the alternate screen.
	problems := []string{}

	// A config creation failure does not stop startup.
	if _, err := cfg.EnsureConfigFile(configPath); err != nil {
		problems = append(problems, "config: "+err.Error())
	}
	// A file written by an earlier version gains what this one brings, before it is read.
	if _, err := cfg.MigrateConfigFile(configPath); err != nil {
		problems = append(problems, "config: "+err.Error())
	}

	loaded := cfg.LoadConfigForWorkingDirectory(configPath)
	problems = append(problems, loaded.Project.Problems...)

	// Read before anything is opened, while the terminal still shows the shell.
	listed, start, err := resolveStartProfile(held, loaded.Profiles, os.Getenv)
	if err != nil {
		return err
	}
	loaded.Profiles = listed

	for _, problem := range loaded.Problems {
		problems = append(problems, problem.Describe())
	}
	for _, warning := range loaded.Warnings {
		problems = append(problems, warning.DescribeWarning())
	}
	for _, problem := range loaded.ThemeProblems {
		problems = append(problems, "theme: "+problem)
	}

	// A history failure does not stop startup.
	historyStore, historyErr := hist.Open(hist.DefaultPath())
	if historyErr != nil {
		problems = append(problems, "history: "+historyErr.Error())
	}
	defer func() { _ = historyStore.Close() }()

	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}

	return open(Client{
		Config: loaded, Start: start, NotebookPath: held.notebookPath,
		History: historyStore, Problems: problems,
	})
}
