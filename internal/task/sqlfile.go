package task

import (
	"os"
	"path/filepath"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
)

// ReadSQLFile returns the text of one SQL file, or why it cannot be read.
func ReadSQLFile(path string) (string, string) {
	text, err := os.ReadFile(core.ExpandHomePath(path))
	if err != nil {
		return "", "cannot read the file: " + db.DescribeError(err)
	}
	return string(text), ""
}

// WriteSQLFile writes one SQL file, and returns why it cannot be written.
func WriteSQLFile(path, text string) string {
	path = core.ExpandHomePath(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "cannot write the file: " + db.DescribeError(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "cannot write the file: " + db.DescribeError(err)
	}
	return ""
}
