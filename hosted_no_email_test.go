package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The pages of a form and of a waitlist where no email goes out (T25 of phase 3, PAY-R19): they
// say so, that all else still arrives, and how email is added. What a box says where nothing is
// sold is tested in hosted_see_plans_test.go, whose list of places has these pages too. The words
// are those of the drawings form.notify.extra (batch-8) and waitlist.write.plan (batch-5).

const addEmail = "Add email"

// withoutEmail are the pages that say it, each with what the box says of it and of what still works.
var withoutEmail = []struct{ name, path, title, says string }{
	{"the settings of a form", "/forms/zz-acme-f/edit", noneAboutMessages, "New messages still arrive in the inbox. Add email to your plan, and each new message is sent to the address below."},
	{"a new form", "/forms/new", noneAboutMessages, "New messages still arrive in the inbox. Add email to your plan, and each new message is sent to the address below."},
	{"the settings of a waitlist", "/waitlists/zz-acme-w/edit", notInYourPlan, "New sign-ups still join the list, and get no confirmation. What you write here is kept, and used once email is in your plan."},
	{"a new waitlist", "/waitlists/new", notInYourPlan, "New sign-ups still join the list, and get no confirmation. What you write here is kept, and used once email is in your plan."},
	{"writing to a waitlist", "/waitlists/zz-acme-w/broadcast", notInYourPlan, "Add email to your plan to write to the 2 people on this list. You can still export them."},
}

const noneAboutMessages = "No emails are sent about new messages"

// addsEmail fails unless a box leads an owner to where email is added, and tells anybody else who
// can change the plan, with no address. It gives where the button leads.
func (a answer) addsEmail(t *testing.T, item string, owns bool, root string) (to string) {
	t.Helper()
	a = plainly(a)
	a.saysNone(t, item, askUs, seePlans, "for more.", "bigger plan", "Upgrade", "$")
	if !owns {
		a.saysAll(t, item, whoCan)
		if strings.Contains(a.body, "<a ") || strings.Contains(a.body, "/admin/plan") {
			t.Errorf("%s it leads somebody on who can't change the plan: %s", item, a.body)
		}
		return ""
	}
	a.saysNone(t, item, "can change the plan")
	if to = a.linkOrNone(addEmail); !strings.HasPrefix(to, root+"/admin"+extrasAt+"/") {
		t.Errorf("%s %q leads to %q, want below %s: %.400s", item, addEmail, to, root+"/admin"+extrasAt+"/", a.reads())
	}
	return to
}

// TestWithoutEmailAPageSaysHowToAddIt, as an owner and an admin open it. A member doesn't come to
// these pages, and learns nothing there.
func TestWithoutEmailAPageSaysHowToAddIt(t *testing.T) { // PAY-AC21, PAY-R19, PAY-R5, form.notify.extra
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.everyRole(func(role roles.Role, v *visitor) {
		for _, one := range withoutEmail {
			item := "PAY-AC21 " + one.name + ", as " + string(role) + ":"
			if role == roles.Member {
				a := v.get(v.root + "/admin" + one.path)
				if is := isRefusal(v, "GET", a); is != "" {
					t.Errorf("%s %s", item, is)
				}
				plainly(a).saysNone(t, item, addEmail, one.title)
				continue
			}
			page := v.at(one.path)
			box := notice(t, page, one.title)
			plainly(box).saysAll(t, item, one.title, one.says)
			if to := box.addsEmail(t, item, role == roles.Owner, v.root); role == roles.Owner && to != v.root+"/admin"+c.extraAt("mail") {
				t.Errorf("%s it leads to %q, want %s", item, to, c.extraAt("mail"))
			}
			// "The address below" is below it.
			if field := strings.Index(page.body, `name="email_to"`); field >= 0 && field < strings.Index(page.body, one.title) {
				t.Errorf("form.notify.extra %s the box stands under the address that it calls the one below", item)
			}
		}
	})
}

