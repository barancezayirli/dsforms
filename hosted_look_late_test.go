package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever opens a page that asks Stripe waits for the answer (T26 of phase 3). By the time it is
// there they may be in the organization no more, or own it no more: the front door let them in
// before that. The presses have the same in hosted_press_late_test.go.

// latePage is a page, or a way to somewhere, in a state in which it asks Stripe.
type latePage struct {
	paid  []string // what Acme pays for; nil for nothing
	opens func(c *counter, v *visitor) (path string)
	shows string // what an owner has of it once Stripe has answered, on the page or in where it leads
}

// latePages has a line for each GET that asks Stripe and each thing that it asks for. A task that
// adds one (T25, T27) adds its line here: what is paid by then, whatever else has to be so done at
// the beginning of opens, and its address; until then the test below names it.
var latePages = map[string]map[string]latePage{
	"GET /admin/plan": {
		"back from the payment page, and it is paid": {shows: "/admin/plan", opens: func(c *counter, v *visitor) string {
			p := c.ofStripe("PAY-AC11", c.goesOn(v, "small"))
			c.pays(p)
			return strings.TrimPrefix(p.Back, c.site)
		}},
		"back from it, and it is not": {shows: "Submissions this month", opens: func(c *counter, v *visitor) string {
			return strings.TrimPrefix(c.ofStripe("PAY-AC11", c.goesOn(v, "small")).Back, c.site)
		}},
	},
	"GET /admin/plan/choose": {
		"the payment page was left": {shows: "Nothing was paid, and nothing changed.", opens: func(c *counter, v *visitor) string {
			return strings.TrimPrefix(c.ofStripe("PAY-AC11", c.goesOn(v, "small")).Left, c.site)
		}},
		"it was left, and it is paid": {shows: "/admin/plan?paid=1", opens: func(c *counter, v *visitor) string {
			p := c.ofStripe("PAY-AC11", c.goesOn(v, "small"))
			c.pays(p)
			return strings.TrimPrefix(p.Left, c.site)
		}},
	},
	"GET /admin/plan/choose/{plan}": {
		"a bigger plan, and what it costs today": {paid: []string{"small"}, shows: upgradeFor, opens: func(c *counter, v *visitor) string {
			return v.root + "/admin" + c.payFor("big")
		}},
		"a smaller plan": {paid: []string{"big"}, shows: goDown, opens: func(c *counter, v *visitor) string {
			return v.root + "/admin" + c.payFor("small")
		}},
		"the new month is just beginning": {paid: []string{"big"}, shows: justBeginning, opens: func(c *counter, v *visitor) string {
			c.notes("small")
			c.itIs(theFirst(0, 10))
			return v.root + "/admin" + c.payFor("big")
		}},
	},
	"GET /admin/plan/extras/{extra}": {
		"an extra, and what it costs today": {paid: []string{"small"}, shows: addFor, opens: func(c *counter, v *visitor) string {
			return v.root + "/admin" + c.extraAt("mail")
		}},
		"the new month is just beginning": {paid: []string{"small"}, shows: justBeginning, opens: func(c *counter, v *visitor) string {
			c.notes("big")
			c.itIs(theFirst(0, 10))
			return v.root + "/admin" + c.extraAt("mail")
		}},
	},
	"GET /admin/plan/payment": {
		"payment and invoices":           {paid: []string{"small"}, shows: invoicesAt + "in_", opens: atItsAddress(billingAt)},
		"back from the page of the card": {paid: []string{"small"}, shows: invoicesAt + "in_", opens: atItsAddress(billingAt + "?from=card")},
	},
	"GET /admin/plan/invoices/{invoice}": {
		"the file of an invoice": {paid: []string{"small"}, shows: "invoice.example", opens: func(c *counter, v *visitor) string {
			return v.root + "/admin" + invoicesAt + fmt.Sprint(c.theInvoices(fmt.Sprint(c.subscription()["customer"]))[0]["id"])
		}},
	},
	"GET /admin/plan/fix": {
		"back from the page of the card, and it pays": {paid: []string{"small"}, shows: billingAt, opens: func(c *counter, v *visitor) string {
			return c.backFromTheCard(v, stripetest.Good)
		}},
		"back from it with a card that is refused": {paid: []string{"small"}, shows: fixAt, opens: func(c *counter, v *visitor) string {
			return c.backFromTheCard(v, stripetest.Refused)
		}},
	},
	"GET /admin/organization/delete": {
		"whether something is paid that goes on": {paid: []string{"small"}, shows: "Cancel the plan first", opens: atItsAddress("/organization/delete")},
	},
}

// atItsAddress is a page that is asked for by its address alone.
func atItsAddress(at string) func(*counter, *visitor) string {
	return func(_ *counter, v *visitor) string { return v.root + "/admin" + at }
}

