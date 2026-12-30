package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

// "Choose this" on the website (T64 of phase 6): from a plan there to the page before its payment, for whoever has no account,
// no organization, or both already. What is expected comes from the case of T64 ("sign-up, then the choice of that plan"),
// E1 of the design and PAY-R of phase 3: a payment begins with a press in the app, by an owner. How the choice is kept on
// the way is not said here: the tests follow the links and press the buttons. The page of the plans itself is in
// hosted_prices_test.go. Every plan, name and price is made up.

// aCounterWithMail is the counter on a day, where emails go out.
func aCounterWithMail(t *testing.T) *counter {
	t.Helper()
	letters := postbox.Open(t)
	c := aCounter(t, aMarchDay, func(d *hostedDeps) { d.sendsTo(letters) })
	c.letters = letters
	return c
}

// choosesThis presses "Choose this" of a plan on the website, by its name, and gives the page it leads to.
func (c *counter) choosesThis(v *visitor, name string) answer {
	c.t.Helper()
	page := must(c.t, v.get(thePrices), http.StatusOK)
	return plainly(must(c.t, v.lands(v.get(page.cardOf(c.t, name).link(c.t, "Choose this"))), http.StatusOK))
}

// signsUpFrom goes on from the page of the sign-up with an email that has no account: once with a password that is too short,
// then rightly, and by the link of the email.
func (c *counter) signsUpFrom(v *visitor, page answer, email string) {
	c.t.Helper()
	const create = "Create account"
	page = v.lands(v.press(page, create, typing{"Email": email, "Password": "short", terms: "on"}))
	page = v.lands(v.press(page, create, typing{"Email": email, "Password": hers, terms: "on"}))
	page.saysAll(c.t, "LCH-R2", checkMail)
	v.confirms(linkAt(c.t, c.site, mailTo(c.t, c.letters, email, 1)), "Confirm", hers)
}

// namesOne names an organization, with a mistake on the way, and gives the page after it.
func (v *visitor) namesOne(name string) answer {
	v.t.Helper()
	page := v.names(v.lands(v.get("/admin")), "evil.example")
	return plainly(v.lands(v.names(page, name)))
}

// before fails unless a page is the one before the payment of this plan, for this organization, and nothing was begun by it.
func (c *counter) before(when string, a answer, id, short string) {
	c.t.Helper()
	if want := rootOf(id) + "/admin" + c.payFor(short); a.path != want || a.status != http.StatusOK || a.buttonOf(goOn) == nil {
		c.t.Errorf("LCH-R2 %s they are at %s (%d), want at the page before the payment of what they chose, %s: %.300s", when, a.path, a.status, want, mainOf(a).reads())
	}
	c.nothingBought(when, id)
}

func (c *counter) nothingBought(when, id string) {
	c.t.Helper()
	if pages, paid := c.opened(), c.paidAll(); len(pages) != 0 || paid != "0 with []" {
		c.t.Errorf("LCH-R2 %s Stripe was asked for %d payment pages, and the subscriptions are %s, before anybody pressed", when, len(pages), paid)
	}
	c.is("LCH-R2 "+when+" the organization has", c.has(id), onStart)
}

