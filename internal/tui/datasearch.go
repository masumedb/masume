package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/masumedb/masume/internal/app"
	"github.com/masumedb/masume/internal/app/search"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/format"
)

// dataMatchPrefix starts the menu ID of one table a data search matched, which is followed by
// the search ID and the place of the match.
const dataMatchPrefix = "data-match:"

// dataSearchState is the schema a search runs on, and the last text it looked for.
type dataSearchState struct {
	schema string
	text   string
}

func (model *Model) openDataSearch(connection *app.Connection, schema string) (tea.Model, tea.Cmd) {
	model.search.schema = schema
	connection.Open(app.Overlay{
		Kind: app.OverlayPrompt, Prompt: app.PromptDataSearch, Title: "search data in " + schema,
		Hint:  "every column of every table, as text, in any case; % and _ are wildcards",
		Draft: app.NewEditorBuffer(model.search.text, len(model.search.text)),
	})
	return model, nil
}

// searchData looks for the text in the schema of the search, and lists the matched tables in
// a menu. Enter opens one, filtered to the rows that matched.
func (model *Model) searchData(connection *app.Connection, text string) (tea.Model, tea.Cmd) {
	if text == "" {
		return model, nil
	}
	schema := model.search.schema
	model.search.text = text
	id, service := model.workspace.FindConnectionID(connection), model.searchService
	connection.Show(format.DescribeDataSearch(schema, text))
	return model, runService(func() search.SearchView { return service.SearchData(id, schema, text) },
		func(found search.SearchView) tea.Cmd {
			if _, _, open := model.findConnection(id); !open {
				return nil
			}
			if found.Problem != "" {
				connection.ShowError(found.Problem)
				return nil
			}
			if found.Summary == "" {
				return nil
			}
			connection.Show(found.Summary)
			if len(found.Matches) == 0 {
				return nil
			}
			actions := make([]app.MenuAction, 0, len(found.Matches))
			for at, match := range found.Matches {
				actions = append(actions, app.MenuAction{
					ID: dataMatchPrefix + strconv.Itoa(found.ID) + ":" + strconv.Itoa(at), Label: match.Relation.Name, Detail: match.Detail,
					Icon: cfg.IconKind(match.Icon),
				})
			}
			connection.Open(app.Overlay{
				Kind: app.OverlayActionMenu, Title: " " + text + " in " + schema + " ",
				Draft: app.NewEditorBuffer("", 0), Actions: actions, Placeholder: "filter tables",
			})
			return nil
		})
}

// openDataMatch opens the table of one match, filtered to the rows that hold the text.
func (model *Model) openDataMatch(connection *app.Connection, chosen string) (tea.Model, tea.Cmd) {
	searchText, atText, _ := strings.Cut(strings.TrimPrefix(chosen, dataMatchPrefix), ":")
	searchID, searchErr := strconv.Atoi(searchText)
	at, atErr := strconv.Atoi(atText)
	if searchErr != nil || atErr != nil {
		return model, nil
	}
	tab, opened := connection.OpenDataMatch(searchID, at)
	if !opened {
		return model, nil
	}
	model.readTabView(tab).focus = app.PaneResult
	return model.runTabRead(connection, tab)
}
