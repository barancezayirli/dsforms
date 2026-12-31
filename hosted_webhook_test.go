package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The service hands its webhooks the guard of internal/reach, whose rules are tested
// there: here, that every way to a webhook goes through it, with the service's own
// addresses as they were set.

// webhookWays are the ways to send to the webhook of a form of Acme, by the handler that has
// the sender. TestWhoeverSendsAWebhookIsKnown says that there is no other.
var webhookWays = map[string]map[string]func(h *hosted, v *visitor, n int, form string) answer{
	// What the runs of the three ways below send by, which has no way of its own.
	"chatDoer": {},
	"SubmitHandler": {"a message": func(h *hosted, _ *visitor, n int, form string) answer {
		req := httptest.NewRequest("POST", site+"/f/"+form, strings.NewReader(url.Values{"name": {"Jane"}, "message": {"About zz-sent-to-" + form + "."}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:7::%x", n+1))
		return newVisitor(h.t, h).send(req)
	}},
	"QuarantineHandler": {
		"not spam": func(h *hosted, v *visitor, _ int, form string) answer {
			h.in(h.acme, func(s *store.Store) { held(h.t, s, form, form+"-one", time.Hour, map[string]string{"name": "Joe"}) })
			return v.post(v.root+"/admin/quarantine/"+form+"-one/restore", nil)
		},
		"not spam, picked": func(h *hosted, v *visitor, _ int, form string) answer {
			h.in(h.acme, func(s *store.Store) { held(h.t, s, form, form+"-two", time.Hour, map[string]string{"name": "Joe"}) })
			return v.post(v.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {form + "-two"}})
		},
	},
	"AdminHandler": {"the test": func(_ *hosted, v *visitor, _ int, form string) answer {
		return v.lands(v.press(v.opensStep(form, 1), sendATest, nil))
	}},
	"BackgroundOptions": {"let in at night": func(h *hosted, _ *visitor, _ int, form string) answer {
		h.in(h.acme, func(s *store.Store) {
			none := store.Allow(h.now(), 0, 0, 14)
			where, err := s.TakeSubmission(store.Submission{ID: form + "-three", FormID: form, RawData: `{"name":"Joe"}`, CreatedAt: h.now()}, none)
			if err != nil || where != store.Waits {
				h.t.Errorf("one that is to wait is %v (%v), so this tests nothing", where, err)
			}
		})
		h.behind.Round(context.Background())
		return answer{}
	}},
}

// TestEveryWebhookOfTheServiceIsGuarded: each way, in each format, to each kind of address.
// It is not parallel, since the log is one for the whole program.
func TestEveryWebhookOfTheServiceIsGuarded(t *testing.T) { // ORG-AC28, ORG-R17, ACT-AC49
	const public, private, own = "93.184.215.14", "10.0.0.5", "116.203.10.9"
	n := ownnet.New(t)
	n.Name("inside.example", private)
	n.Name("hook.example", public)
	for _, a := range []string{public, private, own, "127.0.0.1"} { // whoever is reached takes it
		n.Serve(a+":80", func(http.ResponseWriter, *http.Request) {})
	}
	h := theService(t, func(d *hostedDeps) {
		d.cfg.Hosted.Own = []netip.Prefix{netip.MustParsePrefix("151.101.0.0/22"), netip.MustParsePrefix("116.203.10.0/28")}
		d.guard.Lookup, d.guard.Connect = n.Lookup, n.Connect
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
	})
	v := h.as(h.ada, h.acme)
	logged := ownprocess.LogOf(t)

	each, visitor := 0, 0 // ways, and who sends
	for _, ways := range webhookWays {
		each += len(ways)
	}
	// sendsAll goes every way to one address, and gives what the page says of the test.
	sendsAll := func(form, address, format string) (says string) {
		t.Helper()
		h.addsForm(h.acme, store.Form{ID: form, Name: "Contact", WebhookURL: address, WebhookFormat: format})
		h.later(time.Minute) // an organization sends so many test messages in a minute
		for _, ways := range webhookWays {
			for way, goes := range ways {
				visitor++
				a := goes(h, v, visitor, form)
				switch way {
				case "the test":
					says = plainly(a).reads()
					if notices(a) == "" && reasonAt(a) == "" {
						t.Errorf("ORG-AC28 %s, %s: the page after the test says nothing of it", address, format)
					}
					says = notices(a) + reasonAt(a)
				case "a message":
					if a.status != http.StatusFound || !strings.HasSuffix(a.to, "/f/"+form+"/thanks") {
						t.Errorf("ORG-AC28 %s, %s: the visitor is answered %d, to %q, want thanks", address, format, a.status, a.to)
					}
				case "let in at night": // nobody is answered
				default:
					must(t, a, http.StatusSeeOther)
				}
			}
		}
		if got := h.has(h.acme, "submissions", "zz-sent-to-"+form+"."); got != 1 {
			t.Errorf("ORG-AC28 %s, %s: the message is stored %d times, want once", address, format, got)
		}
		return says
	}

	// An address that is inside by itself is refused at its field, and one that leads there when it is
	// called. Each has one sentence.
	atTheField, called, ofOurOwn := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, address := range []string{"http://127.0.0.1/", "http://" + private + "/", "http://inside.example/", "http://" + own + "/f/f1", "http://[::ffff:127.0.0.1]/"} {
		for _, format := range []string{"generic", "slack", "discord"} {
			form := fmt.Sprintf("in-%d-%s", i, format)
			test := sendsAll(form, address, format)
			if strings.Contains(test, cameThrough) || test == "" {
				t.Errorf("ORG-AC28 %s, %s: the test says %q", address, format, test)
			}
			sentences := atTheField
			if strings.Contains(address, "inside.example") {
				sentences = called
			}
			if strings.Contains(address, own) { // a public address, which either may refuse
				ofOurOwn[test] = true
			} else {
				sentences[test] = true
			}
			// They go out after the answer, and the sender gives each its line.
			line := "webhook of form " + form + ": "
			if err := support.Until(fmt.Sprint(each-1, " refusals of ", form), func() (bool, string, error) {
				refused, reached := strings.Count(logged.String(), line), n.Reached()
				return refused >= each-1 || len(reached) > 0, fmt.Sprintf("%d, and connections to %q", refused, reached), nil
			}); err != nil {
				t.Fatalf("ORG-AC28 %s, %s: %v", address, format, err)
			}
			if reached := n.Reached(); len(reached) > 0 {
				t.Fatalf("ORG-AC28 %s, %s: connections were begun to %q", address, format, reached)
			}
			for l := range strings.Lines(logged.String()) {
				if strings.Contains(l, line) && !strings.Contains(l, "not a public") {
					t.Errorf("ORG-AC28 %s, %s: the log gives another reason: %q", address, format, l)
				}
			}
		}
	}

	// A closed port of a public address is told in the same words.
	called[sendsAll("closed", "http://hook.example:81/", "generic")] = true
	if len(called) != 1 || len(atTheField) != 1 {
		t.Errorf("ORG-AC28 the test of a webhook has more than one sentence: %q, and at its field %q", slices.Collect(maps.Keys(called)), slices.Collect(maps.Keys(atTheField)))
	}

	for test := range ofOurOwn {
		if !called[test] && !atTheField[test] {
			t.Errorf("ORG-AC28 of the service's own address a third sentence is told: %q", test)
		}
	}

	for _, format := range []string{"generic", "slack", "discord"} {
		if test := sendsAll("out-"+format, "http://hook.example/", format); !strings.Contains(test, cameThrough) {
			t.Errorf("ORG-AC28 a public address, %s: the test says %q", format, test)
		}
	}
	want := 3 * each
	if err := support.Until(fmt.Sprint(want, " connections to the public address"), func() (bool, string, error) {
		to := map[string]int{}
		for _, a := range n.Reached() {
			to[a]++
		}
		return to[public+":80"] == want, fmt.Sprint(to), nil
	}); err != nil {
		t.Errorf("ORG-AC28 %v", err)
	}
}

const webhookPkg = "github.com/barancezayirli/formward/internal/webhook"

// sendersIn are the types of a file that keep a sender of webhooks, by the name of its type,
// whichever package that is from.
func sendersIn(f *ast.File) (holders []string) {
	webhooks := astcheck.ImportedAs(f, webhookPkg)
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		if fields, ok := spec.Type.(*ast.StructType); ok {
			for _, field := range fields.Fields.List {
				ast.Inspect(field.Type, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.Ident:
						if n.Name == "WebhookSender" {
							holders = append(holders, spec.Name.Name)
						}
					case *ast.SelectorExpr:
						if from, ok := n.X.(*ast.Ident); ok && n.Sel.Name == "Sender" && webhooks[from.Name] {
							holders = append(holders, spec.Name.Name)
						}
					}
					return true
				})
			}
		}
		return true
	})
	return holders
}

