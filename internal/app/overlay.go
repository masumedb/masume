package app

import (
	"time"

	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/result"
)

// OverlayKind is the workspace overlay category.
type OverlayKind string

// The overlays the client draws.
const (
	OverlayNone        OverlayKind = "none"
	OverlayHelp        OverlayKind = "help"
	OverlayHistory     OverlayKind = "history"
	OverlayRowDetail   OverlayKind = "row-detail"
	OverlayCell        OverlayKind = "cell"
	OverlayCellEdit    OverlayKind = "cell-edit"
	OverlayChanges     OverlayKind = "changes"
	OverlayValueFilter OverlayKind = "value-filter"
	OverlayParameters  OverlayKind = "parameters"
	OverlayPalette     OverlayKind = "palette"
	OverlayObjectMenu  OverlayKind = "object-menu"
	OverlayCopyMenu    OverlayKind = "copy-menu"
	OverlayThemePicker OverlayKind = "theme-picker"
	OverlayActionMenu  OverlayKind = "action-menu"
	OverlayDiagram     OverlayKind = "diagram"
	OverlaySaved       OverlayKind = "saved"
	// OverlayNotebooks lists the notebooks of the project and of the user.
	OverlayNotebooks OverlayKind = "notebooks"
	// OverlayChart is the form of one chart cell.
	OverlayChart          OverlayKind = "chart"
	OverlayActivity       OverlayKind = "activity"
	OverlayConnectionInfo OverlayKind = "connection-info"
	OverlayMessage        OverlayKind = "message"
	OverlayAiChat         OverlayKind = "ai-chat"
	OverlayAiChats        OverlayKind = "ai-chats"
	OverlayConfirm        OverlayKind = "confirm"
	OverlayWritePlan      OverlayKind = "write-plan"
	OverlayChoice         OverlayKind = "choice"
	OverlayExport         OverlayKind = "export"
	// OverlayBuilderTables lists the tables a query builder tab can add.
	OverlayBuilderTables OverlayKind = "builder-tables"
	// OverlayBuilderField is the card of one picked column of a query builder tab.
	OverlayBuilderField OverlayKind = "builder-field"
	// OverlayBuilderJoin is the card of one join of a query builder tab.
	OverlayBuilderJoin OverlayKind = "builder-join"
	OverlayImport      OverlayKind = "import"
	// OverlayDump writes a dump file, or runs one back into the server.
	OverlayDump   OverlayKind = "dump"
	OverlayPrompt OverlayKind = "prompt"
	// OverlayColumns is the list of columns the grid shows or hides.
	OverlayColumns OverlayKind = "columns"
)

// WholeRow is the row index a cell editor uses when it holds a whole new row.
const WholeRow = -1

// MenuAction is one row of a menu: its name, what it does, and whether it destroys data.
type MenuAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// The optional action target icon.
	Icon cfg.IconKind `json:"icon"`
	// The key this row is bound to, so the menu offers what a key also reaches.
	Chord       string `json:"chord"`
	Detail      string `json:"detail"`
	Destructive bool   `json:"destructive"`
	// Divider is the line drawn above the destructive rows. The cursor does not stop on it.
	Divider bool `json:"divider"`
}

// Choice is one answer to a question with more than two answers.
type Choice struct {
	MenuAction
	// The letter that picks it, shown at the start of its line.
	Key string
}

// PaletteAction is one entry of the command palette.
type PaletteAction struct {
	ID     string
	Label  string
	Detail string
	// Its key, drawn in the same column as the keys of a menu.
	Chord string
	// Group is the heading the row is listed under.
	Group string
	// Icon is the glyph of what the row acts on.
	Icon cfg.IconKind
}

// PromptKind is the one-line input category.
type PromptKind string

