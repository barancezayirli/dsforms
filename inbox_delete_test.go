package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

func TestADeleteLeadsToTheInboxWhateverItsAddressSays(t *testing.T) { // GRD-AC20, GRD-AC21
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 60)
	v := admin(t, r)
	evil := url.QueryEscape("//evil.example/a")
	for i, query := range []string{
		"", "?page=999&size=25", "?page=-1&size=-50", "?page=x&size=7", "?page=99999999999999999999&size=25", "?page=" + evil + "&size=" + evil,
		"?back=" + evil + "&next=" + evil + "&return=" + evil, "?page=2%0d%0aLocation:%20https://evil.example&size=25",
	} {
		for what, a := range map[string]answer{
			"one":    v.post(fmt.Sprintf("/admin/submissions/f1-%d/delete%s", 2*i+1, query), nil),
			"picked": v.post("/admin/forms/f1/submissions/bulk-delete"+query, url.Values{"ids": {fmt.Sprintf("f1-%d", 2*i+2)}}),
		} {
			to, err := url.Parse(a.to)
			if err != nil || to.Host != "" || to.Scheme != "" || to.Path != "/admin/forms/f1" || strings.Contains(a.to, "evil") {
				t.Errorf("GRD-AC20 %s, deleted with %q: it leads to %q (%d)", what, query, a.to, a.status)
				continue
			}
			if order, _ := inboxRows(must(t, said(t, v, a), 200)); len(order) == 0 {
				t.Errorf("GRD-AC20 %s, deleted with %q: %q has no messages, and 44 or more are left", what, query, a.to)
			}
		}
	}
	if left := ids(t, s, "f1"); len(left) != 44 {
		t.Errorf("GRD-AC20 %d messages are left, want 44", len(left))
	}
}

// said is the page the browser is sent to, which says what was done in one line.
func said(t *testing.T, v *visitor, a answer) answer {
	t.Helper()
	if a.status != 302 && a.status != 303 {
		t.Fatalf("%s answered %d, want the way to a page: %.200s", a.path, a.status, a.body)
	}
	return v.get(a.to)
}

var deletedLine = regexp.MustCompile(`(?i)\b(\S+ \S+) (?:was |were )?deleted\b`)

func TestDeletedMessagesAreGoneAndCounted(t *testing.T) { // GRD-AC20, GRD-AC49, forms.inbox.5
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Other")
	many(t, s, "f1", 60)
	many(t, s, "f2", 3)
	v := admin(t, r)
	remove := func(form string, picked ...string) answer {
		return v.post("/admin/forms/"+form+"/submissions/bulk-delete", url.Values{"ids": picked})
	}
	once := func(where string, a answer, want string) {
		t.Helper()
		if n := strings.Count(a.words, want); n != 1 {
			t.Errorf("GRD-AC49 %s: %q is there %d times, want once: %q", where, want, n, deletedLine.FindAllString(a.words, -1))
		}
		if a := must(t, v.get("/admin/forms/f1"), 200); deletedLine.MatchString(a.words) {
			t.Errorf("GRD-AC49 %s: the page after it still says it", where)
		}
	}

	page, _ := inboxRows(must(t, v.get("/admin/forms/f1?page=2"), 200))
	if len(page) != 25 {
		t.Fatalf("page 2 has %d messages", len(page))
	}
	before := ids(t, s, "f1")
	once("all of page 2", said(t, v, remove("f1", page...)), "25 submissions deleted.")
	want := slices.DeleteFunc(before, func(id string) bool { return slices.Contains(page, id) })
	if left := ids(t, s, "f1"); !slices.Equal(left, want) {
		t.Errorf("GRD-AC20 %d messages are left, want the %d of the other pages", len(left), len(want))
	}

	must(t, v.post("/admin/submissions/f1-1/delete", nil), 302) // by another window
	v.get("/admin/forms/f1")
	once("two, one of them gone", said(t, v, remove("f1", "f1-1", "f1-2")), "Submission deleted.")
	once("one of another form beside its own", said(t, v, remove("f1", "f1-3", "f2-1", "never-was", "f1-3")), "Submission deleted.")
	if left := ids(t, s, "f2"); len(left) != 3 {
		t.Errorf("GRD-AC20 the other form has %v left, want its 3", left)
	}
	once("from its row or its panel", said(t, v, v.post("/admin/submissions/f1-4/delete", nil)), "Submission deleted.")

	left := ids(t, s, "f1")
	for what, picked := range map[string][]string{"nothing picked": nil, "all gone already": {"f1-1", "f1-2"}, "only another form's": {"f2-1"}} {
		a := said(t, v, remove("f1", picked...))
		if m := deletedLine.FindString(a.words); a.status != 200 || m != "" && (what != "nothing picked" || countDeleted.MatchString(a.words)) {
			t.Errorf("GRD-AC49 %s: %d, and it says %q", what, a.status, m)
		}
	}
	if now := ids(t, s, "f1"); !slices.Equal(now, left) {
		t.Errorf("GRD-AC20 with nothing to delete, %d of %d messages are left", len(now), len(left))
	}
}

