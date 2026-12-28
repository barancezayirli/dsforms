package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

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

// TestAHostedWebhookTestSaysOneSentenceForEveryFailure: whoever can press the button
// chose the address, and would learn from two sentences what stands inside.
func TestAHostedWebhookTestSaysOneSentenceForEveryFailure(t *testing.T) { // ORG-AC28, ORG-R17
	t.Parallel()
	sender, n := hostedSender(t)
	patience := sender.Client.Timeout
	r, s := routerWith(t, serverDeps{webhook: sender})
	v := admin(t, r)
	pages, scripts := map[string][]string{}, map[string][]string{}
	for what, address := range map[string]string{
		"a private number": "http://10.0.0.5/", "a private name": "http://inside.example/", "the service's own": "http://forms.example/f/f1",
		"sent on inside": "http://hook.example/inside", "a closed port": "http://hook.example:81/", "an unknown name": "http://nobody.example/",
		"no answer in time": "http://hook.example/silent", "404": "http://hook.example/404",
	} {
		if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: address, WebhookFormat: "generic"}); err != nil {
			t.Fatal(err)
		}
		sender.Client.Timeout = patience
		if strings.HasSuffix(address, "/silent") {
			sender.Client.Timeout = 50 * time.Millisecond
		}
		script := v.post("/admin/forms/f1/test-webhook", nil)
		var told struct {
			Success bool
			Error   string
		}
		if err := json.Unmarshal([]byte(script.body), &told); err != nil || told.Success || told.Error == "" {
			t.Errorf("ORG-AC28 %s: the script is told %.200q (%v), want a failure", what, script.body, err)
		}
		scripts[told.Error] = append(scripts[told.Error], what)

		page := v.send(asBrowser("POST", "/admin/forms/f1/test-webhook"))
		if page.to != "" {
			page = must(t, v.get(page.to), 200)
		}
		_, why, failed := strings.Cut(page.words, "Failed: ")
		if !failed || told.Error == "" || !strings.HasPrefix(why, told.Error) {
			t.Errorf("ORG-AC28 %s: the page does not say \"Failed: \" and what the script is told, %q: %.200q", what, told.Error, why)
		} else {
			pages[told.Error] = append(pages[told.Error], what)
		}
		if err := s.DeleteForm("f1"); err != nil {
			t.Fatal(err)
		}
	}
	if len(scripts) != 1 || len(pages) != 1 {
		t.Errorf("ORG-AC28 these can be told apart: the script is told %q, the page says %q", scripts, pages)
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
	if !strings.HasSuffix(thanks.to, "/success") {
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
