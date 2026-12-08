package chatrun

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/masumedb/masume/internal/agent"
	"github.com/masumedb/masume/internal/ai"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/mcp"
	"github.com/masumedb/masume/internal/query/language"
	"github.com/masumedb/masume/internal/query/statement"
	"github.com/masumedb/masume/internal/task"
	"github.com/masumedb/masume/internal/writeplan"
)

// BuildRequest writes the request for the model: the prompt of this connection, and the turns
// of the conversation so far.
func BuildRequest(
	session db.SessionInfo, profile cfg.Profile, tables []db.TableRef,
	messages []ai.Message, tools []mcp.Tool,
) ai.Request {
	return ai.Request{
		System: ai.BuildChatSystemPrompt(ai.ChatPromptSource{
			DialectName:   string(profile.Engine),
			Language:      readStatementLanguage(session),
			DefaultSchema: session.Describe().DefaultSchema,
			Tables:        tables,
			Instructions:  profile.AiInstructions,
		}),
		Messages: messages,
		Tools:    buildToolSchemas(tools),
	}
}

// readStatementLanguage returns what a statement of this connection is written in, which
// the chat is told before anything else.
func readStatementLanguage(session db.SessionInfo) ai.StatementLanguage {
	dialect := session.Dialect()
	return ai.StatementLanguage{
		Name: dialect.StatementLanguage, FenceTag: dialect.FenceTag,
		Example: dialect.StatementExample,
	}
}

// Connection is what the tools of one chat run reach. Tables is read once, so the goroutine
// of the run touches nothing the screen writes.
type Connection struct {
	Session          db.Session
	Autocommit       bool
	Tables           []db.TableRef
	Profile          cfg.Profile
	Log              *hist.Store
	StatementTimeout time.Duration
}

// BuildToolDeps returns what the tools of the chat reach.
func BuildToolDeps(
	ctx context.Context, connection Connection, run int, events chan Event,
) agent.ToolDeps {
	session := connection.Session
	autocommit := connection.Autocommit
	tables := append([]db.TableRef{}, connection.Tables...)
	profileName := connection.Profile.Name
	log := connection.Log
	// The undo of the write the user allowed, carried from the question to the report of
	// the run. The tools of one reply run one after the other, so one is enough.
	held := &heldChatUndo{}

	return agent.ToolDeps{
		Session:      session,
		Tables:       func() []db.TableRef { return tables },
		WritePlanOff: connection.Profile.WritePlan == cfg.PlanOff,
		MarkTableDescribed: func(table db.TableRef, detail db.TableDetail) {
			sendChatEvent(ctx, events, Event{
				Run: run, Kind: TableRead, Table: table, Detail: detail,
			})
		},
		Runner: agent.StatementRunner{
			// A chat returns with figures, not with a page of rows.
			RowLimit: connection.Profile.PageSize,
			AskToRun: func(
				ctx context.Context, purpose agent.RunPurpose,
				risk statement.WriteRisk, statements []string,
			) agent.RunPermission {
				// A plan runs nothing, so the panel asks no question for one.
				if purpose == agent.PurposePlan {
					return agent.RunPermission{}
				}
				return askChatToRun(ctx, chatQuestion{
					run: run, events: events, profile: connection.Profile,
					session: session, tables: tables, held: held,
				}, risk, statements)
			},
			// The panel asks the user itself, so a plan of the chat carries no token.
			MeasureWrite: func(
				ctx context.Context, sql string,
			) (agent.MeasuredWrite, bool) {
				return measureChatWrite(ctx, chatQuestion{
					profile: connection.Profile, session: session, tables: tables,
				}, sql)
			},
			// The statement gets a limit, because the panel holds the keyboard while it runs.
			RunStatement: func(
				ctx context.Context, sql string, rowLimit int,
			) (agent.StatementAnswer, error) {
				if err := task.BeginManualTransaction(ctx, session, autocommit, sql); err != nil {
					return agent.StatementAnswer{}, err
				}
				run := func(running context.Context) (db.QueryResult, error) {
					return agent.RunStatementWithin(
						running, session, connection.StatementTimeout,
						func(limited context.Context) (db.QueryResult, error) {
							return session.RunQuery(limited, sql, rowLimit, nil)
						})
				}
				// The server refuses a write inside the unit. A routine the
				// statement calls writes nothing there.
				if session.Language().ResolveWriteRisk(sql) == statement.RiskNone {
					result, err := db.RunGuardedRead(ctx, session, sql, run)
					return agent.StatementAnswer{Result: result}, err
				}
				return runChatWrite(ctx, session, held, run)
			},
			ReportRun: func(report agent.StatementReport) {
				if kept := held.takeKept(); kept.IsHeld() {
					sendChatEvent(ctx, events, Event{
						Run: run, Kind: UndoKept,
						Text: report.SQL, Undo: kept,
					})
				}
				held.clear()
				err := log.Record(hist.HistoryEntry{
					ProfileName: profileName, SQL: report.SQL, RanAt: report.RanAt,
					Elapsed: report.Elapsed, RowCount: report.RowCount,
					HasRowCount: report.HasRowCount, ErrorMessage: report.ErrorMessage,
				})
				if err != nil {
					sendChatEvent(ctx, events, Event{
						Run: run, Kind: HistoryFailed, Problem: err.Error(),
					})
				}
			},
		},
	}
}

