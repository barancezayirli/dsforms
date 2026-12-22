package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// The waitlists, a waitlist's settings and its people (T13). Writing to them is
// in waitlist_write_test.go, and what every page of the task has in common in
// settings_common_test.go.

// aWaitlist makes a waitlist with n people on it: p1@example.com was the first.
func aWaitlist(t *testing.T, s *store.Store, id, name string, n int) {
	t.Helper()
	if err := s.CreateWaitlist(store.Waitlist{ID: id, Name: name}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < @n)
		INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip)
		SELECT @list || '-' || n, @list, 'p' || n || '@example.com', '{}', '' FROM i WHERE @n > 0`, sql.Named("n", n), sql.Named("list", id)); err != nil {
		t.Fatal(err)
	}
}

var personLink = regexp.MustCompile(`/entries/([^/"]+)/delete`)

// peopleOn are the people a page lists, from top to bottom: "#1 p1@example.com".
func peopleOn(a answer) []string {
	order, rows := listRows(a, personLink)
	out := []string{}
	for _, id := range order {
		out = append(out, position.FindString(rows[id].words)+" "+personOf.FindString(rows[id].words))
	}
	return out
}

var (
	position = regexp.MustCompile(`#\d+`)
	personOf = regexp.MustCompile(`\S+@\S+`)
)

// fromTo is what a page should list: the people from one position up to another.
func fromTo(first, last int) []string {
	out := []string{}
	for n := first; n <= last; n++ {
		out = append(out, fmt.Sprintf("#%d p%d@example.com", n, n))
	}
	return out
}

func TestTheWaitlistsShowTheirPeopleAndWhereToGo(t *testing.T) { // GRD-AC27, waitlist.list
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	page := must(t, v.get("/admin/waitlists"), 200)
	if to := hrefs(page, "New waitlist"); len(to) != 0 { // decided for T13: C13
		t.Error("GRD-AC27 without a waitlist two buttons lead to a new one")
	}
	none := mainOf(page)
	for _, says := range []string{"No waitlists yet", "Each person gets a position, and you can write to all of them."} {
		if !strings.Contains(none.words, says) {
			t.Errorf("GRD-AC27 without a waitlist the page does not say %q: %q", says, none.words)
		}
	}
	if !slices.Contains(hrefs(none, "Create a waitlist"), "/admin/waitlists/new") {
		t.Error("GRD-AC27 without a waitlist no button leads to a new one")
	}

	aWaitlist(t, s, "w1", "Workshop places", 54)
	aWaitlist(t, s, "w2", "Spring open day", 27)
	a := must(t, v.get("/admin/waitlists"), 200)
	if !strings.Contains(a.words, "2 waitlists · 81 signups") {
		t.Errorf("GRD-AC27 the page does not say 2 waitlists · 81 signups: %.300q", mainOf(a).words)
	}
	for id, want := range map[string]string{"w1": "Workshop places /w/w1 signups 54", "w2": "Spring open day /w/w2 signups 27"} {
		if !strings.Contains(a.words, want) {
			t.Errorf("GRD-AC27 no card says %q: %.400q", want, mainOf(a).words)
		}
		for _, to := range []string{"/admin/waitlists/" + id, "/admin/waitlists/" + id + "/edit"} {
			if !strings.Contains(a.body, `href="`+to+`"`) {
				t.Errorf("GRD-AC27 no link leads to %s", to)
			}
		}
	}
}

func TestOneWaitlistWithOnePersonIsNoPlural(t *testing.T) { // GRD-AC27, waitlist.list
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 1)
	v := admin(t, r)
	if a := must(t, v.get("/admin/waitlists"), 200); !regexp.MustCompile(`\b1 waitlist · 1 signup\b`).MatchString(a.words) {
		t.Errorf("GRD-AC27 want \"1 waitlist · 1 signup\": %.300q", mainOf(a).words)
	}
}

const (
	typeAName   = "Type a name."
	badRedirect = "Redirect must be a full http(s) URL or a path starting with /."
)

// typedList is what a person filled in for a waitlist, with characters that a
// page could trip over.
func typedList() url.Values {
	return url.Values{"name": {`Workshop "one" <b>now</b> & later`}, "redirect": {"https://shop.example/joined?a=1&b=2"},
		"confirm_subject": {"You are number {{position}} <i>"}, "confirm_body": {"Hi {{name}},\n\n</textarea><b>see you & yours</b>"}}
}

func TestAWaitlistThatCantBeSavedKeepsWhatWasTyped(t *testing.T) { // GRD-AC27, waitlist.new, waitlist.settings, errors
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 2)
	v := admin(t, r)
	before, err := s.ListWaitlists()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/waitlists/new", "/admin/waitlists/w1/edit"} {
		for _, name := range []string{"right", "", "   ", "\t\u00a0\u3000\r\n"} {
			for _, landing := range []string{"right", "shop.example/joined", "javascript:alert(1)"} {
				if name == "right" && landing == "right" {
					continue
				}
				sent, wrong, first := typedList(), map[string]string{}, ""
				if landing != "right" {
					sent.Set("redirect", landing)
					wrong["redirect"], first = badRedirect, "redirect"
				}
				if name != "right" {
					sent.Set("name", name)
					wrong["name"], first = typeAName, "name"
				}
				where := fmt.Sprintf("GRD-AC27 %s with the name %q and the landing page %q", path, name, landing)
				a := v.post(path, sent)
				if a.to != "" || a.status != 200 {
					t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
					continue
				}
				saysWhy(t, where, a, wrong)
				focusOn(t, where, a, first)
				sameFields(t, where+", still on the page", filled(t, a, path), kept(sent))
				if strings.Contains(a.words, "Saved.") {
					t.Errorf("%s: it says \"Saved.\"", where)
				}
				if after, err := s.ListWaitlists(); err != nil || !slices.Equal(after, before) {
					t.Errorf("%s: the waitlists are %+v now, were %+v (%v)", where, after, before, err)
				}
			}
		}
	}
}

