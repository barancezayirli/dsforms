package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// Which messages a list has by their tags, and how many each tag is on (T47; TAG-R1).

// sorted is a form with six messages in its inbox, tagged as their names say, and one of another
// form. What is held has a tag too.
func sorted(t *testing.T) *box {
	b := inMemoryBox(t)
	for _, id := range []string{"none1", "lead1", "both", "lead2", "order", "none2"} {
		b.comes(id, 99)
	}
	b.tags("lead1", "Sales lead")
	b.tags("both", "Big order", "sales lead")
	b.tags("lead2", "sales lead")
	b.tags("order", "big order")
	b.must(b.MarkRead("lead1"))
	b.comes("spam", 99)
	b.tags("spam", "sales lead", "never seen")
	b.marked("spam")
	b.later()
	b.must(second(b.TakeSubmission(b.typed("other", "f2"), b.limits(99, 99))))
	b.tags("other", "Sales LEAD")
	return b
}

func TestAListHasTheMessagesWithATag(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	all := access.AllForms()
	for name, tc := range map[string]struct {
		form          string
		read          ReadFilter
		tag           TagFilter
		scope         access.FormScope
		limit, offset int
		want          string
	}{
		"every message":             {"f1", ReadAny, AnyTag(), all, 99, 0, "none2 order lead2 both lead1 none1"},
		"one tag":                   {"f1", ReadAny, TagFilter{Key: "sales lead"}, all, 99, 0, "lead2 both lead1"},
		"another":                   {"f1", ReadAny, TagFilter{Key: "big order"}, all, 99, 0, "order both"},
		"and not read":              {"f1", ReadUnread, TagFilter{Key: "sales lead"}, all, 99, 0, "lead2 both"},
		"and read":                  {"f1", ReadRead, TagFilter{Key: "sales lead"}, all, 99, 0, "lead1"},
		"without a tag":             {"f1", ReadAny, TagFilter{None: true}, all, 99, 0, "none2 none1"},
		"the second page":           {"f1", ReadAny, TagFilter{Key: "sales lead"}, all, 2, 2, "lead1"},
		"of every form":             {"", ReadAny, TagFilter{Key: "sales lead"}, all, 99, 0, "other lead2 both lead1"},
		"of the forms somebody has": {"", ReadAny, TagFilter{Key: "sales lead"}, access.OnlyForms([]string{"f2"}), 99, 0, "other"},
		"of a form they have not":   {"f1", ReadAny, TagFilter{Key: "sales lead"}, access.OnlyForms([]string{"f2"}), 99, 0, ""},
		"a tag that none has":       {"f1", ReadAny, TagFilter{Key: "zz"}, all, 99, 0, ""},
		"one of a held one alone":   {"f1", ReadAny, TagFilter{Key: "never seen"}, all, 99, 0, ""},
		"what is no tag":            {"f1", ReadAny, TagFilter{Key: "' OR 1=1 --"}, all, 99, 0, ""},
		"a sign for anything":       {"f1", ReadAny, TagFilter{Key: "%"}, all, 99, 0, ""},
	} {
		got, err := b.ListSubmissionsFiltered(tc.form, tc.read, tc.tag, tc.scope, tc.limit, tc.offset)
		if err != nil || idsOf(got) != tc.want {
			t.Errorf("TAG-R1 %s: the list has %q, %v; want %q", name, idsOf(got), err, tc.want)
		}
	}
}

func TestTheNextMessageIsTheNextOfTheList(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	for name, tag := range map[string]TagFilter{"every message": AnyTag(), "a tag": {Key: "sales lead"}, "without a tag": {None: true}} {
		all, err := b.ListSubmissionsFiltered("f1", ReadAny, tag, access.AllForms(), 99, 0)
		b.must(err)
		list := append(append([]string{""}, subIDs(all)...), "")
		if len(all) < 2 {
			t.Fatalf("%s: the list has %q, so this tests nothing", name, list)
		}
		for i := 1; i <= len(all); i++ {
			newer, older, at, of, err := b.Neighbours("f1", list[i], tag)
			got, want := fmt.Sprint(newer, "<", list[i], "<", older, " ", at, "/", of), fmt.Sprint(list[i-1], "<", list[i], "<", list[i+1], " ", i, "/", len(all))
			if err != nil || got != want {
				t.Errorf("TAG-R1 %s: beside it are %s, %v; want %s", name, got, err, want)
			}
		}
	}
}

