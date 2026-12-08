package format

// The sentences of the explorer, the object menu and the schema compare.
const (
	ExplorerReloaded    = "explorer reloaded"
	CatalogNotSaved     = "cannot save the catalog"
	SchemaVisitNotSaved = "cannot save the schema visit"
	FavouriteNotSaved   = "cannot save the favourite"
	DefinitionCopied    = "DDL copied"
	NoCompareTarget     = "no other schema and no other connection to compare with"
	ScriptCopied        = "ALTER script copied"
	ScriptInEditor      = "the ALTER script is open in the editor"
	StatementInEditor   = "the statement is in the editor: read it, then run it"
	NoDetailsForView    = "no details for this view"
	TabShowsStatement   = "this tab describes the statement it ran"
	TabComparesNothing  = "this tab compares no schemas"
)

// DescribeCompareMissing returns the reason a compare cannot read the schemas of a profile
// that is not open.
func DescribeCompareMissing(profile string) string {
	return "connect to " + profile + " to compare"
}

// DescribeScriptMissing returns the reason a compare cannot write the script of a profile
// that is not open.
func DescribeScriptMissing(profile string) string {
	return "connect to " + profile + " to write the script"
}

// DescribeDataSearch returns the line a data search shows while it runs.
func DescribeDataSearch(schema, text string) string {
	return "searching " + schema + " for " + text + "…"
}

// DescribeCounting returns the line a row count shows while it runs.
func DescribeCounting(name string) string {
	return "counting " + name + "…"
}

// The labels of the tables that describe a relation.
const (
	ColumnNotNull    = "not null"
	ColumnNull       = "null"
	ColumnPrimaryKey = "primary key"
	IndexPlain       = "index"
	IndexPrimary     = "primary"
	IndexUnique      = "unique"
)

// ListColumnHeaders returns the headers of the table of the columns of a relation.
func ListColumnHeaders() []string {
	return []string{"column", "type", "null", "default", "key"}
}

// ListIndexHeaders returns the headers of the table of the indexes of a relation.
func ListIndexHeaders() []string {
	return []string{"index", "kind", "definition"}
}

// ListConstraintHeaders returns the headers of the table of the constraints of a relation.
func ListConstraintHeaders() []string {
	return []string{"constraint", "kind", "definition"}
}

// DescribeUnknownEntry returns the reason an entry of the object menu does nothing.
func DescribeUnknownEntry(id string) string {
	return "unknown entry " + id
}
