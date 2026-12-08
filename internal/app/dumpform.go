package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/masumedb/masume/internal/dump"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/present"
	"github.com/masumedb/masume/internal/query/result"
)

// The dump form contains the file and what the dump holds. A restore asks for the file
// alone.

// DumpTransactionProblem is the error of a dump or a restore while a transaction is open.
const DumpTransactionProblem = "commit or roll back the open transaction first"

// RestoreReadOnlyProblem is the error of a restore on a read-only connection.
const RestoreReadOnlyProblem = "this connection is read-only; a dump cannot be restored through it"

// ImportReadOnlyProblem is the error of an import on a read-only connection.
const ImportReadOnlyProblem = "this connection is read-only; data cannot be imported through it"

// BuildDumpFilename returns the file name a dump of the target is offered under.
func BuildDumpFilename(target string, now time.Time) string {
	return result.BuildExportFilename(target, "sql", now.Format("060102150405"))
}

// BuildDumpFields returns the rows of the dump form as it stands now.
func BuildDumpFields(held DumpRequest) []DialogField {
	fields := []DialogField{
		{Key: "path", Label: "file", Value: held.Path},
	}
	if held.Mode == DumpRestore {
		return fields
	}

	contents := make([]string, 0, len(dump.Contents))
	for _, content := range dump.Contents {
		contents = append(contents, string(content))
	}
	return append(fields,
		DialogField{
			Key: "content", Label: "content",
			Value: string(held.Options.Content), Choices: contents,
		},
		DialogField{
			Key: "drop", Label: "drop first",
			Value: DescribeYesOrNo(held.Options.DropsFirst), Choices: YesOrNo,
		},
	)
}

// FindDumpProblem returns why the dump cannot run, and nothing where it can.
func FindDumpProblem(held DumpRequest) string {
	if strings.TrimSpace(held.Path) == "" {
		return "enter a file path"
	}
	return ""
}

// WriteDumpValue writes a typed value or a choice into the field with that key.
func WriteDumpValue(form *TransferForm, key, value string) {
	held := &form.Dump
	switch key {
	case "path":
		held.Path = value
	case "content":
		if content, known := dump.FindContentNamed(value); known {
			held.Options.Content = content
		}
	case "drop":
		held.Options.DropsFirst = value == "yes"
	}
}

// DescribeDumpRun says what a run of the card does.
func DescribeDumpRun(held DumpRequest) string {
	if held.Mode == DumpRestore {
		return "every statement of the file runs on this connection, one at a time"
	}
	return "the tables are read a batch of rows at a time and written as SQL"
}

// DescribeDumpStep describes what Enter does.
func DescribeDumpStep(held DumpRequest) string {
	if held.Running {
		if held.Mode == DumpRestore {
			return "running…"
		}
		return "writing…"
	}
	if held.Mode == DumpRestore {
		return "run the file"
	}
	return "write the dump"
}

// BuildDumpTitle names the card: what it does, and the target of a dump.
func BuildDumpTitle(held DumpRequest) string {
	if held.Mode == DumpRestore {
		if held.Path == "" {
			return " restore "
		}
		return " restore " + present.TruncatePath(filepath.Base(held.Path), 40) + " "
	}
	if held.Target == "" {
		return " dump "
	}
	return " dump " + present.TruncateText(held.Target, 40) + " "
}

// DescribeDumpDetail names the table the dump is reading, and the rows it has written.
func DescribeDumpDetail(held dump.Progress) string {
	written := format.FormatCountOf(held.Rows, "row", "rows")
	if held.Table == "" {
		return written
	}
	return held.Table + " · " + written
}
