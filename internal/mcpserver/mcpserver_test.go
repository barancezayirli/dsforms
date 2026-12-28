package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------------------------------------------------------------------------
// Reads
// ---------------------------------------------------------------------------

func TestListSubmissionsDefaultsToUnreadAndExcludesQuarantine(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)

	tests := []struct {
		name   string
		args   map[string]any
		wantID []string
	}{
		{"default is unread", nil, []string{"s2"}},
		{"explicit unread", map[string]any{"status": "unread"}, []string{"s2"}},
		{"read only", map[string]any{"status": "read"}, []string{"s1"}},
		{"all", map[string]any{"status": "all"}, []string{"s2", "s1"}},
		{"scoped to a form", map[string]any{"form_id": "contact", "status": "all"}, []string{"s2", "s1"}},
		{"unknown form", map[string]any{"form_id": "nope", "status": "all"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := decode[listSubmissionsOut](t, call(t, session, "list_submissions", tt.args))

			var ids []string
			for _, sub := range out.Submissions {
				ids = append(ids, sub.ID)
				if sub.Held {
					t.Errorf("quarantined submission %s appeared in the inbox listing", sub.ID)
				}
				if sub.ID == "spam1" {
					t.Error("the quarantined submission leaked into list_submissions")
				}
			}
			if !slices.Equal(ids, tt.wantID) {
				t.Errorf("ids = %v, want %v", ids, tt.wantID)
			}
			if out.Count != len(out.Submissions) {
				t.Errorf("count = %d, want %d", out.Count, len(out.Submissions))
			}
		})
	}
}

// TestListSubmissionsRefusesAnUnknownStatus. Widening a typo to "all" would hand
// back the whole inbox to a client that asked for unread.
func TestListSubmissionsRefusesAnUnknownStatus(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)

	res := call(t, h.connect(t), "list_submissions", map[string]any{"status": "unraed"})
	if !res.IsError {
		t.Fatalf("an unknown status was accepted: %s", resultText(res))
	}
	if !strings.Contains(resultText(res), "unraed") {
		t.Errorf("the error does not name the bad value: %s", resultText(res))
	}
}

// TestListSubmissionsPopulatesTheWholeSubmission. A tool result that silently
// reports score 0 for a submission the database says scored 2 is the same defect
// as the partial reads AGENTS.md §5 records, one layer further out.
func TestListSubmissionsPopulatesTheWholeSubmission(t *testing.T) {
	t.Parallel()
	// The IP-including harness, because this test is about every field arriving
	// rather than about which fields are shared: withholding is its own test.
	h := newHarnessWithIPs(t, "read")
	h.seed(t)

	out := decode[listSubmissionsOut](t, call(t, h.connect(t), "list_submissions", map[string]any{"status": "unread"}))
	if len(out.Submissions) != 1 {
		t.Fatalf("got %d submissions, want 1", len(out.Submissions))
	}
	got := out.Submissions[0]
	switch {
	case got.FormName != "Contact":
		t.Errorf("FormName = %q, want %q", got.FormName, "Contact")
	case got.Fields["name"] != "Grace":
		t.Errorf("Fields = %v, want the decoded submission body", got.Fields)
	case got.SpamScore != 2:
		t.Errorf("SpamScore = %d, want 2", got.SpamScore)
	case got.Threshold != 6:
		t.Errorf("Threshold = %d, want 6", got.Threshold)
	case got.IP != "198.51.100.2":
		t.Errorf("IP = %q, want the stored value", got.IP)
	case got.CreatedAt == "":
		t.Error("CreatedAt is empty")
	}
}

func TestListQuarantineCarriesTheBreakdown(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)

	out := decode[listQuarantineOut](t, call(t, h.connect(t), "list_quarantine", nil))
	if len(out.Submissions) != 1 {
		t.Fatalf("got %d quarantined, want 1", len(out.Submissions))
	}
	if out.Total != 1 {
		t.Errorf("Total = %d, want 1", out.Total)
	}
	got := out.Submissions[0]
	if !got.Held {
		t.Error("Held = false for a quarantined submission")
	}
	if len(got.Signals) != 1 || got.Signals[0].Check != "markup" {
		t.Fatalf("Signals = %+v, want the recorded markup hit", got.Signals)
	}
	if got.Signals[0].Weight != 9 {
		t.Errorf("Weight = %d, want 9", got.Signals[0].Weight)
	}
}

