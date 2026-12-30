package mcpserver

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The messages of one tag and those without any, page after page (TAG-AC7): list_submissions takes
// tag, untagged and after, and says in next where the page after this one begins.

// tagOnMessage is a tag as it stands with a message.
type tagOnMessage struct {
	Name    string `json:"name"`
	ByAgent bool   `json:"by_agent"`
}

type aMessage struct {
	ID   string         `json:"id"`
	Tags []tagOnMessage `json:"tags"`
}

type aPage struct {
	Submissions []aMessage `json:"submissions"`
	Next        string     `json:"next"` // "" on the last page
}

func (p aPage) ids() (all []string) {
	for _, one := range p.Submissions {
		all = append(all, one.ID)
	}
	return all
}

// TestAMessageComesWithItsTags from each tool that gives one, in the order they were put there, and
// says which an agent put.
func TestAMessageComesWithItsTags(t *testing.T) { // TAG-AC7, TAG-R4
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	h.tags(t, "Lead", "s2")
	if _, err := h.store.Tag("s2", "Hot", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	session := h.connect(t)
	want := []tagOnMessage{{"Lead", false}, {"Hot", true}}
	for tool, args := range map[string]map[string]any{"list_submissions": {"status": "all"}, "search_submissions": {"query": "pricing"}, "get_submission": {"submission_id": "s2"}} {
		got := decode[struct {
			aPage
			Submission aMessage `json:"submission"`
		}](t, call(t, session, tool, args))
		found := append(got.Submissions, got.Submission)
		i := slices.IndexFunc(found, func(one aMessage) bool { return one.ID == "s2" })
		if i < 0 || !slices.Equal(found[i].Tags, want) {
			t.Errorf("TAG-AC7 %s gives %+v, want s2 with %+v", tool, found, want)
		}
	}
	// One without any says nothing of tags, as before there were some.
	if said := wireText(t, call(t, session, "get_submission", map[string]any{"submission_id": "s1"}).StructuredContent); strings.Contains(said, `"tags"`) {
		t.Errorf("TAG-AC6 a message without a tag is given with tags: %s", said)
	}
}

// TestAnAgentAsksForTheMessagesOfOneTagOrOfNone, beside what it could ask for before.
func TestAnAgentAsksForTheMessagesOfOneTagOrOfNone(t *testing.T) { // TAG-AC7
	t.Parallel()
	h := twoForms(t, "read")
	h.takes(t, "mine", time.Now(), "m1", "m2", "m3", "m4")
	h.takes(t, "theirs", time.Now(), "t1", "t2")
	h.tags(t, "Quote sent", "m1", "m2", "t1")
	h.tags(t, "Hot", "m3")
	if err := h.store.MarkRead("m2"); err != nil {
		t.Fatal(err)
	}
	session := h.connect(t)
	for _, one := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"status": "all", "tag": "Quote sent"}, []string{"m1", "m2"}},
		{map[string]any{"status": "all", "tag": " QUOTE  sent"}, []string{"m1", "m2"}},
		{map[string]any{"status": "all", "tag": "Quote sent", "form_id": "mine"}, []string{"m1", "m2"}},
		{map[string]any{"status": "read", "tag": "Quote sent"}, []string{"m2"}},
		{map[string]any{"tag": "Quote sent"}, []string{"m1"}}, // unread, as ever
		{map[string]any{"status": "all", "tag": "Quote sent", "form_id": "theirs"}, nil},
		{map[string]any{"status": "all", "tag": "Nobody has it"}, nil},
		{map[string]any{"status": "all", "untagged": true}, []string{"m4"}},
		{map[string]any{"status": "all", "untagged": true, "form_id": "theirs"}, nil},
		{map[string]any{"status": "read", "untagged": true}, nil},
		{map[string]any{"status": "all", "untagged": false}, []string{"m1", "m2", "m3", "m4"}},
		{map[string]any{"status": "all"}, []string{"m1", "m2", "m3", "m4"}},
	} {
		got := decode[aPage](t, call(t, session, "list_submissions", one.args))
		if !slices.Equal(got.ids(), one.want) || got.Next != "" {
			t.Errorf("TAG-AC7 asked with %v it gives %q and next %q, want %q and no more", one.args, got.ids(), got.Next, one.want)
		}
	}
	// What can't be meant is refused, and is not answered with every message there is.
	for says, args := range map[string]map[string]any{
		"A tag needs at least one letter or digit.":                     {"status": "all", "tag": "  "},
		"A tag has only letters, digits, blanks and - _ / & . ' in it.": {"status": "all", "tag": "<Lead>"},
		"untagged": {"status": "all", "tag": "Lead", "untagged": true},
		"after":    {"status": "all", "after": "zz-no-place"},
	} {
		if res := call(t, session, "list_submissions", args); !res.IsError || !strings.Contains(resultText(res), says) {
			t.Errorf("TAG-AC7 asked with %v it answers %.300q (an error: %v), want it refused with %q", args, resultText(res), res.IsError, says)
		}
	}
}

