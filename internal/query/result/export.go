package result

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/query"
	"github.com/masumedb/masume/internal/query/build"
)

// ExportFormat is a format an export can write.
type ExportFormat string

// The formats a reader may choose.
const (
	ExportCSV     ExportFormat = "csv"
	ExportJSON    ExportFormat = "json"
	ExportNDJSON  ExportFormat = "ndjson"
	ExportXLSX    ExportFormat = "xlsx"
	ExportParquet ExportFormat = "parquet"
	// ExportMarkdown writes a Markdown table, and ExportInserts an INSERT statement per row.
	ExportMarkdown ExportFormat = "markdown"
	ExportInserts  ExportFormat = "inserts"
)

// ReadExtension returns the file name extension of the format.
func (format ExportFormat) ReadExtension() string {
	switch format {
	case ExportMarkdown:
		return "md"
	case ExportInserts:
		return "sql"
	}
	return string(format)
}

// ExportFormats lists the formats in the order the form steps through them.
var ExportFormats = []ExportFormat{ExportCSV, ExportJSON, ExportNDJSON, ExportXLSX, ExportParquet}

// BuildRecordKeys generates unique record keys with numeric suffixes for duplicate column names.
func BuildRecordKeys(columns []query.ResultColumn) []string {
	used := map[string]bool{}
	keys := make([]string, 0, len(columns))
	for _, column := range columns {
		key := column.Name
		suffix := 1
		for used[key] {
			suffix++
			key = fmt.Sprintf("%s_%d", column.Name, suffix)
		}
		used[key] = true
		keys = append(keys, key)
	}
	return keys
}

// CSVQuoting is the quoting rule: every field, or only the ones that need it.
type CSVQuoting string

// The two quoting rules a reader may choose.
const (
	QuoteAsNeeded CSVQuoting = "as-needed"
	QuoteAlways   CSVQuoting = "always"
)

// CSVQuotings lists the rules in the order the form steps through them.
var CSVQuotings = []CSVQuoting{QuoteAsNeeded, QuoteAlways}

// CSVLineEnding is the line ending a CSV export writes.
type CSVLineEnding string

// The two line endings a reader may choose.
const (
	EndingLf   CSVLineEnding = "lf"
	EndingCrlf CSVLineEnding = "crlf"
)

// CSVLineEndings lists the endings in the order the form steps through them.
var CSVLineEndings = []CSVLineEnding{EndingLf, EndingCrlf}

// CSVOptions is the CSV output configuration.
type CSVOptions struct {
	Delimiter string
	Header    bool
	Quoting   CSVQuoting
	// The CSV record separator.
	LineEnding CSVLineEnding
	// The text for a null. Empty by default, which reads as no value.
	NullText string
	// Whether a value a spreadsheet would run as a formula is escaped.
	SanitizeFormulas bool
}

// DefaultCSVOptions returns the initial export options.
func DefaultCSVOptions() CSVOptions {
	return CSVOptions{
		Delimiter: ",", Header: true, Quoting: QuoteAsNeeded, LineEnding: EndingLf,
		SanitizeFormulas: true,
	}
}

var lineEndings = map[CSVLineEnding]string{EndingLf: "\n", EndingCrlf: "\r\n"}

// formulaStarts are the characters a spreadsheet reads as the start of a formula.
var formulaStarts = []string{"=", "+", "-", "@", "\t", "\r"}

var plainNumber = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// sanitizeFormula prefixes possible spreadsheet formulas with an apostrophe. Plain numbers remain unchanged.
func sanitizeFormula(value string) string {
	if value == "" || plainNumber.MatchString(value) {
		return value
	}
	for _, start := range formulaStarts {
		if strings.HasPrefix(value, start) {
			return "'" + value
		}
	}
	return value
}

var csvSpecial = regexp.MustCompile(`["\n\r]`)

// escapeCSVField quotes a field that holds the delimiter, a quote or a line break.
func escapeCSVField(value string, options CSVOptions) string {
	written := value
	if options.SanitizeFormulas {
		written = sanitizeFormula(value)
	}
	needsQuotes := options.Quoting == QuoteAlways ||
		strings.Contains(written, options.Delimiter) || csvSpecial.MatchString(written)
	if !needsQuotes {
		return written
	}
	return `"` + strings.ReplaceAll(written, `"`, `""`) + `"`
}

