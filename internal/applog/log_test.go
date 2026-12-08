package applog_test

import (
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/applog"
)

func TestTheLogKeepsTheNewestEntriesUpToItsLimit(t *testing.T) {
	log := applog.New(3)
	for _, text := range []string{"one", "two", "three", "four", "five"} {
		log.Add(applog.LevelInfo, text)
	}
	listed := log.List()
	texts := []string{}
	for _, entry := range listed {
		texts = append(texts, entry.Text)
	}
	if strings.Join(texts, " ") != "three four five" {
		t.Errorf("the log holds %v", texts)
	}
}

func TestFilterEntriesKeepsTheLevelAndAboveThatHoldTheText(t *testing.T) {
	log := applog.New(10)
	log.Add(applog.LevelInfo, "shop: connected")
	log.Add(applog.LevelWarn, "page read failed: timeout")
	log.Add(applog.LevelError, "shop: statement failed")
	log.Add(applog.LevelError, "mail: connect failed")

	if kept := applog.FilterEntries(log.List(), applog.LevelWarn, ""); len(kept) != 3 {
		t.Errorf("warn and above kept %d entries", len(kept))
	}
	kept := applog.FilterEntries(log.List(), applog.LevelInfo, "SHOP")
	if len(kept) != 2 || kept[1].Text != "shop: statement failed" {
		t.Errorf("the text filter kept %v", kept)
	}
}

func TestDescribeRunNamesTheTimeAndTheRowsOrTheError(t *testing.T) {
	for _, held := range []struct {
		line   string
		wanted string
	}{
		{applog.DescribeRun("shop", 42*time.Millisecond, 1, true, ""), "shop: statement ran in 42 ms, 1 row"},
		{applog.DescribeRun("shop", 2500*time.Millisecond, 12, true, ""), "shop: statement ran in 2.5s, 12 rows"},
		{applog.DescribeRun("shop", 3*time.Millisecond, 0, false, ""), "shop: statement ran in 3 ms"},
		{applog.DescribeRun("shop", 3*time.Millisecond, 0, false, "syntax error"), "shop: statement failed after 3 ms: syntax error"},
	} {
		if held.line != held.wanted {
			t.Errorf("wrote %q, wanted %q", held.line, held.wanted)
		}
	}
}

func TestWriteTextWritesOneLinePerEntry(t *testing.T) {
	log := applog.New(10)
	log.Add(applog.LevelWarn, "config: unknown key")
	text := applog.WriteText(log.List())
	if !strings.HasSuffix(text, "  warn   config: unknown key\n") || strings.Count(text, "\n") != 1 {
		t.Errorf("the text is %q", text)
	}
}
