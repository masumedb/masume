package task

import "testing"

func TestParseTransactionStepReadsTheThreeSteps(t *testing.T) {
	for _, written := range []string{"begin", "commit", "rollback"} {
		if step, found := ParseTransactionStep(written); !found || string(step) != written {
			t.Errorf("ParseTransactionStep(%q) is %q, %v", written, step, found)
		}
	}
	for _, written := range []string{"", "Begin", "savepoint"} {
		if step, found := ParseTransactionStep(written); found {
			t.Errorf("ParseTransactionStep(%q) is %q, wanted no step", written, step)
		}
	}
}