func TestANewWaitlistWithOnlyANameSendsNothingToWhoeverJoins(t *testing.T) { // GRD-AC27, waitlist.new
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	page := must(t, v.get("/admin/waitlists/new"), 200)
	focusOn(t, "GRD-AC27 a new waitlist", page, "name")
	form := filled(t, page, "/admin/waitlists/new")
	form.Set("name", "Workshop places")
	made := must(t, v.post("/admin/waitlists/new", form), 302)
	lists, err := s.ListWaitlists()
	if err != nil || len(lists) != 1 {
		t.Fatalf("there are %d waitlists, want 1 (%v)", len(lists), err)
	}
	got := lists[0].Waitlist
	if want := (store.Waitlist{ID: got.ID, Name: "Workshop places", CreatedAt: got.CreatedAt}); got != want {
		t.Errorf("GRD-AC27 the new waitlist is %+v, want %+v: a confirmation that nobody wrote would go out", got, want)
	}
	if want := "/admin/waitlists/" + got.ID + "/edit"; made.to != want {
		t.Errorf("GRD-AC27 after creating it the browser goes to %q, want %q, where the code is", made.to, want)
	}
}

func TestSavedWaitlistSettingsAreSaidOnce(t *testing.T) { // GRD-AC27, waitlist.settings, saved
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 54)
	const path = "/admin/waitlists/w1/edit"
	v := admin(t, r)
	first := must(t, v.get(path), 200)
	if strings.Contains(first.words, "Saved.") {
		t.Error("GRD-AC27 it says \"Saved.\" before anything was")
	}
	// Opened and saved as it is, and then with something in every field.
	for _, sent := range []url.Values{filled(t, first, path), typedList()} {
		a := must(t, v.post(path, sent), 302)
		wl, err := s.GetWaitlist("w1")
		if err != nil {
			t.Fatal(err)
		}
		want := store.Waitlist{ID: "w1", Name: sent.Get("name"), Redirect: sent.Get("redirect"), ConfirmSubject: sent.Get("confirm_subject"), ConfirmBody: sent.Get("confirm_body"), CreatedAt: wl.CreatedAt}
		if wl != want {
			t.Errorf("GRD-AC27 saved is\n%+v\nwant\n%+v", wl, want)
		}
		page := must(t, v.get(a.to), 200)
		if n := strings.Count(page.words, "Saved."); n != 1 {
			t.Errorf("GRD-AC27 the page after saving, %s, says \"Saved.\" %d times, want once", a.to, n)
		}
		sameFields(t, "GRD-AC27 shown after saving", filled(t, page, path), sent)
		if again := must(t, v.get(a.to), 200); strings.Contains(again.words, "Saved.") {
			t.Error("GRD-AC27 it still says \"Saved.\" when the page is opened again")
		}
	}
}

