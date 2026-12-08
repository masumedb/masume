package format

// The title, the field label and the answer of the question for the path of an SQL file.
const (
	SaveFileTitle     = "save to a file"
	SaveFilePathLabel = "path for the file"
	SaveFileYes       = "write"
)

// NoLineComments is the notice of a line comment in a query language without one.
const NoLineComments = "line comments are not available for this query language"

// NoClosedTab is the notice of a reopen with no closed tab.
const NoClosedTab = "no closed tab to reopen"

// EditorNotToggled is the notice of a toggle of the editor in a tab that is no query tab or
// table tab.
const EditorNotToggled = "only a query tab or a table tab hides its editor"