func buildCSVHeader(columns []query.ResultColumn, options CSVOptions) string {
	written := make([]string, 0, len(columns))
	for _, column := range columns {
		written = append(written, escapeCSVField(column.Name, options))
	}
	return strings.Join(written, options.Delimiter)
}

func buildCSVRow(row []any, columns []query.ResultColumn, options CSVOptions) string {
	written := make([]string, 0, len(row))
	for index, cell := range row {
		if cell == nil {
			written = append(written, escapeCSVField(options.NullText, options))
			continue
		}
		column := query.ResultColumn{}
		if index < len(columns) {
			column = columns[index]
		}
		written = append(written, escapeCSVField(buildExportText(cell, column), options))
	}
	return strings.Join(written, options.Delimiter)
}

// buildExportText formats a cell for export, using relaxed JSON for valid documents.
func buildExportText(value any, column query.ResultColumn) string {
	if held, isDocument := value.(core.DocumentValue); isDocument {
		if relaxed, isJSON := core.RelaxDocumentJSON(held.Text); isJSON {
			return relaxed
		}
	}
	return FormatColumnText(value, column)
}

// FormatColumnText formats a cell as text. A moment of a zoned column keeps its offset.
func FormatColumnText(value any, column query.ResultColumn) string {
	if held, isTime := value.(time.Time); isTime && column.Zoned {
		return core.FormatZonedTime(held)
	}
	return core.FormatCell(value, column.DataType)
}

// castToJSONValue preserves supported JSON values and formats other values as text.
func castToJSONValue(value any, column query.ResultColumn) any {
	if value == nil {
		return nil
	}
	// Embed valid document and list values as JSON.
	if core.IsDocumentType(column.DataType) || core.IsListValue(value) {
		if embedded, isJSON := embedJSONDocument(value, column); isJSON {
			return embedded
		}
	}
	// JSON has no numeric representation for NaN or infinity.
	if held, isFloat := readFloatValue(value); isFloat {
		if math.IsNaN(held) || math.IsInf(held, 0) {
			return buildExportText(value, column)
		}
	}
	switch value.(type) {
	case string, bool, float32, float64,
		int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		if _, isBytes := value.([]byte); isBytes {
			return buildExportText(value, column)
		}
		return value
	}
	return buildExportText(value, column)
}

// readFloatValue converts float32 and float64 values to float64.
func readFloatValue(value any) (float64, bool) {
	switch held := value.(type) {
	case float32:
		return float64(held), true
	case float64:
		return held, true
	}
	return 0, false
}

// embedJSONDocument returns valid JSON from the formatted value.
func embedJSONDocument(value any, column query.ResultColumn) (json.RawMessage, bool) {
	written := buildExportText(value, column)
	if !json.Valid([]byte(written)) {
		return nil, false
	}
	return json.RawMessage(written), true
}

func buildJSONRecord(row []any, columns []query.ResultColumn, keys []string) map[string]any {
	record := map[string]any{}
	for index, column := range columns {
		key := column.Name
		if index < len(keys) {
			key = keys[index]
		}
		var cell any
		if index < len(row) {
			cell = row[index]
		}
		record[key] = castToJSONValue(cell, column)
	}
	return record
}

// buildTextRecord writes every cell of the row as text, which every encoder takes.
func buildTextRecord(
	row []any, columns []query.ResultColumn, keys []string,
) map[string]string {
	record := map[string]string{}
	for index, column := range columns {
		key := column.Name
		if index < len(keys) {
			key = keys[index]
		}
		var cell any
		if index < len(row) {
			cell = row[index]
		}
		record[key] = buildExportText(cell, column)
	}
	return record
}

// ExportWriter formats export batches.
type ExportWriter interface {
	// Begin writes the first text of the file, built from the columns of the result.
	Begin(columns []query.ResultColumn) string
	WriteRows(rows [][]any, columns []query.ResultColumn) string
	// End writes the last text of the file, which JSON needs and CSV does not.
	End() string
}

