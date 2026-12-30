package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "What happened next" on an open message (T35 of phase 4), as its tests read it, and an install
// whose steps go out to a mail server and to addresses of the test.

// stepLine is what one step did, as the page says it.
type stepLine struct {
	answer
	done  bool    // it has the sign that is called "Done"
	again *formOn // what "Try again" sends, or nil
}

// happened is the part of a page that says what happened next.
type happened struct {
	answer
	there bool
	lines []stepLine
}

// happenedOn reads it. It has the name that was drawn, each step is one item of its list, and it
// ends where the spam check begins.
func happenedOn(a answer) (h happened) {
	const name, after = "What happened next", "message-check"
	from := strings.Index(a.body, ">"+name+"<")
	if from < 0 {
		return h
	}
	text, _, _ := strings.Cut(a.body[from+1:], after)
	h.there, h.answer = true, piece(a, name, text)
	for i, item := range strings.Split(text, "<li")[1:] {
		item, _, _ = strings.Cut("<li"+item, "</li>")
		one := stepLine{answer: piece(a, fmt.Sprint(name, " ", i+1), item)}
		one.again = one.buttonOf("Try again")
		for _, el := range one.elements {
			one.done = one.done || el.attr("aria-label") == "Done"
		}
		h.lines = append(h.lines, one)
	}
	return h
}

// atHour is a time as the lines have it (picture message-light).
func atHour(at time.Time) string { return at.UTC().Format("Jan 2, 15:04") }

// againAt is where "Try again" of one step of a message is sent.
func againAt(root, form, message, run string) string {
	return root + "/admin/forms/" + form + "/submissions/" + message + "/runs/" + run + "/again"
}

// others are the servers that a form's steps tell. Each address answers as it is told, and 200
// before that.
type others struct {
	*httptest.Server
	mu   sync.Mutex
	says map[string]http.HandlerFunc
	came map[string]int
}

func newOthers(t *testing.T) *others {
	t.Helper()
	o := &others{says: map[string]http.HandlerFunc{}, came: map[string]int{}}
	o.Server = httptest.NewServer(http.HandlerFunc(o.hears))
	t.Cleanup(o.Close)
	return o
}

func (o *others) hears(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	o.came[r.URL.Path]++
	says := o.says[r.URL.Path]
	o.mu.Unlock()
	if says != nil {
		says(w, r)
	}
}

func (o *others) answers(path string, how http.HandlerFunc) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.says[path] = how
}

func (o *others) times(path string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.came[path]
}

// notFoundThere is an answer that no try will change.
func notFoundThere(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }

// followed is an install with a form f1, whose steps the test gives it, and somebody signed in.
// Nothing looks for steps that are due, so a message stands as the test has it stand.
type followed struct {
	*others
	t   *testing.T
	s   *store.Store
	r   http.Handler
	v   *visitor
	box *postbox.Box

	mail struct {
		sync.Mutex
		says  string // what the mail server answers an email, "" being that it takes it
		waits *gate  // whoever sends one waits here first
	}
}

func newFollowed(t *testing.T, steps ...store.Step) *followed {
	t.Helper()
	f := &followed{others: newOthers(t), t: t, s: installAt(t, oneCache(t.TempDir()+"/own.db"))}
	t.Cleanup(func() { closeAll(t, f.s) })
	f.box = postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string {
		f.mail.Lock()
		says, waits := f.mail.says, f.mail.waits
		f.mail.Unlock()
		if waits != nil {
			waits.wait()
		}
		return says
	}})
	m := &mail.Mailer{Host: f.box.Host, Port: f.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
	f.r = routes(serverDeps{
		store: f.s, templates: shippedTemplates(t), mailer: m, sendMailer: m, webhook: webhook.NewSender(), everyone: roles.Everything(), limits: handler.NoLimits{},
		cfg: config.Config{BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600},
	})
	aForm(t, f.s, "f1", "Quote request")
	for _, one := range steps {
		one.FormID = "f1"
		if _, err := f.s.AddStep(one); err != nil {
			t.Fatal(err)
		}
	}
	f.v = admin(t, f.r)
	return f
}

// emailTo, slackTo, discordTo and hookTo are steps that are on. Of the last three path is at the
// servers of the test, or an address.
func emailTo(address string) store.Step {
	return store.Step{Kind: store.StepEmail, On: true, Target: address}
}

func (o *others) to(kind store.StepKind, path string) store.Step {
	return store.Step{Kind: kind, On: true, Target: o.URL + path}
}

// has gives the form one more step, and gives its id.
func (f *followed) has(one store.Step) string {
	f.t.Helper()
	one.FormID = "f1"
	made, err := f.s.AddStep(one)
	if err != nil {
		f.t.Fatal(err)
	}
	return made.ID
}

// mailSays has the mail server answer every email so from now on.
func (f *followed) mailSays(says string) {
	f.mail.Lock()
	defer f.mail.Unlock()
	f.mail.says = says
}

// mailWaits has every email wait from now on until the gate opens.
func (f *followed) mailWaits() *gate {
	g := newGate(f.t)
	f.mail.Lock()
	defer f.mail.Unlock()
	f.mail.waits = g
	return g
}

