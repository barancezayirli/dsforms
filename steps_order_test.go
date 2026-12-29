package main

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The order in which the steps of a form are done, once its owner has put them in another one
// (ACT-AC4): on an install, and in an organization of the service.

// threeSteps is a form that tells three addresses, and somebody who may put them in another order.
type threeSteps struct {
	*others
	at     string // where the addresses are
	form   string
	owner  *visitor
	adds   func(step store.Step)
	comes  func(message string)            // it is taken, and its steps go on by themselves
	ended  func()                          // waits until all that was begun is done
	opened func(message string) []stepLine // what its page says of each step
}

func TestAMessageIsDoneInTheOrderThatItsFormHadAsItCame(t *testing.T) { // ACT-AC4, ACT-R1, ACT-R3
	t.Parallel()
	for where, made := range map[string]func(t *testing.T) *threeSteps{"on an install": threeStepsOfAnInstall, "in an organization": threeStepsOfAcme} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			f := made(t)
			kinds := []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook}
			first := newGate(t)
			var mu sync.Mutex
			went := map[string][]string{}
			for _, kind := range kinds {
				f.adds(store.Step{FormID: f.form, Kind: kind, On: true, Target: f.at + "/" + string(kind)})
				f.answers("/"+string(kind), func(_ http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					message := "Second"
					if strings.Contains(string(body), "First") {
						message = "First"
					}
					mu.Lock()
					went[message] = append(went[message], string(kind))
					mu.Unlock()
					if message == "First" && kind == kinds[0] {
						first.wait()
					}
				})
			}
			f.comes("First")
			support.Comes(t, "the first message to be at its first step", func() (any, bool) { return first.came.Load(), first.came.Load() == 1 })

			page := f.owner.theList(f.form)
			page = f.owner.lands(f.owner.presses(page, f.owner.stepAt(page, 3), "Move up"))
			page = f.owner.lands(f.owner.presses(page, f.owner.stepAt(page, 1), "Move down"))
			first.letGo()
			f.ended()
			f.comes("Second")
			f.ended()

			mu.Lock()
			defer mu.Unlock()
			for message, want := range map[string][]string{"First": {"slack", "discord", "webhook"}, "Second": {"webhook", "slack", "discord"}} {
				if !slices.Equal(went[message], want) {
					t.Errorf("ACT-AC4 the steps of the message %q were done in the order %q, want %q", message, went[message], want)
				}
				var says []string
				for _, line := range f.opened(message) {
					for _, kind := range want {
						if strings.Contains(strings.ToLower(line.words), kind) {
							says = append(says, kind)
						}
					}
				}
				if !slices.Equal(says, want) {
					t.Errorf("ACT-AC4 the page of the message %q has its steps in the order %q, want %q", message, says, want)
				}
			}
		})
	}
}

func threeStepsOfAnInstall(t *testing.T) *threeSteps {
	f := newFollowed(t)
	id := func(message string) string {
		return value(t, f.s.DB(), "SELECT id FROM submissions WHERE data LIKE '%' || ? || '%'", message)
	}
	last := ""
	return &threeSteps{others: f.others, at: f.URL, form: "f1", owner: f.v,
		adds: func(step store.Step) { f.has(step) },
		comes: func(message string) {
			must(t, newVisitor(t, f.r).post("/f/f1", url.Values{"message": {message}}), http.StatusFound)
			last = id(message)
		},
		ended:  func() { f.tries(last) },
		opened: func(message string) []stepLine { return f.opens(id(message)).lines },
	}
}

func threeStepsOfAcme(t *testing.T) *threeSteps {
	f := newTellsAcme(t, &postbox.Box{})
	f.addsForm(f.acme, store.Form{ID: "f2", Name: "Quote request"})
	ada := f.as(f.ada, f.acme)
	return &threeSteps{others: f.others, at: "http://hook.example", form: "f2", owner: ada,
		adds: func(step store.Step) {
			f.in(f.acme, func(s *store.Store) {
				if _, err := s.AddStep(step); err != nil {
					t.Error(err)
				}
			})
		},
		comes: func(message string) {
			thanked(t, "a message", writes(t, f.hosted, 1, "/f/f2", chrome, "message="+message))
		},
		ended: f.settled,
		opened: func(message string) []stepLine {
			id := f.ofAcme("SELECT id FROM submissions WHERE form_id = 'f2' AND data LIKE '%' || ? || '%'", message)
			return happenedOn(mainOf(must(t, ada.get(ada.root+"/admin/forms/f2/submissions/"+id), http.StatusOK))).lines
		},
	}
}
