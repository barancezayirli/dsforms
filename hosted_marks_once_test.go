package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
)

// rowReason is a row of the quarantine that says why its message was held.
var rowReason = regexp.MustCompile(`<td class="cell-signals">\s*<div class="cluster">\s*<span class="tag">[^<]+</span>`)

// TestAListAsksForTheMembersAsOftenAsForOne: whose marks somebody may read is the same for each
// message of a list. However many it has, the main database is asked as often as for one, and
// each mark is said as before.
func TestAListAsksForTheMembersAsOftenAsForOne(t *testing.T) { // ORG-AC12, ORG-AC15, ORG-AC30
	t.Parallel()
	const n, mark = 12, "qz-morning"
	h := theService(t, withApps)
	h.joins(h.jon, h.acme, h.ada)
	hers := h.tokenNamed(h.mia, h.acme, mark)
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
			t.Fatal(err)
		}
	})
	marks := func(from, to int) { // held by mia's agent, and as many in the inbox
		h.in(h.acme, func(s *store.Store) {
			for i := from; i <= to; i++ {
				for _, of := range []string{"held", "in"} {
					accepted(t, s, "zz-acme-f", fmt.Sprint("zz-", of, i), time.Hour, map[string]string{"name": "Jane", "message": "zz-word"})
				}
			}
		})
		for i := from; i <= to; i++ {
			if said := h.asks(hers, "mark_spam", map[string]any{"submission_id": fmt.Sprint("zz-held", i)}); !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
				t.Fatalf("marking is answered %.300s", said)
			}
		}
	}

	type list struct {
		name string
		ask  func() string
		held int // of how many of the twelve it says who marked them: a page of its open one
	}
	// jon may not see the name of the token, and ada may.
	says := map[string]string{"ada": mark, "jon": "marked by an agent of " + h.mia.Username}
	lists := map[string][]list{}
	for name, who := range map[string]access.User{"ada": h.ada, "jon": h.jon} {
		v, token := h.as(who, h.acme), h.token(who, h.acme)
		page := func(name, path string, held int) list {
			return list{name, func() string { return must(t, v.get(v.root+path), http.StatusOK).reads() }, held}
		}
		tool := func(name string, args map[string]any, held int) list {
			return list{"the tool " + name, func() string {
				said := h.asks(token, name, args)
				if !strings.HasPrefix(said, "200") || strings.Contains(said, `"isError":true`) {
					t.Fatalf("%s is answered %.300s", name, said)
				}
				return said
			}, held}
		}
		lists[name] = []list{
			page("the quarantine", "/admin/quarantine", 1),
			page("a form's messages", "/admin/forms/zz-acme-f", 0),
			page("the search", "/admin/search?q=zz-word", 0),
			page("Home", "/admin", 0),
			page("the forms", "/admin/forms", 0),
			tool("list_quarantine", nil, n),
			tool("list_submissions", map[string]any{"form_id": "zz-acme-f"}, 0),
			tool("search_submissions", map[string]any{"query": "zz-word"}, 0),
		}
	}

	q := dbfail.Watch(t, h.main.DB())
	look := func() (asked map[string]int, said map[string]int) {
		asked, said = map[string]int{}, map[string]int{}
		for who, all := range lists {
			for _, one := range all {
				key := one.name + ", for " + who
				one.ask() // what is noted once, such as the organization used last
				h.settled()
				asked[key] = q.During(nil, func() {
					said[key] = strings.Count(one.ask(), says[who])
					h.settled()
				})
			}
		}
		return asked, said
	}
	marks(1, 1)
	before, once := look()
	marks(2, n)
	after, each := look()
	for who, all := range lists {
		for _, one := range all {
			key := one.name + ", for " + who
			if before[key] == 0 || after[key] != before[key] {
				t.Errorf("ORG-AC30 %s asks the main database %d times with %d messages and %d times with one; want the same", key, after[key], n, before[key])
			}
			if once[key] != min(one.held, 1) || each[key] != one.held {
				t.Errorf("ORG-AC12 %s says %q %d times with %d messages that are marked and %d times with one; want %d and %d", key, says[who], each[key], n, once[key], one.held, min(one.held, 1))
			}
		}
		// Each row has why it was held, and each message whose agent marked it.
		v := h.as(map[string]access.User{"ada": h.ada, "jon": h.jon}[who], h.acme)
		page := must(t, v.get(v.root+"/admin/quarantine"), http.StatusOK)
		if tags := len(rowReason.FindAllString(page.body, -1)); tags != n {
			t.Errorf("ORG-AC12 %d of %d rows tell %s why they were held", tags, n, who)
		}
		for i := range n {
			id := fmt.Sprint("zz-held", i+1)
			if a := must(t, opened(v, v.root+"/admin/quarantine?sel="+id), http.StatusOK); strings.Count(a.reads(), says[who]) != 1 {
				t.Errorf("ORG-AC12 the panel of %s does not tell %s %q: %.500s", id, who, says[who], a.reads())
			}
		}
	}
}
