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

// The tags on an open message (T51), as planning/design/batch-1 draws them. Those in the list are in
// inbox_tags_test.go, what a tag may be in internal/tags, and what it has a step do in internal/store.

// hasTags puts tags on a message, as a person does.
func hasTags(t *testing.T, s *store.Store, message string, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := s.Tag(message, name, false, time.Now()); err != nil {
			t.Fatalf("tag %s with %q: %v", message, name, err)
		}
	}
}

// tagsOn is the tags that are kept of a message, in the order they were put there.
func tagsOn(t *testing.T, s *store.Store, message string) string {
	t.Helper()
	all, err := s.TagsOf([]string{message})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, one := range all[message] {
		names = append(names, one.Name)
	}
	return strings.Join(names, ", ")
}

// tagForm is the form of an open message that puts a tag on, or, with a name, the one that takes that
// tag off: where it is sent, and what a browser sends with it.
func tagForm(t *testing.T, a answer, takes string) (to string, sends url.Values) {
	t.Helper()
	which := 0
	for _, el := range a.elements {
		if takes == "" && el.name == "input" && el.attr("name") == "add" || takes != "" && el.name == "button" && el.attr("name") == "remove" && el.attr("value") == takes {
			which = el.form
			break
		}
	}
	for _, el := range a.elements {
		if el.name == "form" && el.form == which && which != 0 {
			if !strings.EqualFold(el.attr("method"), "post") {
				t.Errorf("TAG-R1 %s: a tag is sent with %q, want post", a.path, el.attr("method"))
			}
			path, _, _ := strings.Cut(a.path, " ")
			return targetOf(path, el), fieldsOf(a, which)
		}
	}
	t.Fatalf("TAG-R1 %s has no form for %q, but these tags: %q", a.path, takes, removable(a))
	return "", nil
}

// tags types a tag on the page of a message and presses "Add".
func (v *visitor) tags(path, name string) answer {
	v.t.Helper()
	to, sends := tagForm(v.t, must(v.t, v.get(path), http.StatusOK), "")
	sends.Set("add", name)
	return v.post(to, sends)
}

// untags presses the cross of a tag there.
func (v *visitor) untags(path, name string) answer {
	v.t.Helper()
	to, sends := tagForm(v.t, must(v.t, v.get(path), http.StatusOK), name)
	sends.Set("remove", name)
	return v.post(to, sends)
}

// removable is the tags that an open message shows with a cross, in their order.
func removable(a answer) (names []string) {
	for _, el := range a.elements {
		if el.name == "button" && el.attr("name") == "remove" {
			names = append(names, el.attr("value"))
		}
	}
	return names
}

// tenTags are as many as a message has, each as long as one may be.
func tenTags() (names []string) {
	for n := range store.MaxTags {
		names = append(names, strings.Repeat("w", 39)+fmt.Sprint(n))
	}
	return names
}

