package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// A form's inbox (T9). One message is in message_test.go, search in
// search_page_test.go, and what only a browser shows in e2e/messages.spec.ts.

// aForm makes a form.
func aForm(t *testing.T, s *store.Store, id, name string) {
	t.Helper()
	if err := s.CreateForm(store.Form{ID: id, Name: name}); err != nil {
		t.Fatal(err)
	}
}

// written makes a message as the form's page makes one.
func written(t *testing.T, form, id string, ago time.Duration, fields map[string]string) store.Submission {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return store.Submission{ID: id, FormID: form, RawData: string(raw), CreatedAt: time.Now().UTC().Add(-ago), IP: "203.0.113.5", HeldThreshold: 6}
}

// accepted puts a message in the inbox of a form.
func accepted(t *testing.T, s *store.Store, form, id string, ago time.Duration, fields map[string]string) {
	t.Helper()
	if err := s.CreateSubmission(written(t, form, id, ago, fields)); err != nil {
		t.Fatal(err)
	}
}

// markup is why held holds a message.
var markup = []store.SpamSignal{{Check: screen.CheckMarkup, Field: "message", Match: "[url=http://example.com]", Weight: 8}}

// held puts a message in the quarantine.
func held(t *testing.T, s *store.Store, form, id string, ago time.Duration, fields map[string]string) {
	t.Helper()
	if err := s.CreateHeldSubmission(written(t, form, id, ago, fields), 8, 6, markup); err != nil {
		t.Fatal(err)
	}
}

// many puts n messages in the inbox of a form at once. Number 1 is the newest,
// and each after it a minute older.
func many(t *testing.T, s *store.Store, form string, n int) {
	t.Helper()
	if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < @n)
		INSERT INTO submissions (id, form_id, data, created_at, held_threshold)
		SELECT @form || '-' || n, @form, json_object('name', printf('Person %05d', n), 'message', 'About the boxes'),
		       datetime('now', printf('-%d minutes', n)), 6 FROM i`, sql.Named("n", n), sql.Named("form", form)); err != nil {
		t.Fatal(err)
	}
}

// ids are the messages of a form that are left in the database, in no order.
func ids(t *testing.T, s *store.Store, form string) []string {
	t.Helper()
	rows, err := s.DB().Query("SELECT id FROM submissions WHERE form_id = ? ORDER BY id", form)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func isRead(t *testing.T, s *store.Store, id string) bool {
	t.Helper()
	sub, err := s.GetSubmission(id)
	if err != nil {
		t.Fatal(err)
	}
	return sub.Read
}

// piece is a part of an answer, read as the whole is.
func piece(a answer, name, text string) answer {
	p := answer{path: a.path + ", " + name, status: a.status, body: text}
	p.elements, p.words = readHTML(text)
	return p
}

// mainOf is what stands in <main>, without the menu and the header.
func mainOf(a answer) answer {
	_, text, _ := strings.Cut(a.body, "<main")
	text, _, _ = strings.Cut(text, "</main>")
	return piece(a, "main", "<main"+text)
}

var (
	messageLink = regexp.MustCompile(`/submissions/([^/"?]+)(?:\?[^"]*)?"`)
	heldLink    = regexp.MustCompile(`"/admin/quarantine\?(?:[^"]*[&;])?sel=([^&"#]+)`)
)

// inboxRows are the messages of a list, from top to bottom, each by its id, and
// heldRows those of the quarantine.
func inboxRows(a answer) (order []string, rows map[string]answer) { return listRows(a, messageLink) }
func heldRows(a answer) (order []string, rows map[string]answer)  { return listRows(a, heldLink) }

// listRows are the rows of a list, by the id in the link that each has.
func listRows(a answer, link *regexp.Regexp) (order []string, rows map[string]answer) {
	rows = map[string]answer{}
	_, text, _ := strings.Cut(a.body, "<tbody")
	text, _, _ = strings.Cut(text, "</tbody>")
	for _, row := range strings.Split(text, "<tr")[1:] {
		m := link.FindStringSubmatch(row)
		if m == nil {
			continue
		}
		order = append(order, m[1])
		rows[m[1]] = piece(a, "row "+m[1], "<tr"+row)
	}
	return order, rows
}

