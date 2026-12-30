package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// hostedSender is the sender of the hosted service, and the network it is in: a public
// server with an address for each way to fail, and a private one that would take all.
func hostedSender(t *testing.T) (*webhook.Sender, *ownnet.Net) {
	t.Helper()
	n := ownnet.New(t)
	const public, private, own = "93.184.215.14", "10.0.0.5", "116.203.10.20"
	n.Name("hook.example", public)
	n.Name("inside.example", private)
	n.Name("forms.example", own)
	stop := make(chan struct{})
	n.Serve(private+":80", func(http.ResponseWriter, *http.Request) {})
	n.Serve(own+":80", func(http.ResponseWriter, *http.Request) {})
	n.Serve(public+":80", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/silent":
			<-stop
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/inside":
			http.Redirect(w, r, "http://inside.example/"+movedTo, http.StatusTemporaryRedirect)
		}
	})
	t.Cleanup(func() { close(stop) }) // before the servers close, which wait for it
	return webhook.NewGuardedSender(reach.Guard{Own: []netip.Prefix{netip.MustParsePrefix(own + "/32")}, Lookup: n.Lookup, Connect: n.Connect}), n
}

// TestAHostedTestSaysOneSentenceForAllButANumber: whoever can press the button chose the address,
// and would learn from two sentences what stands inside. The number of an answer is told only where
// the guard let the address through. An address that is inside by itself is refused at its field:
// TestAnAddressInsideIsRefusedAtItsField.
func TestAHostedTestSaysOneSentenceForAllButANumber(t *testing.T) { // ORG-AC28, ORG-R17, ACT-AC3, E14
	t.Parallel()
	const slow = "93.184.215.15"
	_, n := hostedSender(t)
	n.Name("slow.example", slow)
	h := theService(t, func(d *hostedDeps) {
		d.cfg.Hosted.Own, d.guard.Lookup = []netip.Prefix{netip.MustParsePrefix("116.203.10.20/32")}, n.Lookup
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
		d.guard.Connect = func(with *net.Dialer, ctx context.Context, network, address string) (net.Conn, error) {
			if strings.HasPrefix(address, slow+":") {
				return nil, os.ErrDeadlineExceeded // as after the time that is given to an address
			}
			return n.Connect(with, ctx, network, address)
		}
	})
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	v := h.as(h.ada, h.acme)
	page := v.adds("f1", kindNamed(store.StepWebhook))
	says := map[string][]string{}
	tries := func(address string) string {
		t.Helper()
		a := plainly(v.lands(v.press(page, sendATest, typing{"Address": address})))
		if got, _ := stands(t, a, "Address"); got != address || strings.Contains(beside(a, "target"), address) || strings.Contains(beside(a, "target"), "inside.example") {
			t.Errorf("ORG-AC28 of %q the page shows %q in its field, or beside it", address, got)
		}
		return notices(a)
	}
	for what, address := range map[string]string{
		"a name that leads inside": "http://inside.example/", "the service's own": "http://forms.example/f/f1", "sent on inside": "http://hook.example/inside",
		"a closed port": "http://hook.example:81/", "an unknown name": "http://nobody.example/", "no answer in time": "http://slow.example/",
	} {
		told := tries(address)
		if !strings.Contains(told, notArrived) || !strings.Contains(told, "could not be reached") || strings.Contains(told, cameThrough) {
			t.Errorf("ORG-AC28 %s: the page says %q, want that it could not be reached", what, told)
		}
		says[told] = append(says[told], what)
	}
	if len(says) != 1 {
		t.Errorf("ORG-AC28 these can be told apart by what the page says: %q", says)
	}
	// Saved, what leads inside is refused at its field, before anything calls it.
	for _, inside := range []string{"http://inside.example/", "http://forms.example/f/f1"} {
		a := plainly(v.lands(v.press(page, saveAction, typing{"Address": inside})))
		if got, wrong := stands(t, a, "Address"); got != inside || !wrong || reasonAt(a) == "" {
			t.Errorf("ACT-AC49 %q is saved: in the field stands %q, marked as wrong: %v, with the reason %q", inside, got, wrong, reasonAt(a))
		}
	}
	h.in(h.acme, func(s *store.Store) {
		if got := flow(t, s, "f1"); got != "" {
			t.Errorf("ACT-AC49 what leads inside is kept: %q", got)
		}
	})
	if told := tries("http://hook.example/404"); !strings.Contains(told, notArrived) || !strings.Contains(told, "404") || strings.Contains(told, "could not be reached") {
		t.Errorf("ACT-AC3 an answer of 404: the page says %q, want its number", told)
	}
	if told := tries("http://hook.example/taken"); !strings.Contains(told, cameThrough) || strings.Contains(told, notArrived) {
		t.Errorf("ACT-AC3 an answer of 200: the page says %q", told)
	}
	if reached := n.Reached(); slices.ContainsFunc(reached, func(a string) bool { return !strings.HasPrefix(a, "93.184.215.14:") }) {
		t.Errorf("ORG-AC28 connections were begun to %q, want the public server alone", reached)
	}
}

// TestAVisitorIsThankedWhenTheWebhookIsRefused, and the message is there. It is not
// parallel, since the log is one for the whole program.
func TestAVisitorIsThankedWhenTheWebhookIsRefused(t *testing.T) { // ORG-AC28
	sender, n := hostedSender(t)
	r, s := routerWith(t, serverDeps{webhook: sender})
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "http://inside.example/", WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	logged := ownprocess.LogOf(t)

	thanks := must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {"Jane"}, "message": {"Hello there"}}), 302)
	if !strings.HasSuffix(thanks.to, "/f/f1/thanks") {
		t.Errorf("ORG-AC28 the visitor is sent to %q, want the page that thanks", thanks.to)
	}
	kept, err := s.ListSubmissions("f1")
	if err != nil || len(kept) != 1 || kept[0].Data["message"] != "Hello there" {
		t.Errorf("ORG-AC28 the messages of the form are %+v, %v, want the visitor's", kept, err)
	}

	// It is passed on after the visitor has the answer.
	const failed = "webhook failed for submission"
	support.Comes(t, fmt.Sprintf("the log to say %q (ORG-AC28)", failed), func() (any, bool) { now := logged.String(); return now, strings.Contains(now, failed) })
	if strings.Contains(logged.String(), "inside.example") || strings.Contains(logged.String(), "10.0.0.5") {
		t.Errorf("ORG-AC28 the log has the address: %q", logged)
	}
	if reached := n.Reached(); len(reached) > 0 {
		t.Errorf("ORG-AC28 connections were begun to %q", reached)
	}
}