func TestChooseThisLeadsToThatPlan(t *testing.T) { // LCH-R2, E1
	t.Parallel()
	const jons = "jon@people.example"
	for what, one := range map[string]struct {
		who, name string // and the organization they come to
		begins    func(c *counter) *visitor
		goes      func(c *counter, v *visitor, page answer) answer
	}{
		"signing up, the link of the email and a name": {ivy, "Ivy's", (*counter).stranger, func(c *counter, v *visitor, page answer) answer {
			c.signsUpFrom(v, page, ivy)
			return v.namesOne("Ivy's")
		}},
		"signing up with a session that has ended": {ivy, "Ivy's", func(c *counter) *visitor {
			v := c.browser()
			v.hold("formward_session", "zz-ended")
			return v
		}, func(c *counter, v *visitor, page answer) answer {
			c.signsUpFrom(v, page, ivy)
			return v.namesOne("Ivy's")
		}},
		"signing up after a look at the page to sign in, and a wrong password there": {ivy, "Ivy's", (*counter).stranger, func(c *counter, v *visitor, page answer) answer {
			page = must(c.t, v.get(page.link(c.t, "Sign in")), http.StatusOK)
			page = v.lands(v.press(page, "Sign in", typing{"Email": ivy, "Password": theirPassphrase}))
			page = must(c.t, v.get(page.link(c.t, "Create an account")), http.StatusOK)
			c.signsUpFrom(v, page, ivy)
			return v.namesOne("Ivy's")
		}},
		"an account that signs in instead": {"ada@people.example", acmeName, (*counter).stranger, func(c *counter, v *visitor, page answer) answer {
			return plainly(v.goesOnAs(page, c.ada.Username, theirPassphrase))
		}},
		"an account that was forgotten, and the email says so": {"ada@people.example", acmeName, (*counter).stranger, func(c *counter, v *visitor, page answer) answer {
			n := len(lettersTo(c.letters, c.ada.Username))
			v.lands(v.press(page, "Create account", typing{"Email": c.ada.Username, "Password": hers, terms: "on"}))
			at := linkAt(c.t, c.site, mailTo(c.t, c.letters, c.ada.Username, n+1))
			return plainly(v.goesOnAs(v.lands(v.get(at)), c.ada.Username, theirPassphrase))
		}},
		"an account in no organization that signs in": {jons, "Jon's", (*counter).stranger, func(c *counter, v *visitor, page answer) answer {
			page = v.names(v.goesOnAs(page, jons, theirPassphrase), "evil.example")
			return plainly(v.lands(v.names(page, "Jon's")))
		}},
		"signed in, in no organization": {jons, "Jon's", func(c *counter) *visitor { return c.as(c.jon, c.acme) }, func(_ *counter, v *visitor, page answer) answer {
			return plainly(v.lands(v.names(page, "Jon's")))
		}},
		"signed in, in an organization": {"ada@people.example", acmeName, (*counter).owner, func(_ *counter, _ *visitor, page answer) answer { return page }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounterWithMail(t)
			v := one.begins(c)
			on := one.goes(c, v, c.choosesThis(v, "Small"))
			id := c.organizationNamed(one.who, one.name)
			c.before("by "+what, on, id, "small")
			// Once they were there it is forgotten: what they do next leads where it always does.
			password := theirPassphrase
			if one.who == ivy {
				password = hers
			}
			v.lands(v.press(v.lands(v.get("/admin")), "Sign out", nil))
			v.root = "" // by the page to sign in that everybody has
			if later := v.lands(v.signsIn(one.who, password)); later.status != http.StatusOK || !strings.HasPrefix(later.path, rootOf(id)+"/admin") || strings.Contains(later.path, "/plan") {
				t.Errorf("LCH-R2 when they sign in once more they are at %s (%d), want where a sign-in leads that chose nothing", later.path, later.status)
			}
		})
	}
}

// stranger is somebody who was never here.
func (c *counter) stranger() *visitor { return c.browser() }

// TestWhoMayNotPayChoosesNothing: a member who is signed in sees what that page says to a member, today and from the website.
func TestWhoMayNotPayChoosesNothing(t *testing.T) { // LCH-R2, PAY-AC29
	t.Parallel()
	c := aCounterWithMail(t)
	v := c.as(c.mia, c.acme)
	page := must(t, v.get(thePrices), http.StatusOK)
	if a := v.lands(v.get(page.cardOf(t, "Small").link(t, "Choose this"))); a.status != http.StatusForbidden || !strings.Contains(a.reads(), "This page is for owners") || a.buttonOf(goOn) != nil {
		t.Errorf("LCH-R2 a member who chooses gets %d at %s, want that the page is for owners: %.300s", a.status, a.path, mainOf(a).reads())
	}
	c.nothingBought("when a member chooses", c.acme)

	// Somebody who chooses and then comes in by an invite is a member there too.
	w := c.browser()
	c.choosesThis(w, "Small")
	in := w.lands(w.joinsBy(w.opens(c.linkInto(c.acme, ivy))))
	if in.status != http.StatusOK || !strings.HasPrefix(in.path, rootOf(c.acme)+"/admin") || in.buttonOf(goOn) != nil {
		t.Errorf("LCH-R2 who chose, and was invited as a member, is at %s (%d), want at a page of the organization", in.path, in.status)
	}
	c.nothingBought("when somebody chooses and joins", c.acme)
}