// theRow is one of them.
func theRow(t *testing.T, a answer, id string) answer {
	t.Helper()
	order, rows := inboxRows(a)
	if _, ok := rows[id]; !ok {
		t.Fatalf("%s has no row for %s, only %v", a.path, id, order)
	}
	return rows[id]
}

var personName = regexp.MustCompile(`<[^>]*\bclass="[^"]*\bperson-name\b[^"]*"[^>]*>\s*(?:<[^>]*>\s*)*([^<]*)`)

// sender is the name a part of a page gives to who wrote: the first it shows,
// as the part "person" does.
func sender(a answer) string {
	m := personName.FindStringSubmatch(a.body)
	if m == nil {
		return "(no person-name)"
	}
	return strings.TrimSpace(html.UnescapeString(m[1]))
}

// hrefs are the links with a name that begins so.
func hrefs(a answer, name string) []string {
	var out []string
	for _, link := range strings.Split(a.body, "<a ")[1:] {
		link, _, _ = strings.Cut("<a "+link, "</a>")
		els, words := readHTML(link)
		if strings.HasPrefix(els[0].attr("aria-label"), name) || strings.HasPrefix(words, name) {
			out = append(out, els[0].attr("href"))
		}
	}
	return out
}

func TestARowOfTheInboxSaysWhoWroteAndWhetherItIsNew(t *testing.T) { // GRD-R12, GRD-AC20, forms.inbox.1
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	at := time.Now().UTC()
	accepted(t, s, "f1", "read", 26*time.Hour, map[string]string{"name": "Ada Lind", "email": "ada@example.com", "message": "Soap labels"})
	accepted(t, s, "f1", "new", time.Hour, map[string]string{"name": "Kenji Watanabe", "email": "kenji@example.com", "message": "Tea boxes"})
	accepted(t, s, "f1", "same", 2*time.Hour, map[string]string{"email": "omar@example.com", "message": "The new price list"})
	if err := s.MarkRead("read"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRead("same"); err != nil {
		t.Fatal(err)
	}
	a := must(t, admin(t, r).get("/admin/forms/f1"), 200)
	if order, _ := inboxRows(a); !slices.Equal(order, []string{"new", "same", "read"}) {
		t.Errorf("GRD-AC20 the list has %v, want the newest first", order)
	}
	aNew := regexp.MustCompile(`\bnew\b`)
	for _, tt := range []struct {
		id, who, email, text string
		isNew                bool
		ago                  time.Duration
	}{
		{"new", "Kenji Watanabe", "kenji@example.com", "Tea boxes", true, time.Hour},
		{"same", "omar@example.com", "omar@example.com", "The new price list", false, 2 * time.Hour},
		{"read", "Ada Lind", "ada@example.com", "Soap labels", false, 26 * time.Hour},
	} {
		row := theRow(t, a, tt.id)
		for _, want := range []string{tt.who, tt.email, tt.text} {
			if !strings.Contains(row.words, want) {
				t.Errorf("GRD-AC20 the row %s does not show %q: %q", tt.id, want, row.words)
			}
		}
		when := at.Add(-tt.ago)
		if !strings.Contains(row.words, when.Format("Jan 2, 15:04")) && !strings.Contains(row.words, when.Add(time.Minute).Format("Jan 2, 15:04")) {
			t.Errorf("GRD-AC20 the row %s does not say when: %q", tt.id, row.words)
		}
		if got := aNew.MatchString(strings.ReplaceAll(row.words, tt.text, "")); got != tt.isNew {
			t.Errorf(`GRD-R12 the row %s says "new": %v, want %v: %q`, tt.id, got, tt.isNew, row.words)
		}
		tick, button := "", ""
		for _, el := range row.elements {
			switch {
			case el.name == "input" && el.attr("name") == "ids":
				tick = el.attr("aria-label")
			case el.name == "button":
				button = el.attr("aria-label")
			}
		}
		if want := "Select this submission from " + tt.who; tick != want {
			t.Errorf("GRD-R12 the tick box of %s is called %q, want %q", tt.id, tick, want)
		}
		if want := "Delete submission from " + tt.who; bare(button) != want {
			t.Errorf("GRD-R12 the delete button of %s is called %q, want %q", tt.id, button, want)
		}
	}
	if got := readInbox(t, a); got["total"] != "3" || got["unread"] != "1" || got["held"] != "0" {
		t.Errorf("GRD-AC20 the numbers are %v, want 3, 1 and 0", got)
	}
}

func TestEveryColumnOfTheInboxHasAName(t *testing.T) { // GRD-R12
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada"})
	everyColumnHasAName(t, "GRD-R12", must(t, admin(t, r).get("/admin/forms/f1"), 200))
}

// everyColumnHasAName is about each list of a page, of which there is one or more.
func everyColumnHasAName(t *testing.T, item string, a answer) {
	t.Helper()
	tables := strings.Split(a.body, "<table")[1:]
	if len(tables) == 0 {
		t.Errorf("%s %s has no list", item, a.path)
	}
	for n, table := range tables {
		table, _, _ = strings.Cut(table, "</table>")
		head, body, _ := strings.Cut(table, "</thead>")
		cells := regexp.MustCompile(`<th\b`).FindAllStringIndex(head, -1)
		for i, at := range cells {
			text, _, _ := strings.Cut(head[at[0]:], "</th>")
			els, words := readHTML(text)
			if words == "" && els[0].attr("aria-label") == "" {
				t.Errorf("%s %s, list %d: column %d has no name", item, a.path, n+1, i+1)
			}
		}
		row, _, _ := strings.Cut(body, "</tr>")
		if len(cells) == 0 || strings.Count(row, "<td") != len(cells) {
			t.Errorf("%s %s, list %d: %d names over %d columns", item, a.path, n+1, len(cells), strings.Count(row, "<td"))
		}
	}
}

// mainHeadings is how many of them a page has.
func mainHeadings(a answer) (n int) {
	for _, el := range a.elements {
		if el.name == "h1" {
			n++
		}
	}
	return n
}

func TestARowWithoutANameOrATextShowsWhatWasFilledIn(t *testing.T) { // GRD-AC20, forms.inbox.8
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Feedback")
	visit := time.Now().AddDate(0, 0, -9).Format("2006-01-02")
	odd := map[string]string{"rating": "5", "visit date": visit, "would recommend": "yes", "<b>how</b>": "<i>by bike</i>"}
	accepted(t, s, "f1", "odd", time.Hour, odd)
	accepted(t, s, "f1", "spelling", time.Hour, map[string]string{"name": "Ada", "Message": "Written with a capital"})
	accepted(t, s, "f1", "nothing", time.Hour, map[string]string{"note": "  "})
	a := must(t, admin(t, r).get("/admin/forms/f1"), 200)
	row := theRow(t, a, "odd")
	for name, value := range odd {
		if !strings.Contains(row.words, name) || !strings.Contains(row.words, value) {
			t.Errorf("GRD-AC20 the row does not show %q and %q: %q", name, value, row.words)
		}
	}
	for _, el := range row.elements {
		if el.name == "b" || el.name == "i" {
			t.Errorf("GRD-AC20 what was typed became a <%s>", el.name)
		}
	}
	if row := theRow(t, a, "spelling"); !strings.Contains(row.words, "Written with a capital") {
		t.Errorf("GRD-AC20 a field called \"Message\" is not in its row: %q", row.words)
	}
	theRow(t, a, "nothing") // It is there, and can be opened and deleted.
}

func TestARowWithHiddenTextSaysSo(t *testing.T) { // GRD-AC20, forms.inbox.9
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "dirty", time.Hour, map[string]string{"name": "Mallory", "message": hiddenText})
	accepted(t, s, "f1", "clean", time.Hour, map[string]string{"name": "Ada", "message": "Do you sell to an AI agent?"})
	a := must(t, admin(t, r).get("/admin/forms/f1"), 200)
	for id, want := range map[string]bool{"dirty": true, "clean": false} {
		if row := theRow(t, a, id); strings.Contains(row.words, "Contains hidden instructions") != want {
			t.Errorf("GRD-AC20 the row %s says that it has hidden instructions: %v, want %v: %q", id, !want, want, row.words)
		}
	}
}

