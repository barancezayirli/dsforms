package handler

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// SearchStore is what search needs from storage: the search query, and nothing
// else.
type SearchStore interface {
	SearchSubmissions(query string, forms access.FormScope, limit int) ([]store.SearchResult, error)
}

// SearchHandler serves the header search field and ⌘K.
type SearchHandler struct {
	Base
	Store SearchStore
}

type searchRow struct {
	store.SearchResult
	Name    string
	Initial string
	Preview string
	Age     string
}

type searchData struct {
	PageData
	Rows []searchRow
	// More says that others match than the ones shown.
	More bool
}

// Summary counts what is shown; the page puts what was searched for behind it.
func (d searchData) Summary() string {
	if d.Query == "" {
		return ""
	}
	return plural(len(d.Rows), "result") + " for"
}

// shownResults is how many matches a search shows, the newest first.
const shownResults = 50

// Page renders search results for the header query.
//
// Results are limited and unpaginated on purpose: this is a jump-to, not a
// second inbox. Someone who needs to page through matches wants the form's own
// list with a filter, which is a different feature.
func (h *SearchHandler) Page(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	data := searchData{PageData: h.Shell(w, r, "Search", "forms")}
	data.Title = "Search"
	data.Query = query // a search of spaces is none

	if query != "" {
		// One more than is shown, to know whether there are more.
		results, err := h.Store.SearchSubmissions(query, access.AllForms(), shownResults+1)
		if err != nil {
			// What is searched for can be somebody's address, which the service's log has none of.
			if h.Hosted {
				h.broke(w, fmt.Errorf("search: %w", err))
				return
			}
			h.broke(w, fmt.Errorf("search %q: %w", query, err))
			return
		}
		if len(results) > shownResults {
			results, data.More = results[:shownResults], true
		}
		for _, res := range results {
			name := sender.Label(res.Data)
			data.Rows = append(data.Rows, searchRow{
				SearchResult: res,
				Name:         name,
				Initial:      Initial(name),
				Preview:      sender.Preview(res.Data),
				Age:          Age(res.CreatedAt),
			})
		}
	}
	h.Render(w, "search.html", data)
}
