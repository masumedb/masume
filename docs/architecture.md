# Architecture

masume has one application core and front ends. The terminal UI is the front end today; a native Go UI can be a second. Every decision about data, connections, statements, questions and state lives in the core. A front end draws views and sends user intents.

## Layers

```
front ends     internal/tui            future native UI
                    │                         │
application    internal/app  (Workspace, connections, tabs, flows, questions, events, views)
                    │
operations     internal/task  writeplan  schemadiff  resultdiff  dump  load  datasearch
               hist  chatrun  ai  agent  mcp
                    │
domain         internal/db (+ engines)  query (+ subpackages)  core  cfg  keymap  theme  format
               present  notebook
```

A package imports only packages of its own layer or a lower layer. Front ends import `internal/app` and the domain packages that hold plain values and neutral text (`core`, `cfg`, `keymap`, `theme`, `format`, `present`, `notebook`). Front ends never import `internal/task` or any other operations package.

## Packages

| Package | Holds | Does not hold |
| --- | --- | --- |
| `internal/core`, `internal/cfg`, `internal/db`, `internal/db/engines` | values, configuration, the server port and the drivers | display text, terminal concerns |
| `internal/query` and its subpackages | the query languages: statement splitting, syntax tokens, editor text operations, statement and result building | sessions, display text, terminal concerns |
| `internal/keymap` | action IDs, presets, chord bindings, chord names in a neutral form | terminal delivery rules (they move to `internal/tui`) |
| `internal/theme` | theme files and resolved colours as `image/color` values | lipgloss types |
| `internal/format` | the neutral text forms of values and the user sentences: grid forms of cells, JSON forms, counts, durations, sizes, question bodies, notices | cell widths, truncation, padding, glyph art |
| `internal/present` | the neutral display models: tree rows, document trees, picker rows, screen filters, matching, masking, chart data, charts in SVG and text, meter bars, diagram tables; the width of text in a grid of cells: measuring, cutting, padding and fitting text, and cutting file paths | terminal layout, box drawing, tree guides |
| `internal/notebook` | the notebook file format: cells, cell kinds, chart specs, run policies, parameters, references, the parse and the write of a file, and the notebook directories | sessions, runs, tabs |
| `internal/task` and the other operations packages | single synchronous operations with plain inputs and outputs | `app` types, `keymap` action IDs, display formatting |
| `internal/app` | the application core: `Workspace`, connections, tabs, the question model, the event stream, the view model types | rendering, key handling, scroll positions, focus, sizes |
| `internal/app/<feature>` | one service per feature: the commands and views of that feature | anything another feature owns |
| `internal/tui` | Bubble Tea model, input mapping, rendering, the view state of tabs and connections, terminal layout (`internal/tui/layout`: card and column plans, wrapped text, right-aligned columns, tree guides, box drawings of diagrams) | flow decisions |

## The application core

### Workspace

`app.Workspace` is the root of the client state of one process: the open connections in order, the connection on show, the profiles in use, the settings, the history store. It is created from a `cli.Client` with `app.NewClientWorkspace` and is safe for concurrent use. It holds the config files the client read (`cfg.LoadedConfig`) with the profiles of the picker and the AI settings, the key preset chosen without a change to the config file, and the profiles in use that no config file holds, for the quit question. Each connection has its own lock, `Connection.Lock`, which a service holds for each step that reads or changes the connection state. Long I/O runs outside the locks.

`app.Connection` and `app.Tab` hold domain state only: session, catalog, tabs, editor text, results, staged changes, sort and filter, undo, notebook, builder, chat, transfer forms, pending question. View-only state moves out: grid and tree offsets, focus pane, card cursors, sidebar width, label widths. The pane height of a tab stays with the tab in the saved workspace.

### Services and commands

Each feature is a service in `internal/app/<feature>`, created with the workspace: `run`, `results`, `edits`, `explorer`, `objects`, `compare`, `diagram`, `search`, `notebook`, `builder`, `chat`, `transfer`, `files`, `tabs`, `connections`, `profiles`, `settings`, `palette`, `history`, `activity`.

A command is an exported method of a service. It takes plain values (connection ID, tab ID, text, choices) and returns a view or an `app.Outcome`. One user intent is one command. A command blocks while it works, and the front end chooses the goroutine. Run IDs, result IDs and stale answers are handled inside the core; a front end never compares IDs.