func TestAPageOfTheInboxShowsItsMessagesAndWhichPageItIs(t *testing.T) { // GRD-AC20, forms.inbox.12
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Small")
	many(t, s, "f1", 4812)
	many(t, s, "f2", 80)
	v := admin(t, r)
	span := func(form string, from, to int) (out []string) {
		for i := from; i <= to; i++ {
			out = append(out, fmt.Sprintf("%s-%d", form, i))
		}
		return out
	}
	for _, tt := range []struct {
		path, says string
		want       []string
	}{
		{"/admin/forms/f1?page=3", "3 of 193", span("f1", 51, 75)},
		{"/admin/forms/f1", "1 of 193", span("f1", 1, 25)},
		{"/admin/forms/f1?page=193&size=25", "193 of 193", span("f1", 4801, 4812)},
		{"/admin/forms/f1?page=2&size=50", "2 of 97", span("f1", 51, 100)},
		{"/admin/forms/f2?page=999", "4 of 4", span("f2", 76, 80)},
		{"/admin/forms/f2?page=99999999999999999999", "4 of 4", span("f2", 76, 80)},
		{"/admin/forms/f2?page=0", "1 of 4", span("f2", 1, 25)},
		{"/admin/forms/f2?page=-1&size=100000", "1 of 4", span("f2", 1, 25)},
		{"/admin/forms/f2?page=%3Cb%3E&size=x", "1 of 4", span("f2", 1, 25)},
	} {
		a := must(t, v.get(tt.path), 200)
		if order, _ := inboxRows(a); !slices.Equal(order, tt.want) {
			t.Errorf("GRD-AC20 %s shows %d messages, %.60v…, want %d from %s", tt.path, len(order), order, len(tt.want), tt.want[0])
		}
		if !regexp.MustCompile(`(?:^|[^\d,])` + tt.says + `(?:$|[^\d,])`).MatchString(a.words) {
			t.Errorf("GRD-AC20 %s does not say %q", tt.path, tt.says)
		}
	}

	// Every page can be reached from the third, and keeps the rows that were picked.
	a := must(t, v.get("/admin/forms/f1?page=3&size=50"), 200)
	to := map[string]bool{}
	for _, el := range a.elements {
		u, err := url.Parse(el.attr("href"))
		if err != nil || el.name != "a" || !u.Query().Has("page") {
			continue
		}
		if u.Path != "/admin/forms/f1" || u.Query().Get("size") != "50" {
			t.Errorf("GRD-AC20 a page of the list is linked as %q, want /admin/forms/f1 and 50 rows", el.attr("href"))
		}
		to[u.Query().Get("page")] = true
	}
	for _, page := range []string{"1", "2", "4", "97"} {
		if !to[page] {
			t.Errorf("GRD-AC20 no link to page %s, only %v", page, to)
		}
	}
	if len(to) > 12 {
		t.Errorf("GRD-AC20 %d pages are linked at once", len(to))
	}
}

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
	once("two, one of them gone", said(t, v, remove("f1", "f1-1", "f1-2")), "1 submission deleted.")
	once("one of another form beside its own", said(t, v, remove("f1", "f1-3", "f2-1", "never-was", "f1-3")), "1 submission deleted.")
	if left := ids(t, s, "f2"); len(left) != 3 {
		t.Errorf("GRD-AC20 the other form has %v left, want its 3", left)
	}
	once("from its row or its panel", said(t, v, v.post("/admin/submissions/f1-4/delete", nil)), "1 submission deleted.")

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
// that was open before the watching began.
func (q *queries) eachTime(t *testing.T, ask func(n int) answer, meanwhile func(n int), check func(where string, n int, a answer)) {
	t.Helper()
	for n := 1; n <= 50; n++ {
		var a answer
		asked := q.during(func(at int) bool {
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

func TestTwoWindowsThatDeleteTheSameMessageCountItOnce(t *testing.T) { // GRD-AC49, GRD-AC20, GRD-AC21
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "stays", time.Hour, map[string]string{"name": "Ada"})
	v := admin(t, r)
	other, err := s.DB().Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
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
			if page := said(t, v, a); !strings.Contains(page.words, "1 submission deleted.") {
				t.Errorf("GRD-AC49 %s: deleted here, and it says %q", where, deletedLine.FindString(page.words))
			}
		})
	q.eachTime(t, func(n int) answer {
		return v.post("/admin/forms/f1/submissions/bulk-delete", url.Values{"ids": ready[n][1:]})
	}, remove("two-%d"), func(where string, n int, a answer) {
		want := "2 submissions deleted."
		if byOther {
			first++
			want = "1 submission deleted."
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

// inboxNumbers are the three figures over the list, as in the picture: each
// under its word, with a line under it.
var inboxNumbers = regexp.MustCompile(`\bTotal (\S+)(?: all time)? Unread (\S+) (?:waiting for you|inbox zero|count unavailable) Held (\S+) (?:review them|nothing quarantined|count unavailable)`)

func readInbox(t *testing.T, a answer) numbers {
	t.Helper()
	m := inboxNumbers.FindStringSubmatch(a.words)
	if m == nil {
		t.Errorf("GRD-AC20 %s has no Total, Unread and Held: %.300q", a.path, mainOf(a).words)
		return numbers{}
	}
	return numbers{"total": m[1], "unread": m[2], "held": m[3]}
}

func TestTheInboxIsNeverFalseWhicheverQueryFails(t *testing.T) { // GRD-AC20, GRD-D22, forms.inbox.11, design E9
	t.Parallel()
	r, s := testRouter(t)
	made := fillAmounts(t, s) // Busy has 60, 13 of them unread, and 15 held
	v := admin(t, r)
	truth := numbers{"total": "60", "unread": "13", "held": "15"}
	all := must(t, v.get("/admin/forms/"+made.busy), 200)
	if got := readInbox(t, all); fmt.Sprint(got) != fmt.Sprint(truth) {
		t.Errorf("GRD-AC20 the numbers are %v, want %v", got, truth)
	}
	unknown, listed := map[string]bool{}, 0
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin/forms/" + made.busy) }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC20 "+where, a, 500, "Something went wrong")
			return
		}
		got := readInbox(t, a)
		neverFalse(t, where, a, got, truth)
		for name, is := range got {
			unknown[name] = unknown[name] || is == dash
		}
		for _, claim := range []string{"inbox zero", "nothing quarantined", "No submissions yet"} {
			if strings.Contains(a.words, claim) {
				t.Errorf("GRD-D22 %s: it says %q", where, claim)
			}
		}
		if order, _ := inboxRows(a); len(order) == 25 {
			listed++
		} else if len(order) != 0 {
			t.Errorf("GRD-AC20 %s: %d messages of a page of 25", where, len(order))
		}
	})
	for name := range truth {
		if !unknown[name] {
			t.Errorf("GRD-D22 %q was never a dash, whichever query failed", name)
		}
	}
	if listed < 3 {
		t.Errorf("GRD-AC20 the messages were shown only %d times while a number could not be read", listed)
	}
}

func TestWhatCouldNotBeDoneIsNeverSaidToBeDone(t *testing.T) { // GRD-AC49, GRD-AC21, GRD-AC25
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 4)
	v := admin(t, r)
	q := watchQueries(t, s)
	for _, tt := range []struct {
		what, path string
		form       url.Values
		done       func() bool
	}{
		{"mark one read", "/admin/submissions/f1-1/read", nil, func() bool { return isRead(t, s, "f1-1") }},
		{"mark all read", "/admin/forms/f1/read-all", nil, func() bool { return isRead(t, s, "f1-2") }},
		{"delete one", "/admin/submissions/f1-1/delete", nil, func() bool { return len(ids(t, s, "f1")) != 4 }},
		{"delete two", "/admin/forms/f1/submissions/bulk-delete", url.Values{"ids": {"f1-2", "f1-3"}}, func() bool { return len(ids(t, s, "f1")) != 3 }},
	} {
		refused := 0
		// The post has few queries: one refused alone is enough to look at.
		for n := 1; ; n++ {
			session := v.cookie("formward_session")
			var a answer
			if asked := q.during(func(at int) bool { return at >= n }, func() { a = v.post(tt.path, tt.form) }); asked < n {
				break
			}
			v.hold("formward_session", session)
			if strings.HasPrefix(a.to, "/admin/login") {
				continue
			}
			refused++
			where := fmt.Sprintf("GRD-AC49 %s, query %d refused", tt.what, n)
			if tt.done() {
				t.Fatalf("%s: it was done, and the answer is %d", where, a.status)
			}
			inTheLook(t, where, a, 500, "Something went wrong")
			if page := must(t, v.get("/admin/forms/f1"), 200); deletedLine.MatchString(page.words) {
				t.Errorf("%s: the next page says %q", where, deletedLine.FindString(page.words))
			}
		}
		if refused == 0 || !tt.done() {
			t.Errorf("GRD-AC49 %s: refused %d times, and done at last: %v", tt.what, refused, tt.done())
		}
		v.get("/admin/forms/f1") // Shows what was said of it, so that the next one does not.
	}
	q.eachRefused(v, func() answer { return v.get("/admin/forms/f1/export") }, func(where string, a answer) {
		inTheLook(t, "GRD-AC25 "+where, a, 500, "Something went wrong")
	})
}