var keepsASender = astcheck.Detector{
	Name:  "a type that keeps a sender of webhooks",
	Match: func(f *ast.File) bool { return len(sendersIn(f)) > 0 },
	Positive: map[string]string{
		"its own interface":  "package a\ntype b struct { c WebhookSender }\n",
		"that of handler":    "package a\nimport \"github.com/barancezayirli/formward/internal/handler\"\ntype b struct { c handler.WebhookSender }\n",
		"the sender itself":  "package a\nimport w \"github.com/barancezayirli/formward/internal/webhook\"\ntype b struct { c *w.Sender }\n",
		"inside another one": "package a\ntype b struct { c map[string]WebhookSender }\n",
	},
	Negative: map[string]string{
		"given to a function": "package a\nfunc b(c WebhookSender) {}\n",
		"another sender":      "package a\nimport \"example.com/webhook\"\ntype b struct { c *webhook.Sender }\n",
	},
}

const reachPkg = "github.com/barancezayirli/formward/internal/reach"

// outwards are the ways of Go to reach another computer, by the package that has them.
var outwards = map[string][]string{
	"net/http":   {"Client", "DefaultClient", "Transport", "DefaultTransport", "Get", "Head", "Post", "PostForm"},
	"net":        {"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "DialUnix", "Dialer"},
	"crypto/tls": {"Dial", "DialWithDialer", "Dialer"},
	"net/smtp":   {"Dial", "SendMail"},
	webhookPkg:   {"NewSender", "Sender"},
}

// callsOut are the places where a file makes a sender of webhooks without a guard, opens a
// guard, or calls another computer by itself. To be given a client, or to keep one, is none:
// whoever made it is seen where they did.
func callsOut(f *ast.File) (at []token.Pos) {
	out := map[string][]string{}
	for path, names := range outwards {
		for name := range astcheck.ImportedAs(f, path) {
			out[name] = append(out[name], names...)
		}
	}
	guards := astcheck.ImportedAs(f, reachPkg)
	of := func(n ast.Node) (from, name string) {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok {
				return x.Name, s.Sel.Name
			}
		}
		return "", ""
	}
	given := map[ast.Node]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			ast.Inspect(n.Type, func(n ast.Node) bool {
				if to, ok := n.(*ast.StarExpr); ok {
					if from, name := of(to.X); from != "" && (name == "Client" || name == "Dialer") {
						given[to.X] = true
					}
				}
				return true
			})
		case *ast.SelectorExpr:
			if from, name := of(n); !given[n] && slices.Contains(out[from], name) {
				at = append(at, n.Pos())
			}
		case *ast.CompositeLit:
			if from, name := of(n.Type); !guards[from] || name != "Guard" {
				return true
			}
			for _, e := range n.Elts {
				part, named := e.(*ast.KeyValueExpr)
				if !named {
					at = append(at, e.Pos()) // the first of them is Open
					break
				}
				if key, ok := part.Key.(*ast.Ident); ok && key.Name == "Open" {
					at = append(at, part.Pos())
				}
			}
		case *ast.AssignStmt:
			for i, to := range n.Lhs {
				if s, ok := to.(*ast.SelectorExpr); ok && s.Sel.Name == "Open" && opens(s.X, n.Rhs[min(i, len(n.Rhs)-1)], len(guards) > 0) {
					at = append(at, s.Pos())
				}
			}
		}
		return true
	})
	return at
}