// eachTime asks for one thing again and again, and each time meanwhile is done
// right before another of its queries: a second window that acts at that moment.
// It ends when no query is left to act before. meanwhile must use a connection
// that was open before the watching began, and that waits for no turn of the
// program, which has it already: see anotherWindow.
func (q *queries) eachTime(t *testing.T, ask func(n int) answer, meanwhile func(n int), check func(where string, n int, a answer)) {
	t.Helper()
	for n := 1; n <= 50; n++ {
		var a answer
		asked := q.During(func(at int) bool {
			if at == n {
				meanwhile(n)
			}
			return false
		}, func() { a = ask(n) })
		if asked < n {
			if n < 4 {
				t.Fatalf("only %d queries: this test does not reach what it is about", asked)
			}
			return
		}
		check(fmt.Sprintf("%s, another window first at query %d", a.path, n), n, a)
	}
	t.Fatal("more than 50 queries")
}

// anotherWindow is a connection to the store's file beside the program's own.
func anotherWindow(t *testing.T, s *store.Store) *sql.Conn {
	t.Helper()
	other, err := openShared(t, value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'")).Conn(t.Context())
	if err == nil {
		err = other.PingContext(t.Context())
	}
	if err != nil {
		t.Fatal(err)
	}
	return other
}

func TestTwoWindowsThatDeleteTheSameMessageCountItOnce(t *testing.T) { // GRD-AC49, GRD-AC20, GRD-AC21
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "stays", time.Hour, map[string]string{"name": "Ada"})
	v := admin(t, r)
	other := anotherWindow(t, s)
	q := watchQueries(t, s)
	byOther := false
	remove := func(id string) func(int) {
		return func(n int) {
			res, err := other.ExecContext(context.Background(), "DELETE FROM submissions WHERE id = ?", fmt.Sprintf(id, n))
			if err != nil {
				t.Errorf("the other window: %v", err)
				return
			}
			gone, _ := res.RowsAffected()
			byOther = gone == 1
		}
	}
	first := 0
	put := func(id string, n int) string {
		id = fmt.Sprintf(id, n)
		accepted(t, s, "f1", id, time.Minute, map[string]string{"name": "Kenji"})
		return id
	}

	ready := map[int][]string{}
	for n := range 51 {
		ready[n] = []string{put("one-%d", n), put("two-%d", n), put("too-%d", n)}
	}
	q.eachTime(t, func(n int) answer { return v.post("/admin/submissions/"+ready[n][0]+"/delete", nil) }, remove("one-%d"),
		func(where string, n int, a answer) {
			if byOther {
				first++
				inTheLook(t, "GRD-AC21 "+where, a, 404, "Page not found")
				if page := v.get("/admin/forms/f1"); deletedLine.MatchString(page.words) {
					t.Errorf("GRD-AC49 %s: it says %q", where, deletedLine.FindString(page.words))
				}
				return
			}
			if page := said(t, v, a); !strings.Contains(page.words, "Submission deleted.") {
				t.Errorf("GRD-AC49 %s: deleted here, and it says %q", where, deletedLine.FindString(page.words))
			}
		})
	q.eachTime(t, func(n int) answer {
		return v.post("/admin/forms/f1/submissions/bulk-delete", url.Values{"ids": ready[n][1:]})
	}, remove("two-%d"), func(where string, n int, a answer) {
		want := "2 submissions deleted."
		if byOther {
			first++
			want = "Submission deleted."
		}
		if page := said(t, v, a); !strings.Contains(page.words, want) {
			t.Errorf("GRD-AC49 %s: it says %q, want %q", where, deletedLine.FindString(page.words), want)
		}
	})
	if first < 4 {
		t.Errorf("the other window was first only %d times", first)
	}
	if !slices.Contains(ids(t, s, "f1"), "stays") {
		t.Error("GRD-AC21 a message nobody picked is gone")
	}
}