// The prompts the workspace opens.
const (
	PromptNone       PromptKind = ""
	PromptTabName    PromptKind = "tab-name"
	PromptWhere      PromptKind = "where"
	PromptSearch     PromptKind = "search"
	PromptGoToColumn PromptKind = "go-to-column"
	PromptSaveName   PromptKind = "save-name"
	PromptFind       PromptKind = "find"
	// PromptCellName names the focused cell of a notebook.
	PromptCellName PromptKind = "cell-name"
	// PromptNotebookName is the name a notebook is saved under.
	PromptNotebookName PromptKind = "notebook-name"
	// PromptAiNotebook is what a notebook the model builds is to cover.
	PromptAiNotebook PromptKind = "ai-notebook"
	// PromptNotebookReport is the file the report of a notebook is written to.
	PromptNotebookReport PromptKind = "notebook-report"
	// PromptNotebookExport is the file a notebook is written to as HTML, JSON or CSV. The
	// ending of the path is the format.
	PromptNotebookExport PromptKind = "notebook-export"
	// PromptNotebookRename is the new name of a notebook file.
	PromptNotebookRename PromptKind = "notebook-rename"
	// PromptOpenSQLFile is the SQL file a query tab opens.
	PromptOpenSQLFile PromptKind = "open-sql-file"
	// PromptQuestion is the field of a form question of a service.
	PromptQuestion PromptKind = "question"
	PromptReplace  PromptKind = "replace"
	// PromptBuilderFilter is one condition of the where clause of a query builder tab.
	PromptBuilderFilter PromptKind = "builder-filter"
	// PromptDataSearch is the text a search looks for in every table of a schema.
	PromptDataSearch PromptKind = "data-search"
	// PromptTableCopyName is the name of the copy of a table.
	PromptTableCopyName PromptKind = "table-copy-name"
	// PromptThemeImport is the VS Code colour theme file an import reads.
	PromptThemeImport PromptKind = "theme-import"
)

// ListState is the shared selection, scroll, and filter state for overlay lists.
type ListState struct {
	// The cursor of the list an overlay draws, and how far it has scrolled.
	Cursor int
	Offset int
	// True after scrolling independently of the cursor.
	Rolled bool
	// The term the field at the top of a list holds.
	Term string
}

// RowWindow is the rows already read, which the row viewer steps through.
type RowWindow struct {
	Columns []db.ResultColumn
	Rows    [][]any
	Index   int
	// Truncated is true while the server holds more rows than the window.
	Truncated bool
}

// CellTarget is the one cell the viewer shows and the editor writes.
type CellTarget struct {
	Column      db.ResultColumn
	Value       any
	RowIndex    int
	ColumnIndex int
	// Allowed values for selection instead of text input.
	Choices []string
}

// ChartRequest is the chart the form of a chart cell is building.
type ChartRequest struct {
	// The cell the form writes to.
	Cell string
	// The cell the chart reads, and the two columns it draws.
	Source string
	Label  string
	Value  string
	Shape  string
	// True while the rows are sorted by the value, largest first.
	SortsByValue bool
	// Top is how many rows the chart draws. Zero draws every row.
	Top int
}

// ExportRequest is the export the form is writing.
type ExportRequest struct {
	Path     string
	Format   result.ExportFormat
	CSV      result.CSVOptions
	RowCount int
	// True for the complete query result instead of loaded rows only.
	WholeRead bool
}

// Progress is how far a run of a card has come. A total of zero is a run whose size is not
// known, which shows the count alone and no bar.
type Progress struct {
	Done  int64
	Total int64
	// Label names what is counted: rows, tables or statements.
	Label string
	// Detail names the part running now, such as the table being read.
	Detail string
}

// HoldsBar is true where the size of the run is known, so a bar can show the share done.
func (progress Progress) HoldsBar() bool { return progress.Total > 0 }

// Describe returns the parts done, the parts expected where they are known, and the part
// running now.
func (progress Progress) Describe() string {
	written := format.FormatCount(progress.Done)
	if progress.HoldsBar() {
		written += " of " + format.FormatCount(progress.Total)
	}
	written += " " + progress.Label
	if progress.Detail != "" {
		written += " · " + progress.Detail
	}
	return written
}

// IsStarted is true once the run has reported anything.
func (progress Progress) IsStarted() bool { return progress.Label != "" }

// ImportStage is where an import stands.
type ImportStage string

const (
	// ImportPick is the stage that picks the file out of a directory.
	ImportPick ImportStage = "pick"
	// ImportFile is the stage that asks for the file and how it is read.
	ImportFile ImportStage = "file"
	// ImportMapping is the stage that maps the columns, after the file was read.
	ImportMapping ImportStage = "mapping"
	// ImportReview is the stage that shows what the import would do, and its SQL.
	ImportReview ImportStage = "review"
)

// ImportRequest is the import the form is building.
type ImportRequest struct {
	Stage       ImportStage
	Plan        load.Plan
	TargetNames []string
	// True after an explicit format choice disables filename-based detection.
	FormatChosen    bool
	DelimiterChosen bool
	Report          load.CheckReport
	Statements      []string
	Running         bool
	// How far the write of the rows has come.
	Progress Progress
	// True on a document server: each document of a JSON file is written whole, with no
	// column mapping.
	Documents bool
}

// DumpMode is what the card of a dump file does.
type DumpMode string

const (
	// DumpWrite writes the tables to a file.
	DumpWrite DumpMode = "dump"
	// DumpRestore runs the statements of a file.
	DumpRestore DumpMode = "restore"
)