type csvWriter struct{ options CSVOptions }

func (writer *csvWriter) Begin(columns []query.ResultColumn) string {
	if !writer.options.Header {
		return ""
	}
	return buildCSVHeader(columns, writer.options) + lineEndings[writer.options.LineEnding]
}

func (writer *csvWriter) WriteRows(rows [][]any, columns []query.ResultColumn) string {
	if len(rows) == 0 {
		return ""
	}
	ending := lineEndings[writer.options.LineEnding]
	written := make([]string, 0, len(rows))
	for _, row := range rows {
		written = append(written, buildCSVRow(row, columns, writer.options))
	}
	return strings.Join(written, ending) + ending
}

func (writer *csvWriter) End() string { return "" }

type jsonWriter struct{ written int }

func (writer *jsonWriter) Begin([]query.ResultColumn) string { return "[\n" }

func (writer *jsonWriter) WriteRows(rows [][]any, columns []query.ResultColumn) string {
	if len(rows) == 0 {
		return ""
	}
	keys := BuildRecordKeys(columns)
	records := make([]string, 0, len(rows))
	for _, row := range rows {
		encoded, err := json.Marshal(buildJSONRecord(row, columns, keys))
		if err != nil {
			// Retry failed records with every cell formatted as text.
			encoded, _ = json.Marshal(buildTextRecord(row, columns, keys))
		}
		records = append(records, "  "+string(encoded))
	}
	separator := ",\n"
	if writer.written == 0 {
		separator = ""
	}
	writer.written += len(records)
	return separator + strings.Join(records, ",\n")
}

func (writer *jsonWriter) End() string {
	if writer.written == 0 {
		return "]\n"
	}
	return "\n]\n"
}

// ndjsonWriter writes one JSON object per line, with no enclosing array.
type ndjsonWriter struct{}

func (ndjsonWriter) Begin([]query.ResultColumn) string { return "" }

func (ndjsonWriter) WriteRows(rows [][]any, columns []query.ResultColumn) string {
	keys := BuildRecordKeys(columns)
	var written strings.Builder
	for _, row := range rows {
		encoded, err := json.Marshal(buildJSONRecord(row, columns, keys))
		if err != nil {
			encoded, _ = json.Marshal(buildTextRecord(row, columns, keys))
		}
		written.Write(encoded)
		written.WriteByte('\n')
	}
	return written.String()
}

func (ndjsonWriter) End() string { return "" }

// CreateExportWriter returns the writer for that format.
func CreateExportWriter(format ExportFormat, csv CSVOptions) ExportWriter {
	switch format {
	case ExportCSV:
		return &csvWriter{options: csv}
	case ExportNDJSON:
		return ndjsonWriter{}
	case ExportMarkdown:
		return markdownWriter{}
	}
	return &jsonWriter{}
}

// markdownWriter writes a Markdown table: the header and its rule, then a line per row.
type markdownWriter struct{}

func (markdownWriter) Begin(columns []query.ResultColumn) string {
	return BuildMarkdown(columns, nil) + "\n"
}

func (markdownWriter) WriteRows(rows [][]any, columns []query.ResultColumn) string {
	if len(rows) == 0 {
		return ""
	}
	lines := strings.Split(BuildMarkdown(columns, rows), "\n")
	return strings.Join(lines[2:], "\n") + "\n"
}

func (markdownWriter) End() string { return "" }

// insertWriter writes an INSERT statement per row into one table.
type insertWriter struct {
	table     query.QualifiedName
	dialect   *query.Dialect
	overrides bool
}

func (insertWriter) Begin([]query.ResultColumn) string { return "" }

func (writer insertWriter) WriteRows(rows [][]any, columns []query.ResultColumn) string {
	return BuildInsertScript(columns, rows, writer.table, writer.dialect, writer.overrides)
}

func (insertWriter) End() string { return "" }

