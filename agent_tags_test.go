package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a tag sets off that an agent put on a message (T53 of phase 5; tags-and-agents.md R3, E1 to E3):
// the step for it runs at once and one time, and is noted before it waits.

// startsFrom is an install, or an organization, whose form f1 tells a chat of each message that gets
// the tag Lead, and an agent that may tag there.
type startsFrom struct {
	t *testing.T
	// tag has the agent call tag_submissions, and gives all that it is told.
	tag     func(args map[string]any) string
	in      func(do func(s *store.Store)) // its data
	told    func() int                    // how often the chat was
	settled func()                        // waits until nothing is under way
}

// has puts messages into the inbox.
func (f *startsFrom) has(ids ...string) {
	f.t.Helper()
	f.in(func(s *store.Store) {
		for _, id := range ids {
			accepted(f.t, s, "f1", id, 0, map[string]string{"message": "Tea boxes"})
		}
	})
}

// runs are the runs of a message, as in "done 1": how each stands, and how often it was tried.
func (f *startsFrom) runs(id string) (all []string) {
	f.t.Helper()
	f.in(func(s *store.Store) {
		if err := support.Each(s.DB(), "SELECT state, tries FROM runs WHERE kind = 'slack' AND step_id IN (SELECT id FROM steps WHERE only_tag = 'lead') AND submission_id = '"+id+"'",
			func(row []string) error {
				all = append(all, strings.Join(row, " "))
				return nil
			}); err != nil {
			f.t.Fatal(err)
		}
	})
	return all
}

