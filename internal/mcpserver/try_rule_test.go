package mcpserver

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Trying a rule, and adding the address of a person, where the middle of a call has to be seen from inside (T54 of
// phase 5). What the tools say is in agent_try_rule_test.go and agent_setup_test.go in the root package.

const eves = "eve@evil.example"

// hasAThousand puts 1,000 messages of one stranger into a form.
func (h *harness) hasAThousand(t *testing.T) {
	t.Helper()
	h.sql(t, "INSERT INTO forms (id, name) VALUES ('own', 'Mine')", `WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 1000)
		INSERT INTO submissions (id, form_id, data, created_at, held_threshold)
		SELECT 'm-' || n, 'own', json_object('email', '`+eves+`'), datetime('2026-12-20 10:00:00', printf('-%d seconds', n)), 6 FROM i`)
}

var triesEve = map[string]any{"type": "email", "value": eves}

type tried struct {
	LookedAt int    `json:"looked_at"`
	Accepted int    `json:"accepted"`
	Message  string `json:"message"`
}

// TestARuleIsTriedForAsLongAsTagsArePut and no longer: it says of how many messages it knows by then.
func TestARuleIsTriedForAsLongAsTagsArePut(t *testing.T) { // TAG-R5, E22
	t.Parallel()
	began, asked := time.Now(), atomic.Int64{}
	h := newHarnessOpts(t, Options{Now: func() time.Time { return began.Add(time.Duration(asked.Add(1)) * longestTagging / 4) }}, "test-token", "read", "setup")
	h.hasAThousand(t)
	got := decode[tried](t, call(t, h.connect(t), "try_block_rule", triesEve))
	if got.LookedAt == 0 || got.LookedAt >= 1000 || got.Accepted != got.LookedAt {
		t.Errorf("E22 once its time is over it says %+v; want some of the thousand, and what it found among them", got)
	}
}

// TestARuleIsTriedForNobodyWhoIsGone: it stops soon after the agent hung up, and the next one has its turn.
func TestARuleIsTriedForNobodyWhoIsGone(t *testing.T) { // TAG-R5, E22
	t.Parallel()
	h := newHarness(t, "read", "setup")
	h.hasAThousand(t)
	session, q := h.connect(t), dbfail.Watch(t, h.store.DB())
	var whole int
	whole = q.During(nil, func() { decode[tried](t, call(t, session, "try_block_rule", triesEve)) })
	if whole < 6 {
		t.Fatalf("E22 a thousand messages are read in %d queries, want pieces of them", whole)
	}
	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	ended := make(chan struct{}, 1)
	var within context.Context
	h.server.byScope[serverKey(ParseScopes([]string{"read", "setup"}), false)]().AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			within = ctx
			defer func() { ended <- struct{}{} }()
			return next(ctx, method, req)
		}
	})
	asked := q.During(func(at int) bool {
		if at == 3 {
			hangUp()
			select {
			case <-within.Done():
			case <-time.After(support.Hangs):
				t.Error("TAG-R5 the tool is not told that the agent hung up")
			}
		}
		return false
	}, func() {
		_, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: "try_block_rule", Arguments: triesEve}) // nobody reads it
		select {
		case <-ended:
		case <-time.After(support.Hangs):
			t.Errorf("TAG-R5 %v after the agent hung up the tool still works", support.Hangs)
		}
	})
	if asked > 5 {
		t.Errorf("E22 the agent hung up at query 3, and %d were asked, of %d for the whole", asked, whole)
	}
	if again := decode[tried](t, call(t, session, "try_block_rule", triesEve)); again.LookedAt != 1000 {
		t.Errorf("E22 after that the next one says %+v, want all of the thousand", again)
	}
}

// TestOneRuleIsTriedAtATime: a second one meanwhile is told to call again, and asks the data nothing.
func TestOneRuleIsTriedAtATime(t *testing.T) { // TAG-R5, E22
	t.Parallel()
	h := newHarness(t, "read", "setup")
	h.hasAThousand(t)
	first, second, q := h.connect(t), h.connect(t), dbfail.Watch(t, h.store.DB())
	var meanwhile *mcp.CallToolResult
	tries := func() {
		asked := q.During(func(at int) bool {
			if at != 3 {
				return false
			}
			ctx, over := context.WithTimeout(context.Background(), support.Hangs)
			defer over()
			res, err := second.CallTool(ctx, &mcp.CallToolParams{Name: "try_block_rule", Arguments: triesEve})
			if err != nil {
				t.Errorf("E22 a second one meanwhile is not answered: %v", err)
				return false
			}
			meanwhile = res
			return false
		}, func() {
			if got := decode[tried](t, call(t, first, "try_block_rule", triesEve)); got.LookedAt != 1000 || got.Accepted != 1000 {
				t.Errorf("E22 the first one says %+v, want all of the thousand", got)
			}
		})
		if asked < 3 {
			t.Fatalf("E22 a thousand messages are read in %d queries, want pieces of them", asked)
		}
	}
	tries()
	if meanwhile == nil || !meanwhile.IsError || !strings.Contains(resultText(meanwhile), "again") {
		t.Fatalf("E22 a second one meanwhile is told %+v, want to call again", meanwhile)
	}
	if got := decode[tried](t, call(t, second, "try_block_rule", triesEve)); got.LookedAt != 1000 {
		t.Errorf("E22 after that the second one says %+v, want all of the thousand", got)
	}
}