func TestGetSubmissionReportsWhyItWasHeld(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)

	held := decode[getSubmissionOut](t, call(t, session, "get_submission", map[string]any{"submission_id": "spam1"}))
	if !held.Submission.Held {
		t.Error("Held = false for a quarantined submission")
	}
	if len(held.Signals) != 1 {
		t.Errorf("Signals = %+v, want one", held.Signals)
	}

	// The other half: a submission that was never held reports no signals, which
	// is how a reader tells "held then restored" from "simply passed".
	clean := decode[getSubmissionOut](t, call(t, session, "get_submission", map[string]any{"submission_id": "s1"}))
	if clean.Submission.Held {
		t.Error("Held = true for an accepted submission")
	}
	if len(clean.Signals) != 0 {
		t.Errorf("Signals = %+v for a submission that was never held, want none", clean.Signals)
	}

	missing := call(t, session, "get_submission", map[string]any{"submission_id": "nope"})
	if !missing.IsError {
		t.Error("get_submission on a missing id succeeded")
	}
}

func TestGetStatsReportsTheDatabase(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)

	out := decode[statsOut](t, call(t, h.connect(t), "get_stats", nil))
	if out.Unread != 1 {
		t.Errorf("Unread = %d, want 1", out.Unread)
	}
	if out.Quarantined != 1 {
		t.Errorf("Quarantined = %d, want 1", out.Quarantined)
	}
	if out.TotalAccepted != 2 {
		t.Errorf("TotalAccepted = %d, want 2", out.TotalAccepted)
	}
	if out.Days != 7 {
		t.Errorf("Days = %d, want the default of 7", out.Days)
	}
	if len(out.PerForm) != 1 || out.PerForm[0].FormID != "contact" {
		t.Errorf("PerForm = %+v, want one entry for contact", out.PerForm)
	}
	if len(out.PerDay) == 0 {
		t.Error("PerDay is empty")
	}
}

// TestGetStatsClampsTheWindow. An unbounded day count is an unbounded scan and an
// unbounded result, on an endpoint whose caller is a language model.
func TestGetStatsClampsTheWindow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)

	for _, tc := range []struct{ in, want int }{{0, 7}, {-5, 7}, {3, 3}, {9000, 90}} {
		out := decode[statsOut](t, call(t, session, "get_stats", map[string]any{"days": tc.in}))
		if out.Days != tc.want {
			t.Errorf("days %d clamped to %d, want %d", tc.in, out.Days, tc.want)
		}
	}
}

func TestListFormsCountsTheInbox(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)

	out := decode[listFormsOut](t, call(t, h.connect(t), "list_forms", nil))
	if len(out.Forms) != 1 {
		t.Fatalf("got %d forms, want 1", len(out.Forms))
	}
	f := out.Forms[0]
	switch {
	case f.ID != "contact":
		t.Errorf("ID = %q, want contact", f.ID)
	case f.Unread != 1:
		t.Errorf("Unread = %d, want 1", f.Unread)
	case f.Held != 1:
		t.Errorf("Held = %d, want 1", f.Held)
	case f.Received != 2:
		t.Errorf("Received = %d, want 2 accepted", f.Received)
	case f.SubmitURL != "/f/contact":
		t.Errorf("SubmitURL = %q, want /f/contact", f.SubmitURL)
	}
}

func TestSearchFindsSubmissions(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)

	out := decode[listSubmissionsOut](t, call(t, session, "search_submissions", map[string]any{"query": "pricing"}))
	if len(out.Submissions) != 1 || out.Submissions[0].ID != "s2" {
		t.Errorf("search for \"pricing\" returned %+v, want s2", out.Submissions)
	}

	if res := call(t, session, "search_submissions", map[string]any{"query": "   "}); !res.IsError {
		t.Error("an empty query was accepted")
	}
}

// ---------------------------------------------------------------------------
// Writes
// ---------------------------------------------------------------------------

