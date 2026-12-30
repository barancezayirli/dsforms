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
		"every message":             {"f1", ReadAny, TagFilter{}, all, 99, 0, "none2 order lead2 both lead1 none1"},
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
	for name, tag := range map[string]TagFilter{"every message": {}, "a tag": {Key: "sales lead"}, "without a tag": {None: true}} {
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
		all, err := b.TagCounts(form)
		b.must(err)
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