// TestEmailIsAddedFromAForm: from its box to the payment page and back. Then the pages have no
// box, and when it was stopped and is over they have it again.
func TestEmailIsAddedFromAForm(t *testing.T) { // PAY-AC21, PAY-AC16, PAY-R19
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	boxes := func(when string, want bool) {
		t.Helper()
		for _, one := range withoutEmail {
			a := plainly(mainOf(c.owner().at(one.path)))
			if is := strings.Contains(a.words, one.title); is != want || !want && a.linkOrNone(addEmail) != "" {
				t.Errorf("PAY-AC21 %s %s says that no email goes out: %v, want %v", when, one.name, is, want)
			}
		}
	}
	boxes("before", true)
	page := plainly(ada.lands(ada.get(notice(t, ada.at("/forms/zz-acme-f/edit"), noneAboutMessages).link(t, addEmail))))
	page.saysAll(t, "PAY-AC21", "Add email", "430 a month")
	p := c.ofStripe("PAY-AC21", ada.press(page, goOn, nil))
	boxes("on the payment page", true)
	c.pays(p)
	c.comes(ada, p.Back)
	boxes("when it is paid", false)
	c.stops(ada, "Email")
	boxes("when it was stopped", false)
	c.itIs(at(2027, 4, 1, 0, 0))
	boxes("when it is over", true)
}

// TestWhereEmailIsAdded: at the one extra that gives some, on the page of the plan where there are
// several, and nowhere that wouldn't change how many there are.
func TestWhereEmailIsAdded(t *testing.T) { // PAY-AC21, PAY-AC40, PAY-R19, PAY-R3, design E14
	t.Parallel()
	const itsPage, thePlan, plans, us = "its page", "the page of the plan", "the plans", "us"
	for what, one := range map[string]struct {
		change func(c *counter)
		want   string
	}{
		"one is sold": {func(*counter) {}, itsPage},
		"two are sold": {func(c *counter) {
			c.product["mails"], c.price["mails"] = c.stripe.Sells("Emails", 1900, stripeSettings("formward=extra place=2 emails=4300"))
		}, thePlan},
		"one with emails and one without": {func(c *counter) { c.sellsRoom() }, itsPage},
		"one without emails": {func(c *counter) {
			c.sellsRoom()
			c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
		}, plans},
		"none is sold": {func(c *counter) { c.inStripe("POST", "products/"+c.product["mail"], "active", "false") }, plans},
		"none is sold, and no plan has emails": {func(c *counter) {
			c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "metadata[emails]", "0")
			}
		}, us},
		"an exception says that there are none": {func(c *counter) { c.excepted(plan.Change{Emails: number(0)}) }, us},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			one.change(c)
			c.takesOver()
			ada := c.owner()
			title := notInYourPlan
			a := notice(t, ada.at("/waitlists/zz-acme-w/edit"), title)
			switch item := "PAY-AC21 " + what + ":"; one.want {
			case itsPage:
				if to := a.linkOrNone(addEmail); to != ada.root+"/admin"+c.extraAt("mail") {
					t.Errorf("%s it leads to %q", item, to)
				}
			case thePlan:
				if to := a.linkOrNone(addEmail); to != ada.root+"/admin/plan" {
					t.Errorf("%s it leads to %q, want the page of the plan, which has both", item, to)
				}
			case plans:
				a.showsPlans(t, item, true, ada.root)
			case us:
				a.asksUs(t, item, true)
			}
		})
	}
}

// TestWhoHasTheExtraIsNotLedToItAgain: with its emails used, more come with a bigger plan, or
// from us.
func TestWhoHasTheExtraIsNotLedToItAgain(t *testing.T) { // PAY-AC21, PAY-AC40, PAY-R18
	t.Parallel()
	for what, one := range map[string]struct {
		paid  string
		stops bool
		plans bool
	}{"a bigger plan has more": {"small", false, true}, "it was stopped, and a bigger plan has more": {"small", true, true}, "theirs is the biggest": {"big", false, false}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), one.paid, "mail")
			c.letterIsOver()
			for _, short := range []string{"small", "big", "mail"} {
				emails := map[string]string{"small": "1", "big": "2", "mail": "3"}[short]
				c.inStripe("POST", "products/"+c.product[short], "metadata[emails]", emails)
			}
			c.takesOver()
			for {
				_, ok, err := c.main.TakeEmail(c.acme)
				if c.must(err); !ok {
					break
				}
			}
			ada := c.owner()
			if one.stops {
				c.stops(ada, "Email")
			}
			box := notice(t, ada.at("/waitlists/zz-acme-w/broadcast"), "of March")
			if one.plans {
				box.showsPlans(t, "PAY-AC40 "+what+":", true, ada.root)
			} else {
				box.asksUs(t, "PAY-AC40 "+what+":", true)
			}
			if box.linkOrNone(addEmail) != "" {
				t.Errorf("PAY-AC21 %s: what is there already can be added", what)
			}
		})
	}
}