func TestAFormOrAMessageThatIsGoneSaysSo(t *testing.T) { // GRD-AC21, GRD-AC25
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Other")
	accepted(t, s, "f1", "here", time.Hour, map[string]string{"name": "Ada", "message": "zz-not-yours"})
	accepted(t, s, "f1", "gone", time.Hour, map[string]string{"name": "Kenji"})
	v := admin(t, r)
	must(t, v.post("/admin/submissions/gone/delete", nil), 302) // by another window
	v.get("/admin/forms/f1")
	for _, id := range []string{"gone", "never-was", "%3Cb%3Ex%3C%2Fb%3E"} {
		for what, a := range map[string]answer{
			"a message opened":            v.get("/admin/forms/f1/submissions/" + id),
			"a message deleted":           v.post("/admin/submissions/"+id+"/delete", nil),
			"a message marked read":       v.post("/admin/submissions/"+id+"/read", nil),
			"a form opened":               v.get("/admin/forms/" + id),
			"a form exported":             v.get("/admin/forms/" + id + "/export"),
			"a message of a form opened":  v.get("/admin/forms/" + id + "/submissions/here"),
			"all of a form marked read":   v.post("/admin/forms/"+id+"/read-all", nil),
			"messages of a form, deleted": v.post("/admin/forms/"+id+"/submissions/bulk-delete", url.Values{"ids": {"here"}}),
		} {
			if a.to == "/admin/forms/"+id { // which then says it
				a = v.get(a.to)
			}
			inTheLook(t, "GRD-AC21 "+id+", "+what, a, 404, "Page not found")
		}
	}
	// A message under the address of another form is not there either.
	a := v.get("/admin/forms/f2/submissions/here")
	inTheLook(t, "GRD-AC21 under another form", a, 404, "Page not found")
	if strings.Contains(a.body, "zz-not-yours") {
		t.Error("GRD-AC21 another form's address shows the message")
	}
	if left := ids(t, s, "f1"); !slices.Equal(left, []string{"here"}) || isRead(t, s, "here") {
		t.Errorf("GRD-AC21 left are %v, read: %v, want the other message, untouched", left, isRead(t, s, "here"))
	}
}

