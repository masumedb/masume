package result

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/query"
)

// conditionKeys are the conditions the pane shows, in order.
var conditionKeys = []string{
	"Index Cond", "Recheck Cond", "Hash Cond", "Merge Cond", "Join Filter",
	"Filter", "Sort Key", "Group Key",
}

// misestimateFactor is how far an estimate must be wrong before the node is marked.
const misestimateFactor = 10

// nodeMarker is the arrow a server writes before every node below the first.
const nodeMarker = "->"

var (
	costGroup = regexp.MustCompile(`\(cost=[^)]*?\brows=([\d.eE+-]+)[^)]*\)`)
	// MySQL can use scientific notation for row and loop counts.
	actualGroup = regexp.MustCompile(
		`\(actual (?:time=[\d.eE+-]+\.\.([\d.eE+-]+) )?rows=([\d.eE+-]+) loops=([\d.eE+-]+)\)`)
	// summaryTime matches a line at the end of the plan, which is not a node.
	summaryTime = regexp.MustCompile(`^\s*(Planning|Execution) Time:\s*([\d.]+)\s*ms`)
	// propertyLine matches a property under the node it belongs to.
	propertyLine = regexp.MustCompile(`^\s*([A-Z][A-Za-z ]*[A-Za-z]):\s*(.+)$`)
)

const neverRun = "(never executed)"

// openNode is a node being read, with the lines under it read so far.
type openNode struct {
	// The arrow column for nesting.
	indent int
	label  string
	// The text after a colon on the node line, which is how MySQL writes it.
	inlineDetail     string
	properties       map[string]string
	estimatedRows    float64
	hasEstimatedRows bool
	actualRows       float64
	hasActualRows    bool
	totalMs          float64
	hasTotalMs       bool
	children         []query.PlanNode
}

func findMarkerIndent(line string) (int, bool) {
	marker := strings.Index(line, nodeMarker)
	if marker == -1 || strings.TrimSpace(line[:marker]) != "" {
		return 0, false
	}
	return marker, true
}