// opens says whether of.Open = to can open a guard. Other things have an Open too: a page, a
// till, and the options of the accounts, whose Open is a function.
func opens(of, to ast.Expr, knowsGuards bool) bool {
	name := ""
	switch of := of.(type) {
	case *ast.Ident:
		name = of.Name
	case *ast.SelectorExpr:
		name = of.Sel.Name
	}
	_, does := to.(*ast.FuncLit)
	yes, _ := to.(*ast.Ident)
	return !does && (knowsGuards || strings.EqualFold(name, "guard") || yes != nil && yes.Name == "true")
}

var reachesOut = astcheck.Detector{
	Name:  "a call to another computer that no guard has judged",
	Match: func(f *ast.File) bool { return len(callsOut(f)) > 0 },
	Positive: map[string]string{
		"a sender of an install": "package a\nimport \"github.com/barancezayirli/formward/internal/webhook\"\nvar b = webhook.NewSender()\n",
		"under another name":     "package a\nimport w \"github.com/barancezayirli/formward/internal/webhook\"\nvar b = w.Sender{}\n",
		"a client":               "package a\nimport \"net/http\"\nvar b = &http.Client{}\n",
		"the client of all":      "package a\nimport \"net/http\"\nfunc b() { http.DefaultClient.Do(nil) }\n",
		"in one step":            "package a\nimport \"net/http\"\nfunc b() { http.Post(\"\", \"\", nil) }\n",
		"a new client":           "package a\nimport \"net/http\"\nvar b = new(http.Client)\n",
		"a client that is there": "package a\nimport \"net/http\"\ntype b struct { c http.Client }\n",
		"a connection":           "package a\nimport \"net\"\nfunc b() { net.Dial(\"tcp\", \"\") }\n",
		"a dialer":               "package a\nimport \"net\"\nvar b = net.Dialer{}\n",
		"a connection with TLS":  "package a\nimport \"crypto/tls\"\nfunc b() { tls.Dial(\"tcp\", \"\", nil) }\n",
		"a mail":                 "package a\nimport \"net/smtp\"\nfunc b() { smtp.SendMail(\"\", nil, \"\", nil, nil) }\n",
		"an open guard":          "package a\nimport \"github.com/barancezayirli/formward/internal/reach\"\nvar b = reach.Client(reach.Guard{Open: true})\n",
		"an open one, unnamed":   "package a\nimport \"github.com/barancezayirli/formward/internal/reach\"\nvar b = reach.Guard{true, nil, nil, nil, nil}\n",
		"one opened later":       "package a\nfunc b(c hosting) { c.guard.Open = c.home }\n",
		"one of another name":    "package a\nfunc b(c hosting) { c.network.Open = true }\n",
	},
	Negative: map[string]string{
		"a guarded sender": "package a\nimport \"github.com/barancezayirli/formward/internal/webhook\"\nvar b = webhook.NewGuardedSender(c)\n",
		"a guarded client": "package a\nimport \"github.com/barancezayirli/formward/internal/reach\"\nvar b = reach.Client(reach.Guard{Own: nil})\n",
		"to be given one":  "package a\nimport \"net/http\"\ntype b struct { c *http.Client }\nfunc d(c *http.Client) {}\n",
		"another Open":     "package a\nimport \"github.com/barancezayirli/formward/internal/reach\"\nvar g reach.Guard\nfunc b(c options) { c.Open = func() {} }\n",
		"an open page":     "package a\nfunc b(c page) { c.Open = false }\n",
		"to listen":        "package a\nimport \"net\"\nfunc b() { net.Listen(\"tcp\", \"\") }\n",
		"a route":          "package a\nimport \"net/http\"\nfunc c(r router, w http.ResponseWriter) { r.Post(\"/\", nil); r.Get(\"/\", nil) }\n",
	},
}