// backFromTheCard is the address with which Stripe's page of the card leads back to the month that is
// unpaid, once another card was given there.
func (c *counter) backFromTheCard(v *visitor, then stripetest.Card) string {
	c.t.Helper()
	c.aMonthIsUnpaid()
	page, back := c.toAnotherCard(v)
	c.stripe.Picks(page, then)
	return strings.TrimPrefix(back, c.site)
}

// aMonthIsUnpaid is April, for which the bank said no.
func (c *counter) aMonthIsUnpaid() {
	c.t.Helper()
	c.paysNextWith(stripetest.Refused)
	c.turnsTo(utc(time.April, 1, 12, 0))
	if owed := c.owed(); len(owed) != 1 {
		c.t.Fatalf("open are %v, so this tests no month that is unpaid", owed)
	}
	c.settled()
}

// lateStripe is a way to Stripe that counts what is asked, and keeps the answer to one of it back.
type lateStripe struct {
	http.RoundTripper
	asked, free chan struct{} // asked has one once that one is asked

	mu    sync.Mutex
	on    bool
	n     int  // how many were asked since it is on
	keeps int  // which one waits, 0 for none
	away  bool // from that one on there is no answer
}

var errSlow = errors.New("there was no answer in time")

func (s *lateStripe) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	if s.on {
		s.n++
	}
	waits, away := s.on && s.n == s.keeps, s.on && s.away && s.keeps > 0 && s.n >= s.keeps
	s.mu.Unlock()
	a, err := s.RoundTripper.RoundTrip(r)
	if waits {
		s.asked <- struct{}{}
		<-s.free
	}
	if away && err == nil {
		_, _ = io.Copy(io.Discard, a.Body)
		return nil, errors.Join(errSlow, a.Body.Close())
	}
	return a, err
}

func (s *lateStripe) begins(keeps int, away bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on, s.n, s.keeps, s.away = true, 0, keeps, away
}

// ends gives how many were asked since it began.
func (s *lateStripe) ends() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = false
	return s.n
}

// slow is the service with Acme as the page needs it, its second owner, and the address she opens.
func (p latePage) slow(t *testing.T) (c *counter, s *lateStripe, mia *visitor, path string) {
	t.Helper()
	if p.paid == nil {
		c = aCounter(t, midMarch())
	} else {
		c = aPayer(t, midMarch(), p.paid...)
	}
	s = &lateStripe{RoundTripper: c.stripe.Transport(), asked: make(chan struct{}, 1), free: make(chan struct{})}
	c.startsAgain(func(d *hostedDeps) {
		c.asBefore(d)
		d.paidThrough(t, s)
	})
	c.takesOver()
	mia = c.anotherOwner()
	path = p.opens(c, mia)
	c.settled()
	return c, s, mia, path
}

// TestAPageThatWaitedForStripeIsAskedForAnew: whoever is taken out, or is no owner any more, while
// the last answer of Stripe is awaited has what their next request has, and nothing of what Stripe
// said, also where it has no answer in the end. Who is asked for after the last one is asked for
// after each. Where nothing happens meanwhile the page has what it is for, or none of that would
// say anything.
func TestAPageThatWaitedForStripeIsAskedForAnew(t *testing.T) { // PAY-AC11, PAY-R5, PAY-R11, design §3, E18
	t.Parallel()
	becomes := func(is roles.Role) func(c *counter) error {
		return func(c *counter) error { c.becomes(c.mia, c.acme, is); return nil }
	}
	c := aCounter(t, aMarchDay)
	routes := asksOf(t, c.table(c.acme), rootOf(c.acme))
	for name, states := range latePages {
		meanwhile := map[string]func(c *counter) error{
			"she is taken out":           func(c *counter) error { return c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID) },
			"she is made a plain member": becomes(roles.Member),
		}
		if roles.As(roles.Admin).Can(routes[name].action) { // who has the page then, without what is an owner's
			meanwhile["she is made an admin"] = becomes(roles.Admin)
		}
		for what, one := range states {
			t.Run(what, func(t *testing.T) {
				t.Parallel()
				_, s, mia, path := one.slow(t)
				s.begins(0, false)
				a := mia.get(path)
				last := s.ends()
				if last == 0 || a.status != http.StatusOK && a.status != http.StatusSeeOther || !strings.Contains(a.to+a.body, one.shows) {
					t.Fatalf("PAY-AC11 nothing happens meanwhile: Stripe is asked %d times, and %s is answered %d, to %q, want %q in it: %.500s", last, name, a.status, a.to, one.shows, mainOf(a).words)
				}
				for happens, do := range meanwhile {
					for ends, away := range map[string]bool{"Stripe answers": false, "Stripe has no answer": true} {
						t.Run(happens+", and "+ends, func(t *testing.T) {
							t.Parallel()
							c, s, mia, path := one.slow(t)
							s.begins(last, away)
							answers := make(chan answer, 1)
							go func() { answers <- mia.get(path) }()
							support.Comes(t, "the last question to Stripe", func() (any, bool) {
								return len(answers), len(s.asked) > 0 || len(answers) > 0
							})
							if len(answers) > 0 {
								t.Fatalf("it is answered before question %d to Stripe, so this tests nothing", last)
							}
							c.must(do(c))
							close(s.free)
							a := support.Within(t, support.Hangs, answers, "the page")
							next := mia.get(path) // with Stripe as it was, or the payment is confirmed by then
							if a.status != next.status || a.to != next.to || mainOf(a).words != mainOf(next).words {
								t.Errorf("PAY-AC11 %s is answered %d, to %q: %.300s\nand the next one %d, to %q: %.300s", name, a.status, a.to, mainOf(a).words, next.status, next.to, mainOf(next).words)
							}
							if next.status == http.StatusOK && happens != "she is made an admin" {
								t.Errorf("PAY-AC11 %s has %s all the same afterwards: %.300s", happens, name, mainOf(next).words)
							}
						})
					}
				}
			})
		}
	}
}

