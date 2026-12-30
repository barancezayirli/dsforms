package main

import (
	"fmt"
	"go/ast"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Anybody can type somebody else's address into a form or a waitlist of an install, which then writes to
// it. So one address gets three of those emails in 24 hours, whichever of them they are and wherever it was
// typed (lead, on ACT-R17). The hosted service's own count is in hosted_freebie_email_test.go.

const ofItsDay = 3

// stranged is an install with a mail server, on a clock that the test moves.
type stranged struct {
	t    *testing.T
	s    *store.Store
	r    http.Handler
	v    *visitor
	box  *postbox.Box
	came int // how many visitors have

	mail struct {
		sync.Mutex
		says string // what the mail server answers, "" being that it takes the email
		at   string // a step of the talk before that, as postbox names it, and
		no   string // what it answers to that one
	}
}

func onADay(t *testing.T, test func(d *stranged), as ...func(m *mail.Mailer)) {
	t.Helper()
	d := &stranged{}
	d.box = postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { // outside, since it listens
		d.mail.Lock()
		defer d.mail.Unlock()
		return d.mail.says
	}, Step: func(step string) string {
		d.mail.Lock()
		defer d.mail.Unlock()
		if step != d.mail.at {
			return ""
		}
		return d.mail.no
	}})
	onAClockThatStands(t, func(t *testing.T) {
		d.t, d.s = t, installAt(t, oneCache(t.TempDir()+"/own.db"))
		t.Cleanup(func() { closeAll(t, d.s) })
		deps := depsOf(t, d.s)
		m := &mail.Mailer{Host: d.box.Host, Port: d.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
		for _, change := range as {
			change(m)
		}
		deps.mailer, deps.sendMailer = m, m
		d.r = routes(deps)
		d.v = admin(t, d.r)
		test(d)
	})
}

func (d *stranged) mailSays(says string) {
	d.mail.Lock()
	defer d.mail.Unlock()
	d.mail.says = says
}

// mailSaysAt has the mail server answer one step of the talk with a no, or with "" as ever.
func (d *stranged) mailSaysAt(step, no string) {
	d.mail.Lock()
	defer d.mail.Unlock()
	d.mail.at, d.mail.no = step, no
}

func (d *stranged) sql(statement string, args ...any) {
	d.t.Helper()
	if _, err := d.s.DB().Exec(statement, args...); err != nil {
		d.t.Fatal(err)
	}
}

// goesOn lets time pass, and waits until what was due then is done.
func (d *stranged) goesOn(long time.Duration) {
	time.Sleep(long)
	synctest.Wait()
}

func (d *stranged) next(what string) string {
	d.came++
	return fmt.Sprintf("%s-%d", what, d.came)
}

