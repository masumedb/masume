package format_test

import (
	"strings"
	"testing"
	"time"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query/syntax"
)

func TestTheYesOfAWriteQuestionNamesTheWrite(t *testing.T) {
	for _, held := range []struct {
		statements []string
		wanted     string
	}{
		{[]string{"delete from orders where id = 1"}, "delete"},
		{[]string{"drop table orders"}, "drop"},
		{[]string{"update a set b = 1", "delete from c"}, "run 2 statements"},
	} {
		if label := format.DescribeWriteAnswer(held.statements, syntax.FlavourStandard); label != held.wanted {
			t.Errorf("%q is answered by %q, wanted %q", held.statements, label, held.wanted)
		}
	}
}

func TestTheRunEndNotificationNamesTheProfileAndTheOutcome(t *testing.T) {
	title, body := format.DescribeRunEnd("shop", "orders", 1500*time.Millisecond, false)
	if title != "masume · shop" || body != "orders finished in "+format.FormatDuration(1500*time.Millisecond) {
		t.Errorf("the notification is %q / %q", title, body)
	}
	if _, failed := format.DescribeRunEnd("shop", "orders", time.Second, true); !strings.HasPrefix(failed, "orders failed after ") {
		t.Errorf("the failed run reads %q", failed)
	}
}
