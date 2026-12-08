package results

import (
	"slices"
	"strings"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
)

// documentTreeLimit is the most tree rows one read returns.
const documentTreeLimit = 5000

// FieldView is one result column of the fields view, with the nullability and the keys of
// the table column of the same name in a relation the statement reads.
type FieldView struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Source     string `json:"source"`
	Nullable   string `json:"nullable"`
	PrimaryKey bool   `json:"primaryKey"`
	ForeignKey string `json:"foreignKey"`
}

// DocumentNodeView is one row of the document tree.
type DocumentNodeView struct {
	Path   string `json:"path"`
	Depth  int    `json:"depth"`
	Key    string `json:"key"`
	Value  string `json:"value"`
	Type   string `json:"type"`
	Opens  bool   `json:"opens"`
	Open   bool   `json:"open"`
	Row    int    `json:"row"`
	Guides []bool `json:"guides"`
	Last   bool   `json:"last"`
}

// DocumentTreeView is the document tree of the result on show. Offers is true where the
// result holds a value the tree opens.
type DocumentTreeView struct {
	Offers bool               `json:"offers"`
	Count  int                `json:"count"`
	Nodes  []DocumentNodeView `json:"nodes"`
}

// NodeCopyView is the text of a copy of a row of the document tree, its notice, or the
// reason there is nothing to copy.
type NodeCopyView struct {
	Text    string `json:"text"`
	Notice  string `json:"notice"`
	Problem string `json:"problem"`
}

// ReadFields returns the columns of the result on show for the fields view.
func (service *Service) ReadFields(connectionID, tabID int) []FieldView {
	fields := []FieldView{}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return fields
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	defer connection.Unlock()
	rows := tab.ReadGridRows(zone)
	for _, field := range connection.DescribeResultFields(tab, rows.Columns) {
		fields = append(fields, FieldView{
			Name: field.Name, Type: field.Type, Source: field.Source, Nullable: field.Nullable,
			PrimaryKey: field.PrimaryKey, ForeignKey: field.ForeignKey,
		})
	}
	return fields
}

// readDocumentTree returns the rows of the result on show and their document tree with the
// open nodes.
func (service *Service) readDocumentTree(connectionID, tabID int, opened []string) (app.GridRows, present.DocumentTree, bool) {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.GridRows{}, present.DocumentTree{}, false
	}
	zone := service.workspace.FindTimeZone()
	connection.Lock()
	rows := tab.ReadGridRows(zone)
	rows.Columns = slices.Clone(rows.Columns)
	rows.Values = slices.Clone(rows.Values)
	rows.Indexes = slices.Clone(rows.Indexes)
	connection.Unlock()
	held := map[string]bool{}
	for _, path := range opened {
		held[path] = true
	}
	tree := present.BuildDocumentTree(present.DocumentTreeInput{
		Columns: rows.Columns, Rows: rows.Values, RowIndexes: rows.Indexes, Opened: held,
	})
	return rows, tree, true
}

// ReadDocumentTree returns the rows of the document tree of the result on show with the open
// nodes.
func (service *Service) ReadDocumentTree(connectionID, tabID int, opened []string) DocumentTreeView {
	view := DocumentTreeView{Nodes: []DocumentNodeView{}}
	rows, tree, found := service.readDocumentTree(connectionID, tabID, opened)
	if !found {
		return view
	}
	view.Offers = present.HasDocumentColumn(rows.Columns, rows.Values)
	if !view.Offers {
		return view
	}
	view.Count = tree.CountRows()
	for _, node := range tree.ReadWindow(0, min(view.Count, documentTreeLimit)) {
		view.Nodes = append(view.Nodes, DocumentNodeView{
			Path: node.Path, Depth: node.Depth, Key: node.Key, Value: node.Value, Type: node.Type,
			Opens: node.Opens, Open: node.Open, Row: node.ResultRow, Guides: node.Guides, Last: node.Last,
		})
	}
	return view
}

// CopyDocumentNode returns the value of a row of the document tree, or its field path.
func (service *Service) CopyDocumentNode(connectionID, tabID int, opened []string, at int, path bool) NodeCopyView {
	rows, tree, found := service.readDocumentTree(connectionID, tabID, opened)
	nodes := tree.ReadWindow(at, 1)
	if !found || len(nodes) == 0 {
		return NodeCopyView{Problem: format.NoTreeRow}
	}
	node := nodes[0]
	if path {
		keys := present.ReadDocumentPathKeys(node.Path)
		if len(keys) == 0 {
			return NodeCopyView{Problem: format.NothingToCopy}
		}
		return NodeCopyView{Text: strings.Join(keys, "."), Notice: format.FieldNameCopied}
	}
	if node.RowIndex < 0 || node.RowIndex >= len(rows.Values) {
		return NodeCopyView{Problem: format.NothingToCopy}
	}
	written, held := present.ReadDocumentNodeText(rows.Columns, rows.Values[node.RowIndex], node)
	if !held {
		return NodeCopyView{Problem: format.NothingToCopy}
	}
	return NodeCopyView{Text: written, Notice: format.ValueCopied}
}

// PinResult keeps the result on show of a tab to compare other results with.
func (service *Service) PinResult(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	defer connection.Unlock()
	notice := service.workspace.PinResult(tab)
	return app.Outcome{Notice: notice, Done: notice != ""}
}

// CompareResult shows the compare view of a tab with the pinned result.
func (service *Service) CompareResult(connectionID, tabID int) app.Outcome {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.Outcome{}
	}
	connection.Lock()
	notice, shown := service.workspace.CompareWithPinned(tab)
	connection.Unlock()
	if shown {
		service.workspace.PublishTabChanged(connectionID, tabID)
	}
	return app.Outcome{Notice: notice, Done: shown}
}

// ReadCompare returns the result on show of a tab against the pinned result.
func (service *Service) ReadCompare(connectionID, tabID int) app.RowDiffView {
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return app.RowDiffView{Reason: format.PinResultFirst}
	}
	connection.Lock()
	defer connection.Unlock()
	return service.workspace.BuildRowDiff(tab)
}