// TestTheLastChoiceIsTheOneThatCounts, also when it is the free plan.
func TestTheLastChoiceIsTheOneThatCounts(t *testing.T) { // LCH-R2
	t.Parallel()
	c := aCounterWithMail(t)
	v := c.browser()
	c.choosesThis(v, "Small")
	on := plainly(v.goesOnAs(c.choosesThis(v, "Big"), c.ada.Username, theirPassphrase))
	c.before("after Small and then Big", on, c.acme, "big")

	v = c.browser()
	c.choosesThis(v, "Small")
	free := must(t, v.get(must(t, v.get(thePrices), http.StatusOK).cardOf(t, "Start").link(t, "Start free")), http.StatusOK)
	if at := v.goesOnAs(free, c.ada.Username, theirPassphrase); at.status != http.StatusOK || !strings.HasPrefix(at.path, rootOf(c.acme)+"/admin") || strings.Contains(at.path, "/plan") {
		t.Errorf("LCH-R2 after Small and then the free plan they are at %s (%d), want where a sign-in leads that chose nothing", at.path, at.status)
	}
	c.nothingBought("after the free plan", c.acme)
}

// TestAPlanThatChangesOnTheWay: between "Choose this" and the organization the service sells something else.
func TestAPlanThatChangesOnTheWay(t *testing.T) { // LCH-R2, PAY-AC24
	t.Parallel()
	for what, one := range map[string]struct {
		changes func(c *counter)
		want    func(t *testing.T, c *counter, a answer)
	}{
		"it is taken off sale": {func(c *counter) {
			c.inStripe("POST", "products/"+c.product["small"], "active", "false")
			c.takesOver()
		}, func(t *testing.T, c *counter, a answer) {
			if got := strings.Join(a.offers(t).plans, "; "); !strings.HasSuffix(a.path, "/admin"+thePlans) || strings.Contains(got, "Small") || !strings.Contains(got, "Big") {
				t.Errorf(`LCH-R2 they are at %s with the plans %.300q, want at "Choose a plan" without the one that is gone`, a.path, got)
			}
		}},
		"it costs something else": {func(c *counter) { c.costs("small", 1250); c.takesOver() }, func(t *testing.T, c *counter, a answer) {
			c.before("with another price", a, c.organizationNamed(ivy, "Ivy's"), "small")
			mainOf(a).saysAll(t, "LCH-AC2", "$12.50")
			mainOf(a).saysNone(t, "LCH-AC2", "$11.00")
		}},
		"nothing is sold any more": {func(c *counter) {
			c.startsAgain(func(d *hostedDeps) { withContact(d); d.sendsTo(c.letters) })
		}, func(t *testing.T, c *counter, a answer) {}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounterWithMail(t)
			v := c.browser()
			c.signsUpFrom(v, c.choosesThis(v, "Small"), ivy)
			one.changes(c)
			on := v.namesOne("Ivy's")
			id := c.organizationNamed(ivy, "Ivy's")
			if on.status != http.StatusOK || !strings.HasPrefix(on.path, rootOf(id)+"/admin") {
				t.Errorf("LCH-R2 when %s they are at %s (%d), want at a page of their organization", what, on.path, on.status)
			}
			one.want(t, c, on)
			c.nothingBought("when "+what, id)
		})
	}
}

