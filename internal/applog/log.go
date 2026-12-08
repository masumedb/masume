// Package applog keeps the recent events of the app in memory: connections, runs, failed
// reads and config problems. It holds no passwords and no result rows.
package applog

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Level is the weight of one entry.
type Level string

// The three levels, the lowest first.
const (
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// Levels lists the levels, the lowest first.
var Levels = []Level{LevelInfo, LevelWarn, LevelError}

// Limit is the most entries the log keeps. A new entry drops the oldest one.
const Limit = 1000

// Entry is one event.
type Entry struct {
	At    time.Time
	Level Level
	Text  string
}

// Log is a bounded list of entries, safe for use from many goroutines.
type Log struct {
	guard   sync.Mutex
	limit   int
	entries []Entry
	// next is the slot the next entry goes to once the list is full.
	next int
}

// New returns an empty log that keeps up to limit entries.
func New(limit int) *Log {
	return &Log{limit: limit}
}

// Add keeps one entry.
func (log *Log) Add(level Level, text string) {
	entry := Entry{At: time.Now(), Level: level, Text: text}
	log.guard.Lock()
	defer log.guard.Unlock()
	if len(log.entries) < log.limit {
		log.entries = append(log.entries, entry)
		return
	}
	log.entries[log.next] = entry
	log.next = (log.next + 1) % log.limit
}

// List returns the entries, the oldest first.
func (log *Log) List() []Entry {
	log.guard.Lock()
	defer log.guard.Unlock()
	listed := make([]Entry, 0, len(log.entries))
	listed = append(listed, log.entries[log.next:]...)
	return append(listed, log.entries[:log.next]...)
}

// Default is the log of the running app.
var Default = New(Limit)

// Info keeps an info entry in the default log.
func Info(format string, parts ...any) { Default.Add(LevelInfo, fmt.Sprintf(format, parts...)) }

// Warn keeps a warn entry in the default log.
func Warn(format string, parts ...any) { Default.Add(LevelWarn, fmt.Sprintf(format, parts...)) }

// Error keeps an error entry in the default log.
func Error(format string, parts ...any) { Default.Add(LevelError, fmt.Sprintf(format, parts...)) }

// rankLevel returns the place of a level in Levels, or 0 for an unknown level.
func rankLevel(level Level) int {
	for at, held := range Levels {
		if held == level {
			return at
		}
	}
	return 0
}

// FilterEntries returns the entries at or above the level that contain the text, without
// regard to case.
func FilterEntries(entries []Entry, lowest Level, text string) []Entry {
	needle := strings.ToLower(strings.TrimSpace(text))
	kept := []Entry{}
	for _, entry := range entries {
		if rankLevel(entry.Level) < rankLevel(lowest) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(entry.Text), needle) {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// FormatEntry returns one entry as a line: the time, the level and the text.
func FormatEntry(entry Entry) string {
	return entry.At.Format("2006-01-02 15:04:05.000") + "  " +
		fmt.Sprintf("%-5s", entry.Level) + "  " + entry.Text
}

// WriteText returns the entries as lines, for a log file.
func WriteText(entries []Entry) string {
	var written strings.Builder
	for _, entry := range entries {
		written.WriteString(FormatEntry(entry))
		written.WriteByte('\n')
	}
	return written.String()
}

// DescribeRun returns the line of a finished statement: the profile, the time it took and the
// row count, or the error.
func DescribeRun(profile string, elapsed time.Duration, rows int64, hasRows bool, problem string) string {
	took := formatElapsed(elapsed)
	if problem != "" {
		return fmt.Sprintf("%s: statement failed after %s: %s", profile, took, problem)
	}
	if !hasRows {
		return fmt.Sprintf("%s: statement ran in %s", profile, took)
	}
	unit := "rows"
	if rows == 1 {
		unit = "row"
	}
	return fmt.Sprintf("%s: statement ran in %s, %d %s", profile, took, rows, unit)
}

// RecordRun keeps the line of a finished statement in the default log, at error level for a
// failed one.
func RecordRun(profile string, elapsed time.Duration, rows int64, hasRows bool, problem string) {
	level := LevelInfo
	if problem != "" {
		level = LevelError
	}
	Default.Add(level, DescribeRun(profile, elapsed, rows, hasRows, problem))
}

func formatElapsed(elapsed time.Duration) string {
	if elapsed < time.Second {
		return fmt.Sprintf("%d ms", elapsed.Milliseconds())
	}
	return elapsed.Round(10 * time.Millisecond).String()
}

var (
	seenGuard    sync.Mutex
	seenProblems = map[string]bool{}
)

// RecordConfigProblems keeps each config problem in the default log once, at warn level.
func RecordConfigProblems(problems []string) {
	seenGuard.Lock()
	defer seenGuard.Unlock()
	for _, problem := range problems {
		if seenProblems[problem] {
			continue
		}
		seenProblems[problem] = true
		Default.Add(LevelWarn, "config: "+problem)
	}
}