func countLeadingSpaces(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

func readNumber(written string) (float64, bool) {
	value, err := strconv.ParseFloat(written, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// buildOpenNode parses node measurements and removes measurement groups from the label.
func buildOpenNode(line string, marker int, hasMarker bool, indent int) *openNode {
	body := strings.TrimSpace(line)
	if hasMarker {
		body = strings.TrimSpace(line[marker+len(nodeMarker):])
	}

	cost := costGroup.FindStringSubmatch(body)
	actual := actualGroup.FindStringSubmatch(body)
	loops := 1.0
	if actual != nil {
		if counted, read := readNumber(actual[3]); read {
			loops = counted
		}
	}
	ran := actual != nil || strings.Contains(body, neverRun)

	described := strings.TrimSpace(
		strings.ReplaceAll(actualGroup.ReplaceAllString(
			costGroup.ReplaceAllString(body, ""), ""), neverRun, ""))
	before, after, ok := strings.Cut(described, ": ")

	node := &openNode{indent: indent, properties: map[string]string{}}
	if !ok {
		node.label = described
	} else {
		node.label = before
		node.inlineDetail = after
	}

	if cost != nil {
		if estimated, read := readNumber(cost[1]); read {
			node.estimatedRows = estimated * loops
			node.hasEstimatedRows = true
		}
	}
	if ran {
		counted := 0.0
		if actual != nil {
			if read, isNumber := readNumber(actual[2]); isNumber {
				counted = read
			}
		}
		node.actualRows = counted * loops
		node.hasActualRows = true
		if actual != nil && actual[1] != "" {
			if perLoop, read := readNumber(actual[1]); read {
				node.totalMs = perLoop * loops
				node.hasTotalMs = true
			}
		}
	}
	return node
}

// buildDetail returns inline detail or the first recognized condition in priority order.
func buildDetail(open *openNode) string {
	if open.inlineDetail != "" {
		return open.inlineDetail
	}
	for _, key := range conditionKeys {
		if condition, present := open.properties[key]; present {
			return strings.ToLower(key) + ": " + condition
		}
	}
	return ""
}

func closeOpenNode(open *openNode) query.PlanNode {
	childMs := 0.0
	for _, child := range open.children {
		childMs += child.TotalMs
	}
	node := query.PlanNode{
		Label:            open.label,
		Detail:           buildDetail(open),
		EstimatedRows:    open.estimatedRows,
		HasEstimatedRows: open.hasEstimatedRows,
		ActualRows:       open.actualRows,
		HasActualRows:    open.hasActualRows,
		TotalMs:          open.totalMs,
		HasTotalMs:       open.hasTotalMs,
		Children:         open.children,
	}
	if open.hasTotalMs {
		node.SelfMs = math.Max(0, open.totalMs-childMs)
		node.HasSelfMs = true
	}
	return node
}

// planTimes are the times a plan reports at its end, outside the tree.
type planTimes struct {
	planningMs     float64
	hasPlanningMs  bool
	executionMs    float64
	hasExecutionMs bool
}

func applySummaryTime(times *planTimes, line string) bool {
	summary := summaryTime.FindStringSubmatch(line)
	if summary == nil {
		return false
	}
	value, read := readNumber(summary[2])
	if !read {
		return true
	}
	if summary[1] == "Planning" {
		times.planningMs = value
		times.hasPlanningMs = true
	} else {
		times.executionMs = value
		times.hasExecutionMs = true
	}
	return true
}

func applyProperty(carrying *openNode, line string) {
	property := propertyLine.FindStringSubmatch(line)
	if property != nil {
		carrying.properties[property[1]] = strings.TrimSpace(property[2])
	}
}

// closeNodesTo completes nodes at or above the current indentation and appends each node to its parent.
func closeNodesTo(open *[]*openNode, topLevel *[]query.PlanNode, indent int) {
	for len(*open) > 0 && indent <= (*open)[len(*open)-1].indent {
		node := closeOpenNode((*open)[len(*open)-1])
		*open = (*open)[:len(*open)-1]
		if len(*open) == 0 {
			*topLevel = append(*topLevel, node)
			continue
		}
		parent := (*open)[len(*open)-1]
		parent.children = append(parent.children, node)
	}
}

// joinTopLevel attaches additional roots to the first root. MySQL can return separate trees for subqueries.
func joinTopLevel(topLevel []query.PlanNode) (query.PlanNode, bool) {
	if len(topLevel) == 0 {
		return query.PlanNode{}, false
	}
	main := topLevel[0]
	if len(topLevel) == 1 {
		return main, true
	}
	main.Children = append(append([]query.PlanNode{}, main.Children...), topLevel[1:]...)
	return main, true
}

// ParseTextPlan parses PostgreSQL and MySQL text plans using node arrows and relative indentation.
func ParseTextPlan(text string, analyzed, measurable bool) (query.QueryPlan, bool) {
	open := []*openNode{}
	topLevel := []query.PlanNode{}
	times := planTimes{}

	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if applySummaryTime(&times, line) {
			continue
		}

		marker, hasMarker := findMarkerIndent(line)
		if !hasMarker && len(open) > 0 {
			applyProperty(open[len(open)-1], line)
			continue
		}

		// MySQL uses a root arrow; PostgreSQL does not.
		indent := marker
		if !hasMarker {
			indent = countLeadingSpaces(line)
		}
		closeNodesTo(&open, &topLevel, indent)
		open = append(open, buildOpenNode(line, marker, hasMarker, indent))
	}

	closeNodesTo(&open, &topLevel, -1)
	root, found := joinTopLevel(topLevel)
	if !found {
		return query.QueryPlan{}, false
	}

	plan := query.QueryPlan{
		Root: root, Raw: text, Analyzed: analyzed, Measurable: measurable,
		PlanningMs: times.planningMs, HasPlanningMs: times.hasPlanningMs,
		ExecutionMs: times.executionMs, HasExecutionMs: times.hasExecutionMs,
	}
	// MySQL reports no total, so the root holds the time of the whole run.
	if !plan.HasExecutionMs && analyzed && root.HasTotalMs {
		plan.ExecutionMs = root.TotalMs
		plan.HasExecutionMs = true
	}
	return plan, true
}

// PlanRow is one plan node, flattened for the pane.
type PlanRow struct {
	Depth int
	// One entry per level from 1 to Depth: true where the node on that level has a later
	// sibling.
	Rails []bool
	Node  query.PlanNode
	// The share of the whole run this node took alone, from 0 to 1.
	Share float64
	// True for the node with the most time of its own.
	Slowest bool
	// True when actual rows are at least ten times the positive estimate.
	Misestimated bool
}

type collectedNode struct {
	node  query.PlanNode
	rails []bool
}

func collectNodes(node query.PlanNode, rails []bool, into *[]collectedNode) {
	*into = append(*into, collectedNode{node: node, rails: rails})
	for at, child := range node.Children {
		collectNodes(child, append(slices.Clone(rails), at < len(node.Children)-1), into)
	}
}

// isMisestimated detects positive row estimates at least ten times below actual counts.
func isMisestimated(node query.PlanNode) bool {
	if !node.HasActualRows || !node.HasEstimatedRows || node.EstimatedRows <= 0 {
		return false
	}
	return node.ActualRows/node.EstimatedRows >= misestimateFactor
}

// FlattenPlan builds display rows with time shares and estimate warnings.
func FlattenPlan(plan query.QueryPlan) []PlanRow {
	collected := []collectedNode{}
	collectNodes(plan.Root, nil, &collected)

	total := 0.0
	switch {
	case plan.HasExecutionMs:
		total = plan.ExecutionMs
	case plan.Root.HasTotalMs:
		total = plan.Root.TotalMs
	}

	slowestAt := -1
	for at, entry := range collected {
		if !entry.node.HasSelfMs {
			continue
		}
		if slowestAt == -1 || entry.node.SelfMs > collected[slowestAt].node.SelfMs {
			slowestAt = at
		}
	}

	rows := make([]PlanRow, 0, len(collected))
	for at, entry := range collected {
		share := 0.0
		if total > 0 && entry.node.HasSelfMs {
			share = entry.node.SelfMs / total
		}
		rows = append(rows, PlanRow{
			Depth: len(entry.rails), Rails: entry.rails, Node: entry.node, Share: share,
			Slowest:      at == slowestAt && entry.node.SelfMs > 0,
			Misestimated: isMisestimated(entry.node),
		})
	}
	return rows
}

// DescribePlanCost summarizes plan measurements or estimate-only status.
func DescribePlanCost(plan query.QueryPlan) string {
	if !plan.Analyzed {
		if plan.Measurable {
			return "estimated"
		}
		return "estimated · execution measurements are unavailable"
	}
	parts := []string{}
	if plan.HasPlanningMs {
		parts = append(parts, "planning "+format.GroupDigits(fmt.Sprintf("%.1f", plan.PlanningMs))+" ms")
	}
	if plan.HasExecutionMs {
		parts = append(parts, "execution "+format.GroupDigits(fmt.Sprintf("%.1f", plan.ExecutionMs))+" ms")
	}
	return strings.Join(parts, " · ")
}

// DescribePlanRows writes the rows a node answered against the rows it expected. The
// estimate is a dash where the server gave none.
func DescribePlanRows(node query.PlanNode) string {
	estimated := "—"
	if node.HasEstimatedRows {
		estimated = format.FormatCount(int64(node.EstimatedRows + 0.5))
	}
	if !node.HasActualRows {
		return "est " + estimated
	}
	return format.FormatCount(int64(node.ActualRows)) + " of est " + estimated
}

// DescribePlanTime writes a time of a node, and nothing where the server measured none.
func DescribePlanTime(milliseconds float64, measured bool) string {
	if !measured {
		return ""
	}
	return format.GroupDigits(strconv.FormatFloat(milliseconds, 'f', 1, 64)) + " ms"
}