// TestAnEmailThatIsOpenedElsewhere: who chose on a computer and opens the email on a phone has an account and an organization
// like anybody, whether or not the choice is known there.
func TestAnEmailThatIsOpenedElsewhere(t *testing.T) { // LCH-R2
	t.Parallel()
	c := aCounterWithMail(t)
	v, phone := c.browser(), c.browser()
	page := c.choosesThis(v, "Small")
	v.lands(v.press(page, "Create account", typing{"Email": ivy, "Password": hers, terms: "on"}))
	phone.confirms(linkAt(t, c.site, mailTo(t, c.letters, ivy, 1)), "Confirm", hers)
	if reads := phone.lands(phone.get("/admin")); reads.buttonOf("Sign in") != nil { // the link alone lets nobody in
		phone.lands(phone.signsIn(ivy, hers))
	}
	on := phone.namesOne("Ivy's")
	id := c.organizationNamed(ivy, "Ivy's")
	if on.status != http.StatusOK || !strings.HasPrefix(on.path, rootOf(id)+"/admin") {
		t.Errorf("LCH-R2 they are at %s (%d), want at a page of their organization", on.path, on.status)
	}
	c.nothingBought("with the email opened elsewhere", id)
}

// TestAStrangePlanInTheAddress of "Choose this" is no plan: signing up and signing in go on as ever.
func TestAStrangePlanInTheAddress(t *testing.T) { // LCH-R2
	t.Parallel()
	c := aCounterWithMail(t)
	c.product["gone"], _ = c.stripe.Sells("Gone", 2200, stripeSettings("formward=plan place=9 forms=1 users=1 submissions=1 held_days=9 emails=0 agents=no"))
	c.takesOver()
	c.inStripe("POST", "products/"+c.product["gone"], "active", "false")
	c.takesOver()
	link := c.onTheWebsite().cardOf(t, "Small").link(t, "Choose this")
	if n := strings.Count(link, c.product["small"]); n != 1 {
		t.Fatalf("LCH-R2 %q leads to %q, which names its plan %d times", "Choose this", link, n)
	}
	for what, plan := range map[string]string{
		"made up":           "prod_zz-made-up",
		"one that is gone":  c.product["gone"],
		"the free one":      c.product["start"],
		"an extra":          c.product["mail"],
		"nothing":           "",
		"markup":            `"><script>alert(1)</script>`,
		"another site":      "//evil.example/x",
		"a whole address":   "https://evil.example/x",
		"a way up":          "../../../../admin/logout",
		"dots":              "..",
		"a question":        "x?next=//evil.example",
		"a line break":      "x\r\nSet-Cookie: formward_session=zz",
		"a nought":          "x\x00y",
		"no letters at all": "\xff\xfe",
		"a very long one":   strings.Repeat("prod_", 600),
	} {
		t.Run(what, func(t *testing.T) {
			v := c.browser()
			at := strings.Replace(link, c.product["small"], url.QueryEscape(plan), 1)
			page := v.lands(v.get(at))
			if page.status != http.StatusOK || page.buttonOf("Create account") == nil {
				t.Fatalf("LCH-R2 with %q the page is %s (%d), want the one to sign up: %.300s", plan, page.path, page.status, page.reads())
			}
			if strings.Contains(page.body, "<script>alert") || len(plan) > 2 && strings.Contains(page.reads(), plan) {
				t.Errorf("LCH-R2 with %q the page says it: %.300s", plan, page.reads())
			}
			on := v.goesOnAs(page, c.ada.Username, theirPassphrase)
			if on.status != http.StatusOK || !strings.HasPrefix(on.path, rootOf(c.acme)+"/admin") || on.buttonOf(goOn) != nil {
				t.Errorf("LCH-R2 with %q they are at %s (%d), want at a page of their organization that sells nothing they did not choose", plan, on.path, on.status)
			}
			if strings.Contains(on.body, "<script>alert") || strings.Contains(on.body, "evil.example") {
				t.Errorf("LCH-R2 with %q the page after it has it: %.300s", plan, mainOf(on).reads())
			}
			if !reachesApp(v) {
				t.Errorf("LCH-R2 with %q they are signed out", plan)
			}
		})
	}
	c.nothingBought("whatever the address says", c.acme)
}