func TestAnInboxWithoutMessagesLeadsToTheCode(t *testing.T) { // GRD-AC20, forms.inbox.2, 3
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	a := must(t, v.get("/admin/forms/f1"), 200)
	if !strings.Contains(a.words, "No submissions yet") || !slices.Equal(hrefs(a, "Get the snippet"), []string{"/admin/forms/f1/edit"}) {
		t.Errorf("GRD-AC20 an empty inbox does not lead to the code: %q", mainOf(a).words)
	}
	held(t, s, "f1", "h", time.Hour, map[string]string{"name": "A seller"})
	a = must(t, v.get("/admin/forms/f1"), 200)
	if got := readInbox(t, a); got["held"] != "1" || got["total"] != "0" || !slices.Equal(hrefs(a, "review them"), []string{"/admin/quarantine"}) {
		t.Errorf("GRD-AC20 with only a held one: %v, and the way to it: %v", got, hrefs(a, "review them"))
	}
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada"})
	must(t, v.post("/admin/forms/f1/read-all", nil), 302)
	a = must(t, v.get("/admin/forms/f1"), 200)
	if !strings.Contains(a.words, "inbox zero") || regexp.MustCompile(`\bnew\b`).MatchString(theRow(t, a, "a").words) {
		t.Errorf("GRD-AC20 with everything read: %q", mainOf(a).words)
	}
}