func TestDeletingAWaitlistSaysWhatGoesWithIt(t *testing.T) { // GRD-AC27, waitlist.settings, delete confirm
	t.Parallel()
	r, s := testRouter(t)
	const odd = `Workshop "one" <b>now</b>`
	aWaitlist(t, s, "w1", odd, 54)
	aWaitlist(t, s, "w2", "Spring", 1)
	v := admin(t, r)
	for _, tt := range []struct{ id, title, says string }{
		{"w1", "Delete " + odd + "?", "Its 54 signups and their positions are deleted."},
		{"w2", "Delete Spring?", "Its 1 signup"},
	} {
		title, text := questionBefore(must(t, v.get("/admin/waitlists/"+tt.id+"/edit"), 200), "/admin/waitlists/"+tt.id+"/delete")
		if title != tt.title || !strings.HasPrefix(text, tt.says) || !cantBeUndone.MatchString(text) {
			t.Errorf("GRD-AC27 before %s is deleted it is asked %q, %q; want %q, %q and that it can't be undone", tt.id, title, text, tt.title, tt.says)
		}
	}
	unknown := false
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin/waitlists/w1/edit") }, func(where string, a answer) {
		if a.status != 200 {
			return
		}
		_, text := questionBefore(a, "/admin/waitlists/w1/delete")
		switch {
		case !cantBeUndone.MatchString(text):
			t.Errorf("GRD-AC27 %s: it is asked %q", where, text)
		case !regexp.MustCompile(`\d`).MatchString(text):
			unknown = true
		case !strings.Contains(text, "54"):
			t.Errorf("GRD-D22 %s: it is asked %q", where, text)
		}
	})
	if !unknown {
		t.Error("GRD-D22 the number of signups was always there, whichever query failed: the settings can still be shown")
	}
}

var cantBeUndone = regexp.MustCompile(`This can(?:'t|not) be undone\.`)

func TestAPageOfPeopleIsAlwaysOneThatIsThere(t *testing.T) { // GRD-AC27, waitlist.people
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 45)
	v := admin(t, r)
	for query, want := range map[string]struct {
		people []string
		says   string
	}{
		"":                              {fromTo(1, 25), "1–25 of 45 · Page 1 of 2"},
		"?page=1":                       {fromTo(1, 25), "1–25 of 45 · Page 1 of 2"},
		"?page=2":                       {fromTo(26, 45), "26–45 of 45 · Page 2 of 2"},
		"?page=3":                       {fromTo(26, 45), "26–45 of 45 · Page 2 of 2"},
		"?page=9":                       {fromTo(26, 45), "26–45 of 45 · Page 2 of 2"},
		"?page=99999999999999999999999": {nil, ""}, // any page that is there
		"?page=-1":                      {fromTo(1, 25), "1–25 of 45 · Page 1 of 2"},
		"?page=%3Cb%3E":                 {fromTo(1, 25), "1–25 of 45 · Page 1 of 2"},
	} {
		a := must(t, v.get("/admin/waitlists/w1"+query), 200)
		got := peopleOn(a)
		if want.people == nil {
			want.people, want.says = got, ""
		}
		if len(got) == 0 || !slices.Equal(got, want.people) || !strings.Contains(a.words, want.says) || strings.Contains(a.words, "Nobody yet") {
			t.Errorf("GRD-AC27 %q lists %d people, %.60q, want %d and %q", query, len(got), fmt.Sprint(got), len(want.people), want.says)
		}
		if !regexp.MustCompile(`Signups 45\b`).MatchString(a.words) {
			t.Errorf("GRD-AC27 %q does not say Signups 45: %.300q", query, mainOf(a).words)
		}
	}
}

func TestWithoutPeopleAWaitlistLeadsToItsCode(t *testing.T) { // GRD-AC27, waitlist.people, none
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 0)
	v := admin(t, r)
	for _, path := range []string{"/admin/waitlists/w1", "/admin/waitlists/w1?page=9"} {
		a := must(t, v.get(path), 200)
		if !strings.Contains(a.words, "Nobody yet Put the form on your site, and people show here from number 1.") || !slices.Contains(hrefs(mainOf(a), "Get the form"), "/admin/waitlists/w1/edit") {
			t.Errorf("GRD-AC27 %s does not lead to the code: %q", path, mainOf(a).words)
		}
		if strings.Contains(mainOf(a).body, "number-value") || strings.Contains(a.words, "Signups 0") { // decided for T13: C13
			t.Errorf("GRD-AC27 %s has a card for the number of nobody: %q", path, mainOf(a).words)
		}
	}
}