// TestMarkSpamThroughTheProtocol is the headline capability, asserted end to end
// and then against the database rather than against the tool's own message.
func TestMarkSpamThroughTheProtocol(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)

	out := decode[markSpamOut](t, call(t, session, "mark_spam", map[string]any{"submission_id": "s2"}))
	if !out.OK {
		t.Error("OK = false")
	}
	if !out.Submission.Held {
		t.Error("the returned submission is not held")
	}

	held, err := h.store.GetHeldSubmission("s2")
	if err != nil {
		t.Fatalf("s2 is not in quarantine: %v", err)
	}
	if !held.Notified {
		t.Error("notified was cleared; restoring this would send a duplicate notification")
	}
	if held.SpamScore != 2 {
		t.Errorf("SpamScore = %d, want the original 2", held.SpamScore)
	}

	// The record of who did it, which is the whole reason this writes a signal.
	signals, err := h.store.SubmissionSignals("s2")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 1 || signals[0].Check != "manual" {
		t.Fatalf("signals = %+v, want one manual signal", signals)
	}
	// The user *and* the token that acted — see TestActorNamesTheTokenNotJustTheUser.
	if signals[0].Match != "admin (test-token)" {
		t.Errorf("Match = %q, want the acting user and token", signals[0].Match)
	}

	// A retry says so plainly rather than failing in a way that invites the
	// client to try something else.
	again := call(t, session, "mark_spam", map[string]any{"submission_id": "s2"})
	if !again.IsError {
		t.Fatal("a second mark_spam reported success")
	}
	if !strings.Contains(resultText(again), "already in quarantine") {
		t.Errorf("a repeat call said %q, want it to say the submission is already quarantined", resultText(again))
	}

	missing := call(t, session, "mark_spam", map[string]any{"submission_id": "nope"})
	if !missing.IsError || !strings.Contains(resultText(missing), "no submission") {
		t.Errorf("mark_spam on a missing id said %q", resultText(missing))
	}
}

func TestMarkReadAndBack(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)

	if res := call(t, session, "mark_read", map[string]any{"submission_id": "s2"}); res.IsError {
		t.Fatalf("mark_read: %s", resultText(res))
	}
	if sub, _ := h.store.GetSubmission("s2"); !sub.Read {
		t.Error("s2 is not read")
	}

	// read=false is the explicit undo, and it has to be distinguishable from the
	// field being omitted — which is why the input field is a pointer.
	if res := call(t, session, "mark_read", map[string]any{"submission_id": "s2", "read": false}); res.IsError {
		t.Fatalf("mark_read read=false: %s", resultText(res))
	}
	if sub, _ := h.store.GetSubmission("s2"); sub.Read {
		t.Error("s2 is still read after read=false")
	}

	if res := call(t, session, "mark_read", map[string]any{"submission_id": "nope"}); !res.IsError {
		t.Error("mark_read on a missing submission reported success")
	}
}

func TestMarkAllRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)

	if res := call(t, session, "mark_all_read", map[string]any{"form_id": "contact"}); res.IsError {
		t.Fatalf("mark_all_read: %s", resultText(res))
	}
	n, err := h.store.UnreadCount("contact")
	if err != nil {
		t.Fatalf("UnreadCount: %v", err)
	}
	if n != 0 {
		t.Errorf("UnreadCount = %d, want 0", n)
	}
	// Quarantine is not an inbox and must not be swept into one.
	if held, err := h.store.GetHeldSubmission("spam1"); err != nil || held.Read {
		t.Errorf("the quarantined submission was marked read (err = %v)", err)
	}

	for _, args := range []map[string]any{{"form_id": ""}, {"form_id": "nope"}} {
		if res := call(t, session, "mark_all_read", args); !res.IsError {
			t.Errorf("mark_all_read(%v) reported success", args)
		}
	}
}

// TestAddBlockRuleCannotCreateAnAllowRule is a security test, not a validation
// test.
//
// An allow rule skips the block list and all scoring, and an IP or CIDR allow
// rule turns one forgeable X-Forwarded-For header into a filter bypass — the
// recorded risk in AGENTS.md §6. The kind is a constant at the call site rather
// than an input, so there is no string a client can send to reach it.
func TestAddBlockRuleCannotCreateAnAllowRule(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)

	out := decode[addBlockRuleOut](t, call(t, session, "add_block_rule", map[string]any{
		"type": "email", "value": "spammer@example.com", "note": "from mcp",
	}))
	if out.Rule.Kind != "block" {
		t.Errorf("Kind = %q, want block", out.Rule.Kind)
	}

	// Every shape of "please make it an allow rule" a client could try.
	for _, args := range []map[string]any{
		{"type": "allow", "value": "friend@example.com"},
		{"type": "email", "value": "friend@example.com", "kind": "allow"},
		{"type": "ip", "value": "203.0.113.5", "kind": "allow"},
	} {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "add_block_rule", Arguments: args})
		if err != nil {
			continue // rejected by the input schema, which is also a refusal
		}
		_ = res
	}

	rules, err := h.store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	for _, r := range rules {
		if r.Kind != "block" {
			t.Errorf("an allow rule reached the database through the MCP surface: %+v", r)
		}
	}
}