// DumpStage is where a dump or a restore stands.
type DumpStage string

const (
	// DumpPick is the stage that picks the file out of a directory.
	DumpPick DumpStage = "pick"
	// DumpForm is the stage that asks for the file and the settings.
	DumpForm DumpStage = "form"
)

// DumpRequest is the dump or the restore the form is building.
type DumpRequest struct {
	Mode  DumpMode
	Stage DumpStage
	Path  string
	// The title of the card: the schema or the table the dump was opened on.
	Target  string
	Options dump.Options
	Running bool
	// How far the dump or the restore has come.
	Progress Progress
}

// AnswerCommand is a deferred command returned to the UI loop.
type AnswerCommand func() any

// OverlayAnswers is the overlay response callbacks. Each callback returns a deferred command for the UI loop.
type OverlayAnswers struct {
	// What the answer of a question runs.
	Answer func(bool) AnswerCommand
	// What the answer of a menu or a choice runs.
	ID func(string) AnswerCommand
	// What the answer of a value filter runs.
	Kept func(map[string]bool) AnswerCommand
	// What the answer of a prompt or of a parameter form runs.
	Text func(string) AnswerCommand
}

// Overlay is the active workspace dialog state. Kind is the dialog category; unused fields remain empty.
type Overlay struct {
	Kind  OverlayKind
	Title string
	Body  string
	// The labels of the two answers of a question. Empty gives "run" and "cancel".
	Yes string
	No  string
	// Destructive is true for a question whose yes cannot be taken back. The card and its
	// yes are drawn in the colour of an error.
	Destructive bool

	List ListState

	Entries []hist.HistoryEntry
	Saved   []SavedRow
	// The notebooks the card lists.
	Notebooks []NotebookEntry
	Actions   []MenuAction
	Palette   []PaletteAction
	Choices   []Choice
	Sessions  []db.Activity
	Changes   []ChangeView
	Lines     []string
	// The table the diagram reads to follow it, or empty.
	Following string

	// The last reading of the server, and the state of the card the reader set.
	Server ServerReading
	View   DashboardView

	Window RowWindow
	Cell   CellTarget
	// What the write of the card would do.
	Plan   WritePlanView
	Export ExportRequest
	// The transfer form of the connection that the card draws.
	Transfer *TransferForm
	Answers  OverlayAnswers

	// The content height fixed when the dialog opens.
	ContentRows int
	// The content width in cells fixed when the dialog opens. Zero keeps the width of the kind.
	ContentWidth int
	// ShowsStatements draws the statement and the parameters of each staged change.
	ShowsStatements bool
	// What a key of the card reported, drawn before the keys.
	Notice string
	// The text a field of the overlay holds.
	Draft *EditorBuffer
	// JSONTree is the JSON value of a cell card drawn as a tree, and nil while the card draws
	// the text. TreeEdit is the field of the tree row being written, and TreeEditsName is true
	// while that field holds a member name.
	JSONTree      *present.JSONTree
	TreeEdit      *EditorBuffer
	TreeEditsName bool

	// The values of one column, and the ones kept on screen.
	Values []present.ValueCount
	Kept   map[string]bool

	// The active form field index, or the focused box of a diagram.
	Field int

	ParamNames  []string
	ParamValues []string
	ParamRaw    bool

	// The action menu key scope, with global fallback for unbound actions.
	Scope cfg.KeyScope

	// The prompt a one-line field is asking for.
	Prompt PromptKind
	// The input hint below the prompt.
	Hint string
	// The table a prompt acts on.
	Table db.TableRef
	// The filter placeholder of a menu. Empty is the default placeholder.
	Placeholder string
}

// The panels the dashboard folds.
const (
	PanelBlocking = "blocking"
	PanelSlow     = "slow"
)

// DashboardPanels is the list of collapsible dashboard panels.
var DashboardPanels = []string{PanelBlocking, PanelSlow}

// ServerReading is what one read of the server answered.
type ServerReading struct {
	Load  db.ServerLoad
	Locks []db.LockWait
	Slow  []db.StatementStat
	// Available parts of the server response.
	HasLoad  bool
	HasLocks bool
	HasSlow  bool
	ReadAt   time.Time
	// The label of each session of this client, by server id.
	Own map[int64]string
}

// DashboardView is the retained panel state and previous sample for rate calculations.
type DashboardView struct {
	Folded map[string]bool
	// True while a server request is pending.
	Reading bool
	// The reading before the one on screen, which a rate is measured against.
	Previous    db.ServerLoad
	PreviousAt  time.Time
	HasPrevious bool
	// The column the session list is sorted by, and the direction. The first value keeps
	// the order of the server.
	SortBy     ActivityColumn
	Descending bool
	// True while idle sessions are hidden.
	HidesIdle bool
}

