package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The tags in a form's inbox (T51): on its rows, over the list with how many messages have each, and
// as its filter. Those on an open message are in message_tags_test.go.

// pill is one part of the line over the list, "All" or a tag.
type pill struct {
	name, count, to string
	chosen          bool
}

type pills []pill

// of is the pill of this name, or an empty one.
func (all pills) of(name string) pill {
	i := slices.IndexFunc(all, func(one pill) bool { return one.name == name })
	if i < 0 {
		return pill{}
	}
	return all[i]
}

func (all pills) String() string {
	var out []string
	for _, one := range all {
		text := one.name + " " + one.count
		if one.chosen {
			text = "[" + text + "]"
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

var pillWords = regexp.MustCompile(`^(.+) ([\d,]+|` + dash + `)$`) // a dash where it can't be read

// pillsOf is the line "Filter by tag" of an inbox, from left to right.
func pillsOf(t *testing.T, a answer) (all pills) {
	t.Helper()
	_, line, found := strings.Cut(a.body, `aria-label="Filter by tag"`)
	if !found {
		return nil
	}
	line, _, _ = strings.Cut(line, "</nav>")
	for _, link := range strings.Split(line, "<a ")[1:] {
		link, _, _ = strings.Cut("<a "+link, "</a>")
		els, words := readHTML(link)
		m := pillWords.FindStringSubmatch(strings.Join(strings.Fields(words), " "))
		if m == nil {
			t.Errorf("TAG-AC2 %s: %q in the line of tags is no name with a number", a.path, words)
			continue
		}
		all = append(all, pill{m[1], m[2], els[0].attr("href"), els[0].attr("aria-current") != ""})
	}
	return all
}

// allHave puts a tag on every message of a form, at once.
func allHave(t *testing.T, s *store.Store, form, tag string) {
	t.Helper()
	if _, err := s.DB().Exec("INSERT INTO tags (submission_id, form_id, key, name, tagged_at) SELECT id, form_id, ?, ?, created_at FROM submissions WHERE form_id = ?", tag, tag, form); err != nil {
		t.Fatal(err)
	}
}

// filterOf is the address of a form's inbox with the messages that have a tag.
func filterOf(form, tag string) string {
	return "/admin/forms/" + form + "?" + url.Values{"tag": {tag}}.Encode()
}

// askedFor is what an address asks for, by one name.
func askedFor(address, name string) string {
	at, err := url.Parse(address)
	if err != nil {
		return "(" + err.Error() + ")"
	}
	return at.Query().Get(name)
}

func TestTheInboxShowsTagsWithHowManyHaveThem(t *testing.T) { // TAG-R2, TAG-AC2, picture messages-light
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	many(t, s, "f1", 5)
	many(t, s, "f2", 2)
	hasTags(t, s, "f1-1", "Sales lead")
	hasTags(t, s, "f1-2", "urgent", "big order", "sales lead")
	hasTags(t, s, "f1-3", "SALES LEAD", "big order")
	hasTags(t, s, "f1-5", "sales lead", "seen once") // held below
	hasTags(t, s, "f2-1", "of another form")
	if _, err := s.DB().Exec("UPDATE submissions SET is_held = 1 WHERE id = 'f1-5'"); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	a := must(t, v.get("/admin/forms/f1"), http.StatusOK)
	if got, want := pillsOf(t, a).String(), "[All 4], Sales lead 3, big order 2, urgent 1"; got != want {
		t.Errorf("TAG-AC2 the filter is %q, want %q", got, want)
	}
	if to := pillsOf(t, a).of("All").to; to != "/admin/forms/f1" {
		t.Errorf(`TAG-AC2 "All" leads to %q`, to)
	}
	if !regexp.MustCompile(`<th\b[^>]*>\s*Tags\s*</th>`).MatchString(a.body) {
		t.Error(`TAG-AC2 no column of the list is called "Tags"`)
	}
	for id, want := range map[string][]string{"f1-1": {"Sales lead"}, "f1-2": {"urgent", "big order", "Sales lead"}, "f1-3": {"Sales lead", "big order"}, "f1-4": nil} {
		row, at := theRow(t, a, id), 0
		for _, name := range want {
			next := strings.Index(row.words[at:], name)
			if next < 0 {
				t.Errorf("TAG-AC2 the row %s has not %q in this order: %q", id, want, row.words)
				break
			}
			at += next
		}
		for _, name := range []string{"Sales lead", "big order", "urgent"} {
			if strings.Contains(row.words, name) != slices.Contains(want, name) {
				t.Errorf("TAG-AC2 the row %s shows %q: %q", id, name, row.words)
			}
		}
	}

	one := must(t, v.get(pillsOf(t, a).of("big order").to), http.StatusOK)
	if got, want := pillsOf(t, one).String(), "All 4, Sales lead 3, [big order 2], urgent 1"; got != want {
		t.Errorf("TAG-AC2 filtered by a tag the line is %q, want %q", got, want)
	}
	if order, _ := inboxRows(one); !slices.Equal(order, []string{"f1-2", "f1-3"}) {
		t.Errorf("TAG-AC2 filtered by a tag the list has %v, want f1-2 and f1-3", order)
	}
	if got := readInbox(t, one); got["total"] != "4" || got["unread"] != "4" || got["held"] != "1" {
		t.Errorf("TAG-AC2 the numbers of the whole form are %v with a filter, want 4, 4 and 1", got)
	}
	capitals := must(t, v.get(filterOf("f1", "BIG  Order")), http.StatusOK)
	if order, _ := inboxRows(capitals); len(order) != 2 || !pillsOf(t, capitals).of("big order").chosen {
		t.Errorf("TAG-AC2 the same tag in capitals has %v, and the line is %q", order, pillsOf(t, capitals))
	}

	aForm(t, s, "f3", "Without tags")
	many(t, s, "f3", 2)
	if none := must(t, v.get("/admin/forms/f3"), http.StatusOK); pillsOf(t, none) != nil {
		t.Errorf("TAG-AC2 a form without a tag has the line %q", pillsOf(t, none))
	}
}

func TestReadingAndDeletingStaysInTheFilter(t *testing.T) { // TAG-AC2, TAG-R2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 121)
	for n := 2; n <= 120; n += 2 { // 60 of them: f1-2 is the newest, f1-120 the 60th
		hasTags(t, s, fmt.Sprint("f1-", n), "sales lead")
	}
	v := admin(t, r)
	third := filterOf("f1", "sales lead") + "&page=3"
	page := must(t, v.get(third), http.StatusOK)
	var want []string
	for n := 102; n <= 120; n += 2 {
		want = append(want, fmt.Sprint("f1-", n))
	}
	if order, _ := inboxRows(page); !slices.Equal(order, want) {
		t.Errorf("TAG-AC2 page 3 of the filter has %v, want %v", order, want)
	}
	if !strings.Contains(page.words, "3 of 3") {
		t.Error(`TAG-AC2 page 3 of the filter does not say "3 of 3"`)
	}
	if last, _ := inboxRows(must(t, v.get(filterOf("f1", "sales lead")+"&page=99"), http.StatusOK)); !slices.Equal(last, want) {
		t.Errorf("TAG-AC2 a page after the last of the filter has %v, want those of page 3", last)
	}
	// Whatever leads to a page of the list, or changes how many rows it has, keeps the filter.
	led := 0
	for _, el := range page.elements {
		switch {
		case el.name == "a" && askedFor(el.attr("href"), "page") != "":
			led++
			if askedFor(el.attr("href"), "tag") != "sales lead" {
				t.Errorf("TAG-AC2 a page of the filter is linked as %q", el.attr("href"))
			}
		case el.name == "form" && !strings.EqualFold(el.attr("method"), "post") && fieldsOf(page, el.form).Has("size"):
			led++
			if got := fieldsOf(page, el.form).Get("tag"); got != "sales lead" {
				t.Errorf("TAG-AC2 another number of rows is asked for with the tag %q", got)
			}
		}
	}
	if led < 3 {
		t.Errorf("TAG-AC2 only %d ways lead to another page of the filter", led)
	}

	// From the list to a message, to the ones beside it, and back.
	stays := func(what, address, path string) {
		t.Helper()
		at, _, _ := strings.Cut(address, "?")
		if at != path || askedFor(address, "tag") != "sales lead" {
			t.Errorf("TAG-AC2 %s leads to %q, want %s with the tag", what, address, path)
		}
	}
	link := hrefs(theRow(t, page, "f1-104"), "Person")
	if len(link) != 1 {
		t.Fatalf("TAG-AC2 the row has the links %v to its message", link)
	}
	stays("a row", link[0], "/admin/forms/f1/submissions/f1-104")
	bothWays(t, v, link[0], func(where string, a answer) {
		if at := positionOf.FindString(a.words); at != "52 of 60" {
			t.Errorf("TAG-AC2 %s says %q, want 52 of 60", where, at)
		}
		for name, id := range map[string]string{"Newer": "f1-102", "Older": "f1-106"} {
			to := hrefs(a, name)
			if len(to) != 1 {
				t.Errorf("TAG-AC2 %s: %q leads to %v", where, name, to)
				continue
			}
			stays(where+": "+name, to[0], "/admin/forms/f1/submissions/"+id)
			if askedFor(to[0], "from") != "3" {
				t.Errorf("TAG-AC2 %s: %q forgets page 3: %q", where, name, to[0])
			}
		}
	})
	message := must(t, v.get(link[0]), http.StatusOK)
	back := hrefs(mainOf(message), "Contact")
	if len(back) != 1 {
		t.Fatalf("TAG-AC2 the ways back are %v", back)
	}
	stays("the way back", back[0], "/admin/forms/f1")
	if askedFor(back[0], "page") != "3" {
		t.Errorf("TAG-AC2 the way back forgets page 3: %q", back[0])
	}
	stays("another tag put on it", v.tags(link[0], "urgent").to, "/admin/forms/f1/submissions/f1-104")

	// Deleted where it is read, from its row, and picked.
	deletes := func(a answer, path string) (to string) {
		t.Helper()
		for _, el := range a.elements {
			if el.name == "form" && withoutQuery(el.attr("action")) == path {
				return el.attr("action")
			}
		}
		t.Fatalf("TAG-AC2 %s has no form that goes to %s", a.path, path)
		return ""
	}
	for what, a := range map[string]answer{
		"deleted where it is read": v.post(deletes(message, "/admin/submissions/f1-104/delete"), nil),
		"deleted from its row":     v.post(deletes(page, "/admin/submissions/f1-106/delete"), nil),
		"deleted, picked":          v.post(deletes(page, "/admin/forms/f1/submissions/bulk-delete"), url.Values{"ids": {"f1-108", "f1-110"}}),
	} {
		stays(what, a.to, "/admin/forms/f1")
		if askedFor(a.to, "page") != "3" {
			t.Errorf("TAG-AC2 %s forgets page 3: %q", what, a.to)
		}
	}
	left, _ := inboxRows(must(t, v.get(third), http.StatusOK))
	if want := []string{"f1-102", "f1-112", "f1-114", "f1-116", "f1-118", "f1-120"}; !slices.Equal(left, want) {
		t.Errorf("TAG-AC2 after four were deleted page 3 has %v, want %v", left, want)
	}
}

func TestMarkAllReadMarksWhatTheFilterShows(t *testing.T) { // TAG-AC2 (default)
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Other")
	many(t, s, "f1", 32)
	many(t, s, "f2", 1)
	allHave(t, s, "f1", "sales lead") // more than one page
	allHave(t, s, "f2", "sales lead")
	for _, id := range []string{"f1-31", "f1-32"} { // f1-31 has another tag, and f1-32 none
		if _, err := s.Untag(id, "sales lead", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	hasTags(t, s, "f1-31", "big order")
	if _, err := s.DB().Exec("UPDATE submissions SET is_held = 1 WHERE id = 'f1-30'"); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	unread := func() string {
		return value(t, s.DB(), "SELECT group_concat(id, ' ') FROM (SELECT id FROM submissions WHERE read = 0 ORDER BY id)")
	}
	all := unread()

	// A name that was lost on the way marks nothing, and never every message.
	for _, address := range []string{"?tag=", "?tag=%20", "?tag=" + strings.Repeat("w", 41), "?tag=%3Cb%3E"} {
		if a := v.post("/admin/forms/f1/read-all"+address, nil); a.status != http.StatusNotFound || unread() != all {
			t.Fatalf("TAG-AC2 marking with %q answers %d, want 404, and leaves %q unread", address, a.status, unread())
		}
	}

	press := func(address, says string) answer {
		t.Helper()
		page := must(t, v.get(address), http.StatusOK)
		for _, el := range page.elements {
			if el.name != "form" || withoutQuery(el.attr("action")) != "/admin/forms/f1/read-all" {
				continue
			}
			_, form, _ := strings.Cut(page.body, `action="`+exactly(el.attr("action"))+`"`)
			form, _, _ = strings.Cut(form, "</form>")
			if _, words := readHTML("<form " + form); strings.TrimSpace(words) != says {
				t.Errorf("TAG-AC2 the button of %s says %q, want %q", address, strings.TrimSpace(words), says)
			}
			return v.post(targetOf(address, el), fieldsOf(page, el.form))
		}
		t.Fatalf("TAG-AC2 %s has no button that marks as read", address)
		return answer{}
	}
	a := press(filterOf("f1", "sales lead"), "Mark all with this tag read")
	if withoutQuery(a.to) != "/admin/forms/f1" || askedFor(a.to, "tag") != "sales lead" {
		t.Errorf("TAG-AC2 marked in the filter it leads to %q (%d)", a.to, a.status)
	}
	if got := unread(); got != "f1-30 f1-31 f1-32 f2-1" {
		t.Errorf("TAG-AC2 marked in the filter these are unread: %q, want the held one, the two without the tag, and the one of another form", got)
	}
	if a := press("/admin/forms/f1", "Mark all read"); a.to != "/admin/forms/f1" || unread() != "f1-30 f2-1" {
		t.Errorf("TAG-AC2 marked without a filter it leads to %q, and %q are unread", a.to, unread())
	}
}

func TestAFilterThatFindsNothingSaysSo(t *testing.T) { // TAG-AC2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 3)
	hasTags(t, s, "f1-1", "big order", "urgent")
	v := admin(t, r)
	address := filterOf("f1", "big order")
	link := hrefs(theRow(t, must(t, v.get(address), http.StatusOK), "f1-1"), "Person")
	if len(link) != 1 {
		t.Fatalf("the row has the links %v", link)
	}
	// The last one of the tag loses it where it is read, opened from the filter.
	page := v.lands(v.untags(link[0], "big order"))
	if len(hrefs(page, "Newer"))+len(hrefs(page, "Older")) != 0 || positionOf.MatchString(page.words) {
		t.Errorf("TAG-AC2 a message that left the filter still has a place in it: %q", positionOf.FindString(page.words))
	}
	back := hrefs(mainOf(page), "Contact")
	if len(back) != 1 || askedFor(back[0], "tag") != "big order" {
		t.Fatalf("TAG-AC2 the ways back are %v, want the filter", back)
	}
	for what, address := range map[string]string{"untagged": back[0], "never used": filterOf("f1", "big order") + "&page=3"} {
		a := must(t, v.get(address), http.StatusOK)
		for _, want := range []string{"Nothing has the tag big order", "Open a message to tag it, or see them all."} {
			if !strings.Contains(bare(a.words), want) {
				t.Errorf("TAG-AC2 %s: it does not say %q: %.400q", what, want, mainOf(a).words)
			}
		}
		if strings.Contains(a.words, "No submissions yet") {
			t.Errorf("TAG-AC2 %s: it says that nothing ever came", what)
		}
		if to := hrefs(mainOf(a), "See all messages"); !slices.Equal(to, []string{"/admin/forms/f1"}) {
			t.Errorf(`TAG-AC2 %s: "See all messages" leads to %v`, what, to)
		}
		if got := pillsOf(t, a); got.of("All").count != "3" || got.of("urgent").count != "1" || got.of("All").chosen {
			t.Errorf("TAG-AC2 %s: the line is %q, want All 3 and urgent 1, and All not chosen", what, got)
		}
	}
	// What can be no tag filters by nothing, so no list is shown for it.
	for _, tag := range []string{"", " ", strings.Repeat("w", 41), "<b>zz</b>", "one\ntwo"} {
		a := v.get(filterOf("f1", tag))
		inTheLook(t, fmt.Sprintf("TAG-AC2 the filter %q", tag), a, http.StatusNotFound, "Page not found")
		if order, _ := inboxRows(a); len(order) != 0 {
			t.Errorf("TAG-AC2 the filter %q shows %v", tag, order)
		}
	}
}

func TestAFormWithVeryManyTagsShowsTheMostUsed(t *testing.T) { // TAG-AC2, TAG-R2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 60)
	// 250 tags, each on one message, and one on two. By their names the last are "rare 201" to "rare 250".
	if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 250)
		INSERT INTO tags (submission_id, form_id, key, name) SELECT 'f1-' || (1 + n % 50), 'f1', printf('rare %03d', n), printf('rare %03d', n) FROM i`); err != nil {
		t.Fatal(err)
	}
	hasTags(t, s, "f1-59", "usual")
	hasTags(t, s, "f1-60", "usual")
	v := admin(t, r)
	a := must(t, v.get("/admin/forms/f1"), http.StatusOK)
	got := pillsOf(t, a)
	if len(got) != 201 || got.of("usual").count != "2" || got.of("rare 199").count != "1" || got.of("rare 200").count != "" {
		t.Errorf("TAG-AC2 the line has %d, want All, the usual one and 199 others", len(got))
	}
	if !strings.Contains(a.words, "200 most used") {
		t.Error("TAG-AC2 it does not say that these are the 200 most used alone")
	}
	rare := must(t, v.get(filterOf("f1", "rare 250")), http.StatusOK)
	if order, _ := inboxRows(rare); !slices.Equal(order, []string{"f1-1"}) || strings.Contains(rare.words, "Nothing has the tag") {
		t.Errorf("TAG-AC2 a tag that is not in the line finds %v, want f1-1", order)
	}
	if one := pillsOf(t, rare).of("rare 250"); !one.chosen || one.count != "1" {
		t.Errorf("TAG-AC2 a tag that is not among the most used is not shown as the filter: %+v", one)
	}
	few := must(t, v.get("/admin/forms/f1?tag=usual"), http.StatusOK)
	if order, _ := inboxRows(few); !slices.Equal(order, []string{"f1-59", "f1-60"}) {
		t.Errorf("TAG-AC2 the usual one finds %v", order)
	}
}

func TestTheTagsOfAnInboxAreNeverFalseWhicheverQueryFails(t *testing.T) { // TAG-AC2, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	many(t, s, "f1", 6)
	for _, id := range []string{"f1-1", "f1-3", "f1-5"} {
		hasTags(t, s, id, "sales lead")
	}
	hasTags(t, s, "f1-3", "big order")
	v := admin(t, r)
	q := watchQueries(t, s)
	for address, want := range map[string]struct {
		line string
		rows []string
	}{
		"/admin/forms/f1":            {"[All 6], sales lead 3, big order 1", []string{"f1-1", "f1-2", "f1-3", "f1-4", "f1-5", "f1-6"}},
		filterOf("f1", "sales lead"): {"All 6, [sales lead 3], big order 1", []string{"f1-1", "f1-3", "f1-5"}},
	} {
		shown, noTags, noLine := 0, 0, 0
		q.eachRefused(v, func() answer { return v.get(address) }, func(where string, a answer) {
			if a.status != http.StatusOK {
				inTheLook(t, "TAG-AC2 "+where, a, http.StatusInternalServerError, "Something went wrong")
				return
			}
			shown++
			if order, _ := inboxRows(a); !slices.Equal(order, want.rows) {
				t.Errorf("TAG-AC2 %s: the list has %v, want %v", where, order, want.rows)
				return
			}
			if strings.Contains(a.words, "Nothing has the tag") {
				t.Errorf("TAG-AC2 %s: it says that nothing has the tag", where)
			}
			tagged := strings.Contains(theRow(t, a, "f1-3").words, "sales lead")
			whole := pillsOf(t, a).String() == want.line
			if !tagged {
				noTags++
			}
			if !whole {
				noLine++
			}
			if !(tagged && whole) && !strings.Contains(a.words, notAll) {
				t.Errorf("TAG-AC2 %s: without its tags, or with the line %q, nothing says that something is missing", where, pillsOf(t, a))
			}
		})
		if shown < 4 || noTags == 0 || noLine == 0 {
			t.Errorf("TAG-AC2 %s was shown %d times: %d without the tags of its rows and %d without its line; want each", address, shown, noTags, noLine)
		}
	}
}

func TestTheTagsOfAListAreOneQuestion(t *testing.T) { // TAG-AC2, ORG-AC29
	t.Parallel()
	r, s := testRouter(t)
	for _, form := range []string{"few", "many"} {
		aForm(t, s, form, form)
		many(t, s, form, 25)
		hasTags(t, s, form+"-1", "sales lead")
	}
	for n := range 25 {
		id := fmt.Sprint("many-", n+1)
		hasTags(t, s, id, tenTags()[:9]...)
		hasTags(t, s, id, "sales lead")
	}
	v := admin(t, r)
	q := watchQueries(t, s)
	for _, address := range []string{"/admin/forms/%s", "/admin/forms/%s?tag=sales+lead", "/admin/forms/%[1]s/submissions/%[1]s-1", "/admin/forms/%s/export"} {
		asked := map[string]int{}
		for _, form := range []string{"few", "many"} {
			at := fmt.Sprintf(address, form)
			if a := must(t, v.get(at), http.StatusOK); !strings.Contains(a.body, "sales lead") { // the first time marks as read
				t.Errorf("TAG-R2 %s shows no tag", at)
			}
			asked[form] = q.During(nil, func() { must(t, v.get(at), http.StatusOK) })
		}
		if asked["few"] != asked["many"] || asked["few"] == 0 {
			t.Errorf("ORG-AC29 %s asks %d times with one tag, and %d with 250, want the same", address, asked["few"], asked["many"])
		}
	}
}
