package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "See plans" at every limit (T23 of phase 3, PAY-R23): an owner is led to the plans from each
// place where a limit is met, a colleague reads who can change the plan, and where no plan that is
// sold has more, or none is sold, it is "Ask us for more" as before. More emails are an extra's,
// also for whoever has the biggest plan (T25): hosted_no_email_test.go has the words of those. The places are in one list,
// limitPlaces, which hosted_see_plans_guard_test.go holds against the source. What the box says is
// tested in internal/handler (limits_plans_test.go). The driver is in hosted_counter_test.go, and
// every number is made up.

const (
	seePlans  = "See plans"
	whoCan    = "ada@people.example, the owner, can change the plan."
	fullLimit = "forms=1 users=2 submissions=1 held_days=14 agents=no twenty=no freebie=no"
)

// showsPlans fails unless a box leads an owner to the plans of an organization by its root, and
// tells anybody else who can change the plan, with no address.
func (a answer) showsPlans(t *testing.T, item string, owns bool, root string) {
	t.Helper()
	a = plainly(a)
	a.saysNone(t, item, askUs, "for more.")
	if strings.Contains(a.body, contact) || strings.Contains(a.body, "mailto:") {
		t.Errorf("%s the address to write to is there, beside plans that can be chosen", item)
	}
	if owns {
		a.saysNone(t, item, "can change the plan")
		if to := a.linkOrNone(seePlans); to != root+"/admin"+thePlans {
			t.Errorf("%s %q leads to %q, want %s: %.400s", item, seePlans, to, root+"/admin"+thePlans, a.reads())
		}
		return
	}
	a.saysAll(t, item, whoCan)
	a.saysNone(t, item, seePlans)
	if strings.Contains(a.body, "/admin/plan") {
		t.Errorf("%s it leads somebody on who can't change the plan: %s", item, a.body)
	}
}

// linkOrNone is link for a page that may lack it: "" then.
func (a answer) linkOrNone(words string) string {
	for _, one := range strings.Split(a.body, "<a ")[1:] {
		one, _, _ = strings.Cut("<a "+one, "</a>")
		if els, says := readHTML(one); says == words {
			return els[0].attr("href")
		}
	}
	return ""
}

// ---- the places ----

// whose says what an organization can do about a limit.
type whose string

const (
	aBiggerOne whose = "a bigger plan is sold"
	theBiggest whose = "theirs is the biggest"
	noStripe   whose = "without Stripe"
)

// atEveryLimit is the service with Acme at each of its limits at once: one form, two people, one
// message, of which some wait and some are held, no agents, and as many emails, all used.
func atEveryLimit(t *testing.T, is whose, emails int) *hosted {
	t.Helper()
	var h *hosted
	box := postbox.Open(t) // without a mail server an email to a waitlist is given up, and none waits
	if is == noStripe {
		h = theService(t, func(d *hostedDeps) { withAppsAndContact(d); d.sendsTo(box) })
		h.clock.Store(aMarchDay.UnixNano())
		h.allows(plan.Change{Forms: number(1), Users: number(2), Messages: number(1), HeldDays: number(14), Emails: number(emails), Agents: ptrTo(false), Twenty: ptrTo(false), Freebie: ptrTo(false), OwnName: ptrTo(false)})
	} else {
		c := aCounter(t, aMarchDay, withApps, func(d *hostedDeps) { d.sendsTo(box) })
		small := []string{"start"}
		if is == theBiggest {
			small = []string{"start", "small", "big"}
		}
		for _, short := range small {
			var form []string
			for name, value := range stripeSettings(fullLimit + fmt.Sprintf(" emails=%d", emails)) {
				form = append(form, "metadata["+name+"]", value)
			}
			c.inStripe("POST", "products/"+c.product[short], form...)
		}
		if is == aBiggerOne { // which has the name to take off, Twenty and the freebie
			c.inStripe("POST", "products/"+c.product["big"], "metadata[own_name]", "yes")
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "metadata[twenty]", "yes", "metadata[freebie]", "yes")
			}
		}
		c.takesOver()
		if is == theBiggest {
			c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
		}
		h = c.hosted
	}
	for range emails {
		if _, ok, err := h.main.TakeEmail(h.acme); err != nil || !ok {
			t.Fatalf("one of %d emails is left: %v, %v", emails, ok, err)
		}
	}
	thanked(t, "a message", writes(t, h, 1, "/f/zz-acme-f", chrome, "name=zz-in&message=hello"))
	h.waitsSince(1, "zz-acme-f", "", 2)
	h.waitsSince(1, "", "zz-acme-w", 1)
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "zz-going", WaitlistID: "zz-acme-w", Subject: "News zz-going", Body: "Soon."}, nil); err != nil {
			t.Fatal(err)
		}
	})
	h.settled()
	return h
}

// aPlace is where somebody meets a limit.
type aPlace struct {
	name  string
	words string // the notice that it is in begins with, or has, these
	open  func(h *hosted, v *visitor) answer
	not   []roles.Role // who doesn't come there
	// emails is how many the plan has, all of them used: the place is met with that number alone.
	// -1 is a place that is met with any, and walked with none.
	emails int
	// from are the functions and values of the program that it is said by, as the guard names them.
	from []string
}