// ResolveCounterRate returns the increase per second, or false for nonpositive duration or a decreasing counter.
func ResolveCounterRate(before, after int64, span time.Duration) (float64, bool) {
	if span <= 0 || after < before {
		return 0, false
	}
	return float64(after-before) / span.Seconds(), true
}

// IsPanelFolded is true where the reader folded that panel away.
func (view DashboardView) IsPanelFolded(panel string) bool {
	return view.Folded[panel]
}

// FoldPanel folds a panel away, or opens it again.
func (view *DashboardView) FoldPanel(panel string, folded bool) {
	if view.Folded == nil {
		view.Folded = map[string]bool{}
	}
	view.Folded[panel] = folded
}

// IsOpen is true while an overlay owns the keyboard.
func (overlay Overlay) IsOpen() bool {
	return overlay.Kind != OverlayNone && overlay.Kind != ""
}

// Object menu action IDs.
const (
	ObjectOpen           = "open"
	ObjectOpenInNewTab   = "open-in-new-tab"
	ObjectOpenInSplit    = "open-in-split"
	ObjectOpenWithEditor = "open-with-editor"
	ObjectGenerateSelect = "gen-select"
	ObjectGenerateInsert = "gen-insert"
	ObjectCopyDDL        = "copy-ddl"
	ObjectShowDDL        = "show-ddl"
	ObjectCopyName       = "copy-name"
	ObjectCountRows      = "count-rows"
	ObjectAddColumn      = "add-column"
	ObjectCreateIndex    = "create-index"
	ObjectRenameTable    = "rename-table"
	ObjectCopyTable      = "copy-table"
	ObjectCreateTable    = "create-table"
	ObjectCreateView     = "create-view"
	ObjectErDiagram      = "er-diagram"
	ObjectImportFile     = "import-file"
	ObjectImportNewTable = "import-new-table"
	ObjectDumpTable      = "dump-table"
	ObjectDumpSchema     = "dump-schema"
	ObjectCompareSchema  = "compare-schema"
	ObjectSearchData     = "search-data"
	ObjectRestoreFile    = "restore-file"
	ObjectTruncate       = "truncate"
	ObjectDropRelation   = "drop-relation"
	ObjectDropSchema     = "drop-schema"
	ObjectDropObject     = "drop-object"
)

// The entry offered on a table and on a view, which are read the same way.
var generateSelect = MenuAction{
	ID: ObjectGenerateSelect, Label: "Generate SELECT",
	Icon: cfg.IconQuery,
}

// The entry that copies the definition of a table, a view or another object.
var copyDDL = MenuAction{ID: ObjectCopyDDL, Label: "Copy DDL", Icon: cfg.IconQuery}

// The entries offered on a table and on a view after Copy DDL.
var (
	showDDL   = MenuAction{ID: ObjectShowDDL, Label: "Show DDL", Detail: "in a tab", Icon: cfg.IconQuery}
	copyName  = MenuAction{ID: ObjectCopyName, Label: "Copy name", Icon: cfg.IconQuery}
	countRows = MenuAction{ID: ObjectCountRows, Label: "Count rows", Detail: "on the server", Icon: cfg.IconTable}
)

// Table actions include target icons and destructive action markers.
var tableActions = []MenuAction{
	{
		ID: ObjectErDiagram, Label: "ER diagram", Detail: "related tables",
		Icon: cfg.IconForeignKey,
	},
	generateSelect,
	{
		ID: ObjectGenerateInsert, Label: "Generate INSERT",
		Icon: cfg.IconQuery,
	},
	copyDDL,
	showDDL,
	copyName,
	countRows,
	{
		ID: ObjectImportFile, Label: "Import a file…", Detail: "a CSV or a JSON file",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectDumpTable, Label: "Dump the table…", Detail: "definition and rows as SQL",
		Icon: cfg.IconTable,
	},
	{ID: ObjectAddColumn, Label: "Add column…", Icon: cfg.IconColumn},
	{ID: ObjectCreateIndex, Label: "Create index…", Icon: cfg.IconIndex},
	{ID: ObjectRenameTable, Label: "Rename table…", Icon: cfg.IconTable},
	{ID: ObjectCopyTable, Label: "Duplicate table…", Detail: "into the editor", Icon: cfg.IconTable},
	{
		ID: ObjectTruncate, Label: "Truncate table", Detail: "into the editor",
		Icon: cfg.IconNote, Destructive: true,
	},
	{
		ID: ObjectDropRelation, Label: "Drop table", Detail: "into the editor",
		Icon: cfg.IconNote, Destructive: true,
	},
}