// walk asks for page after page until there is none, and does between between two of them.
func walk(t *testing.T, session *mcp.ClientSession, args map[string]any, between func(aPage)) (seen []string) {
	t.Helper()
	args = maps.Clone(args)
	for pages := 0; ; pages++ {
		if pages > 200 {
			t.Fatalf("TAG-AC7 after %d pages with %v there is still a next one", pages, args)
		}
		page := decode[aPage](t, call(t, session, "list_submissions", args))
		seen = append(seen, page.ids()...)
		if page.Next == "" {
			return seen
		}
		if len(page.Submissions) == 0 {
			t.Fatalf("TAG-AC7 with %v a page is empty and says that there are more", args)
		}
		args["after"] = page.Next
		between(page)
	}
}

// TestNoMessageIsMissedPageAfterPage, while new ones come, others go, and the agent tags what it just
// read, so that the page before gets shorter: an agent that sorts an inbox does exactly this. Many
// came in the same second. What was there all the while is given once each, the newest first.
func TestNoMessageIsMissedPageAfterPage(t *testing.T) { // TAG-AC7
	t.Parallel()
	for seed := range uint64(12) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 53))
			h := newHarness(t, "read", "tag")
			if err := h.store.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
				t.Fatal(err)
			}
			start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
			came := 0
			comes := func(at time.Time) string {
				t.Helper()
				id := fmt.Sprintf("m%03d-%04x", came, random.IntN(1<<16))
				came++
				h.takes(t, "contact", at, id)
				return id
			}
			at := map[string]time.Time{}
			untagged, tagged := map[string]bool{}, map[string]bool{}
			for range 40 + random.IntN(20) {
				when := start.Add(-time.Duration(random.IntN(6)) * time.Second) // ten or so in each second
				id := comes(when)
				at[id] = when
				if random.IntN(2) == 0 {
					h.tags(t, "Lead", id)
					tagged[id] = true
				} else {
					untagged[id] = true
				}
			}
			session := h.connect(t)
			size := 1 + random.IntN(7)
			for _, one := range []struct {
				what  string
				args  map[string]any
				there map[string]bool // what is to be seen, but for those that go meanwhile
			}{
				{"without a tag", map[string]any{"status": "all", "untagged": true, "limit": size, "form_id": "contact"}, untagged},
				{"with one", map[string]any{"status": "all", "tag": "lead", "limit": size}, tagged},
			} {
				what := one.what
				var read []string
				newer := map[string]bool{}
				seen := walk(t, session, one.args, func(page aPage) {
					read = append(read, page.ids()...)
					for range random.IntN(3) { // later than any, so that they stand before all
						id := comes(start.Add(time.Duration(came) * time.Second))
						newer[id] = true
						if what == "with one" {
							h.tags(t, "Lead", id)
						}
					}
					if what == "without a tag" { // sorted, as it was read
						decode[taggedAnswer](t, call(t, session, "tag_submissions", map[string]any{"submission_ids": page.ids(), "tag": "Sorted"}))
					}
					// One goes, read or not, and sometimes the very last that was read.
					var left []string
					for id := range one.there {
						if !slices.Contains(read, id) || id == read[len(read)-1] {
							left = append(left, id)
						}
					}
					slices.Sort(left)
					if len(left) == 0 || random.IntN(3) > 0 {
						return
					}
					gone := left[random.IntN(len(left))]
					var err error
					if random.IntN(2) == 0 {
						err = h.store.DeleteSubmission(gone)
					} else {
						_, err = h.store.HoldByHand(gone, "admin", store.NoLimit())
					}
					if err != nil {
						t.Fatal(err)
					}
					delete(one.there, gone)
				})
				count := map[string]int{}
				for i, id := range seen {
					count[id]++
					if newer[id] {
						continue
					}
					if i > 0 && !newer[seen[i-1]] && at[id].After(at[seen[i-1]]) {
						t.Errorf("TAG-AC7 %s, %d to a page: %s stands after an older one", what, size, id)
					}
				}
				for id := range one.there {
					if count[id] != 1 {
						t.Errorf("TAG-AC7 %s, %d to a page: %s was there all the while, and is given %d times", what, size, id, count[id])
					}
				}
				for id, n := range count {
					if n > 1 {
						t.Errorf("TAG-AC7 %s, %d to a page: %s is given %d times", what, size, id, n)
					}
				}
			}
		})
	}
}

