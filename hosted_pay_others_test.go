package main

import (
	"archive/zip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Who else has no way to the payments, beside those in hosted_pay_who_test.go: an agent, and a
// page of another site. And that the key and the secret of Stripe stay where they are (T31).

// TestAnAgentsTokenAndAnotherSiteHaveNoWayToPay: with a token of the owner that may do everything,
// each address of paying is answered as without one, and what an owner's browser sends for a page
// of another site is refused. Stripe isn't asked, and nothing is changed.
func TestAnAgentsTokenAndAnotherSiteHaveNoWayToPay(t *testing.T) { // PAY-R5, PAY-AC11
	t.Parallel()
	c := aCounter(t, aMarchDay, withAgents)
	ada := c.owner()
	c.ofStripe("PAY-AC11", c.goesOn(ada, "small"))
	_, form := c.ticks(ada, c.opensPay(ada, "big"), goOn)
	token := c.token(c.ada, c.acme)
	c.settled()
	main := dbfail.Keep(t, c.main.DB())
	asked := len(c.stripe.Asked())

	ways := c.waysToPay()
	for name := range c.addressesOfPaying() {
		if strings.HasSuffix(name, " /mcp") {
			continue // what agents ask at, which the service without Stripe here has not
		}
		path := strings.TrimSuffix(name, "*")
		if ways[name] == "" && path != name {
			_, below, _ := strings.Cut(path, " ")
			ways[name] = below + "any"
		}
		if ways[name] == "" {
			t.Errorf("PAY-R5 nobody said how %s is called: add it to waysToPay", name)
		}
	}
	posts := 0
	for name, below := range ways {
		method, _, _ := strings.Cut(name, " ")
		path := ada.root + below
		send := func(says map[string]string) answer {
			req := httptest.NewRequest(method, site+path, strings.NewReader(form.Encode()))
			if method == http.MethodPost {
				req.Header.Set("Content-Type", urlencoded)
			}
			for name, value := range says {
				req.Header.Set(name, value)
			}
			return c.browser().send(req)
		}
		if is := sameAnswer(send(map[string]string{"Authorization": "Bearer " + token}), send(nil)); is != "" {
			t.Errorf("PAY-R5 an agent's token at %s: %s, otherwise than without it", name, is)
		}
		if method != http.MethodPost {
			continue
		}
		posts++
		for from, says := range fromElsewhere {
			if a := ada.postSaying(says, path, form); a.status != http.StatusForbidden || a.to != "" {
				t.Errorf("PAY-R5 what an owner sends to %s from %s is answered %d, to %q, want 403", name, from, a.status, a.to)
			}
		}
	}
	c.settled()
	if posts == 0 {
		t.Error("PAY-R5 no address of paying takes a form")
	}
	if n := len(c.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R5 Stripe was asked %d times", n)
	}
	if changed := main.Changed(); changed != "" {
		t.Errorf("PAY-R5 it changed\n%s", changed)
	}
}

// TestTheKeyAndTheSecretStayWhereTheyAre: a customer pays, asks for the file of the organization,
// and the service is copied; then somebody sets a wrong key, of which Stripe shows a part in its
// answer. Neither the key nor the secret, nor how one begins, is in the log, on a page, in an
// email, or in any file the program wrote, those in the file for the customer included.
func TestTheKeyAndTheSecretStayWhereTheyAre(t *testing.T) { // PAY-R15, design §5
	t.Parallel()
	s, small := aStripeOfToday(t)
	s.Serve()
	box := postbox.Open(t)
	sells := &build{name: "with-stripe-and-a-secret", set: map[string]string{"stripeAt": s.URL}}
	p := newProgram(t, sells.path(t))
	of := aFolderOfTwo(t, p.data())
	sets := func(key string) {
		p.last = append(p.hosting(), "SMTP_PORT="+strconv.Itoa(box.Port), "BASE_URL="+site, "STRIPE_KEY="+key, "STRIPE_WEBHOOK_SECRET="+stripetest.Secret)
	}
	said := map[string]string{} // by where it was said
	looks := func(what string) *visitor {
		at, err := url.Parse(p.start(t))
		if err != nil {
			t.Fatal(err)
		}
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
		session, err := beside.CreateSession(of.ada, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		v := newVisitor(t, &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(at); r.Out.Host = r.In.Host }})
		v.root = rootOf(of.acme)
		v.hold(auth.CookieName, session)
		return v
	}
	reads := func(v *visitor, when string) {
		n := 0
		eachPageOf(t, v, func(path string) bool {
			return !strings.Contains(path, "/submissions/") && !strings.Contains(path, "sel=")
		}, func(path, _ string, a answer) {
			said["the page "+path+" "+when] = a.body + a.to
			n++
		})
		if n < 20 {
			t.Errorf("PAY-R15 %s only %d pages were read", when, n)
		}
	}

	sets(stripetest.Key)
	v := looks("first")
	path, form := v.fills(plainly(v.at("/plan/choose/"+small)), goOn, nil)
	page := v.post(path, form)
	if page.status != http.StatusSeeOther || !strings.HasPrefix(page.to, s.URL+"/c/") {
		t.Fatalf("going on to pay is answered %d, to %q", page.status, page.to)
	}
	if err := s.Pays(page.to, stripetest.Good); err != nil {
		t.Fatal(err)
	}
	for _, proof := range []string{stripetest.Secret, "whsec_of_somebody_else"} {
		for _, news := range s.News() {
			req := httptest.NewRequest("POST", site+newsAt, strings.NewReader(string(news.Body)))
			req.Header.Set("Stripe-Signature", stripetest.Proof(news.Body, proof, time.Now()))
			said["the answer to news"] += v.send(req).body
		}
	}
	reads(v, "as it is paid")
	v.makesFile(nil)
	reads(v, "with the file")
	p.command(t, "backup", "create")
	p.stop()
	said["the log"] = p.logged()

	sets(stripetest.Key[:len(stripetest.Key)-1] + "0") // as one is that was typed wrongly
	v = looks("with a wrong key")
	reads(v, "with a wrong key")
	if err := support.Until("Stripe to be asked with the wrong key", func() (bool, string, error) {
		return slices.ContainsFunc(s.Asked(), func(one stripetest.Asked) bool { return one.Status == http.StatusUnauthorized }), "asked " + strconv.Itoa(len(s.Asked())) + " times", nil
	}); err != nil {
		t.Error(err)
	}
	p.stop()
	said["the log with a wrong key"] = p.logged()

	for n, mail := range box.Got() {
		said["email "+strconv.Itoa(n+1)] = mail.Raw
	}
	files, zips := 0, 0
	if err := filepath.WalkDir(p.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || path == p.path {
			return err
		}
		files++
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		said["the file "+path] = string(content)
		z, err := zip.OpenReader(path)
		if err != nil {
			return nil // it is none
		}
		defer z.Close()
		zips++
		for _, one := range z.File {
			r, err := one.Open()
			if err != nil {
				return err
			}
			text, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			said["the file "+path+", in it "+one.Name] = string(text)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if files < 6 || zips == 0 || len(box.Got()) == 0 || said["the log"] == "" || !strings.Contains(said["the log with a wrong key"], "Stripe") {
		t.Errorf("PAY-R15 there were read %d files, %d of them for customers, %d emails, and a log of %d", files, zips, len(box.Got()), len(said["the log"]))
	}
	for where, text := range said {
		for what, word := range map[string]string{"the key": stripetest.Key[:8], "the end of the key": stripetest.Key[len(stripetest.Key)-10 : len(stripetest.Key)-1], "the secret": stripetest.Secret[:6]} {
			if at := strings.Index(text, word); at >= 0 {
				t.Errorf("PAY-R15 %s has %s: %q", where, what, text[max(0, at-80):min(len(text), at+60)])
			}
		}
	}
}