// besideItsGuard are the places where the client of Stripe reaches out in any other way than its
// one: a client whose transport is guard{next}, and the network of Go as that next.
func besideItsGuard(f *ast.File) (at []token.Pos) {
	web := astcheck.ImportedAs(f, "net/http")
	of := func(n ast.Node, name string) (token.Pos, bool) {
		s, ok := n.(*ast.SelectorExpr)
		if !ok || s.Sel.Name != name {
			return token.NoPos, false
		}
		from, ok := s.X.(*ast.Ident)
		return s.Pos(), ok && web[from.Name]
	}
	fine, guarded := map[token.Pos]bool{}, map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		client, ok := n.(*ast.CompositeLit)
		if !ok || len(client.Elts) != 1 {
			return true
		}
		pos, ok := of(client.Type, "Client")
		if !ok {
			return true
		}
		if by, ok := client.Elts[0].(*ast.KeyValueExpr); ok {
			key, _ := by.Key.(*ast.Ident)
			with, _ := by.Value.(*ast.CompositeLit)
			if key == nil || key.Name != "Transport" || with == nil || len(with.Elts) != 1 {
				return true
			}
			kind, _ := with.Type.(*ast.Ident)
			next, _ := with.Elts[0].(*ast.Ident)
			if kind != nil && kind.Name == "guard" && next != nil {
				fine[pos], guarded[next.Name] = true, true
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				to, _ := n.Lhs[0].(*ast.Ident)
				if pos, ok := of(n.Rhs[0], "DefaultTransport"); ok && to != nil && guarded[to.Name] {
					fine[pos] = true
				}
			}
		case *ast.SelectorExpr: // next.RoundTrip goes around the guard
			if x, ok := n.X.(*ast.Ident); ok && guarded[x.Name] {
				at = append(at, n.Pos())
			}
		}
		return true
	})
	return append(at, slices.DeleteFunc(callsOut(f), func(pos token.Pos) bool { return fine[pos] })...)
}

