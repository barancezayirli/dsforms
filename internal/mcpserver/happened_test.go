package mcpserver

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// What an agent is told of what happened after a submit (T35 of phase 4; after-a-submit.md R5 and
// R6, design §3). The pages say the same in happened_test.go of the program.

// didStep is what get_submission says of one step.
type didStep struct {
	Kind   string `json:"kind"`
	Result string `json:"result"`   // done, failed, waits or left_out
	At     string `json:"at"`       // when it ended
	Next   string `json:"next_try"` // of one that waits for a later try
	Reason string `json:"reason"`   // of one that is not done, in words of our own
	Step   string `json:"step_now"` // "off" or "removed", of one that is not on any more
}

type withSteps struct {
	Submission struct {
		ID string `json:"id"`
	} `json:"submission"`
	Steps *[]didStep `json:"steps"`
}

// has gives a form a step with an address that nobody but who has the form may see.
func (h *harness) has(t *testing.T, form string, kind store.StepKind, target string) string {
	t.Helper()
	one, err := h.store.AddStep(store.Step{FormID: form, Kind: kind, On: true, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	return one.ID
}

func (h *harness) sql(t *testing.T, statements ...string) {
	t.Helper()
	for _, one := range statements {
		if _, err := h.store.DB().Exec(one); err != nil {
			t.Fatalf("%s: %v", one, err)
		}
	}
}

// TestAnAgentReadsWhatEachStepDid: kind, result, time and reason of each, in the order of the
// list, and no address.
func TestAnAgentReadsWhatEachStepDid(t *testing.T) { // ACT-R6, ACT-R5, E8, E14
	t.Parallel()
	h := newHarness(t, "read")
	h.sql(t, "INSERT INTO forms (id, name) VALUES ('f1', 'Quote request')")
	h.has(t, "f1", store.StepEmail, "zz-me@people.example")
	gone := h.has(t, "f1", store.StepSlack, "https://hooks.example/zz-slack")
	h.has(t, "f1", store.StepDiscord, "https://hooks.example/zz-discord")
	h.has(t, "f1", store.StepWebhook, "https://hooks.example/zz-hook?key=zz-key")
	h.has(t, "f1", store.StepEmail, "zz-other@people.example")
	h.has(t, "f1", store.StepWaitlist, "zz-list")
	for _, id := range []string{"m1", "m0"} {
		if _, err := h.store.TakeSubmission(store.Submission{ID: id, FormID: "f1", RawData: `{"message":"Tea boxes"}`, CreatedAt: time.Now()}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	h.sql(t, "DELETE FROM runs WHERE submission_id = 'm0'",
		"UPDATE runs SET state = 'done', tries = 1, said = 'Sent', ended_at = '2026-12-21 04:19:07' WHERE place = 1",
		"UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'send webhook: status 404', ended_at = '2026-12-21 04:20:00' WHERE place = 2",
		"UPDATE runs SET tries = 2, said = 'send webhook: status 503', not_before = '2031-01-02 03:04:05' WHERE place = 4",
		"UPDATE runs SET state = 'left_out', why = 'no_server', said = 'No mail server is set up', ended_at = '2026-12-21 04:22:00' WHERE place = 5",
		"UPDATE runs SET state = 'done', tries = 1, said = 'Number 41 on the list', ended_at = '2026-12-21 04:23:00' WHERE place = 6")
	if err := h.store.RemoveStep(gone); err != nil {
		t.Fatal(err)
	}
	session := h.connect(t)
	res := call(t, session, "get_submission", map[string]any{"submission_id": "m1"})
	got := decode[withSteps](t, res)
	if got.Steps == nil || len(*got.Steps) != 6 {
		t.Fatalf("ACT-R6 an agent is told of these steps: %+v, want 6 (%s)", got.Steps, resultText(res))
	}
	for i, want := range []struct {
		is   didStep // its reason is why
		says string
	}{
		{didStep{Kind: "email", Result: "done", At: "2026-12-21T04:19:07Z"}, `^$`},
		{didStep{Kind: "slack", Result: "failed", At: "2026-12-21T04:20:00Z", Step: "removed"}, `404`},
		{didStep{Kind: "discord", Result: "waits"}, `^$`},
		{didStep{Kind: "webhook", Result: "waits", Next: "2031-01-02T03:04:05Z"}, `503`},
		{didStep{Kind: "email", Result: "left_out", At: "2026-12-21T04:22:00Z"}, `(?i)mail server`},
		{didStep{Kind: "waitlist", Result: "done", At: "2026-12-21T04:23:00Z"}, `^Number 41 on the list$`},
	} {
		one := (*got.Steps)[i]
		if !regexp.MustCompile(want.says).MatchString(one.Reason) {
			t.Errorf("ACT-R6 of step %d an agent is told the reason %q, want %s in it", i+1, one.Reason, want.says)
		}
		if one.Reason = ""; one != want.is {
			t.Errorf("ACT-R6 of step %d an agent is told %+v, want %+v", i+1, one, want.is)
		}
	}
	for _, never := range []string{"zz-", "people.example", "hooks.example"} {
		if said := resultText(res); strings.Contains(said, never) {
			t.Errorf("ACT-R5 an agent is told %q: %s", never, said)
		}
	}
	// One that was cut off at its last try (review H5).
	var run string
	if err := h.store.DB().QueryRow("SELECT id FROM runs WHERE submission_id = 'm1' AND kind = 'webhook'").Scan(&run); err != nil {
		t.Fatal(err)
	}
	h.sql(t, "UPDATE runs SET tries = 5, said = '', not_before = '', claimed_until = '2026-12-21 04:30:00' WHERE id = '"+run+"'")
	if _, _, mine, err := h.store.ClaimRun(run, time.Now()); mine || err != nil {
		t.Fatalf("a run whose last try was cut off is to be had: %v, %v", mine, err)
	}
	after := decode[withSteps](t, call(t, session, "get_submission", map[string]any{"submission_id": "m1"}))
	if cut := (*after.Steps)[3]; cut.Result != "failed" || cut.Reason != "It was cut off, so it may have arrived" {
		t.Errorf("ACT-R6 of a step that was cut off an agent is told %+v, want that it may have arrived", cut)
	}
	// Nothing is known of one from before the update: a list with nothing in it.
	if none := decode[withSteps](t, call(t, session, "get_submission", map[string]any{"submission_id": "m0"})); none.Steps == nil || len(*none.Steps) != 0 {
		t.Errorf("ACT-R6 of a message without steps an agent is told %+v, want an empty list", none.Steps)
	}
}

// oneOfTheMonth has room for the first message of a month alone.
type oneOfTheMonth struct{}

func (oneOfTheMonth) Allowance() store.Allowance { return store.Allow(time.Now(), 1, 1, 14) }

// TestAnAgentReadsNoStepsOfWhatItMayNotSee: a message of a form that its token does not have, and
// one that waits over the limit, are not found, and nothing tells that they are there.
func TestAnAgentReadsNoStepsOfWhatItMayNotSee(t *testing.T) { // ACT-R6, ORG-E7
	t.Parallel()
	h := newHarnessScoped(t, []string{"mine"}, "read")
	h.sql(t, "INSERT INTO forms (id, name) VALUES ('mine', 'Mine'), ('theirs', 'Theirs')")
	for _, form := range []string{"mine", "theirs"} {
		h.has(t, form, store.StepSlack, "https://hooks.example/zz-"+form)
	}
	limit := oneOfTheMonth{}.Allowance()
	for _, one := range []struct {
		id, form string
		may      store.Allowance
		out      store.Outcome
	}{{"seen", "mine", limit, store.InInbox}, {"over", "mine", limit, store.Waits}, {"other", "theirs", store.NoLimit(), store.InInbox}} {
		out, err := h.store.TakeSubmission(store.Submission{ID: one.id, FormID: one.form, RawData: `{"message":"Tea boxes"}`, CreatedAt: time.Now()}, one.may)
		if err != nil || out != one.out {
			t.Fatalf("%s is %q, %v; want %q", one.id, out, err, one.out)
		}
	}
	h.sql(t, "UPDATE runs SET state = 'failed', said = 'It was not taken', ended_at = '2026-12-21 04:20:00'")
	session := h.connect(t)
	ask := func(id string) (bool, string) {
		res := call(t, session, "get_submission", map[string]any{"submission_id": id})
		return res.IsError, strings.ReplaceAll(resultText(res), id, "ID")
	}
	if failed, said := ask("seen"); failed || !strings.Contains(said, "It was not taken") {
		t.Fatalf("ACT-R6 of a message it may see an agent is told %q, so this shows nothing of the others", said)
	}
	_, never := ask("never")
	for _, id := range []string{"over", "other"} {
		if failed, said := ask(id); !failed || said != never {
			t.Errorf("ORG-E7 of %q an agent is told %q, want as of one that never was: %q", id, said, never)
		}
	}
}

// TestAnAgentIsToldWhenTheStepsCanNotBeRead, and not that there were none.
func TestAnAgentIsToldWhenTheStepsCanNotBeRead(t *testing.T) { // ACT-R6, GRD-D22
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)
	h.sql(t, "PRAGMA legacy_alter_table = ON", "ALTER TABLE runs RENAME TO zz_away")
	res := call(t, session, "get_submission", map[string]any{"submission_id": "s1"})
	if said := resultText(res); !res.IsError || strings.Contains(said, "Ada") {
		t.Errorf("ACT-R6 when the steps can't be read an agent is told (an error: %v) %q, want an error alone", res.IsError, said)
	}
}

// TestAnAgentIsToldWhichKindsOfStepsThereAre: each that can do something of a message.
func TestAnAgentIsToldWhichKindsOfStepsThereAre(t *testing.T) { // ACT-R6, ACT-R11
	t.Parallel()
	h := newHarness(t, "read")
	tools, err := h.connect(t).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "get_submission" {
			continue
		}
		schema, err := json.Marshal(tool.OutputSchema)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range store.StepKinds {
			if kind != store.StepPage && !regexp.MustCompile(`"description":"[^"]*\b`+string(kind)+`\b[^"]*\bor\b|\bor `+string(kind)+`"`).Match(schema) {
				t.Errorf("ACT-R6 what an agent is told of the kinds of steps has no %q: %s", kind, schema)
			}
		}
		return
	}
	t.Fatal("there is no get_submission")
}