// TestTheWayFromTheWebsiteToAPayment is the whole of it once, by a press of the owner and no sooner.
func TestTheWayFromTheWebsiteToAPayment(t *testing.T) { // LCH-R2, LCH-AC2
	t.Parallel()
	c := aCounterWithMail(t)
	v := c.browser()
	page := plainly(v.goesOnAs(c.choosesThis(v, "Small"), c.ada.Username, theirPassphrase))
	c.before("after signing in", page, c.acme, "small")
	for where, a := range map[string]answer{"the website": c.onTheWebsite().cardOf(t, "Small"), "the page before the payment": mainOf(page)} {
		if !strings.Contains(a.reads(), "$11.00") {
			t.Errorf("LCH-AC2 %s does not say $11.00 a month: %.400s", where, a.reads())
		}
	}
	p := c.ofStripe("going on", v.press(page, goOn, nil))
	c.is("LCH-R2 before the card the organization has", c.has(c.acme), onStart)
	c.pays(p)
	c.comes(v, p.Back)
	c.is("LCH-R2 after it", c.has(c.acme), onSmall)
}

// TestAPlanIsChosenWhereTheirRoleMayPay: whoever is in several organizations comes to the plan of one that they own, the
// last used of those, whichever they used last of all; and who owns none is told that the page is for owners.
func TestAPlanIsChosenWhereTheirRoleMayPay(t *testing.T) { // LCH-R2, PAY-AC29
	t.Parallel()
	const none, acme, box, third = "none", "Acme", "Boxworks", "the third"
	for what, one := range map[string]struct {
		role  roles.Role // of Ada in Boxworks; she owns Acme
		third bool       // whether she owns a third one too
		used  []string   // one after the other, the last one last
		want  string
	}{
		"a member of the one used last":                    {roles.Member, false, []string{acme, box}, acme},
		"an admin of the one used last":                    {roles.Admin, false, []string{acme, box}, acme},
		"an owner of the one used last":                    {roles.Owner, false, []string{acme, box}, box},
		"an owner of two others, the first used later":     {roles.Member, true, []string{third, acme, box}, acme},
		"an owner of two others, the second used later":    {roles.Member, true, []string{acme, third, box}, third},
		"a member who used the one they own never before":  {roles.Member, false, []string{box}, acme},
		"an owner of none, who is a member of two of them": {roles.Member, false, []string{acme, box}, none},
	} {
		for in, way := range map[string]func(c *counter, who access.User) answer{
			"signed out": func(c *counter, who access.User) answer {
				v := c.browser()
				return v.goesOnAs(c.choosesThis(v, "Small"), who.Username, theirPassphrase)
			},
			"signed in": func(c *counter, who access.User) answer {
				v := c.as(who, c.box)
				page := must(c.t, v.get(thePrices), http.StatusOK)
				return v.lands(v.get(page.cardOf(c.t, "Small").link(c.t, "Choose this")))
			},
		} {
			t.Run(what+", "+in, func(t *testing.T) {
				t.Parallel()
				c := aCounterWithMail(t)
				who, ids := c.ada, map[string]string{acme: c.acme, box: c.box}
				if one.want == none {
					who = c.mia // a member of both
				} else {
					c.joinsAs(c.ada, c.box, c.ben, service.Role(one.role))
				}
				if one.third {
					ids[third] = c.organizationOf(c.jon, "The third") // nobody makes a second free one
					c.joinsAs(c.ada, ids[third], c.jon, service.Owner)
				}
				for _, name := range one.used {
					c.must(c.main.SetLastUsed(ids[name], who.ID))
				}
				on := way(c, who)
				if one.want != none {
					c.before("as "+what+", "+in+",", plainly(on), ids[one.want], "small")
					return
				}
				if on.status != http.StatusForbidden || !strings.Contains(on.reads(), "This page is for owners") || on.buttonOf(goOn) != nil {
					t.Errorf("LCH-R2 they are at %s (%d), want that the page is for owners: %.300s", on.path, on.status, mainOf(on).reads())
				}
				c.nothingBought("without a role to pay", c.acme)
			})
		}
	}
}

