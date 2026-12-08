package app

import "slices"

// SchemaCompare is the source schema of the connection of the tab, and the target schema of
// a connection. An empty TargetProfile is the connection of the tab.
type SchemaCompare struct {
	SourceSchema  string `json:"sourceSchema"`
	TargetProfile string `json:"targetProfile"`
	TargetSchema  string `json:"targetSchema"`
}

// DescribeTitle returns the two schemas, such as `public → prod.public`.
func (compare SchemaCompare) DescribeTitle() string {
	target := compare.TargetSchema
	if compare.TargetProfile != "" {
		target = compare.TargetProfile + "." + target
	}
	return compare.SourceSchema + " → " + target
}

// DescribeTarget returns the label and the detail of the target of a compare: the schema of
// this connection, or the profile of another connection and its schema.
func (compare SchemaCompare) DescribeTarget() (string, string) {
	if compare.TargetProfile != "" {
		return compare.TargetProfile, "schema " + compare.TargetSchema
	}
	return compare.TargetSchema, "this connection"
}

// NewCompareTab returns a tab that shows the differences between two schemas.
func NewCompareTab(id int, compare SchemaCompare) *Tab {
	tab := newTab(id, TabCompare, "")
	tab.Compare = &compare
	tab.View = ViewDiff
	return tab
}

// OpenCompare opens a compare tab, or shows the one that compares the same schemas.
func (connection *Connection) OpenCompare(compare SchemaCompare) *Tab {
	for at, tab := range connection.Tabs {
		if tab.Kind == TabCompare && tab.Compare != nil && *tab.Compare == compare {
			connection.ActiveIndex = at
			return tab
		}
	}
	connection.nextTabID++
	return connection.showTab(NewCompareTab(connection.nextTabID, compare))
}

// compareTargetRoom is the most targets the compare card offers, one per letter.
const compareTargetRoom = 26

// CompareSide is an open connection as a target of a schema compare: its profile, its default
// schema and its schemas.
type CompareSide struct {
	Profile       string
	DefaultSchema string
	Schemas       []string
}

// DescribeCompareSide returns the connection as a target of a schema compare.
func (connection *Connection) DescribeCompareSide() CompareSide {
	return CompareSide{
		Profile: connection.Profile().Name, DefaultSchema: connection.Session.Describe().DefaultSchema,
		Schemas: connection.Catalog.Schemas,
	}
}

// ListCompareTargets returns the other schemas of the connection, then each other open
// connection with the schema of the same name, or its default schema.
func (connection *Connection) ListCompareTargets(source string, others []CompareSide) []SchemaCompare {
	targets := []SchemaCompare{}
	for _, schema := range connection.Catalog.Schemas {
		if schema != source {
			targets = append(targets, SchemaCompare{SourceSchema: source, TargetSchema: schema})
		}
	}
	for _, other := range others {
		schema := other.DefaultSchema
		if slices.Contains(other.Schemas, source) {
			schema = source
		}
		targets = append(targets, SchemaCompare{
			SourceSchema: source, TargetProfile: other.Profile, TargetSchema: schema,
		})
	}
	return targets[:min(len(targets), compareTargetRoom)]
}

// DescribeCompareLegend returns the legend of the marks of the compare view.
func DescribeCompareLegend(source string) string {
	return "+ is only in the target, - only in " + source + ", ~ in both and different."
}