func TestHowManyMessagesATagIsOn(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	counts := func(form string) string {
		t.Helper()
		all, _ := b.tagCounts(form)
		var out []string
		for _, one := range all {
			out = append(out, fmt.Sprintf("%s=%s %d", one.Key, one.Name, one.Count))
		}
		return strings.Join(out, ", ")
	}
	b.want("TAG-R1 the tags of the inbox", counts("f1"), "sales lead=Sales lead 3, big order=Big order 2")
	b.want("TAG-R1 those of the other form", counts("f2"), "sales lead=Sales LEAD 1")
	b.want("TAG-R1 those of no form", counts("gone"), "")
	b.untags("lead1", "sales lead")
	b.want("TAG-R1 as many of each, by their names", counts("f1"), "big order=Big order 2, sales lead=Sales lead 2")
	b.release(99, "spam")
	b.want("TAG-R1 with what was given back", counts("f1"), "sales lead=Sales lead 3, big order=Big order 2, never seen=never seen 1")
	b.must(second(b.DeleteSubmissions("f1", []string{"both", "order"})))
	b.want("TAG-R1 with two deleted", counts("f1"), "sales lead=Sales lead 2, never seen=never seen 1")
}

// filters are those of a list, each with what "sorted" has for it in f1, in the order of the ids.
var filters = map[string]struct {
	tag  TagFilter
	want string
}{
	"every message":          {AnyTag(), "both lead1 lead2 none1 none2 order"},
	"one tag":                {TagFilter{Key: "sales lead"}, "both lead1 lead2"},
	"without a tag":          {TagFilter{None: true}, "none1 none2"},
	"a tag that none has":    {TagFilter{Key: "zz"}, ""},
	"one of a held one only": {TagFilter{Key: "never seen"}, ""},
	"what is no tag":         {TagFilter{Key: "' OR 1=1 --"}, ""},
}

func TestAFilterIsCountedAsItIsListed(t *testing.T) { // TAG-AC2, TAG-R2
	t.Parallel()
	b := sorted(t)
	for name, tc := range filters {
		if n, err := b.CountFiltered("f1", tc.tag); err != nil || n != len(strings.Fields(tc.want)) {
			t.Errorf("TAG-AC2 %s: %d messages, %v; want those of %q", name, n, err, tc.want)
		}
	}
	if n, err := b.CountFiltered("f2", TagFilter{Key: "sales lead"}); err != nil || n != 1 {
		t.Errorf("TAG-AC2 the other form has %d with the tag, %v; want 1", n, err)
	}
	if n, err := b.CountFiltered("f1", TagFilter{}); err == nil {
		t.Errorf("TAG-AC2 a filter that names no tag counts %d messages, want an error", n)
	}
}

func TestOnlyWhatAFilterHasIsMarkedAsRead(t *testing.T) { // TAG-AC2 (default)
	t.Parallel()
	read := func(b *box) string {
		all, err := b.ListSubmissionsFiltered("", ReadRead, AnyTag(), access.AllForms(), 99, 0)
		b.must(err)
		ids := subIDs(all)
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}
	for name, tc := range filters {
		b := sorted(t)
		b.must(b.MarkUnread("lead1")) // the one that was read
		if err := b.MarkFilteredRead("f1", tc.tag); err != nil {
			t.Errorf("TAG-AC2 %s: %v", name, err)
		}
		b.want("TAG-AC2 read after marking "+name, read(b), tc.want)
		if held, err := b.GetSubmission("spam"); err != nil || held.Read {
			t.Errorf("TAG-AC2 marking %s: the held one is read: %v, %v", name, held.Read, err)
		}
	}
	b := sorted(t)
	if err := b.MarkFilteredRead("f1", TagFilter{}); err == nil {
		t.Error("TAG-AC2 a filter that names no tag marks messages, want an error")
	}
	b.want("TAG-AC2 read after a filter that names no tag", read(b), "lead1")
}

func TestTheTagsOfMoreMessagesThanOnePage(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	for _, none := range [][]string{nil, {}, {"gone"}} {
		if all, err := b.TagsOf(none); err != nil || len(all) != 0 {
			t.Errorf("TAG-R1 the tags of %q are %v, %v", none, all, err)
		}
	}
	ids := []string{"both", "both"}
	for n := range 40000 { // more than a statement of SQLite takes marks
		ids = append(ids, fmt.Sprint("gone ", n))
	}
	all, err := b.TagsOf(append(ids, "lead1"))
	b.must(err)
	if len(all) != 2 || len(all["both"]) != 2 || len(all["lead1"]) != 1 {
		t.Errorf("TAG-R1 the tags of two among 40,000 are %v", all)
	}
	if !slices.IsSortedFunc(all["both"], func(a, b Tagged) int { return a.At.Compare(b.At) }) {
		t.Errorf("TAG-R1 their order is %v, want that in which they were put there", all["both"])
	}
}