func TestWhoeverStandsAfterARemovedPersonMovesUp(t *testing.T) { // GRD-AC27
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 30)
	aWaitlist(t, s, "w2", "Other", 3)
	v := admin(t, r)
	page := must(t, v.get("/admin/waitlists/w1?page=2"), 200)
	_, rows := listRows(page, personLink)
	row, there := rows["w1-27"]
	if !there {
		t.Fatalf("GRD-AC27 the second page lists %v, want the 27th person on it", peopleOn(page))
	}
	name := buttonsOf(row)
	if len(name) != 1 || !strings.HasPrefix(name[0], "Remove") || !strings.Contains(name[0], "p27@example.com") {
		t.Errorf("GRD-AC27 the button of a row is called %q, want who it removes", name)
	}
	_, asks := questionBefore(page, removes(page, "w1-27"))
	if !strings.Contains(asks, "p27@example.com") || !regexp.MustCompile(`moves? up`).MatchString(asks) {
		t.Errorf("GRD-AC27 before a person is removed it is asked %q, want who, and that those after them move up", asks)
	}

	after := must(t, said(t, v, v.post(removes(page, "w1-27"), nil)), 200)
	want := []string{"#26 p26@example.com", "#27 p28@example.com", "#28 p29@example.com", "#29 p30@example.com"}
	if got := peopleOn(after); !slices.Equal(got, want) {
		t.Errorf("GRD-AC27 after it the page lists %v, want the same page, %v", got, want)
	}
	if n, err := s.CountEntries("w2"); err != nil || n != 3 {
		t.Errorf("GRD-AC27 the other waitlist has %d people, want 3 (%v)", n, err)
	}

	// The same person again, one who never was, and one of another waitlist.
	for _, id := range []string{"w1-27", "never-was", "w2-1"} {
		inTheLook(t, "GRD-AC27 removing "+id, v.post("/admin/waitlists/w1/entries/"+id+"/delete", nil), 404, "Page not found")
	}
	if n, err := s.CountEntries("w2"); err != nil || n != 3 {
		t.Errorf("GRD-AC27 the other waitlist has %d people, want 3 (%v)", n, err)
	}
	// The last on a page: the one before it is shown.
	aWaitlist(t, s, "w3", "Third", 26)
	last := must(t, v.get("/admin/waitlists/w3?page=2"), 200)
	if got := peopleOn(must(t, said(t, v, v.post(removes(last, "w3-26"), nil)), 200)); len(got) != 25 {
		t.Errorf("GRD-AC27 the only one of a page was removed, and then %d people are listed, want 25", len(got))
	}
}

// removes is the address of the form in the row of a person, as it stands on the page.
func removes(a answer, id string) string {
	for _, el := range a.elements {
		if el.name == "form" && strings.Contains(el.attr("action"), "/entries/"+id+"/delete") {
			return el.attr("action")
		}
	}
	return "/no form removes " + id
}

func TestWhatIsOnAWaitlistThatIsGoneIsNeverBareText(t *testing.T) { // GRD-AC27, GRD-AC28, T5's decisions
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	aWaitlist(t, s, "w2", "Other", 3)
	if err := s.CreateBroadcast(store.Broadcast{ID: "b2", WaitlistID: "w2", Subject: "News", Body: "x"}, []string{"p1@example.com"}); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	must(t, v.post("/admin/waitlists/w1/delete", nil), 302) // by another window
	noName := typedList()
	noName.Set("name", "")
	letter := url.Values{"subject": {"News"}, "body": {"We open soon."}}
	for _, id := range []string{"w1", "never-was", "%3Cb%3Ex%3C%2Fb%3E"} {
		at := "/admin/waitlists/" + id
		for what, a := range map[string]answer{
			"opened": v.get(at), "its settings": v.get(at + "/edit"), "its export": v.get(at + "/export"), "to write to it": v.get(at + "/broadcast"),
			"one of its emails": v.get(at + "/broadcasts/b2"), "saved": v.post(at+"/edit", typedList()), "saved, with a mistake": v.post(at+"/edit", noName),
			"written to": v.post(at+"/broadcast", letter), "deleted": v.post(at+"/delete", nil), "a person removed": v.post(at+"/entries/w2-1/delete", nil),
		} {
			inTheLook(t, "GRD-AC27 "+id+", "+what, a, 404, "Page not found")
		}
	}
	for _, id := range []string{"b2", "never-was"} { // of another waitlist, and of none
		aWaitlist(t, s, "own-"+id, "Own", 0)
		inTheLook(t, "GRD-AC27 the email "+id, v.get("/admin/waitlists/own-"+id+"/broadcasts/"+id), 404, "Page not found")
	}
	var lists, emails int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM waitlist_entries WHERE waitlist_id = 'w2'), (SELECT count(*) FROM broadcasts)").Scan(&lists, &emails); err != nil || lists != 3 || emails != 1 {
		t.Errorf("GRD-AC27 the other waitlist has %d people and %d emails, want 3 and 1 (%v)", lists, emails, err)
	}
}
