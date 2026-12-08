package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/load"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query"
)

// The import form contains file options and column mappings.

// SkipColumn is what a mapping shows for a column of the file the import leaves out.
const SkipColumn = "(skip)"

// MappingKeyPrefix marks a row of the form that maps one column of the file. The name of
// the column follows it.
const MappingKeyPrefix = "map:"

// ImportUnavailable is the message of an import on a server that takes no file.
const ImportUnavailable = "file import is not available for this server"

// ListImportExtensions returns the extensions of a file the import reads.
func ListImportExtensions(documents bool) []string {
	if documents {
		return load.ListDocumentExtensions()
	}
	return load.ListFileExtensions()
}

// ListTargetNames returns the names a mapping steps through. A column the server fills
// itself is left out.
func ListTargetNames(target []load.TargetColumn) []string {
	names := make([]string, 0, len(target))
	for _, column := range target {
		if column.Generated {
			continue
		}
		names = append(names, column.Name)
	}
	return names
}

// BuildImportFields returns the rows of the import form as it stands now.
func BuildImportFields(form TransferForm) []DialogField {
	held := form.Import
	options := held.Plan.Options

	formats := make([]string, 0, len(load.FileFormats))
	for _, format := range load.FileFormats {
		formats = append(formats, string(format))
	}

	if held.Documents {
		return []DialogField{
			{Key: "path", Label: "file", Value: held.Plan.Path},
			{Key: "table", Label: "collection", Value: held.Plan.Table.Name},
		}
	}
	fields := []DialogField{
		{Key: "path", Label: "file", Value: held.Plan.Path},
		{Key: "table", Label: "table", Value: DescribeImportTable(held)},
		{Key: "format", Label: "format", Value: string(options.Format), Choices: formats},
	}
	if options.Format == load.FileCSV {
		fields = append(fields,
			DialogField{Key: "delimiter", Label: "delimiter", Value: options.Delimiter},
			DialogField{
				Key: "header", Label: "header",
				Value: DescribeYesOrNo(options.HasHeader), Choices: YesOrNo,
			},
			DialogField{Key: "null-text", Label: "null as", Value: options.NullText},
		)
	}
	return append(fields, buildMappingFields(held)...)
}

// buildMappingFields returns one row per column of the file, which steps through the
// columns of the table.
func buildMappingFields(held ImportRequest) []DialogField {
	if held.Stage == ImportFile {
		return nil
	}

	choices := append([]string{SkipColumn}, held.TargetNames...)
	fields := make([]DialogField, 0, len(held.Plan.Mappings))
	for at, mapping := range held.Plan.Mappings {
		value := SkipColumn
		if mapping.Target != "" {
			value = mapping.Target
		}
		fields = append(fields, DialogField{
			Key:   MappingKeyPrefix + mapping.Source,
			Label: describeSourceColumn(held.Plan.Sample.Columns[at]),
			Value: value, Choices: choices,
		})
	}
	return fields
}

// describeSourceColumn names one column of the file and what it holds. The arrow points at
// the column of the table the row writes into, which the value beside it names.
func describeSourceColumn(column load.SourceColumn) string {
	return column.Name + " " + string(column.Kind) + " →"
}

// DescribeImportTable returns the table the rows are written into.
func DescribeImportTable(held ImportRequest) string {
	return held.Plan.Table.Schema + "." + held.Plan.Table.Name
}

// FindImportProblem returns why the import cannot go on, and nothing where it can.
func FindImportProblem(form TransferForm, dialect *query.Dialect) string {
	held := form.Import
	if strings.TrimSpace(held.Plan.Path) == "" {
		return "enter a file path"
	}
	if held.Documents {
		if strings.TrimSpace(held.Plan.Table.Name) == "" {
			return "enter a collection name"
		}
		return ""
	}
	options := held.Plan.Options
	if options.Format == load.FileCSV && len([]rune(options.Delimiter)) != 1 {
		return "the delimiter must be one character"
	}
	if held.Stage == ImportFile {
		return ""
	}
	return held.Plan.FindPlanProblem(dialect)
}

// WriteImportValue writes what was typed into the field with that key.
func WriteImportValue(form *TransferForm, key, written string) {
	held := &form.Import
	switch key {
	case "path":
		held.Plan.Path = written
	case "table":
		if held.Documents {
			held.Plan.Table.Name = strings.TrimSpace(written)
			return
		}
		writeImportTable(held, written)
	case "delimiter":
		held.Plan.Options.Delimiter = written
		held.DelimiterChosen = true
	case "null-text":
		held.Plan.Options.NullText = written
	}
}

// writeImportTable writes the table the rows go into. A name with a dot in it names its
// schema as well, and a name without one keeps the schema the form opened with.
func writeImportTable(held *ImportRequest, written string) {
	name := strings.TrimSpace(written)
	if schema, table, found := strings.Cut(name, "."); found {
		held.Plan.Table.Schema = strings.TrimSpace(schema)
		held.Plan.Table.Name = strings.TrimSpace(table)
		return
	}
	held.Plan.Table.Name = name
}