func (d *stranged) aList() (id string) {
	d.t.Helper()
	id = d.next("list")
	if err := d.s.CreateWaitlist(store.Waitlist{ID: id, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
		d.t.Fatal(err)
	}
	return id
}

func (d *stranged) fillsIn(form, who string) {
	d.t.Helper()
	d.came++
	if _, a := fillsIn(d.t, d.r, 100+d.came, form, chrome, typedBy("Somebody", who).Encode()); a.status != http.StatusFound && a.status != http.StatusBadRequest {
		d.t.Fatalf("the form answers %d to %q", a.status, who)
	}
	synctest.Wait()
}

func (d *stranged) signsUp(list, who string) {
	d.t.Helper()
	d.came++
	writes(d.t, d.r, 100+d.came, "/w/"+list, asJSON, url.Values{"email": {who}}.Encode())
	synctest.Wait()
}

// isOnTheList fails unless the one of a list stays on it, and is owed no confirmation any more.
func (d *stranged) isOnTheList(item, list string) {
	d.t.Helper()
	if is := value(d.t, d.s.DB(), "SELECT count(*) || ', owed ' || coalesce(sum(confirm_owed), 0) FROM waitlist_entries WHERE waitlist_id = ? AND left_at = ''", list); is != "1, owed 0" {
		d.t.Errorf("%s on the list are %s, want 1, owed 0", item, is)
	}
}

// line is that of somebody on "Who got it".
func (d *stranged) line(item, form string) aLine {
	d.t.Helper()
	return lineFor(d.t, item, linesOn(must(d.t, d.v.get("/admin/forms/"+form+"/freebie/recipients"), http.StatusOK)), "Somebody")
}

// aSender is one way in which an install writes to an address that a stranger typed.
type aSender struct {
	name string
	from string // the function that puts its email together, as the guard below names it
	// asks has it write to somebody, from a form or a list of its own, and gives what says that it was left out.
	asks func(d *stranged, who string) (isLeftOut func(item string))
}

// toStrangers is each of them. One that is added stands here too, or the guard names it.
func toStrangers() []aSender {
	all := []aSender{
		{"a freebie", "internal/handler/owed.go Do", func(d *stranged, who string) func(string) {
			form := d.next("form")
			aForm(d.t, d.s, form, "Quote request")
			givesFile(d.t, d.s, form, "list.pdf", priceList)
			d.fillsIn(form, who)
			return func(item string) {
				d.t.Helper()
				line := d.line(item, form)
				line.isNotSent(d.t, item, ofToday)
				if line.again == nil {
					return
				}
				d.v.lands(d.v.post(line.again.action, line.again.values))
				synctest.Wait()
				d.line(item+", sent again", form).isNotSent(d.t, item+", sent again", ofToday)
			}
		}},
		{"a confirmation", "internal/handler/waitlist_submit.go sendConfirmation", func(d *stranged, who string) func(string) {
			list := d.aList()
			d.signsUp(list, who)
			return func(item string) { d.isOnTheList(item, list) }
		}},
		{"a confirmation that was owed", "internal/handler/confirm_owed.go Send", func(d *stranged, who string) func(string) {
			list := d.aList()
			d.sql("UPDATE waitlists SET confirm_subject = '' WHERE id = ?", list)
			d.signsUp(list, who)
			d.sql("UPDATE waitlists SET confirm_subject = 'You are in' WHERE id = ?", list)
			d.sql("UPDATE waitlist_entries SET confirm_owed = 1 WHERE waitlist_id = ?", list)
			d.goesOn(time.Minute) // to the next round
			return func(item string) { d.isOnTheList(item, list) }
		}},
	}
	// The step comes with T35, which is merged beside this.
	if step := store.StepKind("waitlist"); slices.Contains(store.StepKinds, step) {
		all = append(all, aSender{"a step of a submit", "internal/handler/form_step_waitlist.go handOver", func(d *stranged, who string) func(string) {
			form, list := d.next("form"), d.aList()
			aForm(d.t, d.s, form, "Contact")
			if _, err := d.s.AddStep(store.Step{FormID: form, Kind: step, On: true, Target: list}); err != nil {
				d.t.Fatal(err)
			}
			d.fillsIn(form, who)
			return func(item string) { d.isOnTheList(item, list) }
		}})
	}
	return all
}

// TestAnInstallWritesToAStrangerThreeTimesADay: whichever is the first and whichever the fourth, however the
// address was typed. What is left out is not sent later; 24 hours after the first the next goes.
func TestAnInstallWritesToAStrangerThreeTimesADay(t *testing.T) { // ACT-R17, E30, ACT-AC38
	t.Parallel()
	all := toStrangers()
	typed := []string{"stranger@example.com", "Stranger+a@Example.com", "stranger+b@EXAMPLE.com", "STRANGER@example.com"}
	for first := range all {
		turn := func(n int) aSender { return all[(first+n)%len(all)] }
		fourth := turn(ofItsDay)
		t.Run("the fourth is "+fourth.name, func(t *testing.T) {
			t.Parallel()
			onADay(t, func(d *stranged) {
				has := func(when string, want int) {
					d.t.Helper()
					if got := emailsTo(d.box, "stranger@"); got != want {
						d.t.Fatalf("ACT-R17 %s the address has %d emails, want %d:\n%s", when, got, want, strings.Join(addressed(d.box, "stranger@"), "\n"))
					}
				}
				for n := range ofItsDay {
					turn(n).asks(d, typed[n])
					has("after "+turn(n).name, n+1)
				}
				fourth.asks(d, typed[3])("ACT-R17 " + fourth.name + ", the fourth,")
				has("after the fourth", ofItsDay)
				fourth.asks(d, "somebody.else@example.com")
				if got := emailsTo(d.box, "somebody.else@"); got != 1 {
					d.t.Errorf("ACT-R17 somebody else has %d emails, want 1", got)
				}
				d.goesOn(23 * time.Hour)
				fourth.asks(d, typed[0])
				has("23 hours later", ofItsDay)
				d.goesOn(2 * time.Hour)
				has("25 hours later, by itself", ofItsDay)
				fourth.asks(d, typed[1])
				has("asked again after 25 hours", ofItsDay+1)
			})
		})
	}
}

// TestWhatTheMailServerRefusedIsNoEmailOfTheDay: it surely never arrived, so three more go.
func TestWhatTheMailServerRefusedIsNoEmailOfTheDay(t *testing.T) { // ACT-R17
	t.Parallel()
	for _, one := range toStrangers() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			onADay(t, func(d *stranged) {
				d.mailSays("550 no such mailbox")
				for range 2 {
					one.asks(d, "stranger@example.com")
				}
				d.mailSays("")
				for n := range ofItsDay + 1 {
					one.asks(d, "stranger@example.com")
					if got, want := emailsTo(d.box, "stranger@"), min(n+1, ofItsDay); got != want {
						d.t.Fatalf("ACT-R17 two were refused, and of %d more %d came, want %d", n+1, got, want)
					}
				}
			})
		})
	}
}