// onPage is a page of the organization, by its address.
func onPage(path string) func(h *hosted, v *visitor) answer {
	return func(_ *hosted, v *visitor) answer { return v.lands(v.get(v.root + "/admin" + path)) }
}

var onlyMembers = []roles.Role{roles.Member}

// limitPlaces is every page on which a limit is named. One that is added stands here too, or the
// guard names it.
func limitPlaces() []aPlace {
	return []aPlace{
		{"the list of the forms", "1 of 1 form", onPage("/forms"), onlyMembers, -1, []string{"internal/handler/limits_box.go Reached"}},
		{"a new form", "1 of 1 form", onPage("/forms/new"), onlyMembers, -1, nil},
		{"a new form, sent", "1 of 1 form", func(_ *hosted, v *visitor) answer {
			return v.sendsTo("/forms/new", url.Values{"name": {"One too many"}})
		}, onlyMembers, -1, nil},
		{"the members", "2 of 2 users", onPage("/members"), onlyMembers, -1, []string{"internal/hosted/members.go noPlace"}},
		{"an invite", "2 of 2 users", onPage("/members/invite"), onlyMembers, -1, nil},
		{"an invite, sent", "2 of 2 users", func(_ *hosted, v *visitor) answer {
			return v.sendsTo("/members/invite", url.Values{"email": {"ivy@people.example"}, "role": {"member"}})
		}, onlyMembers, -1, nil},

		{"Home, while some wait", "are waiting", onPage(""), nil, -1, []string{"internal/handler/limits_box.go Waits", "internal/handler/limits_box.go becomes", "internal/handler/limits_box.go why"}},
		{"the list of the forms, while some wait", "are waiting", onPage("/forms"), nil, -1, nil},
		{"a form, while some wait", "are waiting", onPage("/forms/zz-acme-f"), nil, -1, nil},
		{"a waitlist, while some wait", "sign-up waits", onPage("/waitlists/zz-acme-w"), nil, -1, nil},
		{"the plan, while some wait", "are waiting", onPage("/plan"), onlyMembers, -1, []string{"internal/hosted/plan.go Plan"}},

		{"a hidden message", hiddenTitle, func(h *hosted, v *visitor) answer { return v.at("/quarantine?sel=" + h.heldHere(false)) }, nil, -1,
			[]string{"internal/handler/limits_box.go Hidden"}},
		{`"Not spam" with the month full`, "waits for room", func(h *hosted, v *visitor) answer {
			return v.sendsTo("/quarantine/"+h.heldHere(true)+"/restore", nil)
		}, nil, -1, []string{"internal/handler/limits_box.go Released"}},

		{"the settings of a form", notInYourPlan, onPage("/forms/zz-acme-f/edit"), onlyMembers, 0, []string{"internal/handler/limits_mail.go noEmail", "internal/handler/limits_mail.go noNoticeEmails"}},
		{"a new waitlist", notInYourPlan, onPage("/waitlists/new"), onlyMembers, 0, []string{"internal/handler/limits_mail.go noConfirmation",
			"internal/handler/limits_mail.go noEmailTitle", "internal/handler/limits_mail.go confirmationsAdded"}},
		{"the settings of a waitlist", notInYourPlan, onPage("/waitlists/zz-acme-w/edit"), onlyMembers, 0, nil},
		{"writing to a waitlist", notInYourPlan, onPage("/waitlists/zz-acme-w/broadcast"), onlyMembers, 0, []string{"internal/handler/limits_mail.go toWriteTo"}},
		{"an email that is on its way", notInYourPlan, onPage("/waitlists/zz-acme-w/broadcasts/zz-going"), onlyMembers, 0, []string{"internal/handler/waitlist_broadcast.go BroadcastDetail"}},
		{"writing to a waitlist, all used", "of March", onPage("/waitlists/zz-acme-w/broadcast"), onlyMembers, 1, []string{"internal/handler/limits_mail.go usedUp", "internal/handler/waitlist_broadcast.go compose"}},
		{"an email that is on its way, all used", "of March", onPage("/waitlists/zz-acme-w/broadcasts/zz-going"), onlyMembers, 1, nil},

		{"the freebie of a form that gives none", noFreebieInPlan, onPage("/forms/zz-acme-f/freebie"), onlyMembers, -1, []string{"internal/handler/form_freebie.go freebieInPlan"}},
		{"a freebie to add", noFreebieInPlan, onPage("/forms/zz-acme-f/freebie?add=1"), onlyMembers, -1, []string{"internal/handler/form_freebie.go freebieInPlan"}},

		{"the tokens", notInPlan, onPage("/tokens"), nil, -1, []string{"internal/handler/limits_agents.go agentsBox"}},
		{"a new token", notInPlan, onPage("/tokens/new"), nil, -1, nil},
		{"the skills for an agent", notInPlan, onPage("/skills"), nil, -1, nil},
		{"an app that asks to be let in", notInPlan, func(h *hosted, v *visitor) answer {
			if v.root != rootOf(h.acme) {
				h.t.Fatal("she is somewhere else")
			}
			h.usedLast(h.mia, h.acme)
			return v.askedBy(h.app("Assistant"))
		}, nil, -1, nil},

		{"the page of Twenty", noTwenty, onPage("/twenty"), onlyMembers, -1, nil},
		{"a new step to Twenty", noTwenty, onPage("/forms/zz-acme-f/after/new/twenty"), onlyMembers, -1, nil},
		{"the name before visitors", offIsNotIn, onPage("/settings/branding"), onlyMembers, -1, []string{"internal/handler/admin_branding.go may"}},
	}
}