// TestEveryPageThatAsksStripeIsTriedSlow finds the pages of an organization that ask Stripe by the
// code, whatever has to be so for it, and by opening them, and wants each in latePages.
func TestEveryPageThatAsksStripeIsTriedSlow(t *testing.T) { // PAY-AC11, design §3
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	routes := asksOf(t, c.table(c.acme), rootOf(c.acme))
	answered, asks := whatAnswers(t), whoAsksStripe(t)
	ada := c.owner()
	for _, name := range slices.Sorted(maps.Keys(routes)) {
		path, page := strings.CutPrefix(name, "GET ")
		if !page || strings.HasSuffix(path, "/*") || !strings.HasPrefix(path, "/admin") { // else nobody signs in for it
			continue
		}
		by, known := answered[path]
		if !known {
			t.Errorf("%s is registered in no way that whatAnswers can read, so nobody can say whether it asks Stripe", name)
		}
		asking := slices.ContainsFunc(by, func(one string) bool { return asks[one] })
		if !asking && !strings.Contains(path, "{") {
			before := len(c.stripe.Asked())
			ada.get(ada.root + path)
			asking = len(c.stripe.Asked()) > before
		}
		if tried := len(latePages[name]) > 0; asking && !tried {
			t.Errorf("PAY-AC11 %s asks Stripe, and nobody said how it is opened: add it to latePages", name)
		} else if tried && !asking {
			t.Errorf("%s is in latePages, and asks Stripe nothing that is found here", name)
		}
	}
	for name := range latePages {
		if _, is := routes[name]; !is {
			t.Errorf("PAY-AC11 %s is not there", name)
		}
	}
}

// whatAnswers reads off the code which methods may answer each address of a page: the one that its
// route names, or those that are put in the place that it names, such as o.billing.
func whatAnswers(t *testing.T) map[string][]string {
	t.Helper()
	in, routes := map[string][]string{}, map[string][]string{}
	_, files := astcheck.Package(t, ".")
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			one, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if place, ok := one.Key.(*ast.Ident); ok {
				ast.Inspect(one.Value, func(n ast.Node) bool {
					if to, ok := n.(*ast.SelectorExpr); ok {
						in[place.Name] = append(in[place.Name], to.Sel.Name)
					}
					return true
				})
			}
			return true
		})
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 || !callOf("Get")(call) {
				return true
			}
			path, ok := call.Args[0].(*ast.BasicLit)
			to, is := call.Args[1].(*ast.SelectorExpr)
			if ok && is {
				at := astcheck.Strings(path)[0]
				if by := in[to.Sel.Name]; by != nil {
					routes[at] = append(routes[at], by...)
				} else {
					routes[at] = append(routes[at], to.Sel.Name)
				}
			}
			return true
		})
	}
	return routes
}

// whoAsksStripe are the functions of internal/hosted by name that call a method of its Till, or
// something in the package that does.
func whoAsksStripe(t *testing.T) map[string]bool {
	t.Helper()
	fset, files := astcheck.Package(t, "internal/hosted")
	uses := types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
	// What is imported is not looked up, and what the package itself declares is all that counts.
	_, _ = (&types.Config{Error: func(error) {}}).Check("checked", fset, slices.Collect(maps.Values(files)), &uses)
	calledBy, asks := map[types.Object][]types.Object{}, map[types.Object]bool{}
	var ofTill []types.Object
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			me := uses.Defs[fn.Name]
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				name, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				to, ok := uses.Uses[name].(*types.Func)
				if !ok {
					return true
				}
				calledBy[to] = append(calledBy[to], me)
				if of := to.Signature().Recv(); of != nil {
					if till, is := of.Type().(*types.Named); is && till.Obj().Name() == "Till" {
						ofTill = append(ofTill, to)
					}
				}
				return true
			})
		}
	}
	names := map[string]bool{}
	for todo := ofTill; len(todo) > 0; todo = todo[1:] {
		for _, by := range calledBy[todo[0]] {
			if !asks[by] {
				asks[by], names[by.Name()] = true, true
				todo = append(todo, by)
			}
		}
	}
	return names
}
