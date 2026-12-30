package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tools that set up a form (T54 of phase 5), where the end of a call has to be seen from inside. What they do
// is in agent_setup_test.go and the files beside it, in the root package.

// setsUpWhole is a call of each tool that changes something, for the form "own", in as many parts as it takes.
var setsUpWhole = map[string]map[string]any{
	"create_form": {"name": "Orders", "title": "Ask us", "thanks": "Soon", "colours": "dark", "spam_threshold": 3, "only_these_fields": true, "fields": []map[string]any{{"name": "email", "kind": "email", "required": true}, {"name": "message", "kind": "long"}}},
	"change_form": {"form_id": "own", "name": "Orders", "title": "Ask us", "thanks": "Soon", "colours": "dark", "spam_threshold": 3, "trap": "zz_trap", "only_these_fields": true, "fields": []map[string]any{{"name": "email", "kind": "email", "required": true}, {"name": "message", "kind": "long"}}},
	"add_action":  {"form_id": "own", "kind": "webhook", "to": "https://hooks.example.com/orders", "tag": "Lead"},
	"set_freebie": {"form_id": "own", "link": "https://boxworks.example/prices", "link_name": "Prices", "subject": "Your price list", "text": "Here it is."},
}

// setUp is what there is, but for the ids and the times that differ each time.
func (h *harness) setUp(t *testing.T) (is string) {
	t.Helper()
	if err := h.store.DB().QueryRow(`SELECT (SELECT group_concat(one, char(10)) FROM (SELECT name || '|' || ready_title || '|' || ready_thanks || '|' || ready_colours || '|' || spam_threshold || '|' || trap || '|' || chosen_fields || '|' ||
			(SELECT count(*) || coalesce(max(name || kind || required), '') FROM form_fields WHERE form_id = forms.id) AS one FROM forms ORDER BY one)) || char(10) ||
		(SELECT count(*) || coalesce(max(target || waits || only_tag), '') FROM steps) || char(10) ||
		(SELECT count(*) || coalesce(max(name || subject || body || link || link_waits || link_name || (link_at <> '')), '') FROM freebies)`).Scan(&is); err != nil {
		t.Fatal(err)
	}
	return is
}

// TestAnAgentThatHangsUpWhileItSetsUpLeavesAllOrNothing, at whichever query it does.
func TestAnAgentThatHangsUpWhileItSetsUpLeavesAllOrNothing(t *testing.T) { // TAG-R5, TAG-AC8
	t.Parallel()
	for tool, args := range setsUpWhole {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			own := func() *harness {
				h := newHarness(t, "setup")
				if err := h.store.CreateForm(store.Form{ID: "own", Name: "Mine"}); err != nil {
					t.Fatal(err)
				}
				return h
			}
			h := own()
			before := h.setUp(t)
			if res := call(t, h.connect(t), tool, args); res.IsError {
				t.Fatalf("TAG-AC8 %s is refused: %.300s", tool, resultText(res))
			}
			whole, left := h.setUp(t), 0
			for n := 1; ; n++ {
				h := own()
				ctx, hangUp := context.WithCancel(context.Background())
				var within context.Context
				ended := make(chan struct{}, 1)
				h.server.byScope[serverKey(ParseScopes([]string{"setup"}), false)]().AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
					return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
						if method != "tools/call" {
							return next(ctx, method, req)
						}
						within = ctx
						defer func() { ended <- struct{}{} }()
						return next(ctx, method, req)
					}
				})
				session, q := h.connect(t), dbfail.Watch(t, h.store.DB())
				gone := false
				asked := q.During(func(at int) bool {
					if at == n {
						gone = true
						hangUp()
						select {
						case <-within.Done():
						case <-time.After(support.Hangs):
							t.Error("TAG-R5 the tool is not told that the agent hung up")
						}
					}
					return false
				}, func() {
					_, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args}) // nobody reads it
					select {
					case <-ended:
					case <-time.After(support.Hangs):
						t.Errorf("TAG-R5 %v after the agent hung up at query %d the tool still works", support.Hangs, n)
					}
				})
				hangUp()
				if !gone || asked == 0 {
					break
				}
				left++
				if now := h.setUp(t); now != before && now != whole {
					t.Errorf("TAG-R5 the agent hangs up at query %d, and there is\n%s\nwant\n%s\nor\n%s", n, now, whole, before)
				}
			}
			if left < 2 {
				t.Errorf("TAG-R5 %s has %d queries at which an agent can hang up: this tests little", tool, left)
			}
		})
	}
}