// signsInBy is a sign-in by a link that names a page to go on to, a look at that page, and a sign-out after it.
func (v *visitor) signsInBy(link, email string) {
	v.t.Helper()
	page := must(v.t, v.get(link), http.StatusOK)
	there := must(v.t, v.lands(v.press(page, "Sign in", typing{"Email": email, "Password": theirPassphrase})), http.StatusOK)
	if !strings.HasSuffix(there.path, "/admin/waitlists") {
		v.t.Fatalf("the link leads to %s, want to the page that it names", there.path)
	}
	v.lands(v.press(there, "Sign out", nil))
}

const toWaitlists = "/admin/login?next=%2Fadmin%2Fwaitlists"

// TestAChoiceEndsWithTheNextSignIn, also with one by a link that names another page: days later nobody expects to be led to
// a payment. The question of an app is still open then.
func TestAChoiceEndsWithTheNextSignIn(t *testing.T) { // LCH-R2, ORG-AC15
	t.Parallel()
	c := aCounterWithMail(t)
	v := c.browser()
	c.choosesThis(v, "Small")
	v.signsInBy(toWaitlists, c.ada.Username)
	if on := v.lands(v.signsIn(c.ada.Username, theirPassphrase)); on.status != http.StatusOK || strings.Contains(on.path, "/plan") {
		t.Errorf("LCH-R2 signed in once by a link to another page, and then plainly, they are at %s (%d), want where a sign-in leads that chose nothing", on.path, on.status)
	}

	h := theService(t, withApps)
	a, w := h.app("Assistant"), h.browser()
	must(t, w.lands(w.get(a.question)), http.StatusOK)
	w.signsInBy(toWaitlists, h.ada.Username)
	a.led(t, "signed in once by a link to another page, and then plainly", w.signsIn(h.ada.Username, theirPassphrase))
}

// TestAChoiceIsKeptAsLongAsThePrivacyPageSays, and no longer.
func TestAChoiceIsKeptAsLongAsThePrivacyPageSays(t *testing.T) { // LCH-R2, LCH-R3
	t.Parallel()
	c := aCounterWithMail(t)
	says := regexp.MustCompile(`or which plan you chose on our website, for (\d+) hours`).FindStringSubmatch(c.legalPage("/privacy").reads())
	if says == nil {
		t.Fatal("LCH-R3 the page about privacy does not say how long a browser keeps the plan that was chosen")
	}
	hours, err := strconv.Atoi(says[1])
	c.must(err)
	early, late := c.browser(), c.browser()
	link := must(t, early.get(thePrices), http.StatusOK).cardOf(t, "Small").link(t, "Choose this")
	early.lands(early.get(link))
	if lasts := late.get(link).lastsFor(t, "formward_question"); lasts != time.Duration(hours)*time.Hour {
		t.Errorf("LCH-R3 the browser is told to keep the plan for %v, and the page about privacy says %d hours", lasts, hours)
	}
	c.passes(time.Duration(hours)*time.Hour - time.Minute)
	c.before("a minute before it ends", plainly(early.lands(early.signsIn(c.ada.Username, theirPassphrase))), c.acme, "small")
	c.passes(2 * time.Minute)
	if on := late.lands(late.signsIn(c.ada.Username, theirPassphrase)); on.status != http.StatusOK || strings.Contains(on.path, "/plan") {
		t.Errorf("LCH-R3 a minute after it ends they are at %s (%d), want where a sign-in leads that chose nothing", on.path, on.status)
	}
}