const (
	notInYourPlan   = "Email is not in your plan"
	noFreebieInPlan = "A freebie is not in your plan"
)

// whereItIsAdded are the words of a place where email can be added, if they are others than those
// where nothing is sold.
var whereItIsAdded = map[string]string{"the settings of a form": noneAboutMessages}

// heldHere has one more message held in Acme's form, and gives its id: one that can be read, or
// one that came over what the plan has.
func (h *hosted) heldHere(read bool) (id string) {
	h.t.Helper()
	id = fmt.Sprintf("zz-late-%d", h.came.Add(1))
	many, want := 0, store.HeldHidden
	if read {
		many, want = 1000, store.Held
	}
	h.in(h.acme, func(s *store.Store) {
		out, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: "zz-acme-f", CreatedAt: h.now(), Data: map[string]string{"name": "Joe", "message": "casino"}}, 9, 5, nil, store.Allow(h.now(), 0, many, 14))
		if err != nil || out != want {
			h.t.Fatalf("%s is %q, %v", id, out, err)
		}
	})
	return id
}

// TestEveryLimitLeadsToThePlans walks all the places in turn, as each role.
func TestEveryLimitLeadsToThePlans(t *testing.T) { // PAY-AC40, PAY-AC5, PAY-R23, PAY-R4, limit.reached, limit.waiting, plan.usage
	t.Parallel()
	for _, is := range []whose{aBiggerOne, theBiggest, noStripe} {
		t.Run(string(is), func(t *testing.T) {
			t.Parallel()
			places, ran := limitPlaces(), map[string]bool{}
			for _, emails := range []int{0, 1} {
				h := atEveryLimit(t, is, emails)
				h.everyRole(func(role roles.Role, v *visitor) {
					owns := role == roles.Owner
					for _, one := range places {
						if slices.Contains(one.not, role) || max(one.emails, 0) != emails {
							continue
						}
						ran[one.name] = true
						item := fmt.Sprintf("PAY-AC40 %s, %s, as %s:", is, one.name, role)
						// Email is added where the plan has none, and where they are used and no plan has more.
						adds := one.emails == 0 || one.emails == 1 && is == theBiggest
						words := one.words
						if other := whereItIsAdded[one.name]; other != "" && is != noStripe {
							words = other
						}
						box := notice(t, one.open(h, v), words)
						switch {
						case adds && is != noStripe:
							box.addsEmail(t, item, owns, v.root)
						case is == aBiggerOne:
							box.showsPlans(t, item, owns, v.root)
						default:
							box.asksUs(t, item, owns)
						}
					}
				})
			}
			if len(ran) != len(places) {
				t.Errorf("%d of %d places were walked", len(ran), len(places))
			}
		})
	}
}

// TestThePlansAreReachedFromALimit: the button leads to a page that is there, with a plan on it
// that has more, for the owner alone.
func TestThePlansAreReachedFromALimit(t *testing.T) { // PAY-AC40, PAY-AC11
	t.Parallel()
	h := atEveryLimit(t, aBiggerOne, 0)
	ada := h.as(h.ada, h.acme)
	page := ada.lands(ada.get(notice(t, ada.at("/forms"), "1 of 1 form").link(t, seePlans)))
	must(t, page, http.StatusOK).saysAll(t, "PAY-AC40", "Choose a plan")
	plainly(page).cardOf(t, "Small").saysAll(t, "PAY-AC40", "13 forms")
	if card := page.cardOf(t, "Small"); card.linkOrNone("Upgrade") == "" {
		t.Errorf("PAY-AC40 the plan that has more can't be chosen: %s", card.words)
	}
}

// ---- whether a plan helps ----