// CreateInsertWriter returns the writer of INSERT statements into a table. overrides carries
// the clause of the dialect that writes a value into a column the server fills itself.
func CreateInsertWriter(table query.QualifiedName, dialect *query.Dialect, overrides bool) ExportWriter {
	return insertWriter{table: table, dialect: dialect, overrides: overrides}
}

// ExportProgressRows is the row interval between progress reports.
const ExportProgressRows = 10_000

var unsafeFilenameCharacters = regexp.MustCompile(`[^\w.-]+`)

// BuildExportFilename builds a filename from the label, timestamp, and format.
func BuildExportFilename(label string, format ExportFormat, stamp string) string {
	safeLabel := strings.Trim(unsafeFilenameCharacters.ReplaceAllString(label, "_"), "_")
	if safeLabel == "" {
		safeLabel = "result"
	}
	return fmt.Sprintf("%s-%s.%s", safeLabel, stamp, format.ReadExtension())
}

// renderSQLLiteral writes a value inside a script. A missing value is written as a null.
func renderSQLLiteral(value any, dataType string, dialect *query.Dialect) string {
	if value == nil {
		return "null"
	}
	return build.RenderLiteral(value, dialect, dataType)
}

var markdownBreak = regexp.MustCompile(`\s*\n\s*`)

// BuildMarkdown formats a table with escaped pipes and spaces in place of newlines.
func BuildMarkdown(columns []query.ResultColumn, rows [][]any) string {
	escapeCell := func(text string) string {
		return markdownBreak.ReplaceAllString(strings.ReplaceAll(text, "|", `\|`), " ")
	}
	header := make([]string, 0, len(columns))
	separator := make([]string, 0, len(columns))
	for _, column := range columns {
		header = append(header, escapeCell(column.Name))
		separator = append(separator, "---")
	}

	lines := []string{
		"| " + strings.Join(header, " | ") + " |",
		"| " + strings.Join(separator, " | ") + " |",
	}
	for _, row := range rows {
		cells := make([]string, 0, len(row))
		for index, value := range row {
			column := query.ResultColumn{}
			if index < len(columns) {
				column = columns[index]
			}
			cells = append(cells, escapeCell(FormatColumnText(value, column)))
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
	}
	return strings.Join(lines, "\n")
}

// BuildInClause builds a list of unique nonnull column values for an IN predicate.
func BuildInClause(
	columns []query.ResultColumn, rows [][]any, columnIndex int, dialect *query.Dialect,
) string {
	dataType := ""
	if columnIndex >= 0 && columnIndex < len(columns) {
		dataType = columns[columnIndex].DataType
	}
	written := []string{}
	seen := map[string]bool{}

	for _, row := range rows {
		if columnIndex < 0 || columnIndex >= len(row) {
			continue
		}
		value := row[columnIndex]
		if value == nil {
			continue
		}
		literal := renderSQLLiteral(value, dataType, dialect)
		if seen[literal] {
			continue
		}
		seen[literal] = true
		written = append(written, literal)
	}
	if len(written) == 0 {
		return ""
	}
	return "(" + strings.Join(written, ", ") + ")"
}

// BuildInsertScript writes the result as INSERT statements, one per row. overrides carries
// the clause of the dialect that writes a value into a column the server fills itself.
func BuildInsertScript(
	columns []query.ResultColumn, rows [][]any, table query.QualifiedName,
	dialect *query.Dialect, overrides bool,
) string {
	if len(rows) == 0 {
		return ""
	}
	target := dialect.BuildQualifiedName(table)
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, dialect.QuoteIdentifier(column.Name))
	}
	override := ""
	if overrides && dialect.InsertOverride != "" {
		override = dialect.InsertOverride + " "
	}

	statements := make([]string, 0, len(rows))
	for _, row := range rows {
		values := make([]string, 0, len(columns))
		for index, column := range columns {
			var cell any
			if index < len(row) {
				cell = row[index]
			}
			values = append(values, renderSQLLiteral(cell, column.DataType, dialect))
		}
		statements = append(statements, fmt.Sprintf("insert into %s (%s) %svalues (%s);",
			target, strings.Join(names, ", "), override, strings.Join(values, ", ")))
	}
	return strings.Join(statements, "\n") + "\n"
}