// ofExtras are the words that a page has of an extra.
var ofExtras = regexp.MustCompile(`\bExtras?\b|\bAdd email\b|Added to any plan|Emails this month|Keep it\b|add email to your plan`)

// TestWithoutStripeThereAreNoExtras: also where some were sold before. No page has a word of them,
// and none asks the main database more than it did. An install knows nothing of it.
func TestWithoutStripeThereAreNoExtras(t *testing.T) { // PAY-AC5, PAY-AC21, PAY-AC42, PAY-R4, PAY-R24
	t.Parallel()
	for text, is := range map[string]bool{"Extras": true, "Add email to your plan": true, "Emails this month": true, "Extra text": true, "extra": false, "80 emails a month": false} {
		if ofExtras.MatchString(text) != is {
			t.Fatalf("that %q is of an extra is %v", text, !is)
		}
	}
	for _, emails := range []int{0, 80} {
		h := theService(t, withContact)
		h.isSoldWith(t, "Small (made up)")
		if err := h.main.PutOnPlan(h.acme, "first"); err != nil {
			t.Fatal(err)
		}
		h.allows(plan.Change{Emails: number(emails)})
		h.letterIsOver()
		q := dbfail.Watch(t, h.main.DB())
		q.OfTheRequestAlone()
		ada := h.as(h.ada, h.acme)
		paths := []string{"/plan"}
		for _, one := range withoutEmail {
			paths = append(paths, one.path)
		}
		for _, path := range paths {
			must(t, ada.get(ada.root+"/admin"+path), http.StatusOK)
			h.settled()
			var a answer
			n := q.During(nil, func() { a = plainly(mainOf(must(t, ada.get(ada.root+"/admin"+path), http.StatusOK))) })
			if most, known := askedBefore[path]; known && n > most {
				t.Errorf("PAY-AC5 with %d emails and no Stripe /admin%s asks the main database %d times, and before it was %d", emails, path, n, most)
			}
			if found := ofExtras.FindString(a.words); found != "" || strings.Contains(a.body, extrasAt) {
				t.Errorf("PAY-AC5 with %d emails and no Stripe /admin%s speaks of an extra: %q", emails, path, found)
			}
		}
	}
	r, s := testRouterWith(t, func(*serverDeps) {})
	v := admin(t, r)
	aForm(t, s, "f1", "Contact")
	for _, path := range []string{"/forms/new", "/forms/f1/edit", "/waitlists/new", "/account"} {
		a := plainly(must(t, v.get("/admin"+path), http.StatusOK))
		if found := ofExtras.FindString(a.words); found != "" || strings.Contains(a.body, extrasAt) {
			t.Errorf("PAY-AC42 on an install /admin%s speaks of an extra: %q", path, found)
		}
	}
}

// TestTheLinkOfAnEmailToAddEmailStillLeads: whatever has become of the extra since.
func TestTheLinkOfAnEmailToAddEmailStillLeads(t *testing.T) { // PAY-AC21, PAY-AC40
	t.Parallel()
	for what, one := range map[string]struct {
		change func(c *counter)
		pays   string // the button that the page has, by its first word, or ""
	}{
		"nothing":        {func(*counter) {}, goOn},
		"it was added":   {func(c *counter) { c.paysFor(stripetest.Good, "mail") }, ""},
		"a plan is paid": {func(c *counter) { c.paysFor(stripetest.Good, "small") }, addFor},
		"it isn't sold any more": {func(c *counter) {
			c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
			c.takesOver()
		}, ""},
		"a month has gone by": {func(c *counter) { c.passes(31 * 24 * time.Hour) }, goOn},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			to := rootOf(c.acme) + "/admin" + c.extraAt("mail")
			one.change(c)
			ada := c.owner()
			a := ada.lands(ada.get(to))
			if a.status != http.StatusOK || !strings.HasPrefix(a.path, ada.root+"/admin/plan") {
				t.Errorf("PAY-AC21 %s, and the link leads to %s (%d)", what, a.path, a.status)
			}
			found := ""
			for _, name := range buttonsOf(a) {
				if name == goOn || strings.HasPrefix(name, addFor) {
					found = name
				}
			}
			if !strings.HasPrefix(found, one.pays) || (found == "") != (one.pays == "") {
				t.Errorf("PAY-AC21 %s, and the page has the button %q, want %q", what, found, one.pays)
			}
		})
	}
}