// TestARefusalWithoutATextEndsWithItsTitle, and with no blank: a plan for no form at all has nothing more to say.
func TestARefusalWithoutATextEndsWithItsTitle(t *testing.T) { // D5 of the end of phase 5, TAG-R5, E14
	t.Parallel()
	for _, tt := range []struct {
		used, of int
		want     string
	}{{0, 0, "You use 0 of 0 forms."}, {2, 2, "You use 2 of 2 forms. The forms you have keep working."}} {
		full := &plan.FullError{Room: plan.Room{Limit: plan.Forms, Used: tt.used, Of: tt.of}}
		h := newHarnessOpts(t, Options{Setup: Setup{Make: func(bool, string, func() error) error { return full }}}, "test-token", "setup")
		res := call(t, h.connect(t), "create_form", map[string]any{"name": "Orders"})
		if got := resultText(res); !res.IsError || got != tt.want {
			t.Errorf("D5 with %d of %d forms the agent is told %q, want %q", tt.used, tt.of, got, tt.want)
		}
	}
}

// TestTheNameOfAnAgentIsCutBetweenSigns beside what it set up, and is not said to go on.
func TestTheNameOfAnAgentIsCutBetweenSigns(t *testing.T) { // D4 of the end of phase 5, TAG-R6, T58
	t.Parallel()
	const of = ", an agent of admin"
	fits := strings.Repeat("a", maxAgentName-len(of))
	for name, want := range map[string]string{
		fits:       fits + of,
		fits + "a": (fits + "a" + of)[:maxAgentName],
		strings.Repeat("a", maxAgentName-1) + "e\u0301 and more": strings.Repeat("a", maxAgentName-1),
	} {
		h := newHarnessNamed(t, name, "setup")
		h.sql(t, "INSERT INTO forms (id, name) VALUES ('own', 'Mine')")
		if res := call(t, h.connect(t), "add_action", map[string]any{"form_id": "own", "kind": "webhook", "to": "https://hooks.example.com/orders"}); res.IsError {
			t.Fatal(resultText(res))
		}
		all, err := h.store.Steps("own")
		if err != nil || len(all) != 1 {
			t.Fatalf("the actions are %+v, %v", all, err)
		}
		if got := all[0].AddedBy; got != want {
			t.Errorf("T58 of an agent with a name of %d letters is kept %+q, want %+q", len([]rune(name)), got, want)
		}
	}
}

// TestAnActionToAWaitlistThatIsGoneSaysSo, as the list of the page does. A token for some forms is told of no
// waitlist, and so not that one is gone.
func TestAnActionToAWaitlistThatIsGoneSaysSo(t *testing.T) { // TAG-R5, ACT-R11, E13
	t.Parallel()
	for whose, tc := range map[string]struct {
		forms       FormAccess
		there, gone string
	}{
		"a token for every form": {FormAccess{All: true}, "Spring places", "This waitlist is gone"},
		"a token for this form":  {FormAccess{IDs: []string{"contact"}}, "A waitlist", "A waitlist"},
	} {
		t.Run(whose, func(t *testing.T) {
			t.Parallel()
			h := newHarnessFull(t, Options{}, "test-token", tc.forms, "setup")
			h.seed(t)
			if err := h.store.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Spring places"}); err != nil {
				t.Fatal(err)
			}
			id := h.has(t, "contact", store.StepWaitlist, "w1")
			session := h.connect(t)
			goesTo := func() string {
				t.Helper()
				for _, one := range decode[getFormOut](t, call(t, session, "get_form", map[string]any{"form_id": "contact"})).Actions {
					if one.ActionID == id {
						return one.GoesTo
					}
				}
				t.Fatal("the action is not on the form")
				return ""
			}
			if got := goesTo(); got != tc.there {
				t.Errorf("TAG-R5 while the waitlist is there the action goes to %q, want %q", got, tc.there)
			}
			if err := h.store.DeleteWaitlist("w1"); err != nil {
				t.Fatal(err)
			}
			if got := goesTo(); got != tc.gone {
				t.Errorf("ACT-R11 once the waitlist is deleted the action goes to %q, want %q", got, tc.gone)
			}
		})
	}
}
