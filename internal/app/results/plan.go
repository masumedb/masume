package results

import (
	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/query/result"
)

// PlanRowView is one node of the plan tree.
type PlanRowView struct {
	Depth        int     `json:"depth"`
	Rails        []bool  `json:"rails"`
	Label        string  `json:"label"`
	Detail       string  `json:"detail"`
	Rows         string  `json:"rows"`
	Self         string  `json:"self"`
	Total        string  `json:"total"`
	Share        float64 `json:"share"`
	Slowest      bool    `json:"slowest"`
	Misestimated bool    `json:"misestimated"`
}

// PlanView is the plan the last explain of a tab read, or the reason there is none.
type PlanView struct {
	Statement string        `json:"statement"`
	Cost      string        `json:"cost"`
	Analyzed  bool          `json:"analyzed"`
	Raw       string        `json:"raw"`
	Rows      []PlanRowView `json:"rows"`
	Error     string        `json:"error"`
}

// ReadPlan returns the plan the last explain of a tab read, flattened into the rows of a
// tree.
func (service *Service) ReadPlan(connectionID, tabID int) PlanView {
	view := PlanView{Rows: []PlanRowView{}}
	connection, tab, found := service.findTab(connectionID, tabID)
	if !found {
		return view
	}
	connection.Lock()
	content, written := tab.ViewData, tab.StatementToExplain(connection.Session)
	connection.Unlock()
	view.Statement = written
	switch content.Kind {
	case app.DataFailed:
		view.Error = content.Message
		return view
	case app.DataPlan:
	default:
		return view
	}
	plan := content.Plan
	view.Cost, view.Analyzed, view.Raw = result.DescribePlanCost(plan), plan.Analyzed, plan.Raw
	for _, row := range result.FlattenPlan(plan) {
		rails := row.Rails
		if rails == nil {
			rails = []bool{}
		}
		view.Rows = append(view.Rows, PlanRowView{
			Depth: row.Depth, Rails: rails, Label: row.Node.Label, Detail: row.Node.Detail,
			Rows: result.DescribePlanRows(row.Node), Self: result.DescribePlanTime(row.Node.SelfMs, row.Node.HasSelfMs),
			Total: result.DescribePlanTime(row.Node.TotalMs, row.Node.HasTotalMs), Share: row.Share,
			Slowest: row.Slowest, Misestimated: row.Misestimated,
		})
	}
	return view
}