var leavesItsGuard = astcheck.Detector{
	Name:  "a call to Stripe that its guard doesn't see",
	Match: func(f *ast.File) bool { return len(besideItsGuard(f)) > 0 },
	Positive: map[string]string{
		"no transport":           "package a\nimport \"net/http\"\nvar b = &http.Client{}\n",
		"the network by itself":  "package a\nimport \"net/http\"\nfunc b() { next := http.DefaultTransport; c(&http.Client{Transport: next}) }\n",
		"another guard":          "package a\nimport \"net/http\"\nfunc b() { next := http.DefaultTransport; c(&http.Client{Transport: open{next}}) }\n",
		"a second client":        "package a\nimport \"net/http\"\nfunc b() { next := http.DefaultTransport; c(&http.Client{Transport: guard{next}}, &http.Client{Timeout: 1}) }\n",
		"around it":              "package a\nimport \"net/http\"\nfunc b() { next := http.DefaultTransport; c(&http.Client{Transport: guard{next}}); next.RoundTrip(nil) }\n",
		"the network once more":  "package a\nimport \"net/http\"\nfunc b() { next := http.DefaultTransport; c(&http.Client{Transport: guard{next}}, http.DefaultTransport) }\n",
		"the client of all":      "package a\nimport w \"net/http\"\nfunc b() { w.DefaultClient.Do(nil) }\n",
		"in one step, with none": "package a\nimport \"net/http\"\nfunc b() { http.Get(\"\") }\n",
	},
	Negative: map[string]string{
		"behind it":         "package a\nimport \"net/http\"\nfunc b(next http.RoundTripper) { if next == nil { next = http.DefaultTransport }; c(&http.Client{Transport: guard{next}}) }\n",
		"no call to Stripe": "package a\nimport \"net/http\"\nfunc b(w http.ResponseWriter) {}\n",
	},
}

// TestWhoeverSendsAWebhookIsKnown reads the whole program: which handlers keep a sender, so
// that the test above goes every way, and who makes one or calls out beside it. The door is
// given a guard and no sender, so that there is none without.
func TestWhoeverSendsAWebhookIsKnown(t *testing.T) { // ORG-AC28, ACT-AC49
	t.Parallel()
	keepsASender.Verify(t)
	reachesOut.Verify(t)
	leavesItsGuard.Verify(t)
	astcheck.Declared(t, ".", webhookPkg+".Sender", webhookPkg+".NewSender", reachPkg+".Guard", reachPkg+".Client", handlerPkg+".WebhookSender")
	may := map[string]string{
		"main.go":                                          "an install, whose webhook may lead into the home network",
		"internal/webhook/webhook.go":                      "it makes the sender of an install",
		"internal/reach/guard.go":                          "it is the guard",
		"internal/mail/smtp.go":                            "it calls the mail server, which whoever runs the program chose",
		"internal/usage/send.go":                           "it calls OpenPanel, which whoever runs the service chose in its settings",
		"internal/sender/lookedup.go":                      "it asks net/http how a name is looked up, and whoever is to connect for it calls nobody",
		"internal/screen/internal/score/maketable/main.go": "it is a tool, and no part of the program",
	}
	// It has a guard of its own, and may reach out through that alone. It asks one address, which
	// nobody can type: TestTheProgramAloneSaysWhereStripeIs.
	const stripes = "internal/stripepay/stripepay.go"
	unused := maps.Clone(may)
	unused[stripes] = "it asks Stripe"
	handOver := []string{"serverDeps", "hosting", "Telling"} // what the routes, the door and a send are made with
	keep := map[string]bool{}
	for _, folder := range astcheck.Folders(t, ".") {
		fset, files := astcheck.Package(t, folder)
		for path, f := range files {
			for _, holder := range sendersIn(f) {
				if !slices.Contains(handOver, holder) {
					keep[holder] = true
				}
			}
			out := callsOut(f)
			if len(out) > 0 {
				delete(unused, path)
			}
			if path == stripes {
				out = besideItsGuard(f)
			}
			if may[path] == "" {
				for _, pos := range out {
					t.Errorf("ORG-AC28 %s reaches out without a guard", fset.Position(pos))
				}
			}
		}
	}
	for path, why := range unused {
		t.Errorf("ORG-AC28 %s may reach out (%s), and doesn't any more", path, why)
	}
	got, want := slices.Sorted(maps.Keys(keep)), slices.Sorted(maps.Keys(webhookWays))
	if !slices.Equal(got, want) {
		t.Errorf("ORG-AC28 these keep a sender of webhooks: %q, and the ways through these are tested: %q", got, want)
	}
}