var viewActions = []MenuAction{
	generateSelect,
	copyDDL,
	showDDL,
	copyName,
	countRows,
	{
		ID: ObjectDropRelation, Label: "Drop view", Detail: "into the editor",
		Icon: cfg.IconNote, Destructive: true,
	},
}

var objectActions = []MenuAction{
	copyDDL,
	{
		ID: ObjectDropObject, Label: "Drop", Detail: "into the editor",
		Icon: cfg.IconNote, Destructive: true,
	},
}

// The entries on a collection and on a database of a document server.
var collectionActions = []MenuAction{{
	ID: ObjectImportFile, Label: "Import a file…", Detail: "a JSON or an NDJSON file",
	Icon: cfg.IconTable,
}}

var databaseActions = []MenuAction{
	{
		ID: ObjectImportNewTable, Label: "Import a file…", Detail: "into a new collection",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectSearchData, Label: "Search data…", Detail: "a text in every collection",
		Icon: cfg.IconTable,
	},
}

var schemaActions = []MenuAction{
	{
		ID: ObjectImportNewTable, Label: "Import a file…", Detail: "into a new table",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectDumpSchema, Label: "Dump the schema…", Detail: "every table as SQL",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectCompareSchema, Label: "Compare with…", Detail: "another schema or connection",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectSearchData, Label: "Search data…", Detail: "a text in every table",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectCreateTable, Label: "Create table…",
		Icon: cfg.IconTable,
	},
	{
		ID: ObjectCreateView, Label: "Create view…",
		Icon: cfg.IconView,
	},
	{
		ID: ObjectRestoreFile, Label: "Restore a dump…", Detail: "runs a SQL file",
		Icon: cfg.IconQuery, Destructive: true,
	},
	{
		ID: ObjectDropSchema, Label: "Drop schema", Detail: "into the editor",
		Icon: cfg.IconNote, Destructive: true,
	},
}

// objectActionNeeds is the server capability check for each restricted action.
var objectActionNeeds = map[string]func(core.Capabilities) bool{
	ObjectTruncate: func(capabilities core.Capabilities) bool { return capabilities.TruncatesTable },
	ObjectImportNewTable: func(capabilities core.Capabilities) bool {
		return !capabilities.NeedsTableKey
	},
	ObjectCopyTable: func(capabilities core.Capabilities) bool { return capabilities.CopiesTable },
}

// BuildObjectActions returns the actions of a tree node.
func BuildObjectActions(node present.TreeNode, capabilities core.Capabilities) []MenuAction {
	if !capabilities.WritesDDL {
		return buildDocumentActions(node, capabilities)
	}

	offered := func(actions []MenuAction) []MenuAction {
		kept := make([]MenuAction, 0, len(actions))
		for _, action := range actions {
			needs, held := objectActionNeeds[action.ID]
			if held && !needs(capabilities) {
				continue
			}
			kept = append(kept, action)
		}
		return kept
	}

	switch node.Kind {
	case present.NodeSchema:
		return offered(schemaActions)
	case present.NodeObject:
		return offered(objectActions)
	case present.NodeTable:
		if node.Table.Kind == db.RelationTable {
			return offered(tableActions)
		}
		return offered(viewActions)
	}
	return nil
}

// buildDocumentActions returns the actions of a server that writes no DDL: the import and
// the data search on a document server, and nothing on any other.
func buildDocumentActions(node present.TreeNode, capabilities core.Capabilities) []MenuAction {
	if !capabilities.StoresDocuments {
		return nil
	}
	switch node.Kind {
	case present.NodeSchema:
		return databaseActions
	case present.NodeTable:
		if node.Table.Kind == db.RelationTable {
			return collectionActions
		}
	}
	return nil
}

// BuildObjectTitle returns the object menu title.
func BuildObjectTitle(node present.TreeNode) string {
	switch node.Kind {
	case present.NodeSchema:
		return "schema " + node.Schema
	case present.NodeTable:
		return string(node.Table.Kind) + " " + node.Table.Name
	case present.NodeObject:
		return string(node.Object.Kind) + " " + node.Object.Name
	}
	return ""
}

// FilterHistory returns the statements of the history card that the term keeps.
func (overlay Overlay) FilterHistory(term string) []hist.HistoryEntry {
	return present.KeepMatchingRows(overlay.Entries, term,
		func(entry hist.HistoryEntry) string { return entry.SQL })
}