// TestAPlanIsOfferedOnlyWhereItHelps: by what a plan on sale would change of the limit that is
// met, read from the copy of what is sold at each look. For forms and people it has to have room
// for one more than there are, and not only a higher number than theirs.
func TestAPlanIsOfferedOnlyWhereItHelps(t *testing.T) { // PAY-AC40, PAY-R3, PAY-R23
	t.Parallel()
	for name, one := range map[string]struct {
		change              func(c *counter)
		forms, people, says bool // whether the boxes lead to the plans; says is that of the tokens
	}{
		"each bigger plan has more": {func(*counter) {}, true, true, true},
		"nothing else is on sale": {func(c *counter) {
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "active", "false")
			}
		}, false, false, false},
		"what is dearer has more of one thing alone": {func(c *counter) {
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "metadata[forms]", "1", "metadata[agents]", "no")
			}
		}, false, true, false},
		"they have the biggest": {func(c *counter) {
			c.inStripe("POST", "products/"+c.product["big"], "metadata[forms]", "1", "metadata[users]", "2", "metadata[agents]", "no")
			c.inStripe("POST", "products/"+c.product["small"], "metadata[forms]", "1", "metadata[users]", "2", "metadata[agents]", "no")
			c.takesOver()
			c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
		}, false, false, false},
		"theirs isn't sold any more, and a bigger one is": {func(c *counter) {
			c.isOnAnOldPlan("forms=1 users=2")
		}, true, true, true},
		"theirs isn't sold any more, and none is bigger": {func(c *counter) {
			c.isOnAnOldPlan("forms=1 users=2")
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "metadata[forms]", "1", "metadata[users]", "1", "metadata[agents]", "no")
			}
		}, false, false, false},
		"more of both than the biggest has":                        {outgrown(2, 3), false, false, true},
		"exactly as many as the biggest has":                       {outgrown(3, 4), false, false, true},
		"the biggest alone has room, for exactly one more of each": {outgrown(4, 5), true, true, true},
		// What was agreed with them holds beside every plan, so another one changes nothing.
		"an exception says how many forms":  {func(c *counter) { c.excepted(plan.Change{Forms: number(1)}) }, false, true, true},
		"an exception says how many people": {func(c *counter) { c.excepted(plan.Change{Users: number(2), Agents: ptrTo(false)}) }, true, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay, withApps)
			c.inStripe("POST", "products/"+c.product["start"], "metadata[forms]", "1", "metadata[users]", "2")
			one.change(c)
			c.takesOver()
			ada := c.owner()
			has, err := c.main.Usage(c.acme)
			c.must(err)
			for _, box := range []struct {
				path, words string
				helps       bool
			}{{"/forms", fmt.Sprintf("%d of 1 form", has.Forms), one.forms}, {"/members", fmt.Sprintf("%d of 2 users", has.Users), one.people}, {"/tokens", notInPlan, one.says}} {
				a, item := notice(t, ada.at(box.path), box.words), "PAY-AC40 "+name+", "+box.path+":"
				if box.helps {
					a.showsPlans(t, item, true, ada.root)
				} else {
					a.asksUs(t, item, true)
				}
			}
		})
	}
}

// outgrown gives Acme three forms and four people, one of them invited, and the biggest plan that is
// sold so many. The one before it has fewer of both than there are.
func outgrown(forms, users int) func(c *counter) {
	return func(c *counter) {
		c.t.Helper()
		for n := range 2 {
			c.addsForm(c.acme, store.Form{ID: fmt.Sprint("zz-more-", n), Name: fmt.Sprint("More ", n)})
		}
		c.joins(c.jon, c.acme, c.ada)
		_, _, err := c.main.CreateInvite(service.Invite{Organization: c.acme, Email: "ivy@people.example", Role: service.Member, By: c.ada.ID, Until: c.now().Add(24 * time.Hour)})
		c.must(err)
		c.inStripe("POST", "products/"+c.product["small"], "metadata[forms]", "2", "metadata[users]", "3")
		c.inStripe("POST", "products/"+c.product["big"], "metadata[forms]", fmt.Sprint(forms), "metadata[users]", fmt.Sprint(users))
	}
}

// TestAHigherNumberHelpsHoweverMuchIsUsed, of messages and of emails: they are counted anew with
// each month, so it helps from the next one on at the latest.
func TestAHigherNumberHelpsHoweverMuchIsUsed(t *testing.T) { // PAY-AC40, PAY-R23
	t.Parallel()
	for more, helps := range map[int]bool{1: true, 0: false} {
		t.Run(fmt.Sprint(more, " more"), func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			for n := range 5 {
				thanked(t, "a message", writes(t, c.hosted, n, "/f/zz-acme-f", chrome, fmt.Sprint("message=zz-", n)))
			}
			c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
			for range 5 {
				if _, ok, err := c.main.TakeEmail(c.acme); err != nil || !ok {
					t.Fatalf("an email is left: %v, %v", ok, err)
				}
			}
			c.must(c.main.PutOnPlan(c.acme, c.product["start"]))
			c.inStripe("POST", "products/"+c.product["start"], "metadata[submissions]", "1", "metadata[emails]", "1")
			for _, short := range []string{"small", "big"} {
				c.inStripe("POST", "products/"+c.product[short], "metadata[submissions]", fmt.Sprint(1+more), "metadata[emails]", fmt.Sprint(1+more))
			}
			c.takesOver()
			c.waitsSince(1, "zz-acme-f", "", 2)
			ada := c.owner()
			for path, words := range map[string]string{"/forms": "are waiting", "/waitlists/zz-acme-w/broadcast": "of March"} {
				a, item := notice(t, ada.at(path), words), fmt.Sprintf("PAY-AC40 with %d more of it, %s:", more, path)
				switch {
				case helps:
					a.showsPlans(t, item, true, ada.root)
				case words == "of March": // an extra has more, and no plan
					a.addsEmail(t, item, true, ada.root)
				default:
					a.asksUs(t, item, true)
				}
			}
		})
	}
}