func (f *followed) sql(statements ...string) {
	f.t.Helper()
	for _, one := range statements {
		if _, err := f.s.DB().Exec(one); err != nil {
			f.t.Fatalf("%s: %v", one, err)
		}
	}
}

// stands is how the nth step of a message stands, as in "failed refused 1": its state, why, and
// how often it was tried.
func (f *followed) stands(message string, n int) string {
	f.t.Helper()
	return value(f.t, f.s.DB(), "SELECT trim(state || ' ' || why) || ' ' || tries FROM runs WHERE submission_id = ? ORDER BY place LIMIT 1 OFFSET ?", message, n-1)
}

// run is the id of the nth step's run of a message.
func (f *followed) run(message string, n int) string {
	f.t.Helper()
	return value(f.t, f.s.DB(), "SELECT id FROM runs WHERE submission_id = ? ORDER BY place LIMIT 1 OFFSET ?", message, n-1)
}

// ends waits until the nth step of a message has ended, and says how it stands.
func (f *followed) ends(message string, n int) (stands string) {
	f.t.Helper()
	support.Comes(f.t, fmt.Sprintf("the end of step %d of %s", n, message), func() (any, bool) {
		stands = f.stands(message, n)
		return stands, !strings.HasPrefix(stands, "waits")
	})
	return stands
}

// writes sends a message as a visitor does, waits until each of its steps was tried, and gives its id.
func (f *followed) writes(fields url.Values) (id string) {
	f.t.Helper()
	before := value(f.t, f.s.DB(), "SELECT count(*) FROM submissions")
	must(f.t, newVisitor(f.t, f.r).post("/f/f1", fields), http.StatusFound)
	if value(f.t, f.s.DB(), "SELECT count(*) FROM submissions") == before {
		f.t.Fatal("the message was not taken")
	}
	id = value(f.t, f.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	f.tries(id)
	return id
}

// tries waits until each step of a message was tried.
func (f *followed) tries(id string) {
	f.t.Helper()
	support.Comes(f.t, "each step of the message to be tried", func() (any, bool) {
		left := value(f.t, f.s.DB(), "SELECT count(*) FROM runs WHERE submission_id = ? AND state = 'waits' AND (tries = 0 OR claimed_until <> '')", id)
		return left + " not yet", left == "0"
	})
}

// at is the address of a message of the form, and opens gives what its page says happened next.
func (f *followed) at(message string) string { return "/admin/forms/f1/submissions/" + message }

func (f *followed) opens(message string) happened {
	f.t.Helper()
	return happenedOn(mainOf(must(f.t, f.v.get(f.at(message)), http.StatusOK)))
}

// lineOf is the line of the nth step of a message, of as many as there are to be.
func (h happened) lineOf(t *testing.T, item string, n, of int) stepLine {
	t.Helper()
	if len(h.lines) != of {
		t.Fatalf("%s the page says of %d steps what happened, want %d: %q", item, len(h.lines), of, h.words)
	}
	return h.lines[n-1]
}

// isBeingTried fails unless a line says that its step is tried, with nothing to press.
func (l stepLine) isBeingTried(t *testing.T, item string) {
	t.Helper()
	if l.again != nil || l.done || !strings.Contains(strings.ToLower(l.words), "tr") || failedWords.MatchString(l.words) {
		t.Errorf("%s the line reads %q (done: %v, a button: %v), want that it is being tried, and nothing to press", item, l.words, l.done, l.again != nil)
	}
}

// presses presses "Try again" of the nth step of a message, of as many as there are.
func (f *followed) presses(item, message string, n, of int) answer {
	f.t.Helper()
	return f.pressesOn(item, f.opens(message), n, of)
}

// pressesOn is presses on a page that was opened before.
func (f *followed) pressesOn(item string, page happened, n, of int) answer {
	f.t.Helper()
	to := page.lineOf(f.t, item, n, of).again
	if to == nil {
		f.t.Fatalf("%s step %d has no \"Try again\": %q", item, n, page.lines[n-1].words)
	}
	return f.v.post(to.action, to.values)
}

// away takes a table away from under the program.
func (f *followed) away(table string) {
	f.t.Helper()
	f.sql("PRAGMA foreign_keys = OFF", "PRAGMA legacy_alter_table = ON", "ALTER TABLE "+table+" RENAME TO zz_away")
}

// isSpam marks a message as spam, as a person or an agent does.
func (f *followed) isSpam(message string) {
	f.t.Helper()
	if _, err := f.s.HoldByHand(message, "admin", store.NoLimit()); err != nil {
		f.t.Fatal(err)
	}
}

// hasFailed gives a message a step that failed, as the last of its list. What it goes by now is a
// step to a chat, where there is one: what the message had of that one is replaced.
func hasFailed(t *testing.T, s *store.Store, message, run string) {
	t.Helper()
	if _, err := s.DB().Exec(`INSERT OR REPLACE INTO runs (id, submission_id, step_id, kind, place, state, why, tries, said, ended_at)
		VALUES (?, ?, coalesce((SELECT id FROM steps WHERE kind = 'slack' LIMIT 1), 'gone'), 'slack', 9, 'failed', 'refused', 1, 'It was not taken', '2026-12-21 04:20:00')`, run, message); err != nil {
		t.Fatal(err)
	}
}