func TestAddBlockRuleReportsValidationProblems(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)

	for _, args := range []map[string]any{
		{"type": "nonsense", "value": "x"},
		{"type": "email", "value": "not-an-email"},
		{"type": "cidr", "value": "not-a-cidr"},
	} {
		if res := call(t, session, "add_block_rule", args); !res.IsError {
			t.Errorf("add_block_rule(%v) reported success", args)
		}
	}
}

// F4-3: an agent can't add a rule that the rules page then calls useless. It is told
// what is wrong in the sentence of that page, and nothing is saved.
func TestAddBlockRuleRefusesWhatCanNeverMatchAsThePageDoes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)
	for _, tt := range []struct{ ruleType, value, says string }{
		{"email", "@example.com", "A rule can't be made of @example.com, because it is not an email address."},
		{"email", "ada@example.com..", "A rule can't be made of ada@example.com.., because it is not an email address."},
		{"email", "ada@example..com", "A rule can't be made of ada@example..com, because it is not an email address."},
		{"email", "ada@example.com,", "A rule can't be made of ada@example.com,, because it is not an email address."},
		{"email", "bot@localhost", "A rule can't be made of bot@localhost, because it is not an email address."},
		{"domain", "no dot", "A rule can't be made of no dot, because it is not a domain such as example.com."},
		{"ip", "45.155.204", "A rule can't be made of 45.155.204, because it is not an IP address."},
		{"cidr", "45.155.204.0/99", "A rule can't be made of 45.155.204.0/99, because it is not an address range such as 45.155.204.0/24."},
		{"keyword", "a", "A rule can't be made of a, because a keyword needs at least two characters."},
		{"email", "  ", "Type what the rule is for."},
	} {
		res := call(t, session, "add_block_rule", map[string]any{"type": tt.ruleType, "value": tt.value})
		if !res.IsError || !strings.Contains(resultText(res), tt.says) {
			t.Errorf("F4-3 a rule of the type %s for %q: refused is %v, with %q; want %q", tt.ruleType, tt.value, res.IsError, resultText(res), tt.says)
		}
	}
	if rules, err := h.store.ListFilterRules(); err != nil || len(rules) != 0 {
		t.Errorf("F4-3 the rules are %+v (%v), want none", rules, err)
	}
	for _, tt := range [][3]string{{"domain", "@example.com", "example.com"}, {"domain", "example.org.", "example.org"}, {"email", "ada@example.com.", "ada@example.com"}} {
		out := decode[addBlockRuleOut](t, call(t, session, "add_block_rule", map[string]any{"type": tt[0], "value": tt[1]}))
		if out.Rule.Value != tt[2] {
			t.Errorf("F4-3 the %s %s is saved as %q, want %s", tt[0], tt[1], out.Rule.Value, tt[2])
		}
	}
}

// F4-1: an older version saved a form's address with the dot at the end of a whole
// domain name. An agent reads the address that gets the email.
func TestListFormsShowsAnAddressWithoutTheDotAtTheEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	if _, err := h.store.DB().Exec(support.EmailTo("", "me@example.com.")); err != nil {
		t.Fatal(err)
	}
	out := decode[listFormsOut](t, call(t, h.connect(t), "list_forms", nil))
	if len(out.Forms) == 0 {
		t.Fatal("F4-1 there are no forms")
	}
	for _, form := range out.Forms {
		if form.EmailTo != "me@example.com" {
			t.Errorf("F4-1 the form %s has the address %q, want me@example.com", form.ID, form.EmailTo)
		}
	}
}

// ---------------------------------------------------------------------------
// Deletes
// ---------------------------------------------------------------------------