// heldChatUndo carries the undo of a write from the question the user answered, through the
// run that reads it, to the report of that run. Protected by mu for concurrent HTTP tool calls.
type heldChatUndo struct {
	mu   sync.Mutex
	undo writeplan.UndoPlan
	kept writeplan.Undo
}

func (h *heldChatUndo) setUndo(plan writeplan.UndoPlan) {
	h.mu.Lock()
	h.undo = plan
	h.mu.Unlock()
}

func (h *heldChatUndo) takeUndo() writeplan.UndoPlan {
	h.mu.Lock()
	plan := h.undo
	h.undo = writeplan.UndoPlan{}
	h.mu.Unlock()
	return plan
}

func (h *heldChatUndo) setKept(undo writeplan.Undo) {
	h.mu.Lock()
	h.kept = undo
	h.mu.Unlock()
}

func (h *heldChatUndo) takeKept() writeplan.Undo {
	h.mu.Lock()
	kept := h.kept
	h.kept = writeplan.Undo{}
	h.mu.Unlock()
	return kept
}

func (h *heldChatUndo) clear() {
	h.mu.Lock()
	h.undo, h.kept = writeplan.UndoPlan{}, writeplan.Undo{}
	h.mu.Unlock()
}

// runChatWrite runs the statement, and reads its undo inside the same transaction where the
// plan of the write keeps one.
func runChatWrite(
	ctx context.Context, session db.Session, held *heldChatUndo,
	run func(context.Context) (db.QueryResult, error),
) (agent.StatementAnswer, error) {
	result, undo, err := writeplan.RunWithUndo(ctx, session, held.takeUndo(), run)
	if err != nil {
		return agent.StatementAnswer{}, err
	}
	held.setKept(undo)
	return agent.StatementAnswer{
		Result: result, Undo: undo.Display, UndoReason: undo.Reason,
	}, nil
}

// chatQuestion is what one question of the chat needs: where the answer goes, and what
// measures the write it asks about.
type chatQuestion struct {
	run     int
	events  chan Event
	profile cfg.Profile
	session db.Session
	tables  []db.TableRef
	held    *heldChatUndo
}

// RefusedByUser is the refusal the model reads after the user answers no.
const RefusedByUser = "the user did not approve execution; the requested statements did not run"

// refusedReadOnly is the refusal the model reads for a write on a read-only connection.
const refusedReadOnly = "this connection is read-only; the statements were not sent"

// askChatToRun measures the write, asks the user whether it may run, and waits for the
// answer. The panel asks it, not a card: only one overlay is drawn at a time, and a card
// would cover the conversation.
func askChatToRun(
	ctx context.Context, question chatQuestion,
	risk statement.WriteRisk, statements []string,
) agent.RunPermission {
	profile := question.profile
	if profile.AccessMode == cfg.AccessReadOnly && risk != statement.RiskNone {
		return agent.RunPermission{Refusal: refusedReadOnly}
	}
	summary := statement.DescribeRisk(risk, len(statements)) + " on " + string(profile.Environment)
	ai.LogEvent("> asking to run (" + summary + "): " + strings.Join(statements, "; "))

	plan, measured := buildChatWritePlan(ctx, question, risk, statements)
	if raised := writeplan.RaiseRiskForRoutine(risk, plan); raised != risk {
		summary = statement.DescribeRisk(raised, len(statements)) +
			" on " + string(profile.Environment)
	}
	pending := PendingRun{Summary: summary, SQL: strings.Join(statements, ";\n")}
	if measured {
		pending.Plan = writeplan.DescribeLines(plan)
	}

	allowed := make(chan bool, 1)
	if !sendChatEvent(ctx, question.events, Event{
		Run: question.run, Kind: RunAsked, Allowed: allowed, Ask: pending,
	}) {
		return agent.RunPermission{Refusal: RefusedByUser}
	}

	select {
	case confirmed := <-allowed:
		if !confirmed {
			ai.LogEvent("< run refused")
			return agent.RunPermission{Refusal: RefusedByUser}
		}
		ai.LogEvent("< run allowed")
		if measured {
			question.held.setUndo(plan.Undo)
		}
		return agent.RunPermission{}
	case <-ctx.Done():
		return agent.RunPermission{Refusal: RefusedByUser}
	}
}