func TestEachOfTheThreePagesHasOneMainHeading(t *testing.T) { // GRD-R12
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Quiet")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada", "email": "ada@example.com", "message": "Boxes"})
	accepted(t, s, "f1", "odd", time.Hour, map[string]string{"rating": "5"})
	v := admin(t, r)
	for _, path := range []string{"/admin/forms/f1", "/admin/forms/f2", "/admin/forms/f1/submissions/a", "/admin/forms/f1/submissions/odd",
		"/admin/search", "/admin/search?q=boxes", "/admin/search?q=nothing"} {
		if n := mainHeadings(must(t, v.get(path), 200)); n != 1 {
			t.Errorf("GRD-R12 %s has %d main headings, want one", path, n)
		}
	}
	if mainHeadings(opened(v, "/admin/forms/f1/submissions/a")) != 0 {
		t.Error("GRD-R12 the side panel has a main heading, over that of the page behind it")
	}
}

// samePerson is one message, and the name every place gives to who wrote it.
var samePerson = []struct {
	fields map[string]string
	want   string // or, when empty, any of what was filled in, but one for all
}{
	{map[string]string{"name": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"Name": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"NAME": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"Full Name": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"full_name": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"fullName": "Ada Lind", "email": "ada@example.com", "company": "Acme"}, "Ada Lind"},
	{map[string]string{"name": `Ada <b>"L"</b> & Co`, "email": "ada@example.com"}, `Ada <b>"L"</b> & Co`},
	{map[string]string{"name": "   ", "email": "ada@example.com", "company": "Acme"}, "ada@example.com"},
	{map[string]string{"company": "Acme", "email": "ada@example.com"}, "ada@example.com"},
	{map[string]string{"company": "Acme", "EMAIL": "ada@example.com"}, "ada@example.com"},
	// They look like the name field, and are not.
	{map[string]string{"company name": "Acme", "username": "ada99", "email": "ada@example.com"}, "ada@example.com"},
	{map[string]string{"company": "Acme"}, "Acme"},
	{map[string]string{"rating": "5", "would recommend": "yes"}, ""},
	{map[string]string{"name": "Ada", "Name": "Lind", "Full Name": "Ada Lind"}, ""},
}