// isOnAnOldPlan puts Acme on a plan that isn't sold any more.
func (c *counter) isOnAnOldPlan(with string) {
	c.t.Helper()
	c.product["old"], _ = c.stripe.Sells("Old", 500, stripeSettings("formward=plan place=2 submissions=600 held_days=9 emails=0 agents=no "+with))
	c.takesOver()
	c.must(c.main.PutOnPlan(c.acme, c.product["old"]))
	c.inStripe("POST", "products/"+c.product["old"], "active", "false")
	c.takesOver()
}

// excepted gives Acme an exception for the month after the counter's day too.
func (c *counter) excepted(change plan.Change) {
	c.t.Helper()
	lasts, err := plan.NewException(change, c.now().AddDate(0, 2, 0))
	c.must(err)
	c.must(c.main.SetException(service.Exception{Organization: c.acme, Exception: lasts, Why: "a test"}))
}

// TestWhatIsSoldCountsAtTheNextLook: a bigger plan that comes, or goes, changes what the same box
// says, with no start in between and without a question to Stripe.
func TestWhatIsSoldCountsAtTheNextLook(t *testing.T) { // PAY-AC40, PAY-AC1, PAY-R16
	t.Parallel()
	c := aCounter(t, aMarchDay)
	for _, short := range []string{"start", "small", "big"} {
		c.inStripe("POST", "products/"+c.product[short], "metadata[forms]", "1")
	}
	c.takesOver()
	ada := c.owner()
	box := func() answer { return notice(t, ada.at("/forms"), "1 of 1 form") }
	box().asksUs(t, "PAY-AC40 with no plan for more forms", true)
	c.inStripe("POST", "products/"+c.product["big"], "metadata[forms]", "2")
	c.takesOver()
	asked := len(c.stripe.Asked())
	box().showsPlans(t, "PAY-AC40 once a plan has more forms", true, ada.root)
	c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
	if a := ada.at("/forms"); strings.Contains(a.words, "1 of 2 forms") || a.linkOrNone("New form") == "" {
		t.Errorf("PAY-AC40 with the bigger plan there is still a limit: %.300s", mainOf(a).words)
	}
	if n := len(c.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R16 for the box of a limit Stripe is asked %d times", n)
	}
}

// ---- a second organization ----

// TestASecondFreeOrganizationLeadsToThePlansOfTheFirst, while they own that one and a plan that
// costs something is sold: from the page of any organization, and from the page of whoever is in
// none. It names the one that is paid for then, which may be another one than that of the page.
func TestASecondFreeOrganizationLeadsToThePlansOfTheFirst(t *testing.T) { // PAY-AC40, ORG-D18
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.joinsAs(c.jon, c.acme, c.ada, service.Admin)
	const its1st = `Mine & "<i>his</i>"` // a name that tries to be more than one
	mine, err := c.main.CreateOrganization(its1st, c.jon.ID)
	c.must(err)
	c.settled()
	here, there := c.as(c.jon, mine.ID), c.as(c.jon, c.acme)
	its := rootOf(mine.ID) + "/admin" + thePlans
	pages := map[string]func() answer{
		"his own":                       func() answer { return here.at("/organizations/new") },
		"that of another":               func() answer { return there.at("/organizations/new") },
		"his own, with a name sent":     func() answer { return here.sendsTo("/organizations/new", url.Values{"name": {"Second"}}) },
		"that of another, and one sent": func() answer { return there.sendsTo("/organizations/new", url.Values{"name": {"Second"}}) },
	}
	leads := func(when string, plans bool) {
		t.Helper()
		for from, open := range pages {
			a := plainly(mainOf(must(t, open(), http.StatusOK)))
			item := "PAY-AC40 " + when + ", from " + from
			if plans {
				a.saysAll(t, item, "You have a free organization already: "+its1st+".")
			} else {
				a.saysAll(t, item, "You have a free organization already")
			}
			if strings.Contains(a.body, "<i>his") {
				t.Errorf("%s the page obeys the name", item)
			}
			if to := a.linkOrNone(seePlans); plans && (to != its || strings.Contains(a.body, "mailto:")) {
				t.Errorf("%s it leads to %q, want the plans of his own, %s", item, to, its)
			}
			if to := a.linkOrNone(askUs); !plans && (!strings.HasPrefix(to, "mailto:"+contact) || a.linkOrNone(seePlans) != "") {
				t.Errorf("%s it leads to %q, want an email to %s: %s", item, to, contact, a.reads())
			}
			if strings.Contains(a.body, rootOf(c.acme)+"/admin/plan") {
				t.Errorf("%s it leads to the plan of an organization that isn't his", item)
			}
		}
	}
	leads("while he owns the first", true)
	for _, short := range []string{"small", "big"} {
		c.inStripe("POST", "products/"+c.product[short], "active", "false")
	}
	c.takesOver()
	leads("with nothing else on sale", false)
	for _, short := range []string{"small", "big"} {
		c.inStripe("POST", "products/"+c.product[short], "active", "true")
	}
	c.takesOver()
	leads("with plans on sale again", true)

	c.joinsAs(c.ben, mine.ID, c.jon, service.Owner)
	c.becomes(c.jon, mine.ID, roles.Admin)
	leads("after he handed it on, and is an admin there", false)
	for _, open := range pages { // no more his, so it isn't said to be
		plainly(mainOf(open())).saysNone(t, "PAY-AC40 after he handed it on", "already: ")
	}
	c.must(c.main.RemoveMember(mine.ID, c.jon.ID, c.ben.ID))
	delete(pages, "his own")
	delete(pages, "his own, with a name sent")
	leads("after he left it", false)

	c.must(c.main.RemoveMember(c.acme, c.jon.ID, c.ada.ID))
	none := c.browser()
	page := none.lands(none.signsIn(c.jon.Username, theirPassphrase))
	page.saysAll(t, "PAY-AC40 in none", freeOne)
	page.saysNone(t, "PAY-AC40 in none", seePlans)
	if to := page.linkOrNone(askUs); !strings.HasPrefix(to, "mailto:"+contact) {
		t.Errorf("PAY-AC40 whoever is in none is led to %q", to)
	}
}

