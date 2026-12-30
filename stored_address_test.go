package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestAnAddressSavedBeforeThatNobodyReadsNowLosesNoMessage: until 1.25 Go read an address of the web
// with more than one colon in its server, so an install may have one saved. No browser ever opened
// it. Whoever writes or signs up is kept and thanked by a page of our own, the message is passed on
// as before, and every page of the owner opens, the one with that address to put right among them.
func TestAnAddressSavedBeforeThatNobodyReadsNowLosesNoMessage(t *testing.T) { // LCH-R16
	t.Parallel()
	for what, server := range map[string]string{"two ports": "zz-old.example:80:80", "a number of IPv6 without brackets": "2001:db8::5"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			in := newInstall(t)
			saved := "http://" + server + "/thanks"
			if _, err := url.Parse(saved); err == nil {
				t.Fatalf("Go reads %s, so this tests nothing", saved)
			}
			if err := in.s.CreateForm(store.Form{ID: "f8", Name: "Old", EmailTo: "owner@example.org", Redirect: saved, WebhookURL: saved}); err != nil {
				t.Fatal(err)
			}
			if err := in.s.CreateWaitlist(store.Waitlist{ID: "w8", Name: "Old list", Redirect: saved}); err != nil {
				t.Fatal(err)
			}
			n := 0
			for who, way := range map[string]struct {
				says         map[string]string
				status       int
				form, signUp string // where each leads
			}{
				"a browser":           {map[string]string{"Accept": chrome}, http.StatusFound, "/f/f8/thanks", "/success?position="},
				"a script":            {map[string]string{"Accept": asJSON}, http.StatusOK, "", ""},
				"the ready-made form": {map[string]string{"Accept": asJSON, "Formward-Form": "1"}, http.StatusOK, "", ""},
			} {
				n++
				way.says["X-Forwarded-For"] = fmt.Sprintf("2001:db8:59::%x", n) // many from one computer look like spam
				typed := url.Values{"email": {strings.ReplaceAll(who, " ", "-") + "@example.com"}, "message": {"A question from " + who}}
				for path, to := range map[string]string{"/f/f8": way.form, "/w/w8": way.signUp} {
					a := newVisitor(t, in.r).postSaying(way.says, path, typed)
					if a.status != way.status || !strings.HasPrefix(a.to, to) || to == "" && a.to != "" {
						t.Errorf("LCH-R16 %s at %s is answered %d, to %q, want %d, to %q: %.200q", who, path, a.status, a.to, way.status, to, a.body)
					}
					if next := a.header.Get("Formward-Next"); next != "" {
						t.Errorf("LCH-R16 %s at %s is led on to %q, which nobody can open", who, path, next)
					}
					if left, has := lastOf(t, in.s, path); has != n || left.held || left.fields["message"] != typed.Get("message") {
						t.Errorf("LCH-R16 %s at %s: %d are kept, the last %+v, want %d with this one", who, path, has, left, n)
					}
				}
			}
			in.box.Wait(t, n)
			if err := support.Until("each message to be passed on", func() (bool, string, error) {
				return len(in.passedOn) == n, fmt.Sprintf("%d of %d are", len(in.passedOn), n), nil
			}); err != nil {
				t.Errorf("LCH-R16 %v", err)
			}
			shown := 0
			eachPage(t, in.owner, func(_, _ string, a answer) { // it fails for one that doesn't open
				if strings.Contains(a.body, server) {
					shown++
				}
			})
			if shown == 0 {
				t.Error("LCH-R16 no page shows the owner the address that is to be put right")
			}
		})
	}
}