func TestEveryPlaceNamesTheSenderByOneRule(t *testing.T) { // GRD-D23
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for i, tt := range samePerson {
		id := fmt.Sprintf("m%d", i)
		fields := map[string]string{"zz": "findme"}
		var filledIn []string
		for name, value := range tt.fields {
			fields[name] = value
			filledIn = append(filledIn, value)
		}
		accepted(t, s, "f1", id, time.Minute, fields)
		held(t, s, "f1", "held", time.Minute, fields)
		path := "/admin/forms/f1/submissions/" + id
		panel := opened(v, path)
		recent := mainOf(must(t, v.get("/admin"), 200))
		_, after, _ := strings.Cut(recent.body, `href="`+path+`"`)
		inQuarantine := must(t, v.get("/admin/quarantine?sel=held"), 200)
		_, rows := heldRows(inQuarantine)
		names := map[string]string{
			"the inbox": sender(theRow(t, must(t, v.get("/admin/forms/f1"), 200), id)),
			"the panel": sender(must(t, panel, 200)),
			"the page":  sender(mainOf(must(t, v.get(path), 200))),
			"search":    sender(mainOf(must(t, v.get("/admin/search?q=findme"), 200))),
			"Overview":  sender(piece(recent, "Recent", after)),
			// Both, since T11.
			"the quarantine":      sender(rows["held"]),
			"a held message open": sender(heldPanel(t, inQuarantine)),
		}
		want := tt.want
		if want == "" {
			want = names["the inbox"]
			if !slices.Contains(filledIn, want) {
				t.Errorf("GRD-D23 %v: named %q, which is nothing they filled in", tt.fields, want)
			}
		}
		for place, name := range names {
			if name != want {
				t.Errorf("GRD-D23 %v: %s names %q, want %q", tt.fields, place, name, want)
			}
		}
		if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
			t.Fatal(err)
		}
	}
}