// ChooseImportValue sets the field with that key to one of its choices.
func ChooseImportValue(form *TransferForm, key, value string) {
	held := &form.Import
	if source, found := strings.CutPrefix(key, MappingKeyPrefix); found {
		target := value
		if value == SkipColumn {
			target = ""
		}
		held.Plan.MapColumn(source, target)
		return
	}
	switch key {
	case "format":
		if format, known := load.FindFormatNamed(value); known {
			held.Plan.Options.Format = format
		}
		held.FormatChosen = true
		held.Stage = ImportFile
	case "header":
		held.Plan.Options.HasHeader = value == "yes"
		held.Stage = ImportFile
	}
}

// PickImportFile takes the file the user picked into the form. A collection with no name
// takes the name of the file.
func PickImportFile(form *TransferForm, path string) {
	held := &form.Import
	held.Plan.Path = path
	held.Stage = ImportFile
	form.Problem = ""
	ApplyImportPath(form)
	if held.Documents && held.Plan.Table.Name == "" {
		held.Plan.Table.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
}

// KeepImportSample keeps what a read of the file found, so the form can map its columns.
func KeepImportSample(form *TransferForm, sample load.Sample, target []load.TargetColumn) {
	form.Problem = ""
	held := &form.Import
	held.TargetNames = ListTargetNames(target)
	held.Plan = load.BuildPlan(held.Plan.Path, held.Plan.Options, sample,
		held.Plan.Table, target)
	held.Stage = ImportMapping
}

// KeepImportCheck keeps what the dry run found and shows the review.
func KeepImportCheck(form *TransferForm, report load.CheckReport, statements []string) {
	form.Problem = ""
	form.Import.Report = report
	form.Import.Statements = statements
	form.Import.Stage = ImportReview
}

// LeaveImportReview takes the review back to the form.
func LeaveImportReview(form *TransferForm) bool {
	held := &form.Import
	if form.Kind != TransferImport || held.Stage != ImportReview {
		return false
	}
	held.Stage = ImportMapping
	if held.Documents {
		held.Stage = ImportFile
	}
	held.Statements = nil
	form.Problem = ""
	return true
}

// ApplyImportPath sets the format and the delimiter from the name of the file. A format the
// user chose themselves is kept.
func ApplyImportPath(form *TransferForm) {
	held := &form.Import
	if held.Documents {
		return
	}
	options := load.BuildReadOptions(held.Plan.Path)
	if !held.FormatChosen {
		held.Plan.Options.Format = options.Format
	}
	if !held.DelimiterChosen {
		held.Plan.Options.Delimiter = options.Delimiter
	}
}

// DescribeImportSummary returns what the import would do, in one line, for the review.
func DescribeImportSummary(held ImportRequest) string {
	if held.Documents {
		return format.FormatCount(int64(held.Report.Rows-held.Report.Refused)) + " of " +
			DescribeImportCount(held, held.Report.Rows) + " into " + held.Plan.Table.Name
	}
	mapped := len(held.Plan.ListMappedColumns())
	written := format.FormatCount(int64(held.Report.Rows - held.Report.Refused))
	return written + " of " +
		format.FormatCountOf(int64(held.Report.Rows), "row", "rows") +
		" into " + held.Plan.Table.Name + ", " +
		format.FormatCountOf(int64(mapped), "column", "columns")
}

// DescribeImportCount returns a count of the rows, or of the documents, of the file.
func DescribeImportCount(held ImportRequest, count int) string {
	if held.Documents {
		return format.FormatCountOf(int64(count), "document", "documents")
	}
	return format.FormatRowCount(int64(count))
}

// DescribeImportAdvance describes the next stage of the form.
func DescribeImportAdvance(held ImportRequest) string {
	if held.Running {
		return "reading…"
	}
	if held.Stage == ImportFile && !held.Documents {
		return "read the file"
	}
	return "review"
}

// BuildImportTitle names the card: the file being read, and the rows it holds once they
// have been counted.
func BuildImportTitle(held ImportRequest) string {
	relation := "table"
	if held.Documents {
		relation = "collection"
	}
	if held.Plan.Path == "" {
		if held.Plan.CreatesTable {
			return " import into a new " + relation + " in " + held.Plan.Table.Schema + " "
		}
		return " import into " + DescribeImportTable(held) + " "
	}
	title := " import " + present.TruncatePath(filepath.Base(held.Plan.Path), 40)
	if held.Plan.CreatesTable {
		title += " · new " + relation
	}
	if held.Report.Rows > 0 {
		title += " · " + DescribeImportCount(held, held.Report.Rows)
	} else if len(held.Plan.Sample.Rows) > 0 && held.Plan.Sample.More {
		title += " · " + strconv.Itoa(len(held.Plan.Sample.Rows)) + "+ rows"
	}
	return title + " "
}

// DescribeRowProblem returns one refused row as the review lists it.
func DescribeRowProblem(problem load.RowProblem) string {
	if problem.Column == "" {
		return problem.Reason
	}
	return problem.Column + ": " + problem.Reason
}

// DescribeImportRun describes what running the import writes.
func DescribeImportRun(held ImportRequest) string {
	if held.Running {
		return "writing…"
	}
	return "write " + DescribeImportCount(held, held.Report.Rows-held.Report.Refused)
}