// aProgramAtHome is a server on this computer that takes whatever comes. came counts the
// connections to it, and got the messages.
func aProgramAtHome(t *testing.T) (address string, came, got *atomic.Int32) {
	t.Helper()
	came, got = new(atomic.Int32), new(atomic.Int32)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got.Add(1) }))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			came.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, came, got
}

// addsForm puts a form in an organization while the program does not run.
func (p *program) addsForm(t *testing.T, id string, f store.Form) {
	t.Helper()
	main, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	all := orgs.New(orgs.Options{Dir: p.data(), Limits: orgs.Usual, Work: new(underway.Work)})
	if err := errors.Join(main.AddAddress(id, service.AForm, f.ID),
		all.Use(context.Background(), id, func(o *orgs.Org) error { return o.Store.CreateForm(f) }), support.HadBefore(main.DB(), id, f.EmailTo), all.Close(), main.Close()); err != nil {
		t.Fatal(err)
	}
}

// TestTheServiceThatIsStartedSendsNothingInside: the program as it is built. A stop waits
// for what is on its way, so nothing can come after it.
func TestTheServiceThatIsStartedSendsNothingInside(t *testing.T) { // ORG-AC28
	t.Parallel()
	home, came, _ := aProgramAtHome(t)
	p := newProgram(t, patient.path(t))
	o := aFolderOfTwo(t, p.data())
	formats := []string{"generic", "slack", "discord"}
	for _, format := range formats {
		p.addsForm(t, o.acme, store.Form{ID: format, Name: "Contact", WebhookURL: home, WebhookFormat: format})
	}
	p.last = p.hosting()
	site := p.start(t)
	owner := newBrowser(t, site)
	owner.post(t, rootOf(o.acme)+"/admin/login", rootOf(o.acme)+"/admin/forms", url.Values{"username": {o.ada.Username}, "password": {theirPassphrase}})
	for i, format := range formats {
		if a := sends(site, "/f/"+format, i, url.Values{"message": {"Hello zz-" + format}}); a.status != http.StatusOK {
			t.Errorf("ORG-AC28 %s: the visitor is answered %d, %v", format, a.status, a.err)
		}
		kind := strings.Replace(format, "generic", "webhook", 1)
		resp, err := owner.client.PostForm(site+rootOf(o.acme)+"/admin/forms/"+format+"/after/new/"+kind, url.Values{"target": {home}, "do": {"test"}})
		if err != nil {
			t.Fatal(err)
		}
		page, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(page), `aria-invalid="true"`) || strings.Contains(string(page), cameThrough) {
			t.Errorf("ORG-AC28 %s: the test is answered %d, %v, and not at the field: %.300q", format, resp.StatusCode, err, page)
		}
	}
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	if n := came.Load(); n != 0 {
		t.Errorf("ORG-AC28 %d connections came to a server on this computer, want none", n)
	}
	if said := p.logged(); strings.Count(said, "not a public") < 3 { // of each message; what is refused at a field may say nothing
		t.Errorf("ORG-AC28 the log does not say 3 times that the address is not a public one:\n%s", said)
	}
	if messages := messagesIn(t, p.data("orgs", o.acme+".db")); !slices.ContainsFunc(messages, func(m string) bool { return strings.Contains(m, "zz-slack") }) {
		t.Errorf("ORG-AC28 the messages that are stored are %q", messages)
	}
}

// TestAnInstallThatIsStartedSendsToAProgramAtHome: the same program without HOSTED_DIR.
func TestAnInstallThatIsStartedSendsToAProgramAtHome(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	home, _, got := aProgramAtHome(t)
	p := installed(t, patient)
	p.sql(t, "INSERT INTO forms (id, name, webhook_url, webhook_format) VALUES ('home', 'Home', '"+home+"', 'generic')")
	site := p.start(t)
	if a := sends(site, "/f/home", 1, url.Values{"message": {"Hello there"}}); a.status != http.StatusOK {
		t.Errorf("ORG-AC29 the visitor is answered %d, %v", a.status, a.err)
	}
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	if n := got.Load(); n != 1 {
		t.Errorf("ORG-AC29 the program at home got %d messages, want one", n)
	}
}