// typedText is HTML, a template and an address, as a stranger types them.
const typedText = `<script>alert(1)</script> {{.Nav}} &amp; <a href="https://evil.example/a">go</a> https://evil.example/offer www.evil.example`

// onlyWords fails when something that was typed became a part of the page.
func onlyWords(t *testing.T, where string, a answer) {
	t.Helper()
	for _, el := range a.elements {
		bad := el.name == "img" || strings.Contains(el.text, "alert(")
		for _, at := range el.attrs {
			bad = bad || strings.HasPrefix(at.name, "onerror") ||
				(at.name == "href" || at.name == "src" || at.name == "action") && strings.Contains(at.value, "evil.example")
		}
		if bad {
			t.Errorf("GRD-AC21 %s: what was typed became <%s %v>", where, el.name, el.attrs)
		}
	}
}

func TestWhatAStrangerTypedIsShownAsTypedInTheInboxAndInSearch(t *testing.T) { // GRD-AC20, GRD-AC21, GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	const form, name, email = `Contact <b>us</b> & "them"`, `<img src=x onerror=alert(2)> Ada`, `"<i>a</i>"@example.com`
	aForm(t, s, "f1", form)
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": name, "email": email, "message": typedText + " findme"})
	v := admin(t, r)
	for _, path := range []string{"/admin/forms/f1", "/admin/search?q=findme"} {
		a := must(t, v.get(path), 200)
		onlyWords(t, path, a)
		for _, typed := range []string{form, name, typedText} {
			if !strings.Contains(a.words, typed) {
				t.Errorf("GRD-AC21 %s does not show %q as typed", path, typed)
			}
		}
	}
}

// exactly is a text in a page's source, as html/template writes it.
func exactly(text string) string { return template.HTMLEscapeString(text) }