Signatures use JSON-safe types only. A native UI calls them as plain Go.

### Questions

A flow that needs an answer stops and returns an `app.Outcome` with a `Question`: an ID, a kind (confirm, choice, form, write plan, password), a topic, a title, a body, choices or fields, and the plan rows of a write. The topic marks a question that a front end treats apart, such as the question about the connections that no config file holds; a front end never compares question text. A choice has an ID, a key, a label, a detail and a destructive mark. A confirm question has the choices `yes` and `no`, and can have more, such as `commit`. A form question has the choice `yes`, and its answer carries `yes` with the field values. A flow asks with `Workspace.Ask(connectionID, question, continuation)`, and the workspace keeps the continuation with the connection. Connection ID 0 is the workspace itself, for a flow of no connection such as the quit. `Workspace.Answer(questionID, app.Answer{Choice, Values})` continues the flow and returns the next `Outcome`. One question per connection is pending at a time; a command on the same connection while a question is pending returns the pending question. `Workspace.DropQuestion` forgets a pending question; a quit drops the question of an earlier quit and asks again with the state of now. An empty choice cancels a question, and a front end answers every question that the user closes without an answer.

An `Outcome` also has `Done`, true once the flow did what the command asked: the tab closed, the file was written, the database changed, the client may end.

The TUI draws a question as a card.

### Events

Work that continues after a command returns publishes events: run progress and batch steps, page arrivals, catalog changes, chat stream parts, transfer progress, health changes, notices. `Workspace.Subscribe(func(app.Event))` registers a listener. `Subscribe` returns the function that removes the listener. An event names what changed (`ConnectionsChanged{}`, `TabChanged{Connection, Tab}`, `CatalogChanged{Connection}`, `ProfileSaved{Profile}`, `ChatChanged{Connection}`, `ChatWrote{Connection}`, `TransferStep{Connection}`, `NoticePosted{...}`) and carries small payloads only. A front end reacts by reading the views it shows again.

The TUI turns events into `tea.Msg` values with `Program.Send`. Each listener runs on a goroutine of its own and receives the events in order. `Publish` never waits for a listener.

### Views

A view is a plain Go struct built by the core for one thing to draw: `TabView`, `GridWindow` (rows from, count), `TreeView`, `PickerView`, `FormView`, `PlanView`, `DiagramView`, `NotebookView`, `BuilderView`, `TransferView`, `ChatView`, `PaletteView`, `SettingsView`. Views carry values and roles, never drawing: a tone such as `error` or `warn` instead of a colour, an icon kind instead of a glyph, a cell value with its kind instead of padded text. Views carry JSON tags in lowerCamelCase. No front end defines a copy of a view type.

Text a person reads comes from `internal/format`. Errors become user text in one place, `format.DescribeError`, and reach front ends as a `Notice` or as the `Problem` of a view.

### Platform effects

The core performs no platform effect. Copying returns the text, and the front end writes it to the clipboard. A command that needs a file path takes the path as a parameter, and the front end asks for it with its own file picker or OS dialog. Notifications, window titles and the quit sequence of the window belong to the front end.

## Front ends

### Terminal UI

`internal/tui` keeps the Bubble Tea model. `Update` maps keys and mouse to commands and question answers, and turns core events into messages. `View` renders views with `internal/tui/layout` and lipgloss. TUI-only state is focus, scroll offsets, sizes, card cursors, the file picker and the text caches of rendering.

### Native UI

A native Go UI calls the same services and subscribes to the same events. It needs no adapter.

## Rules

1. `internal/app` and everything below it import no package of `charm.land`, `github.com/charmbracelet` or any UI toolkit.
2. Nothing under `internal/` imports `internal/tui`.
3. `internal/task` and the operations packages import no `internal/app` and no `internal/keymap`.
4. Front ends import no operations package. `internal/format`, `internal/present`, `internal/notebook` and the `internal/query` packages are domain packages, and front ends may import them.
5. Rules 1 to 4 have an import test in `internal/archtest` that fails on a violation. The rules have no exceptions.

The import test reads the imports of the root module with `go list`, test files left out. It treats `internal/tui` and its subpackages as front ends, and the packages of the operations row of the layer diagram, with their subpackages, as operations packages. UI toolkits are the packages under `charm.land/` and `github.com/charmbracelet/`. Rule 1 applies to `internal/headless`, which writes results to a stream.