// measureChatWrite measures one write for the plan_write tool of the chat.
func measureChatWrite(
	ctx context.Context, question chatQuestion, sql string,
) (agent.MeasuredWrite, bool) {
	statements := question.session.Language().SplitStatements(sql)
	risk := language.ResolveBatchRisk(statements, question.session.Language())
	plan, measured := buildChatWritePlan(ctx, question, risk, statements)
	if !measured {
		return agent.MeasuredWrite{}, false
	}
	return agent.MeasuredWrite{
		Lines: writeplan.DescribeLines(plan),
		Table: plan.Table.Schema + "." + plan.Table.Name,
		Rows:  plan.Rows, HasRows: plan.HasRows,
		Total: plan.Total, HasTotal: plan.HasTotal,
		Columns:    plan.Columns,
		UndoRows:   plan.Undo.Rows,
		UndoReason: plan.Undo.Reason,
	}, true
}

// buildChatWritePlan checks the rows affected by the proposed write.
func buildChatWritePlan(
	ctx context.Context, question chatQuestion,
	risk statement.WriteRisk, statements []string,
) (writeplan.Plan, bool) {
	profile := question.profile
	if !writeplan.Measures(profile, question.session.Capabilities(),
		risk, len(statements)) {
		return writeplan.Plan{}, false
	}
	return writeplan.Build(ctx, question.session, writeplan.Request{
		SQL: statements[0], Tables: question.tables, Mode: profile.WritePlan,
		UndoRows: profile.UndoRows,
		InTransaction: question.session.ReadTransactionState() ==
			db.TransactionOpen,
	})
}

// Reply is everything one reply of the chat needs.
type Reply struct {
	Responder ai.Responder
	Request   ai.Request
	Tools     []mcp.Tool
	Run       int
	Events    chan Event
	Provider  string
	Profile   cfg.Profile
	// MaxSteps is the step limit of the tool loop of masume. An agent runs a loop of its
	// own, so its limit is zero here.
	MaxSteps int
	// Close ends what the source of the answer needed, such as the tool server of an agent.
	Close func()
}

// RunReply asks the model, runs what it asks for, and reports everything through the
// channel. It closes the channel when it is done, whatever happened.
func RunReply(ctx context.Context, held Reply) {
	defer close(held.Events)
	defer held.Close()

	result, err := held.Responder.Reply(ctx, held.Request, ai.RunHooks{
		StartTextBlock: func() {
			sendChatEvent(ctx, held.Events,
				Event{Run: held.Run, Kind: TextStarted})
		},
		AppendText: func(delta string) {
			sendChatEvent(ctx, held.Events, Event{
				Run: held.Run, Kind: TextArrived, Text: delta,
			})
		},
		StartToolStep: func(id, label string) {
			sendChatEvent(ctx, held.Events, Event{
				Run: held.Run, Kind: StepStarted, Text: label, StepID: id,
			})
		},
		FinishToolStep: func(id string) {
			sendChatEvent(ctx, held.Events,
				Event{Run: held.Run, Kind: StepFinished, StepID: id})
		},
		CallTool: func(
			callCtx context.Context, name string, input map[string]any,
		) string {
			return callTool(callCtx, held.Tools, name, input)
		},
		AskPermission: func(askCtx context.Context, title, detail string) bool {
			return askAgentToAct(askCtx, held, title, detail)
		},
		LogEvent: ai.LogEvent,
	})

	ended := Event{
		Run: held.Run, Kind: Ended,
		Usage: Usage{
			InputTokens: result.Usage.InputTokens, OutputTokens: result.Usage.OutputTokens,
			CachedInputTokens: result.Usage.CachedInputTokens,
		},
	}
	switch {
	case err != nil && ctx.Err() == nil:
		ended.Problem = db.DescribeError(err)
		ai.LogEvent("! " + ended.Problem)
	case err == nil:
		ai.LogEvent("< " + result.FinishReason + " · " +
			strconv.Itoa(result.ReceivedChars) + " chars")
		ended.Problem = ai.FindEmptyReplyProblem(
			result.ReceivedChars, result.FinishReason, held.MaxSteps)
	}
	if usage := ended.Usage; usage.InputTokens > 0 || usage.OutputTokens > 0 {
		ai.LogEvent("< usage: " + strconv.Itoa(usage.InputTokens) + " in (" +
			strconv.Itoa(usage.CachedInputTokens) + " cached), " + strconv.Itoa(usage.OutputTokens) + " out")
	}
	sendChatEvent(ctx, held.Events, ended)
}

// askAgentToAct asks the user whether one action of an agent may run, and waits for the
// answer. The panel asks it, as it asks about a write.
func askAgentToAct(ctx context.Context, held Reply, title, detail string) bool {
	ai.LogEvent("> asking to act: " + title)
	allowed := make(chan bool, 1)
	if !sendChatEvent(ctx, held.Events, Event{
		Run: held.Run, Kind: RunAsked, Allowed: allowed,
		Ask: PendingRun{
			Summary: title + " on " + string(held.Profile.Environment), SQL: detail,
		},
	}) {
		return false
	}

	select {
	case confirmed := <-allowed:
		if !confirmed {
			ai.LogEvent("< act refused")
			return false
		}
		ai.LogEvent("< act allowed")
		return true
	case <-ctx.Done():
		return false
	}
}

// sendChatEvent sends the event, and returns false where the run is cancelled first.
func sendChatEvent(ctx context.Context, events chan<- Event, event Event) bool {
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}