// ---- in emails ----

// lettersOf has the service send each of its emails about a limit of Acme, by its subject.
func lettersOf(t *testing.T, h *hosted, box *postbox.Box) (all map[string]postbox.Email) {
	t.Helper()
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec(support.EmailTo("id = 'zz-acme-f'", h.ada.Username)); err != nil {
			t.Fatal(err)
		}
	})
	for n := range 6 { // five in, of which each is an email, and one that waits
		thanked(t, "a message", writes(t, h, n, "/f/zz-acme-f", chrome, fmt.Sprintf("name=zz-%d&message=hello", n)))
		h.settled()
	}
	all = map[string]postbox.Email{}
	for _, one := range newLetters(box) {
		if ofALimit.MatchString(one.Raw) {
			e := one.Open(t)
			if e.To.Address != h.ada.Username {
				t.Errorf("PAY-AC40 %q goes to %s, who is no owner", e.Subject, e.To.Address)
			}
			all[e.Subject] = e
		}
	}
	if len(all) != 4 {
		t.Fatalf("PAY-AC40 the emails about limits are %d, want one near and one at the end, of the messages and of the emails: %v", len(all), subjectsIn(all))
	}
	return all
}

func subjectsIn(all map[string]postbox.Email) (names []string) {
	for name := range all {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// usedByNow is how many emails of the month Acme has used, once the one that every test begins
// with is over: that one may count in this month.
func (h *hosted) usedByNow() int {
	h.t.Helper()
	h.letterIsOver()
	n, err := h.main.EmailsUsed(h.acme)
	if err != nil {
		h.t.Fatal(err)
	}
	return n
}

// fiveOfEach gives these plans five messages a month, and leaves Acme five emails.
func (c *counter) fiveOfEach(plans ...string) {
	c.t.Helper()
	set := func(emails int) {
		for _, short := range plans {
			c.inStripe("POST", "products/"+c.product[short], "metadata[submissions]", "5", "metadata[emails]", strconv.Itoa(emails))
		}
		c.takesOver()
	}
	set(100) // or the email that every test begins with waits for a plan that has some
	set(c.usedByNow() + 5)
}

// ofTheEmails are the subjects of those that are about the emails of a month.
var ofTheEmails = regexp.MustCompile(`\bemails? left|\bemails? of \w+ (?:is|are) used`)

// TestTheEmailsOfALimitLeadToThePlans, each of the four by its one button and in its plain text.
// Those about emails lead to where more of them are added, where no plan has more.
func TestTheEmailsOfALimitLeadToThePlans(t *testing.T) { // PAY-AC40, PAY-AC5, PAY-R23, email.account.near, .over
	t.Parallel()
	for _, is := range []whose{aBiggerOne, theBiggest, noStripe} {
		t.Run(string(is), func(t *testing.T) {
			t.Parallel()
			box := postbox.Open(t)
			var h *hosted
			if is == noStripe {
				h = theService(t, func(d *hostedDeps) { withContact(d); d.sendsTo(box) })
				h.clock.Store(aMarchDay.UnixNano())
				h.allows(plan.Change{Messages: number(5), Emails: number(h.usedByNow() + 5)})
			} else {
				c := aCounter(t, aMarchDay, func(d *hostedDeps) { d.sendsTo(box) })
				if is == theBiggest {
					c.fiveOfEach("start", "small", "big")
					c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
				} else {
					c.fiveOfEach("start")
				}
				h = c.hosted
			}
			ofEmails := 0
			for subject, e := range lettersOf(t, h, box) {
				item := "PAY-AC40 " + string(is) + ", " + subject + ":"
				plans := site + rootOf(h.acme) + "/admin" + thePlans
				links := e.Page.Links()
				if len(links) == 0 {
					t.Errorf("%s it has no button", item)
					continue
				}
				if is != noStripe && ofTheEmails.MatchString(subject) {
					ofEmails++
				}
				if is == theBiggest && ofTheEmails.MatchString(subject) {
					to := site + rootOf(h.acme) + "/admin" + extrasAt + "/"
					if !strings.HasPrefix(links[0], to) || !strings.Contains(e.Text, links[0]) || !strings.Contains(e.Text, addEmail) || strings.Contains(e.Raw, "mailto:") || strings.Contains(e.Text, askUs) || strings.Contains(e.Text, seePlans) {
						t.Errorf("%s the button leads to %q, want below %s: %.600s", item, links[0], to, e.Text)
					}
					continue
				}
				if is == aBiggerOne {
					if links[0] != plans || !strings.Contains(e.Text, plans) || !strings.Contains(e.Text, seePlans) || strings.Contains(e.Raw, "mailto:") || strings.Contains(e.Text, askUs) {
						t.Errorf("%s the button leads to %q, want %s: %.600s", item, links[0], plans, e.Text)
					}
					continue
				}
				if !strings.HasPrefix(links[0], "mailto:"+contact+"?subject=Acme") || !strings.Contains(e.Text, askUs) || strings.Contains(e.Text, seePlans) || strings.Contains(e.Text, "/admin/plan") {
					t.Errorf("%s the button leads to %q, want an email to us: %.600s", item, links[0], e.Text)
				}
			}
			if is != noStripe && ofEmails != 2 {
				t.Errorf("PAY-AC40 %d emails are about the emails, want two", ofEmails)
			}
		})
	}
}

// TestAnEmailThatWasSentBeforeStillLeadsToThePlans: whatever has become of the plan and of the
// person since, and through signing in, where nobody is signed in.
func TestAnEmailThatWasSentBeforeStillLeadsToThePlans(t *testing.T) { // PAY-AC40, PAY-AC11
	t.Parallel()
	box := postbox.Open(t)
	c := aCounter(t, aMarchDay, func(d *hostedDeps) { d.sendsTo(box) })
	c.fiveOfEach("start")
	mia := c.anotherOwner()
	c.becomes(c.mia, c.acme, roles.Member)
	letters := lettersOf(t, c.hosted, box)
	about := slices.DeleteFunc(subjectsIn(letters), ofTheEmails.MatchString)
	if len(about) != 2 {
		t.Fatalf("PAY-AC40 about messages are %q", about)
	}
	to := linkIn(t, letters[about[0]])
	if !strings.HasSuffix(to, "/admin"+thePlans) {
		t.Fatalf("PAY-AC40 the email leads to %q", to)
	}
	ada := c.owner()
	opens := func(when string) {
		t.Helper()
		for who, page := range map[string]answer{"signed in": ada.lands(ada.get(to)), "signed out": func() answer {
			v := c.browser()
			return v.lands(v.press(v.lands(v.get(to)), "Sign in", typing{"Email": c.ada.Username, "Password": theirPassphrase}))
		}()} {
			if page.status != http.StatusOK || !strings.HasSuffix(strings.SplitN(page.path, "?", 2)[0], "/admin"+thePlans) || !strings.Contains(page.words, "Choose a plan") {
				t.Errorf("PAY-AC40 %s, %s, the link leads to %s (%d): %.300s", when, who, page.path, page.status, page.reads())
			}
		}
	}
	opens("with the plan of then")
	c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
	opens("with the biggest plan by now")
	for _, short := range []string{"small", "big"} {
		c.inStripe("POST", "products/"+c.product[short], "active", "false")
	}
	c.takesOver()
	opens("with a plan that isn't sold any more")
	// Somebody it was handed to reads that it is for owners, as at every page that is.
	if is := isRefusal(mia, "GET", mia.get(to)); is != "" {
		t.Errorf("PAY-AC11 a member who opens the link: %s", is)
	}
}

// ---- to an agent ----

// toldOfHidden is what an agent is told in place of a hidden message, without the signs that set
// a name apart.
func (h *hosted) toldOfHidden(token string) string {
	h.t.Helper()
	said := h.asks(token, "list_quarantine", nil)
	_, said, there := strings.Cut(said, `"text_hidden":"`)
	if !there {
		h.t.Fatal("ORG-AC21 an agent is not told of a hidden message")
	}
	said, _, _ = strings.Cut(strings.ReplaceAll(said, `\"`, "'"), `"`)
	return strings.NewReplacer("\u2068", "", "\u2069", "", `\u2068`, "", `\u2069`, "", "'", `"`).Replace(said)
}

// TestAnAgentIsToldWhoCanChangeThePlan and never an address: of a hidden message, and where the
// plan has no agents. Without Stripe, and with the biggest plan, it is told what it was before.
func TestAnAgentIsToldWhoCanChangeThePlan(t *testing.T) { // PAY-AC40, PAY-AC5, PAY-R23, ORG-AC21, ORG-AC26
	t.Parallel()
	const before = plan.HiddenWhy
	for _, is := range []whose{aBiggerOne, theBiggest, noStripe} {
		t.Run(string(is), func(t *testing.T) {
			t.Parallel()
			var h *hosted
			var agents func(yes string)
			if is == noStripe {
				h = theService(t, withAppsAndContact)
				agents = func(yes string) { h.agentsIn(yes == "yes") }
			} else {
				c := aCounter(t, aMarchDay, withApps)
				h = c.hosted
				all := []string{"start"}
				if is == theBiggest {
					all = []string{"start", "small", "big"}
					c.must(c.main.PutOnPlan(c.acme, c.product["big"]))
				}
				agents = func(yes string) {
					for _, short := range all {
						c.inStripe("POST", "products/"+c.product[short], "metadata[agents]", yes, "metadata[submissions]", "1")
					}
					c.takesOver()
				}
			}
			agents("yes")
			h.heldHere(false)
			its := map[roles.Role]string{roles.Owner: h.token(h.ada, h.acme)}
			for _, role := range []roles.Role{roles.Admin, roles.Member} {
				h.becomes(h.mia, h.acme, role)
				its[role] = h.token(h.mia, h.acme)
				h.saysToAgent(t, is, role, before, h.toldOfHidden(its[role]))
			}
			h.saysToAgent(t, is, roles.Owner, before, h.toldOfHidden(its[roles.Owner]))

			agents("no")
			for _, role := range []roles.Role{roles.Member, roles.Owner} {
				w := h.calls("203.0.113.9", its[role])
				if w.Code != http.StatusForbidden {
					t.Errorf("ORG-AC26 without agents in the plan %s's is answered %d", role, w.Code)
				}
				said := strings.NewReplacer("\u2068", "", "\u2069", "").Replace(strings.TrimSpace(w.Body.String()))
				h.saysToAgent(t, is, role, noAgents, said)
			}
		})
	}
}

// saysToAgent fails unless an agent of somebody with a role is told this of a limit, and then what
// to do about it.
func (h *hosted) saysToAgent(t *testing.T, is whose, role roles.Role, limit, said string) {
	t.Helper()
	item := fmt.Sprintf("PAY-AC40 %s, an agent of an %s:", is, role)
	after, ok := strings.CutPrefix(said, limit)
	switch after = strings.TrimSpace(after); {
	case !ok:
		t.Errorf("%s it is told %q, want it to begin with %q", item, said, limit)
	case is != aBiggerOne && after != "":
		t.Errorf("%s it is told %q more than before", item, after)
	case is == aBiggerOne && role == roles.Owner && !strings.Contains(after, seePlans):
		t.Errorf("%s it is told %q, want where an owner finds %q", item, after, seePlans)
	case is == aBiggerOne && role != roles.Owner && after != whoCan:
		t.Errorf("%s it is told %q, want %q", item, after, whoCan)
	}
	for _, no := range []string{"/admin", "http", "mailto:", contact, thePlans, "$", h.acme} {
		if strings.Contains(said, no) {
			t.Errorf("%s it learns of %q: %q", item, no, said)
		}
	}
}

// ---- where nothing is sold ----

// askedBefore is how many questions each of these pages had for the main database before plans
// were sold, with Acme at every limit and an owner who looks.
var askedBefore = map[string]int{"": 10, "/forms": 16, "/forms/zz-acme-f": 11, "/forms/zz-acme-f/edit": 11, "/members": 16, "/plan": 18, "/tokens": 13, "/organizations/new": 8}

// TestWithoutStripeALimitIsWhatItWas: no word of plans, and no question more to the main database
// than each page had.
func TestWithoutStripeALimitIsWhatItWas(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	h := atEveryLimit(t, noStripe, 0)
	h.isSoldWith(t, "Small (made up)") // plans were sold before
	if err := h.main.PutOnPlan(h.acme, "first"); err != nil {
		t.Fatal(err)
	}
	q := dbfail.Watch(t, h.main.DB())
	q.OfTheRequestAlone()
	ada := h.as(h.ada, h.acme)
	for path, most := range askedBefore {
		must(t, ada.get(ada.root+"/admin"+path), http.StatusOK)
		h.settled()
		var a answer
		n := q.During(nil, func() { a = must(t, ada.get(ada.root+"/admin"+path), http.StatusOK) })
		if n > most {
			t.Errorf("PAY-AC5 without Stripe /admin%s asks the main database %d times, and before it was %d", path, n, most)
		}
		plainly(a).saysNone(t, "PAY-AC5 without Stripe "+path, seePlans, "can change the plan", "Upgrade", "$")
		if strings.Contains(a.body, thePlans) {
			t.Errorf("PAY-AC5 without Stripe /admin%s leads to the plans", path)
		}
	}
}

// TestAnInstallKnowsNoPlans: neither the words nor the address.
func TestAnInstallKnowsNoPlans(t *testing.T) { // PAY-AC42, PAY-R24
	t.Parallel()
	r, s := testRouterWith(t, func(*serverDeps) {})
	v := admin(t, r)
	aForm(t, s, "f1", "Contact")
	for _, path := range []string{"", "/forms", "/forms/new", "/forms/f1", "/forms/f1/edit", "/waitlists/new", "/quarantine", "/tokens", "/tokens/new"} {
		a := plainly(must(t, v.get("/admin"+path), http.StatusOK))
		a.saysNone(t, "PAY-AC42 on an install "+path, seePlans, askUs, "change the plan", "your plan", "Upgrade", addEmail)
		if strings.Contains(a.body, "/admin/plan") {
			t.Errorf("PAY-AC42 on an install /admin%s leads to a plan", path)
		}
	}
}