// becameOf is what an answer of tag_submissions says of each message.
func (f *startsFrom) becameOf(said string) (ok []bool) {
	f.t.Helper()
	_, text, _ := strings.Cut(said, " ")
	var got struct {
		Results []struct {
			OK bool `json:"ok"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		f.t.Fatalf("%v: %.300q", err, said)
	}
	for _, one := range got.Results {
		ok = append(ok, one.OK)
	}
	return ok
}

// forLead is the step for the tag, as somebody made it before any message came.
func forLead(target string) store.Step {
	return store.Step{FormID: "f1", Kind: store.StepSlack, On: true, Target: target, OnlyTag: "Lead", AddedAt: time.Now().Add(-time.Hour)}
}

func onAnInstall(t *testing.T) *startsFrom {
	t.Helper()
	service, work := &chat{}, new(underway.Work)
	r, s := routerWith(t, serverDeps{webhook: service, work: work, cfg: config.Config{MCPEnabled: true}})
	aForm(t, s, "f1", "Quote request")
	if _, err := s.AddStep(forLead("https://hooks.example/zz-lead")); err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Sorter", []string{"tag"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &startsFrom{t: t, in: func(do func(*store.Store)) { do(s) }, told: func() int { return len(service.got()) },
		tag: func(args map[string]any) string {
			status, answer, err := support.Ask(through(r), site, token, "tag_submissions", args)
			if err != nil {
				t.Error(err)
			}
			said, _ := json.Marshal(answer)
			return fmt.Sprint(status, " ", string(said))
		},
		settled: func() {
			ctx, done := context.WithTimeout(context.Background(), support.Hangs)
			defer done()
			if left := work.Wait(ctx); len(left) > 0 {
				t.Fatalf("after %v these are under way: %v", support.Hangs, left)
			}
		}}
}

func onTheService(t *testing.T) (*startsFrom, *tellsAcme) {
	t.Helper()
	f := newTellsAcme(t, nil)
	in := func(do func(*store.Store)) { f.in(f.acme, do) }
	in(func(s *store.Store) {
		if _, err := s.AddStep(forLead("http://hook.example/zz-lead")); err != nil {
			t.Fatal(err)
		}
	})
	token, _, err := f.main.For(f.acme).CreateAPIToken(f.ada.ID, "Sorter", []string{"tag"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &startsFrom{t: t, in: in, told: func() int { return f.times("/zz-lead") }, settled: f.settled,
		tag: func(args map[string]any) string { return f.asks(token, "tag_submissions", args) }}, f
}

// TestATagOfAnAgentStartsItsStepOnce, at once: nothing here looks for steps that are due. The same tag
// again, in capitals, or by several at the same time starts nothing more, and one that is taken away
// undoes nothing.
func TestATagOfAnAgentStartsItsStepOnce(t *testing.T) { // TAG-R3, TAG-AC7, E1, E2, E3
	t.Parallel()
	for where, made := range map[string]func(*testing.T) *startsFrom{
		"an install":  onAnInstall,
		"the service": func(t *testing.T) *startsFrom { f, _ := onTheService(t); return f },
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			f := made(t)
			f.has("m1", "m2", "m3", "other")
			f.in(func(s *store.Store) { held(t, s, "f1", "h1", 0, map[string]string{"message": "casino"}) })
			said := f.tag(map[string]any{"submission_ids": []string{"m1", "h1", "m2", "gone"}, "tag": "Lead"})
			if got := f.becameOf(said); !slices.Equal(got, []bool{true, false, true, false}) {
				t.Fatalf("TAG-AC7 of a message, a held one, a message and one that never was it says %v: %.400s", got, said)
			}
			support.Comes(t, "the chat to be told of the two that have the tag", func() (any, bool) { return f.told(), f.told() == 2 })
			var all sync.WaitGroup
			for _, tag := range []string{"LEAD", " lead ", "Lead", "leaD"} {
				all.Go(func() { f.tag(map[string]any{"submission_ids": []string{"m1", "m2", "m3"}, "tag": tag}) })
			}
			all.Wait()
			f.settled()
			f.tag(map[string]any{"submission_ids": []string{"m1"}, "tag": "Lead", "remove": true})
			f.tag(map[string]any{"submission_ids": []string{"m1"}, "tag": "Lead"})
			f.tag(map[string]any{"submission_ids": []string{"other"}, "tag": "Cold"})
			f.settled()
			if got := f.told(); got != 3 {
				t.Errorf("E2 the chat was told %d times, want once of each of three messages", got)
			}
			for id, want := range map[string][]string{"m1": {"done 1"}, "m2": {"done 1"}, "m3": {"done 1"}, "other": nil, "h1": nil} {
				if got := f.runs(id); !slices.Equal(got, want) {
					t.Errorf("E2 the step for the tag stands so for %s: %q, want %q", id, got, want)
				}
			}
		})
	}
}

// TestAStepStartsAtOnceBesideATagThatWasNotSaved: of three messages one can't be saved, so the call is
// an error. The steps of the other two start all the same, and nothing here looks for steps that are due.
func TestAStepStartsAtOnceBesideATagThatWasNotSaved(t *testing.T) { // TAG-R3, TAG-AC7
	t.Parallel()
	for where, made := range map[string]func(*testing.T) *startsFrom{
		"an install":  onAnInstall,
		"the service": func(t *testing.T) *startsFrom { f, _ := onTheService(t); return f },
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			f := made(t)
			f.has("m1", "m2", "m3")
			f.in(func(s *store.Store) {
				if _, err := s.DB().Exec("CREATE TRIGGER zz_breaks BEFORE INSERT ON tags WHEN NEW.submission_id = 'm2' BEGIN SELECT RAISE(ABORT, 'zz-broke'); END"); err != nil {
					t.Fatal(err)
				}
			})
			said := f.tag(map[string]any{"submission_ids": []string{"m1", "m2", "m3"}, "tag": "Lead"})
			support.Comes(t, "the chat to be told of the two that have the tag", func() (any, bool) { return fmt.Sprint(f.told(), " after ", said), f.told() == 2 })
			f.settled()
			for id, want := range map[string][]string{"m1": {"done 1"}, "m2": nil, "m3": {"done 1"}} {
				if got := f.runs(id); !slices.Equal(got, want) {
					t.Errorf("TAG-R3 the step for the tag stands so for %s: %q, want %q", id, got, want)
				}
			}
		})
	}
}

// TestATagOfAnAgentIsNotedBeforeItIsKept: at each write to the database of the organization the main
// one says that steps are due, so whenever the program ends somebody opens it for them. Of many
// messages that is written once or twice and not for each, and it is gone once all is done.
func TestATagOfAnAgentIsNotedBeforeItIsKept(t *testing.T) { // TAG-R3, TAG-AC5, E1, E58 of phase 4
	t.Parallel()
	f, h := onTheService(t)
	var ids []string
	for n := range 20 {
		ids = append(ids, fmt.Sprintf("m%02d", n))
	}
	f.has(ids...)
	f.settled()
	kept := dbfail.CommitsOf(t, h.file(h.acme))
	f.in(func(s *store.Store) { // on connections that are opened from here on
		s.DB().SetMaxIdleConns(0)
		s.DB().SetMaxIdleConns(2)
	})
	for _, one := range []string{"CREATE TABLE zz_notes (at TEXT)", "CREATE TRIGGER zz_i AFTER INSERT ON steps_due BEGIN INSERT INTO zz_notes VALUES ('in'); END",
		"CREATE TRIGGER zz_u AFTER UPDATE ON steps_due BEGIN INSERT INTO zz_notes VALUES ('up'); END"} {
		if _, err := h.main.DB().Exec(one); err != nil {
			t.Fatal(err)
		}
	}
	waits := newGate(t)
	h.answers("/zz-lead", func(http.ResponseWriter, *http.Request) { waits.wait() })
	var seen sync.Mutex
	writes, unnoted := 0, 0
	kept.Refuse(func() bool {
		var notes int
		err := h.main.DB().QueryRow("SELECT count(*) FROM steps_due WHERE organization_id = ?", h.acme).Scan(&notes)
		seen.Lock()
		defer seen.Unlock()
		if writes++; err != nil || notes == 0 {
			unnoted++
		}
		return false
	})
	if got := f.becameOf(f.tag(map[string]any{"submission_ids": ids, "tag": "Lead"})); len(got) != len(ids) || slices.Contains(got, false) {
		t.Fatalf("TAG-AC7 it says %v of %d messages", got, len(ids))
	}
	if n := value(t, h.main.DB(), "SELECT count(*) FROM zz_notes"); n != "1" && n != "2" {
		t.Errorf("TAG-R3 for %d messages the note is written %s times, want once or twice", len(ids), n)
	}
	if n := value(t, h.main.DB(), "SELECT count(*) FROM steps_due WHERE organization_id = ?", h.acme); n != "1" {
		t.Errorf("TAG-R3 while the steps wait there are %s notes", n)
	}
	waits.letGo()
	h.settled()
	kept.Refuse(nil)
	seen.Lock()
	defer seen.Unlock()
	if writes < len(ids) || unnoted > 0 {
		t.Errorf("TAG-R3 at %d of %d writes nobody was noted to have a step due", unnoted, writes)
	}
	if got := f.told(); got != len(ids) {
		t.Errorf("TAG-R3 the chat was told of %d, want %d", got, len(ids))
	}
	if n := value(t, h.main.DB(), "SELECT count(*) FROM steps_due"); n != "0" {
		t.Errorf("TAG-R3 with nothing left there are %s notes", n)
	}
}