// TestAnotherSpellingIsNoNewDayOfAnInstall: as on hosted, all of them together have at most one day's more
// than the plain one.
func TestAnotherSpellingIsNoNewDayOfAnInstall(t *testing.T) { // ACT-R17, E30
	t.Parallel()
	for _, one := range toStrangers() {
		for name, domain := range aDomain() {
			t.Run(one.name+" to "+name, func(t *testing.T) {
				t.Parallel()
				onADay(t, func(d *stranged) {
					for i, spelled := range slices.Concat(domain.plain, domain.others) {
						one.asks(d, "stranger@"+spelled)
						if got := emailsTo(d.box, "stranger@"); i == len(domain.plain)-1 && got != ofItsDay {
							d.t.Fatalf("ACT-R17 the plain spelling has %d emails, want %d", got, ofItsDay)
						}
					}
					if got := emailsTo(d.box, "stranger@"); got > 2*ofItsDay {
						d.t.Errorf("ACT-R17 all spellings together have %d emails, want at most %d:\n%s", got, 2*ofItsDay, strings.Join(addressed(d.box, "stranger@"), "\n"))
					}
				})
			})
		}
	}
}

// TestFirstSignUpsAreCountedToo, and not only those who come back: by five spellings of one address, which are
// five people for a list. Each is on it, and three emails go.
func TestFirstSignUpsAreCountedToo(t *testing.T) { // ACT-R17, E30
	t.Parallel()
	const many = 5
	for name, one := range map[string]bool{"at one list": true, "each at a list of its own": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onADay(t, func(d *stranged) {
				list := d.aList()
				for n := range many {
					if !one && n > 0 {
						list = d.aList()
					}
					d.signsUp(list, fmt.Sprintf("stranger+%d@example.com", n))
				}
				if on := value(d.t, d.s.DB(), "SELECT count(DISTINCT email) || ', owed ' || sum(confirm_owed) FROM waitlist_entries WHERE left_at = ''"); on != "5, owed 0" {
					d.t.Errorf("ACT-R17 on the lists are %s, want 5, owed 0", on)
				}
				if got := emailsTo(d.box, "stranger+"); got != ofItsDay {
					d.t.Errorf("ACT-R17 %d first sign-ups had %d emails, want %d", many, got, ofItsDay)
				}
			})
		})
	}
}

