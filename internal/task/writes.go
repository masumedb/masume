package task

import (
	"context"
	"time"

	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/writeplan"
)

// The write-plan dialog and saved undo data.

// planReadTimeout is the total read timeout for one write plan.
const planReadTimeout = 10 * time.Second

// BuildWritePlan measures what one write changes, and returns false where the write could
// not be measured.
func BuildWritePlan(session writeplan.Source, request writeplan.Request) (writeplan.Plan, bool) {
	ctx, stop := context.WithTimeout(context.Background(), planReadTimeout)
	defer stop()
	return writeplan.Build(ctx, session, request)
}

// StagedPlanBuilt returns the plans of the staged changes of one tab. Measured is false
// where one change could not be measured.
type StagedPlanBuilt struct {
	ConnectionID int
	TabID        int
	Changes      []db.Change
	Plans        []writeplan.Plan
	Measured     bool
}

// BuildStagedPlans measures what each staged change of a tab changes.
func BuildStagedPlans(
	connectionID, tabID int, changes []db.Change,
	session writeplan.Source, request writeplan.Request,
) StagedPlanBuilt {
	ctx, stop := context.WithTimeout(context.Background(), planReadTimeout)
	defer stop()

	answered := StagedPlanBuilt{
		ConnectionID: connectionID, TabID: tabID, Changes: changes,
	}
	for _, change := range changes {
		written, inlined := statement.InlineBoundParameters(
			change.Display, change.Params, session.Dialect())
		if !inlined {
			return answered
		}
		request.SQL = written
		plan, measured := writeplan.Build(ctx, session, request)
		if !measured {
			return answered
		}
		answered.Plans = append(answered.Plans, plan)
	}
	answered.Measured = true
	return answered
}

// UndoWritten returns an attempt at undoing a write.
type UndoWritten struct {
	ConnectionID int
	Table        db.TableRef
	Rows         int
	Problem      string
}

// ApplyUndo runs the undo of a write, all of it or none.
func ApplyUndo(
	ctx context.Context, connectionID int, session db.Session, autocommit bool,
	undo writeplan.Undo,
) UndoWritten {
	answered := UndoWritten{
		ConnectionID: connectionID, Table: undo.Table, Rows: undo.Rows,
	}
	err := BeginManualTransaction(ctx, session, autocommit, "")
	if err == nil {
		err = session.ApplyChanges(ctx, undo.Changes)
	}
	if err != nil {
		answered.Problem = DescribeRunError(ctx, err)
	}
	return answered
}