// TestAMessageInAnotherListIsNotBesideIt: whoever opens a message by an address with a tag that it
// has not gets no neighbours of another list.
func TestAMessageInAnotherListIsNotBesideIt(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	newer, older, at, _, err := b.Neighbours("f1", "none1", TagFilter{Key: "sales lead"})
	if err != nil && !errors.Is(err, ErrNotFound) || newer != "" || older != "" || at != 0 {
		t.Errorf("TAG-R1 beside one without the tag are %q and %q at %d, %v", newer, older, at, err)
	}
}

// inUse is what TagCounts says.
type inUse struct {
	Tags []TagCount
	More bool
}

func tagCounts(s *Store, form string) (c inUse, err error) {
	c.Tags, c.More, err = s.TagCounts(form)
	return c, err
}

func (b *box) tagCounts(form string) (all []TagCount, more bool) {
	b.t.Helper()
	c, err := tagCounts(b.Store, form)
	b.must(err)
	return c.Tags, c.More
}

// TestOnlyTheMostUsedTagsAreCounted: an agent can invent one for each message, and a page names 200.
func TestOnlyTheMostUsedTagsAreCounted(t *testing.T) { // TAG-R1, S2
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 9)
	b.comes("m2", 9)
	b.must(second(b.TakeSubmission(b.typed("other", "f2"), b.limits(9, 9))))
	b.comes("spam", 9)
	b.marked("spam")
	on := func(id, form string, from, to int) {
		t.Helper()
		b.must(second(b.DB().Exec("WITH RECURSIVE n(i) AS (SELECT ? UNION ALL SELECT i + 1 FROM n WHERE i < ?) "+
			"INSERT INTO tags (submission_id, form_id, key, name) SELECT ?, ?, printf('tag %03d', i), printf('Tag %03d', i) FROM n", from, to, id, form)))
	}
	on("m1", "f1", 1, 200)
	on("other", "f2", 1, 3)
	on("spam", "f1", 150, 400) // which nobody finds in the inbox
	all, more := b.tagCounts("f1")
	if len(all) != 200 || more {
		t.Errorf("TAG-R1 of 200 there are %d, and more: %v; want all, and no more", len(all), more)
	}
	on("m1", "f1", 201, 205)
	on("m2", "f1", 204, 204)
	all, more = b.tagCounts("f1")
	if len(all) != 200 || !more {
		t.Fatalf("TAG-R1 of 205 there are %d, and more: %v; want 200, and that there are more", len(all), more)
	}
	b.want("TAG-R1 the first of them", fmt.Sprint(all[:2]), "[{tag 204 Tag 204 2} {tag 001 Tag 001 1}]")
	b.want("TAG-R1 the last of them", fmt.Sprint(all[199]), "{tag 199 Tag 199 1}")
	if all, more := b.tagCounts("f2"); len(all) != 3 || more {
		t.Errorf("TAG-R1 of the other form there are %d, and more: %v; want its 3", len(all), more)
	}
}

// TestAFilterThatNamesNoTagIsRefused: whoever asks by a tag, and lost its name on the way, must not
// see every message.
func TestAFilterThatNamesNoTagIsRefused(t *testing.T) { // TAG-R1
	t.Parallel()
	b := sorted(t)
	for what, tag := range map[string]TagFilter{"an empty key": {Key: ""}, "blanks": {Key: "  "}} {
		for _, form := range []string{"f1", ""} {
			if all, err := b.ListSubmissionsFiltered(form, ReadAny, tag, access.AllForms(), 99, 0); err == nil || len(all) > 0 {
				t.Errorf("TAG-R1 by %s the list of %q has %q, %v; want it refused", what, form, idsOf(all), err)
			}
		}
		if newer, older, at, of, err := b.Neighbours("f1", "both", tag); err == nil || newer != "" || older != "" || at != 0 || of != 0 {
			t.Errorf("TAG-R1 by %s beside it are %q and %q, %d of %d, %v; want it refused", what, newer, older, at, of, err)
		}
	}
}