func TestDeleteSubmission(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write", "delete")
	h.seed(t)
	session := h.connect(t)

	if res := call(t, session, "delete_submission", map[string]any{"submission_id": "s1"}); res.IsError {
		t.Fatalf("delete_submission: %s", resultText(res))
	}
	if _, err := h.store.GetSubmission("s1"); err == nil {
		t.Error("s1 still exists")
	}

	// A second delete is a clear "no such submission", not a silent success —
	// without the read-first there is no count to tell the two apart.
	again := call(t, session, "delete_submission", map[string]any{"submission_id": "s1"})
	if !again.IsError {
		t.Error("deleting a missing submission reported success")
	}
}

// TestDeleteQuarantinedRefusesAnEmptyList. An empty array from a client that
// meant to build one is the likeliest accidental request for a mass delete, so
// it is refused rather than interpreted.
func TestDeleteQuarantinedRefusesAnEmptyList(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write", "delete")
	h.seed(t)
	session := h.connect(t)

	if res := call(t, session, "delete_quarantined", map[string]any{"submission_ids": []string{}}); !res.IsError {
		t.Error("an empty id list was accepted")
	}
	if _, err := h.store.GetHeldSubmission("spam1"); err != nil {
		t.Errorf("the quarantine was emptied by an empty id list: %v", err)
	}
}

// TestDeleteQuarantinedCannotReachTheInbox. DeleteHeld scopes its statement to
// held rows; this asserts that scoping survives the tool, because an id-only
// delete here would let a "clean up spam" call destroy real submissions.
func TestDeleteQuarantinedCannotReachTheInbox(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read", "write", "delete")
	h.seed(t)
	session := h.connect(t)

	out := decode[deleteCountOut](t, call(t, session, "delete_quarantined", map[string]any{
		"submission_ids": []string{"spam1", "s1", "s2"},
	}))
	if out.Deleted != 1 {
		t.Errorf("Deleted = %d, want 1 — only the quarantined row should go", out.Deleted)
	}
	for _, id := range []string{"s1", "s2"} {
		if _, err := h.store.GetSubmission(id); err != nil {
			t.Errorf("accepted submission %s was deleted through the quarantine tool: %v", id, err)
		}
	}
	if !strings.Contains(out.Message, "not in quarantine") {
		t.Errorf("Message = %q; it must say the rest were not deleted rather than imply they were", out.Message)
	}
}

// TestListSubmissionsReadIsFilteredBeforePaging is the protocol-level
// regression test for the bug the code review found.
//
// The read filter used to be applied to the page the store had already chosen
// with LIMIT and OFFSET, so an inbox where every read submission sorts behind a
// full page of unread ones answered "you have no read messages". The seeded
// fixture in this file has only three submissions, so it passed either way —
// which is the point: this one is shaped to break the old code.
func TestListSubmissionsReadIsFilteredBeforePaging(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	if err := h.store.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	base := time.Now().UTC().Truncate(time.Second)
	if _, err := h.store.TakeSubmission(store.Submission{
		ID: "old-read", FormID: "contact", RawData: `{"message":"answered last week"}`,
		CreatedAt: base.Add(-100 * time.Hour),
	}, store.NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if err := h.store.MarkRead("old-read"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	// A full default page of newer, unread submissions on top of it.
	for i := range 30 {
		id := fmt.Sprintf("unread-%02d", i)
		if _, err := h.store.TakeSubmission(store.Submission{
			ID: id, FormID: "contact", RawData: `{"message":"new"}`,
			CreatedAt: base.Add(-time.Duration(i) * time.Minute),
		}, store.NoLimit()); err != nil {
			t.Fatalf("TakeSubmission(%s): %v", id, err)
		}
	}

	out := decode[listSubmissionsOut](t, call(t, h.connect(t), "list_submissions",
		map[string]any{"form_id": "contact", "status": "read"}))

	if out.Count != 1 || len(out.Submissions) != 1 || out.Submissions[0].ID != "old-read" {
		t.Fatalf("status=read returned count=%d %v, want exactly old-read.\n"+
			"A read submission behind a screenful of unread ones is invisible, "+
			"which reads to a client as an empty inbox.", out.Count, out.Submissions)
	}
	if !out.Submissions[0].Read {
		t.Error("the returned submission is not marked read")
	}
}