// TestWhatTheOwnerSendsIsNotCounted: the notices of new messages, to an address that the owner chose, and an
// email to everyone on a list. They go when the address had its three, and take none of them.
func TestWhatTheOwnerSendsIsNotCounted(t *testing.T) { // ACT-R17
	t.Parallel()
	const who = "ada@example.com"
	for name, before := range map[string]bool{"before a stranger types the address": true, "after": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onADay(t, func(d *stranged) {
				has := func(when string, want int) {
					d.t.Helper()
					if got := emailsTo(d.box, "ada@"); got != want {
						d.t.Fatalf("ACT-R17 %s the address has %d emails, want %d", when, got, want)
					}
				}
				aForm(d.t, d.s, "f1", "Contact")
				if _, err := d.s.AddStep(store.Step{FormID: "f1", Kind: store.StepEmail, On: true, Target: who}); err != nil {
					d.t.Fatal(err)
				}
				aWaitlist(d.t, d.s, "own", "Launch", 0)
				d.sql("INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES ('own-1', 'own', ?, '{}', '')", who)
				worker := newWorker(config.Config{BaseURL: site, BroadcastMaxAttempts: 1}, d.s, new(underway.Work),
					&mail.Mailer{Host: d.box.Host, Port: d.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site})
				ownerSends := func(had int) {
					d.t.Helper()
					for n := range 4 {
						d.fillsIn("f1", fmt.Sprintf("p%d@example.com", n))
						id := fmt.Sprint("news-", n)
						if _, err := d.s.BroadcastToWaitlist(store.Broadcast{ID: id, WaitlistID: "own", Subject: id, Body: "Soon."}, nil); err != nil {
							d.t.Fatal(err)
						}
						if _, err := worker.RunOnce(); err != nil {
							d.t.Fatal(err)
						}
					}
					has("with 4 notices and 4 emails to everyone on a list,", had+8)
				}
				had := 0
				if before {
					ownerSends(0)
					had = 8
				}
				for n := range ofItsDay + 1 {
					d.signsUp(d.aList(), who)
					has(fmt.Sprintf("after %d sign-ups by a stranger", n+1), had+min(n+1, ofItsDay))
				}
				if !before {
					ownerSends(ofItsDay)
				}
			})
		})
	}
}

// notToAStranger puts together an email of the same look that the owner sends.
var notToAStranger = map[string]string{
	"internal/broadcaster/broadcaster.go sendOne":  "an email that the owner writes to everyone on a list",
	"internal/handler/form_people.go FreebieEmail": "\"See the email\" shows it on a page and sends nothing: TestSeeingTheEmailDoesNothing",
	"internal/setup/address.go asVisitorsGet":      "it looks for an address in what an agent wrote, and sends nothing",
	"internal/handler/owed.go Confirm":             "of each confirmation, whose callers are the senders",
}

// writesToStrangers are the functions of a file that put such an email together, by their names.
func writesToStrangers(f *ast.File) (all []string) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		does := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch called := call.Fun.(type) {
			case *ast.Ident:
				does = does || called.Name == "Confirm" && f.Name.Name == "handler"
			case *ast.SelectorExpr:
				x, _ := called.X.(*ast.Ident)
				does = does || x != nil && (x.Name == "letter" && strings.HasPrefix(called.Sel.Name, "For") || x.Name == "handler" && called.Sel.Name == "Confirm")
			}
			return true
		})
		if does {
			all = append(all, fn.Name.Name)
		}
	}
	return all
}

// TestEveryoneWhoWritesToAStrangerIsCounted: one that is added stands among the senders, whose tests
// above it then has to pass.
func TestEveryoneWhoWritesToAStrangerIsCounted(t *testing.T) { // ACT-R17
	t.Parallel()
	known := map[string]bool{}
	for one := range notToAStranger {
		known[one] = false
	}
	for _, one := range toStrangers() {
		known[one.from] = false
	}
	for path, f := range everyFile(t) {
		for _, name := range writesToStrangers(f) {
			one := path + " " + name
			if _, is := known[one]; !is {
				t.Errorf("ACT-R17 %s writes to somebody, and is none of the senders: add it there, or to notToAStranger with the reason", one)
			}
			known[one] = true
		}
	}
	for one, found := range known {
		if !found {
			t.Errorf("ACT-R17 %s puts no email together any more, or not yet", one)
		}
	}
}