// TestWhoeverLeavesWhileTheirAddressIsAddedIsNotWrittenTo, at whichever moment they do: once somebody is out before
// the tool has looked for the last time, the action waits for a person.
func TestWhoeverLeavesWhileTheirAddressIsAddedIsNotWrittenTo(t *testing.T) { // TAG-R6, E8, ORG-AC34
	t.Parallel()
	const ada, mia = "ada@acme.example", "mia@acme.example"
	adds := func(t *testing.T, leavesAt, failsAt int) (looked int, state string, step store.Step) {
		t.Helper()
		var h *harness
		looks := func() bool { // whether she is out by now
			looked++
			if all, err := h.store.Steps("own"); err != nil || len(all) > 0 && (all[0].On || !all[0].Waits) {
				t.Errorf("E8 at look %d the action is on already, %+v, %v: whoever stops here leaves it so", looked, all, err)
			}
			return leavesAt > 0 && looked >= leavesAt
		}
		fails := func() error {
			if looked == failsAt {
				return context.DeadlineExceeded
			}
			return nil
		}
		h = newHarnessOpts(t, Options{Setup: Setup{Rules: setup.Rules{Hosted: true}, Root: "https://app.example/o/acme",
			People: func() ([]string, error) {
				if looks() {
					return []string{ada}, fails()
				}
				return []string{ada, mia}, fails()
			},
			Left: func() ([]string, error) {
				if looks() {
					return []string{mia}, fails()
				}
				return nil, fails()
			}}}, "test-token", "setup")
		h.sql(t, "INSERT INTO forms (id, name) VALUES ('own', 'Mine')")
		res := call(t, h.connect(t), "add_action", map[string]any{"form_id": "own", "kind": "email", "to": mia})
		all, err := h.store.Steps("own")
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			if len(all) > 0 && all[0].On {
				t.Errorf("E8 the agent is told %.300s, and the action is on", resultText(res))
			}
			return looked, "refused", store.Step{}
		}
		if len(all) != 1 {
			t.Fatalf("E8 there are %d actions, want one", len(all))
		}
		return looked, decode[struct {
			State string `json:"state"`
		}](t, res).State, all[0]
	}
	looks, state, step := adds(t, 0, 0)
	if state != "on" || !step.On || step.Waits {
		t.Fatalf("E8 the address of a member is %q, %+v; want that it works at once", state, step)
	}
	if looks < 4 {
		t.Errorf("E8 who is in it and who is out is looked up %d times, want also after the action is saved", looks)
	}
	for at := 1; at <= looks; at++ {
		if _, state, step := adds(t, at, 0); state != "waits" || step.On || !step.Waits {
			t.Errorf("E8 she leaves before look %d of %d, and the agent is told %q, on %v, waits %v; want that it waits", at, looks, state, step.On, step.Waits)
		}
		if _, state, step := adds(t, 0, at); state == "on" || step.On {
			t.Errorf("E8 look %d of %d fails, and the action is on", at, looks)
		}
	}
}

// TestAnActionToAMemberIsOnOnlyWhereTheAgentIsToldSo, whichever query fails or is the last: what was not seen to its
// end waits for a person.
func TestAnActionToAMemberIsOnOnlyWhereTheAgentIsToldSo(t *testing.T) { // TAG-R6, E8, T15-AC2
	t.Parallel()
	const mia = "mia@acme.example"
	h := newHarnessOpts(t, Options{Setup: Setup{Root: "https://app.example/o/acme", People: func() ([]string, error) { return []string{mia}, nil }}}, "test-token", "setup")
	h.sql(t, "INSERT INTO forms (id, name) VALUES ('own', 'Mine')")
	session, q := h.connect(t), dbfail.Watch(t, h.store.DB())
	adds := func() (on bool) {
		res := call(t, session, "add_action", map[string]any{"form_id": "own", "kind": "email", "to": mia})
		return !res.IsError && decode[struct {
			State string `json:"state"`
		}](t, res).State == "on"
	}
	whole := q.During(nil, func() {
		if !adds() {
			t.Fatal("E8 the address of a member does not work at once")
		}
	})
	waited := 0
	for _, onwards := range []bool{false, true} { // one query fails, or everything from it on, as where the program stops
		for n := 1; n <= whole; n++ {
			q.Unwatched(func() { h.sql(t, "DELETE FROM steps") })
			var told bool
			q.During(func(at int) bool { return at == n || onwards && at > n }, func() { told = adds() })
			q.Unwatched(func() {
				all, err := h.store.Steps("own")
				if err != nil {
					t.Fatal(err)
				}
				if len(all) > 1 || len(all) == 1 && (all[0].On != told || all[0].Waits == told) || len(all) == 0 && told {
					t.Errorf("E8 query %d of %d fails, and all after it %v: the agent is told that it is on, %v, and there is %+v", n, whole, onwards, told, all)
				}
				if len(all) == 1 && all[0].Waits {
					waited++
				}
			})
		}
	}
	if waited == 0 {
		t.Error("E8 no failure leaves the action waiting, so none came between the two writes")
	}
}
