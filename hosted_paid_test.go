package main

import (
	"bytes"
	"go/ast"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is paid is what counts, in the whole program (T21 of phase 3): one that is killed and
// started again, and that there is no other way in than to ask Stripe. The rest is tested in
// internal/hosted (look_test.go). What is expected comes from planning/specs/payments.md, the
// design's §3 and the epic's T21. Every name, number and price is made up.

// TestTheProgramIsKilledRightAfterTheNews: Stripe was answered 200, so it never tells again.
func TestTheProgramIsKilledRightAfterTheNews(t *testing.T) { // PAY-AC32, PAY-AC30, design E3
	t.Parallel()
	s := stripetest.New(t)
	s.Sells("Start", 0, map[string]string{"formward": "plan", "first": "yes", "place": "1", "forms": "3", "users": "2", "submissions": "70", "held_days": "9", "emails": "0", "agents": "no"})
	_, price := s.Sells("Small", 1100, map[string]string{"formward": "plan", "place": "2", "forms": "13", "users": "12", "submissions": "170", "held_days": "19", "emails": "40", "agents": "yes"})
	s.Serve()
	sells := &build{name: "with-stripe-killed", set: map[string]string{"stripeAt": s.URL}}
	p := newProgram(t, sells.path(t))
	p.last = append(p.hosting(), "STRIPE_KEY="+stripetest.Key, "STRIPE_WEBHOOK_SECRET="+stripetest.Secret)
	at := p.start(t)

	beside, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	if err := support.Until("the plans of Stripe to be on sale", func() (bool, string, error) {
		plans, _, err := beside.OnSale()
		return len(plans) == 2, "on sale is less", err
	}); err != nil {
		t.Fatal(err)
	}
	ada, err := beside.CreateAccount("zz-ada@people.example", passphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	one, err := beside.CreateOrganization("zz-name", ada.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The next look is most of a minute away, and the program is gone before it.
	began := len(s.News())
	customer, _ := s.Bought(one.ID, stripetest.Good, price)
	for _, news := range s.News()[began:] {
		req, err := http.NewRequest("POST", at+newsAt, bytes.NewReader(news.Body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Stripe-Signature", stripetest.Proof(news.Body, stripetest.Secret, time.Now()))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PAY-AC30 the program answers genuine news with %d, want 200", resp.StatusCode)
		}
	}
	p.stop()
	p.start(t)
	if err := support.Until("the plan that was paid to be there", func() (bool, string, error) {
		is, err := beside.InForce(one.ID)
		return is.Name == "Small", "the plan is " + is.Name, err
	}); err != nil {
		t.Errorf("PAY-AC32 killed right after the news, and started again: %v", err)
	}
	charges, _ := s.Does("GET", "charges", "customer", customer)["data"].([]any)
	if len(charges) != 1 {
		t.Errorf("PAY-AC32 there are %d payments, want one", len(charges))
	}
	if said := p.logged(); strings.Contains(said, stripetest.Key) || strings.Contains(said, customer) || strings.Contains(said, one.ID) {
		t.Errorf("PAY-R15 the log names the key or who has paid:\n%s", said)
	}
}

// callOf finds a call of something with this name.
func callOf(name string) func(n ast.Node) bool {
	return func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == name
	}
}

// usesOf finds something with this name that is handed on without a call, too.
func usesOf(name string) func(n ast.Node) bool {
	return func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == name
	}
}

var writesWhatIsPaid = regexp.MustCompile(`(?is)\b(?:insert\s+(?:or\s+\w+\s+)?into|replace\s+into|update(?:\s+or\s+\w+)?|delete\s+from)\s+["\x60\[]?(?:subscriptions|subscription_extras)\b`)

// TestOnlyALookWritesHowASubscriptionStands. News, a page or a command that wrote it from what
// it was told would be a second way, which nobody asks Stripe about.
func TestOnlyALookWritesHowASubscriptionStands(t *testing.T) { // PAY-AC30, PAY-R14, design §3
	t.Parallel()
	astcheck.Declared(t, ".", "github.com/barancezayirli/formward/internal/service.Settle", "github.com/barancezayirli/formward/internal/hosted.Look",
		"github.com/barancezayirli/formward/internal/service.PutOnPlan")
	for _, tc := range []struct {
		d    astcheck.Detector
		want []string
	}{
		{astcheck.Detector{Name: "what writes how a subscription stands", Match: anyNode(usesOf("Settle")),
			Positive: map[string]string{"a call": inside("_ = m.Settle(id, s)"), "handed on": inside("each(m.Settle)"), "of a field": inside("b.o.Main.Settle(id, s)")},
			Negative: map[string]string{"another": inside("m.Settled(id)"), "one of its own": inside("Settle()"), "its declaration": "package p\nfunc (m *Main) Settle() {}"},
		}, []string{"internal/hosted/look.go"}},
		{astcheck.Detector{Name: "SQL that writes what is paid", Match: anyNode(func(n ast.Node) bool {
			text, ok := writtenOut(n)
			return ok && writesWhatIsPaid.MatchString(text)
		}),
			Positive: map[string]string{"a new row": inside(`x("INSERT INTO subscriptions (a) VALUES (1)")`), "or none": inside(`x("insert or replace into subscription_extras VALUES (1)")`),
				"a change": inside("x(`UPDATE\n subscriptions SET a = 1`)"), "an end": inside(`x("DELETE FROM subscription_extras WHERE a = 1")`)},
			Negative: map[string]string{"a question": inside(`x("SELECT a FROM subscriptions")`), "a trigger on it": inside(`x("INSERT ON subscription_extras")`), "another table": inside(`x("DELETE FROM subscriptions_more")`)},
		}, []string{"internal/service/standing.go"}},
		// By hand, for a service without Stripe and one that is given a plan.
		{astcheck.Detector{Name: "what puts an organization on a plan", Match: anyNode(callOf("PutOnPlan")),
			Positive: map[string]string{"a call": inside("_ = m.PutOnPlan(a, b)")},
			Negative: map[string]string{"another": inside("m.PutOnPlans(a, b)")},
		}, []string{"internal/cli/hosted.go"}},
	} {
		got := whereFound(t, tc.d)
		got = slices.DeleteFunc(got, func(path string) bool { return strings.HasPrefix(path, "e2e/") })
		if !slices.Equal(got, tc.want) {
			t.Errorf("PAY-AC30 %s is in %q, want it in %q alone: everybody else has hosted.Look do it", tc.d.Name, got, tc.want)
		}
	}
}
