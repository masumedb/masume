package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/editor"
	"github.com/masumedb/masume/internal/query/statement"
)

// BuildSchemaKnowledge returns what the local check of a buffer knows of the catalog: the
// tables, and the columns of every relation a statement of the buffer reads.
func (connection *Connection) BuildSchemaKnowledge(text string) editor.SchemaKnowledge {
	// The same columns as the list offers, by name only, which is all the check needs.
	byQualifier := map[string][]string{}
	// Every statement of the buffer is checked, so every relation any of them reads is
	// known here.
	known := connection.FindCompletionColumns(text)
	for qualifier, columns := range known {
		names := make([]string, 0, len(columns))
		for _, column := range columns {
			names = append(names, column.Name)
		}
		byQualifier[qualifier] = names
	}

	return editor.SchemaKnowledge{
		Loaded:       len(connection.Catalog.Tables) > 0,
		SuggestTable: connection.SuggestTableName,
		IsKnownTable: func(reference statement.TableReference) bool {
			_, known := connection.FindCatalogTable(reference.SelectSource)
			return known
		},
		ColumnsByQualifier: byQualifier,
	}
}

// FindLocalDiagnostics returns the faults the scanner finds in the buffer of a tab.
func (connection *Connection) FindLocalDiagnostics(tab *Tab) []editor.Diagnostic {
	if !tab.EditsStatements() {
		return nil
	}
	return connection.Session.Language().FindLocalDiagnostics(
		tab.Editor.Text, connection.BuildSchemaKnowledge(tab.Editor.Text))
}

// ChooseDiagnostics returns the faults of the buffer: the ones the scanner found, and the
// ones the server named where the scan found none.
func (tab *Tab) ChooseDiagnostics(local []editor.Diagnostic) []editor.Diagnostic {
	if !tab.EditsStatements() {
		return nil
	}
	if len(local) > 0 {
		return local
	}
	if tab.Served.SQL == tab.Editor.Text {
		return tab.Served.Found
	}
	return nil
}

// KeepServedDiagnostics keeps the faults the server found in the buffer it was given. The
// keys that step through the faults and the row that reports one read them in the order
// they stand in the statement.
func (tab *Tab) KeepServedDiagnostics(sql string, found []editor.Diagnostic) {
	sorted := slices.Clone(found)
	slices.SortStableFunc(sorted, func(left, right editor.Diagnostic) int {
		return left.Start - right.Start
	})
	tab.Served = ServedDiagnostics{SQL: sql, Found: sorted}
}

// FindShownFault returns the fault the pane reports: the one on the line of the caret, or
// the first one.
func FindShownFault(
	faults []editor.Diagnostic, text string, caretLine int,
) (editor.Diagnostic, bool) {
	if len(faults) == 0 {
		return editor.Diagnostic{}, false
	}
	for _, fault := range faults {
		if editor.ResolvePosition(text, fault.Start).Line-1 == caretLine {
			return fault, true
		}
	}
	return faults[0], true
}

// DescribeFault returns where a fault stands and what it says, in one line.
func DescribeFault(text string, fault editor.Diagnostic) string {
	at := editor.ResolvePosition(text, fault.Start)
	return strconv.Itoa(at.Line) + ":" + strconv.Itoa(at.Column) + "  " +
		strings.ReplaceAll(fault.Message, "\n", " ")
}

// DescribeFaultPlace returns the place of the shown fault among the faults, such as 2/3, and
// nothing for a single fault.
func DescribeFaultPlace(faults []editor.Diagnostic, shown editor.Diagnostic) string {
	if len(faults) < 2 {
		return ""
	}
	place := 1
	for index, fault := range faults {
		if fault == shown {
			place = index + 1
			break
		}
	}
	return strconv.Itoa(place) + "/" + strconv.Itoa(len(faults))
}

// StepProblem moves the caret to the fault after the one it stands on, wrapping at the end,
// and returns the message of the step.
func (tab *Tab) StepProblem(faults []editor.Diagnostic) string {
	if len(faults) == 0 {
		return "no errors"
	}
	at := 0
	for index, fault := range faults {
		if fault.Start > tab.Editor.Caret {
			at = index
			break
		}
	}
	// The caret is put where the fault begins rather than over the whole of it, because a
	// fault the server reports can run to the end of the statement.
	tab.Editor.PlaceCaret(faults[at].Start, false)
	return strconv.Itoa(at+1) + " of " + format.FormatCountOf(int64(len(faults)), "error", "errors")
}

// ClaimNamedTables returns the relations the buffer names whose columns are not read yet,
// and marks them as read now, so a second call does not return them again.
func (connection *Connection) ClaimNamedTables(text string) []db.TableRef {
	if connection.Catalog.Details == nil {
		connection.Catalog.Details = map[string]present.TableDetailState{}
	}
	claimed := []db.TableRef{}
	for _, reference := range statement.FindTableReferences(text, connection.Session.Dialect().Syntax) {
		table, found := connection.FindCatalogTable(reference.SelectSource)
		if !found {
			continue
		}
		tableID := present.BuildTableID(table)
		if _, read := connection.Catalog.Details[tableID]; read {
			continue
		}
		connection.Catalog.Details[tableID] = present.TableDetailState{Kind: present.DetailLoading}
		claimed = append(claimed, table)
	}
	return claimed
}

// KeepTableDetail keeps the columns and the keys of one relation, or the problem of the
// read. After a read that succeeded, every tab with an edit target of that relation sets its
// edit target again.
func (connection *Connection) KeepTableDetail(tableID string, detail db.TableDetail, problem string) {
	if connection.Catalog.Details == nil {
		connection.Catalog.Details = map[string]present.TableDetailState{}
	}
	if problem != "" {
		connection.Catalog.Details[tableID] = present.TableDetailState{Kind: present.DetailFailed, Message: problem}
		return
	}
	connection.Catalog.Details[tableID] = present.TableDetailState{Kind: present.DetailReady, Detail: detail}
	for _, tab := range connection.Tabs {
		if tab.Target.Table.Name != "" && present.BuildTableID(tab.Target.Table) == tableID {
			tab.Target = connection.ResolveEditTarget(tab)
		}
	}
}
