package format

// The sentences of the history store.
const (
	SavedQueryNeedsName    = "a saved query needs a name"
	EditorHoldsNoStatement = "the editor holds no statement"
	QueryNotSaved          = "cannot save the query: "
	SavedQueryNotDeleted   = "cannot delete the saved query: "
	RecentCommandNotSaved  = "cannot save the recent command: "
	TabsNotStored          = "the tabs were not stored: "
	ConversationNotRemoved = "the conversation was not removed: "
	ThemeNotImported       = "cannot import the theme: "
)

// DescribeQuerySaved returns the notice of a statement saved under a name.
func DescribeQuerySaved(name string) string {
	return "saved as " + name
}

// DescribeQueryDeleted returns the notice of a saved statement that was removed.
func DescribeQueryDeleted(name string) string {
	return "deleted " + name
}

// DescribeProjectSource returns the refusal of a change to something a project file holds.
func DescribeProjectSource(name, projectFile string) string {
	return name + " comes from " + projectFile
}

// DescribeLogWritten returns the notice of a log written to a file.
func DescribeLogWritten(count int, path string) string {
	return "wrote " + FormatCount(int64(count)) + " entries to " + path
}