func TestAMessageShowsItsTagsAndWhichAnAgentSet(t *testing.T) { // TAG-R1, TAG-AC1, picture message-light
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	for _, id := range []string{"none", "three", "ten"} {
		accepted(t, s, "f1", id, time.Hour, map[string]string{"name": "Kenji Watanabe", "email": "kenji@example.com", "message": "Tea boxes with a small window."})
	}
	hasTags(t, s, "three", "urgent")
	if _, err := s.Tag("three", "Sales lead", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	hasTags(t, s, "three", "big order")
	hasTags(t, s, "ten", tenTags()...)
	v := admin(t, r)
	for id, want := range map[string][]string{"none": nil, "three": {"urgent", "Sales lead", "big order"}, "ten": tenTags()} {
		bothWays(t, v, "/admin/forms/f1/submissions/"+id, func(where string, a answer) {
			if got := removable(a); !slices.Equal(got, want) {
				t.Errorf("TAG-AC1 %s shows the tags %q, want %q", where, got, want)
			}
			for _, el := range a.elements {
				if el.name == "button" && el.attr("name") == "remove" && !strings.HasPrefix(bare(el.attr("aria-label")), "Remove tag "+el.attr("value")) {
					t.Errorf("TAG-AC1 %s: the cross of %q is called %q", where, el.attr("value"), el.attr("aria-label"))
				}
				if el.name == "input" && el.attr("name") == "add" && (el.attr("aria-label") != "New tag" || el.attr("placeholder") != "New tag") {
					t.Errorf("TAG-AC1 %s: the field for a tag is called %q and shows %q, want New tag", where, el.attr("aria-label"), el.attr("placeholder"))
				}
			}
			if n := strings.Count(a.words, "by agent"); (n == 1) != (id == "three") || n > 1 || n == 1 && !strings.Contains(a.words, "Sales lead by agent") {
				t.Errorf(`TAG-R1 %s says "by agent" %d times; an agent set "Sales lead" of "three" alone: %q`, where, n, a.words)
			}
			if id == "ten" {
				return // whether there is a field for an eleventh, which is refused, is no matter here
			}
			tagForm(t, a, "")
			text, tags, check := strings.Index(a.words, "Tea boxes"), strings.Index(a.words, " tags "), strings.Index(a.words, "Spam check")
			if text < 0 || tags < text || check < tags {
				t.Errorf("TAG-AC1 %s: the text is at %d, the tags at %d and the spam check at %d, want that order", where, text, tags, check)
			}
		})
	}
}

func TestATagIsPutOnAndTakenOffWhereAMessageIsRead(t *testing.T) { // TAG-R1, TAG-AC1, TAG-AC5, E2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada"})
	accepted(t, s, "f1", "b", time.Hour, map[string]string{"name": "Kenji"})
	v := admin(t, r)
	const path = "/admin/forms/f1/submissions/a"
	is := func(what string, a answer, want ...string) {
		t.Helper()
		if a.to != path {
			t.Errorf("TAG-AC1 %s leads to %q (%d), want %q", what, a.to, a.status, path)
		}
		if page := v.lands(a); !slices.Equal(removable(page), want) {
			t.Errorf("TAG-AC1 %s, the page shows %q, want %q", what, removable(page), want)
		}
		if got := tagsOn(t, s, "a"); got != strings.Join(want, ", ") {
			t.Errorf("TAG-R1 %s, it is kept with %q, want %q", what, got, want)
		}
	}
	is("the first one", v.tags(path, "Big order"), "Big order")
	is("a second one, with blanks around it", v.tags(path, "  sales lead "), "Big order", "sales lead")
	is("the first again, in other letters", v.tags(path, "BIG  order"), "Big order", "sales lead")
	all, err := s.TagsOf([]string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all["a"] {
		if one.ByAgent {
			t.Errorf("TAG-R1 a person put %q there, and it is kept as set by an agent", one.Name)
		}
	}
	to, sends := tagForm(t, must(t, v.get(path), http.StatusOK), "Big order")
	sends.Set("remove", "Big order")
	is("taken off", v.post(to, sends), "sales lead")
	is("taken off once more, from a page of before", v.post(to, sends), "sales lead")
	if got := tagsOn(t, s, "b"); got != "" {
		t.Errorf("TAG-R1 another message has %q", got)
	}
}

func TestATagThatIsRefusedSaysWhy(t *testing.T) { // TAG-R1, E5, E6
	t.Parallel()
	const letters = "A tag has only letters, digits, blanks and - _ / & . ' in it."
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada"})
	accepted(t, s, "f1", "ten", time.Hour, map[string]string{"name": "Kenji"})
	hasTags(t, s, "a", "big order")
	hasTags(t, s, "ten", tenTags()...)
	held(t, s, "f1", "held", time.Hour, map[string]string{"name": "A seller"})
	accepted(t, s, "f1", "gone", time.Hour, map[string]string{"name": "Omar"})
	if err := s.DeleteSubmission("gone"); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for _, tt := range []struct{ id, name, says string }{
		{"a", "", "A tag needs at least one letter or digit."},
		{"a", " . ", "A tag needs at least one letter or digit."},
		{"a", strings.Repeat("ä", 41), "A tag has 40 characters at most."},
		{"a", "one\ntwo", letters},
		{"a", "<b>zz-typed</b>", letters},
		{"a", "https://zz-typed.example", letters},
		{"a", "zz\u202etyped", letters},
		{"ten", "an eleventh", "A message has 10 tags at most."},
		{"held", "sales lead", "A message that is held as spam takes no tag."},
	} {
		had := tagsOn(t, s, tt.id)
		a := v.lands(v.post("/admin/submissions/"+tt.id+"/tag", url.Values{"add": {tt.name}}))
		if !strings.Contains(a.words, tt.says) {
			t.Errorf("TAG-R1 %q for %s: the page (%d) does not say %q: %.400q", tt.name, tt.id, a.status, tt.says, mainOf(a).words)
		}
		onlyWords(t, "TAG-R1 "+tt.name, a)
		if now := tagsOn(t, s, tt.id); now != had {
			t.Errorf("TAG-R1 %q for %s was refused, and it has %q now instead of %q", tt.name, tt.id, now, had)
		}
		if again := v.get("/admin/forms/f1"); strings.Contains(again.words, tt.says) {
			t.Errorf("TAG-R1 %q for %s: the page after it still says so", tt.name, tt.id)
		}
	}
	if a := must(t, v.post("/admin/submissions/ten/tag", url.Values{"add": {strings.ToUpper(tenTags()[3])}}), http.StatusSeeOther); a.to != "" && strings.Contains(v.lands(a).words, "at most") {
		t.Error("TAG-AC5 one that is there already is refused as an eleventh")
	}
	for _, id := range []string{"gone", "never"} {
		for _, form := range []url.Values{{"add": {"sales lead"}}, {"remove": {"sales lead"}}} {
			if a := v.post("/admin/submissions/"+id+"/tag", form); a.status != http.StatusNotFound {
				t.Errorf("TAG-R1 %v for a message that is %s answers %d, want 404", form, id, a.status)
			}
		}
	}
}

// oddTags are as odd as E6 allows: what would be a tag of HTML, another part of an address, a way to
// another folder or a formula, were it written as it is.
var oddTags = []string{"&ltimg src/onerror&gt", "a&size", "../../rules", "-1/2", "'' onclick'", "&amp", "O'Neill & Sons", "ZÜRICH.x"}

func TestAnOddTagIsShownAsItIsTyped(t *testing.T) { // TAG-R2, TAG-AC2, E6
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for n, name := range oddTags {
		accepted(t, s, "f1", fmt.Sprint("m", n), time.Duration(n+1)*time.Hour, map[string]string{"name": "Ada"})
		path := fmt.Sprint("/admin/forms/f1/submissions/m", n)
		if a := v.tags(path, name); a.status != http.StatusSeeOther {
			t.Fatalf("TAG-R2 %q is not taken (%d)", name, a.status)
		}
		bothWays(t, v, path, func(where string, a answer) {
			onlyWords(t, where, a)
			if got := removable(a); !slices.Equal(got, []string{name}) || !strings.Contains(a.words, name) {
				t.Errorf("TAG-R2 %s shows the tags %q, want %q as typed", where, got, name)
			}
		})
	}
	all := must(t, v.get("/admin/forms/f1"), http.StatusOK)
	onlyWords(t, "the inbox", all)
	shown := pillsOf(t, all)
	for n, name := range oddTags {
		id, pill := fmt.Sprint("m", n), shown.of(name)
		if pill.count != "1" {
			t.Errorf("TAG-R2 the filter %q has %q messages, want 1, of %v", name, pill.count, shown)
			continue
		}
		if row := theRow(t, all, id); !strings.Contains(row.words, name) {
			t.Errorf("TAG-R2 the row of %s does not show %q: %q", id, name, row.words)
		}
		one := must(t, v.get(pill.to), http.StatusOK)
		if order, _ := inboxRows(one); !slices.Equal(order, []string{id}) {
			t.Errorf("TAG-R2 the filter %q, %s, shows %q, want %s", name, pill.to, order, id)
		}
		if to := v.untags("/admin/forms/f1/submissions/"+id, name); to.status != http.StatusSeeOther || tagsOn(t, s, id) != "" {
			t.Errorf("TAG-R2 %q can't be taken off: %d, and %s has %q", name, to.status, id, tagsOn(t, s, id))
		}
	}
}

var tagsUnread = regexp.MustCompile(`(?i)\btags can.t be read\b`)

func TestAMessageWhoseTagsCantBeReadSaysSo(t *testing.T) { // TAG-AC1, GRD-AC21
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada", "message": "Is it still there?"})
	hasTags(t, s, "a", "big order")
	v := admin(t, r)
	const path = "/admin/forms/f1/submissions/a"
	if a := must(t, v.get(path), http.StatusOK); tagsUnread.MatchString(a.words) || !slices.Equal(removable(a), []string{"big order"}) {
		t.Errorf("TAG-AC1 with nothing refused it shows the tags %q", removable(a))
	}
	q := watchQueries(t, s)
	for _, ask := range []func() answer{func() answer { return v.get(path) }, func() answer { return opened(v, path) }} {
		unread := 0
		q.eachRefused(v, ask, func(where string, a answer) {
			if a.status != http.StatusOK {
				return // TestAMessageIsNeverFalseWhicheverQueryFails
			}
			if says := tagsUnread.MatchString(a.words); says == (len(removable(a)) == 1) || says && !strings.Contains(a.words, notAll) {
				t.Errorf("TAG-AC1 %s: it shows the tags %q, and that they can't be read: %v", where, removable(a), says)
			} else if says {
				unread++
			}
		})
		if unread == 0 {
			t.Error("TAG-AC1 whichever query failed, its tags were never said to be unread")
		}
	}
}

// TestATagThatIsNotKeptIsNotSaidToBe: whichever query of the press fails, the answer is that
// something went wrong and nothing changed, or that it leads on and the change is kept. What is asked
// after that, such as which steps wait, changes the answer no more.
func TestATagThatIsNotKeptIsNotSaidToBe(t *testing.T) { // TAG-R1, GRD-AC49, E1
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada"})
	v := admin(t, r)
	q := watchQueries(t, s)
	for _, tt := range []struct {
		what        string
		form        url.Values
		before, now string
	}{
		{"a tag put on", url.Values{"add": {"big order"}}, "", "big order"},
		{"a tag taken off", url.Values{"remove": {"big order"}}, "big order", ""},
	} {
		// Pressed once with nothing refused, which says how many queries there are to refuse.
		press := func() (a answer) { return v.post("/admin/submissions/a/tag", tt.form) }
		var a answer
		asks := q.During(nil, func() { a = press() })
		if a.status != http.StatusSeeOther || tagsOn(t, s, "a") != tt.now {
			t.Fatalf("TAG-R1 %s: %d, and the tags are %q", tt.what, a.status, tagsOn(t, s, "a"))
		}
		if steps := slices.ContainsFunc(q.Who(), func(one string) bool { return strings.Contains(one, ".runsOf ") }); steps != (tt.now != "") {
			t.Errorf("TAG-AC5 %s: the steps that wait are asked for: %v; only a tag that is put on has any wait\n%s", tt.what, steps, strings.Join(q.Who(), "\n"))
		}
		back := func() {
			var err error
			if tt.before == "" {
				_, err = s.Untag("a", tt.now, time.Now())
			} else {
				_, err = s.Tag("a", tt.before, false, time.Now())
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		q.Unwatched(back)
		failed := 0
		for n := 1; n <= asks; n++ {
			q.During(func(at int) bool { return at >= n }, func() { a = press() })
			where := fmt.Sprintf("GRD-AC49 %s, all from query %d of %d on refused", tt.what, n, asks)
			kept := tagsOn(t, s, "a") == tt.now
			if kept {
				q.Unwatched(back)
			}
			if v.uncheckedSignIn(a) {
				continue
			}
			if !kept {
				failed++
				inTheLook(t, where, a, http.StatusInternalServerError, "Something went wrong")
			} else if a.status != http.StatusSeeOther {
				t.Errorf("%s: it is kept, and the answer is %d", where, a.status)
			}
		}
		press() // the next one begins where this one ends
		if failed == 0 {
			t.Errorf("GRD-AC49 %s: it never failed, so this tests nothing", tt.what)
		}
	}
}

// TestAMemberTagsUntilSheIsRemoved: on hosted a member may tag, as she may mark (design §3), and what she
// sends from a page that is still open after she was removed does nothing.
func TestAMemberTagsUntilSheIsRemoved(t *testing.T) { // TAG-AC3, TAG-R1, ORG-AC14
	t.Parallel()
	h := withForms(t)
	mia := h.as(h.mia, h.acme)
	has := func() (tags string) {
		h.in(h.acme, func(s *store.Store) { tags = tagsOn(t, s, "zz-acme-1") })
		return tags
	}
	path := mia.root + "/admin/forms/zz-acme-f/submissions/zz-acme-1"
	if page := mia.lands(mia.tags(path, "sales lead")); page.status != http.StatusOK || !slices.Contains(removable(page), "sales lead") || has() != "sales lead" {
		t.Fatalf("TAG-AC3 a member tags: %d, the page shows %q and it is kept with %q", page.status, removable(page), has())
	}
	open := must(t, mia.get(path), http.StatusOK)
	adds, add := tagForm(t, open, "")
	add.Set("add", "zz-late")
	takes, take := tagForm(t, open, "sales lead")
	take.Set("remove", "sales lead")
	h.settled()
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	for what, a := range map[string]answer{"a tag": mia.post(adds, add), "taking one off": mia.post(takes, take)} {
		inTheLook(t, "TAG-AC3 "+what+", sent by whoever was removed", a, http.StatusNotFound, "Page not found")
	}
	if got := has(); got != "sales lead" {
		t.Errorf("TAG-AC3 after whoever was removed sent two the message has %q, want what it had", got)
	}
}
