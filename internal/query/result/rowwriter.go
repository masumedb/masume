package result

import (
	"io"

	"github.com/masumedb/masume/internal/query"
)

// Shared streaming result output for interactive and headless clients.

// RowWriter writes the rows of one result to a stream.
type RowWriter interface {
	// WriteRows writes one batch. The columns are the same for every batch of a result.
	WriteRows(rows [][]any, columns []query.ResultColumn) error
	// Close completes output, including an empty JSON array or an optional CSV header for empty results.
	Close(columns []query.ResultColumn) error
}

// CreateRowWriter returns the writer of that format.
func CreateRowWriter(format ExportFormat, csv CSVOptions, out io.Writer) RowWriter {
	switch format {
	case ExportXLSX:
		return newXlsxRowWriter(out)
	case ExportParquet:
		return newParquetRowWriter(out)
	}
	return &textRowWriter{out: out, writer: CreateExportWriter(format, csv)}
}

// CreateTextRowWriter returns the row writer of a format that an ExportWriter builds as text.
func CreateTextRowWriter(writer ExportWriter, out io.Writer) RowWriter {
	return &textRowWriter{out: out, writer: writer}
}

// textRowWriter writes a format that is built as text.
type textRowWriter struct {
	out    io.Writer
	writer ExportWriter
	began  bool
}

func (writer *textRowWriter) begin(columns []query.ResultColumn) error {
	if writer.began {
		return nil
	}
	writer.began = true
	_, err := io.WriteString(writer.out, writer.writer.Begin(columns))
	return err
}

func (writer *textRowWriter) WriteRows(rows [][]any, columns []query.ResultColumn) error {
	if err := writer.begin(columns); err != nil {
		return err
	}
	_, err := io.WriteString(writer.out, writer.writer.WriteRows(rows, columns))
	return err
}

func (writer *textRowWriter) Close(columns []query.ResultColumn) error {
	if err := writer.begin(columns); err != nil {
		return err
	}
	_, err := io.WriteString(writer.out, writer.writer.End())
	return err
}