// TestWhereAPageEndsIsNoSecretAndNoKey: next, made with one token or for other questions, gives
// nobody a message that they could not list, and says of none that it is there.
func TestWhereAPageEndsIsNoSecretAndNoKey(t *testing.T) { // TAG-R4, TAG-AC7
	t.Parallel()
	h := twoForms(t, "read")
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	h.takes(t, "theirs", at, "t1", "t2", "t3")
	h.takes(t, "mine", at.Add(-time.Hour), "m1", "m2", "m3")
	everything := h.asked(t, map[string]any{FormsKey: FormAccess{All: true}, TokenNameKey: "all"}, "read").connect(t)
	first := decode[aPage](t, call(t, everything, "list_submissions", map[string]any{"status": "all", "limit": 2}))
	if !slices.Equal(first.ids(), []string{"t1", "t2"}) || first.Next == "" {
		t.Fatalf("TAG-AC7 the first page of two is %q, and next %q", first.ids(), first.Next)
	}
	// Going on behind it, whoever may read one form alone has that form's.
	for _, args := range []map[string]any{{"status": "all"}, {"status": "all", "form_id": "theirs"}} {
		args["after"] = first.Next
		res := call(t, h.connect(t), "list_submissions", args)
		want := []string{"m1", "m2", "m3"}
		if args["form_id"] != nil {
			want = nil
		}
		if res.IsError || !slices.Equal(decode[aPage](t, res).ids(), want) {
			t.Errorf("TAG-R4 with the place of another's page and %v it gives %s, want %q", args, resultText(res), want)
		}
	}
	// It is the same place whether or not the message that ended the page is still there.
	if err := h.store.DeleteSubmission("t2"); err != nil {
		t.Fatal(err)
	}
	if got := decode[aPage](t, call(t, everything, "list_submissions", map[string]any{"status": "all", "limit": 2, "after": first.Next})).ids(); !slices.Equal(got, []string{"t3", "m1"}) {
		t.Errorf("TAG-AC7 with the last of the page deleted the next one is %q, want t3 and m1", got)
	}
}

// TestAnAgentIsNotToldOfNoTagsWhereNobodyCouldLook: an agent that asks which have none, to do
// something with them, is told of a failure rather than of all.
func TestAnAgentIsNotToldOfNoTagsWhereNobodyCouldLook(t *testing.T) { // TAG-R4, TAG-AC7, T15-AC2
	t.Parallel()
	h := newHarness(t, "read", "tag")
	h.seed(t)
	h.tags(t, "Lead", "s1", "s2")
	session := h.connect(t)
	asks := map[string]map[string]any{"list_submissions": {"status": "all"}, "search_submissions": {"query": "pricing"}, "get_submission": {"submission_id": "s2"}, "list_tags": {"form_id": "contact"}}
	h.sql(t, "PRAGMA legacy_alter_table = ON", "ALTER TABLE tags RENAME TO zz_tags_away")
	for tool, args := range asks {
		if res := call(t, session, tool, args); !res.IsError {
			t.Errorf("TAG-R4 where the tags can't be read %s answers all the same: %.300q", tool, resultText(res))
		}
	}
	h.sql(t, "ALTER TABLE zz_tags_away RENAME TO tags")
	for tool, args := range asks {
		if res := call(t, session, tool, args); res.IsError || !strings.Contains(resultText(res), "Lead") {
			t.Errorf("TAG-R4 once they can be read %s answers %.300q", tool, resultText(res))
		}
	}
}
