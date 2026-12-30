package hosted_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests of what the service does when nobody asks (T13 of phase 2):
// organizations with databases of their own in one folder, a mail server and a chat that
// keep what they are given, and a clock that the test moves. The folder and what stands
// outside stay when a program ends, and another one can go on with them. The tests are in
// round_test.go, letting_in_test.go, waitlist_mail_test.go and killed_test.go. What is
// expected comes from planning/specs/organizations.md, planning/designs/phase-2-organizations.md
// and the epic's T13. Every number of a plan is made up.

// night is when a round is done here, in the middle of a month.
var night = time.Date(2027, time.March, 15, 3, 30, 0, 0, time.UTC)

const day = 24 * time.Hour

// outside is the mail server and the chats. Each notice is a line in it: who was told of
// what, and how.
type outside struct {
	mu   sync.Mutex
	told []string
	busy map[string]int
	most map[string]int           // how many of one way there were at the same moment
	says func(line string) error  // what it answers, before it has the notice; nil takes all
	life *life                    // of the program that sends, nil for one that nobody kills
	text map[string]letter.Letter // of the emails to people on a waitlist, by whom they are to

	letters []aLetter // of the service itself to owners, as they came
}

func (o *outside) take(way, line string) error {
	line = way + " " + line
	o.mu.Lock()
	o.busy[way]++
	o.most[way] = max(o.most[way], o.busy[way])
	says, life := o.says, o.life
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.busy[way]--
	}()
	if says != nil {
		if err := says(line); err != nil {
			return err
		}
	}
	if !life.step(line) {
		return errKilled
	}
	o.mu.Lock()
	o.told = append(o.told, line)
	o.mu.Unlock()
	return nil
}

func (o *outside) answers(says func(line string) error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.says = says
}

// answersInTurn is answers for a says that keeps something: it is asked once at a time. An email
// and a chat go out at the same moment, so it may not wait for another notice.
func (o *outside) answersInTurn(says func(line string) error) {
	var turn dbfail.Turn
	o.answers(func(line string) error {
		defer turn.Take()()
		return says(line)
	})
}

// all is what was told until now, in the order of the alphabet, or as it came.
func (o *outside) all() []string { return slices.Sorted(slices.Values(o.asTold())) }

func (o *outside) asTold() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.told)
}

// emails is a mailer of the organizations. *mail.Mailer is one.
type emails struct{ *outside }

func (e emails) SendNotification(form store.Form, sub store.Submission) error {
	return e.take("email", form.EmailTo+" "+sub.ID)
}

func (e emails) SendNotificationOutside(form store.Form, sub store.Submission, _, _ string) error {
	return e.SendNotification(form, sub)
}

func (e emails) SendLetter(to, subject string, l letter.Letter) error {
	e.mu.Lock()
	e.text[to] = l
	e.mu.Unlock()
	return e.take("email", to+" "+subject)
}

// owners is the mailer of the service's own emails, those to the owners of an organization.
type owners struct{ *outside }

type aLetter struct {
	to, subject string
	letter.Letter
}

func (o owners) SendLetter(to, subject string, l letter.Letter) error {
	if err := o.take("owner", to+" "+subject); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.letters = append(o.letters, aLetter{to, subject, l})
	return nil
}

type chats struct{ *outside }

func (c chats) Send(form store.Form, sub store.Submission) error {
	return c.take("chat", form.WebhookURL+" "+sub.ID)
}

var errKilled = errors.New("the program is no more")

// life is that of a program that is killed at one of its steps: each thing it asks of a
// database, and each notice it hands over. From that step on it does nothing.
type life struct {
	turn  dbfail.Turn // of the step that is taken now, while a test looks
	mu    sync.Mutex  // nothing is called with it held
	at    int
	ends  int // the step that is not done any more; 0 is none
	sent  int // the step of the last notice
	last  string
	ended bool
	each  func() // what a test looks at before each step, whose number is at
	over  func() // ends whatever it waits for, as its clock may stand still: who is no more waits for nothing
}

func (l *life) step(what string) bool {
	if l == nil {
		return true
	}
	defer l.turn.Take()()
	l.mu.Lock()
	if l.ended {
		l.mu.Unlock()
		return false
	}
	l.at++
	each := l.each
	l.mu.Unlock()
	if each != nil {
		each()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at == l.ends {
		l.ended = true
		l.over()
		return false
	}
	if what != "" {
		l.sent, l.last = l.at, what
	}
	return true
}

// folder is what a program finds and leaves: the databases of the service, and the world
// outside. Organization n has the form fn, the waitlist wn and the owner n@people.example.
type folder struct {
	t       testing.TB
	dir     string
	ids     []string
	ada     string // the account that made and owns each of them
	goesOn  bool   // the clock, see from
	clock   *atomic.Int64
	tells   bool                  // the owners of a limit (T14)
	asked   string                // whom they ask for more, "" for nobody
	till    hosted.Till           // Stripe, for a program whose setup names none
	exports *hosted.ExportOptions // how files with everything of an organization are made, nil makes none
	texts   []legal.Page          // the legal texts of now (T65), nil tells nobody of them
	helpers []legal.Helper        // who helps to run it now, nil tells nobody
	*outside
}

func (f *folder) now() time.Time {
	if f.goesOn {
		return time.Now().UTC()
	}
	return time.Unix(0, f.clock.Load()).UTC()
}

// from has the folder's clock go on by itself from a moment, which is synctest's.
func (f *folder) from(at time.Time) {
	time.Sleep(time.Until(at))
	f.goesOn = true
}

// later moves the clock to a moment.
func (f *folder) later(to time.Time) { f.clock.Store(to.UnixNano()) }

func (f *folder) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

const (
	theirMessages = 9 // of a month, for each organization here
	theirDays     = 4 // a held message is kept
	triedAtMost   = 5 // times is a step of a message, and then it is given up (ACT-AC12)
	mailedAtMost  = 3 // times is any other email that goes out by itself (ORG-AC20, ORG-AC24)
)

func newOutside() *outside {
	return &outside{busy: map[string]int{}, most: map[string]int{}, text: map[string]letter.Letter{}}
}

// newFolder is the service of n organizations at the night, with nothing in them.
func newFolder(t testing.TB, n int) *folder {
	t.Helper()
	f := &folder{t: t, dir: t.TempDir(), clock: new(atomic.Int64), outside: newOutside()}
	f.later(night)
	if n > oftenMade {
		f.isNew(n)
		return f
	}
	made.Lock()
	defer made.Unlock()
	is := made.of[n]
	if is.files == nil {
		f.isNew(n)
		is = aFilledFolder{ids: f.ids, ada: f.ada, files: map[string][]byte{}}
		f.must(filepath.WalkDir(f.dir, func(path string, what fs.DirEntry, err error) error {
			if err != nil || what.IsDir() {
				return err
			}
			name, err := filepath.Rel(f.dir, path)
			if err == nil {
				is.files[name], err = os.ReadFile(path)
			}
			return err
		}))
		made.of[n] = is
		return f
	}
	f.ids, f.ada = slices.Clone(is.ids), is.ada
	for name, holds := range is.files {
		f.must(os.MkdirAll(filepath.Dir(filepath.Join(f.dir, name)), 0o700))
		f.must(os.WriteFile(filepath.Join(f.dir, name), holds, 0o600))
	}
	return f
}

// oftenMade is how many organizations most tests have at most. A folder with so many is made once, and
// each test has a copy: to make the tables anew was a quarter of the time of them all. Nothing in it goes
// by the clock of who made it.
const oftenMade = 3

type aFilledFolder struct {
	files map[string][]byte // by their name in the folder
	ids   []string
	ada   string
}

var made = struct {
	sync.Mutex
	of map[int]aFilledFolder
}{of: map[int]aFilledFolder{}}

// isNew makes all that is in a new folder.
func (f *folder) isNew(n int) {
	f.t.Helper()
	main := f.main()
	name := "The one"
	for _, id := range []string{"first", "theirs"} {
		_, err := main.SetPlan(id, service.PlanChange{Name: &name, First: id == "first", Change: hosted.AllOn(20, 20, theirMessages, theirDays)})
		f.must(err)
	}
	ada, err := main.CreateAccount("zz-ada@people.example", "a long passphrase", "2027-01")
	f.must(err)
	f.ada = ada.ID
	for i := range n {
		one, err := main.CreateOrganization(fmt.Sprint("zz-name ", i), ada.ID)
		f.must(err)
		f.must(main.PutOnPlan(one.ID, "theirs")) // or there could be no second one of hers
		f.ids = append(f.ids, one.ID)
		f.must(os.MkdirAll(filepath.Dir(f.file(i)), 0o700))
		own, err := store.OpenWork(f.file(i))
		f.must(err)
		form := store.Form{ID: fmt.Sprint("f", i), Name: "zz-form", EmailTo: fmt.Sprint(i, "@people.example"),
			WebhookURL: fmt.Sprint("http://hook.example/", i), WebhookFormat: "slack"}
		list := store.Waitlist{ID: fmt.Sprint("w", i), Name: "zz-list", ConfirmSubject: "Welcome", ConfirmBody: "You are number {{position}}."}
		f.must(main.AddAddress(one.ID, service.AForm, form.ID))
		f.must(main.AddAddress(one.ID, service.AWaitlist, list.ID))
		f.must(errors.Join(own.CreateForm(form), own.CreateWaitlist(list), own.Close()))
		f.must(support.HadBefore(main.DB(), one.ID, form.EmailTo))
	}
	// That they were put on a plan is no news.
	looks, err := main.ToLookAt()
	f.must(err)
	for _, one := range looks {
		f.must(main.LookedAt(one))
	}
	f.must(main.Close())
}

// copied is the same folder again, for another life, with nothing outside.
func (f *folder) copied(t testing.TB) *folder {
	t.Helper()
	c := &folder{t: t, dir: t.TempDir(), ids: f.ids, ada: f.ada, clock: new(atomic.Int64), outside: newOutside(), tells: f.tells, asked: f.asked, till: f.till, exports: f.exports, texts: f.texts, helpers: f.helpers}
	c.later(f.now())
	c.must(os.CopyFS(c.dir, os.DirFS(f.dir)))
	return c
}

// file is the database of organization n, and of the service for -1.
func (f *folder) file(n int) string {
	if n < 0 {
		return filepath.Join(f.dir, "service.db")
	}
	return filepath.Join(f.dir, "orgs", f.ids[n]+".db")
}

// main is the main database for a command beside the service.
func (f *folder) main() *service.Main {
	f.t.Helper()
	main, err := service.Open(f.dir)
	f.must(err)
	main.Now = f.now
	f.t.Cleanup(func() { _ = main.Close() })
	return main
}

// by does something as a command does it, which ends.
func (f *folder) by(do func(m *service.Main) error) {
	f.t.Helper()
	main := f.main()
	f.must(errors.Join(do(main), main.Close()))
}

// allows is the number of messages an organization has from now on, by an exception.
func (f *folder) allows(n, messages int) {
	f.t.Helper()
	f.excepts(n, plan.Change{Messages: &messages})
}

func (f *folder) excepts(n int, c plan.Change) {
	f.t.Helper()
	f.by(func(m *service.Main) error {
		return m.SetException(service.Exception{Organization: f.ids[n], Why: "zz", Exception: plan.Exception{Change: c, LastDay: f.now().AddDate(1, 0, 0)}})
	})
}

// fills writes into the database of an organization without opening it in the service.
func (f *folder) fills(n int, do func(s *store.Store) error) {
	f.t.Helper()
	s, err := store.OpenWorkThere(f.file(n))
	f.must(err)
	f.must(errors.Join(do(s), s.Close()))
}

// message is one of a visitor, whose words are nobody's business.
func message(n int, id string, came time.Time) store.Submission {
	return store.Submission{ID: id, FormID: fmt.Sprint("f", n), IP: "203.0.113.9", RawData: `{"email":"zz-visitor@example.org","message":"zz-word"}`,
		Data: map[string]string{"email": "zz-visitor@example.org", "message": "zz-word"}, CreatedAt: came}
}

func signUp(n int, id string, came time.Time) store.WaitlistEntry {
	return store.WaitlistEntry{ID: id, WaitlistID: fmt.Sprint("w", n), Email: id + "@example.org", RawData: "{}", CreatedAt: came}
}

// comes has things come to an organization at a moment, when it has room for so many of the
// month: a message, or a sign-up where the id begins with an s. Of a message that found room
// everybody was told then.
func (f *folder) comes(n, room int, at time.Time, ids ...string) {
	f.t.Helper()
	f.fills(n, func(s *store.Store) error {
		a := store.Allow(at, room, 100, theirDays)
		for _, id := range ids {
			var err error
			if strings.HasPrefix(id, "s") {
				_, err = s.TakeEntry(signUp(n, id, at), a)
			} else {
				_, err = s.TakeSubmission(message(n, id, at), a)
			}
			if err := errors.Join(err, wasTold(s, id)); err != nil {
				return err
			}
		}
		return nil
	})
}

// wasTold says of a message that each of its steps is done.
func wasTold(s *store.Store, id string) error {
	// In its turn with the program's own writes.
	_, err := dbconn.Queued(s.DB()).Exec("UPDATE runs SET state = 'done' WHERE submission_id = ?", id)
	return err
}

// many makes so many more of one message or sign-up, m1 or s1, with their ids counted on:
// each written by itself they would take as many writes.
func (f *folder) many(n, more int, id string) {
	f.t.Helper()
	table, email := "submissions", ""
	if strings.HasPrefix(id, "s") {
		table, email = "waitlist_entries", " WHEN 'email' THEN 'printf(''%s-%04d@example.org'', id, n)'"
	}
	columns := f.list(n, "SELECT name FROM pragma_table_info('"+table+"')")
	values := f.list(n, "SELECT CASE name WHEN 'id' THEN 'printf(''%s-%04d'', id, n)'"+email+" ELSE name END FROM pragma_table_info('"+table+"')")
	f.sql(n, fmt.Sprintf(`WITH RECURSIVE one(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM one WHERE n < %d)
		INSERT INTO %s (%s) SELECT %s FROM %s, one WHERE id = '%s'`, more, table, columns, values, table, id))
}

// holds has the filter hold messages of an organization.
func (f *folder) holds(n int, at time.Time, a store.Allowance, ids ...string) {
	f.t.Helper()
	f.fills(n, func(s *store.Store) error {
		for _, id := range ids {
			if _, err := s.TakeHeldSubmission(message(n, id, at), 9, 5, nil, a); err != nil {
				return err
			}
		}
		return nil
	})
}

// sql changes a database in place, as no program of ours does.
func (f *folder) sql(n int, statements ...string) {
	f.t.Helper()
	db, err := support.Open(f.file(n))
	f.must(err)
	defer db.Close()
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			f.t.Fatalf("%s: %v", one, err)
		}
	}
}

// list is what a question about a database gives, one row after another.
func (f *folder) list(n int, question string, args ...any) string {
	f.t.Helper()
	db, err := support.Open(f.file(n))
	f.must(err)
	defer db.Close()
	rows, err := db.Query(question, args...)
	f.must(err)
	defer rows.Close()
	var all []string
	for rows.Next() {
		var one sql.NullString
		f.must(rows.Scan(&one))
		all = append(all, one.String)
	}
	f.must(rows.Err())
	return strings.Join(all, ", ")
}

// where is every message and sign-up of an organization, and where it is.
func (f *folder) where(n int) string {
	f.t.Helper()
	return f.list(n, `SELECT id || ' ' || CASE is_held WHEN 0 THEN 'in' WHEN 1 THEN 'held' ELSE 'waits' END FROM submissions
		UNION ALL SELECT id || ' ' || CASE waits_until WHEN '' THEN 'in' ELSE 'waits' END FROM waitlist_entries ORDER BY 1`)
}

// counted is the tally of an organization by month, as it has it itself, and as the service
// does. A month with nothing in it is none.
func (f *folder) counted(n int) (own, main string) {
	f.t.Helper()
	const as = "month || ': ' || accepted || ' and ' || held"
	return f.list(n, "SELECT "+as+" FROM tally WHERE accepted + held > 0 ORDER BY month"),
		f.list(-1, "SELECT "+as+" FROM usage WHERE organization_id = ? AND accepted + held > 0 ORDER BY month", f.ids[n])
}

func (f *folder) is(what, got, want string) {
	f.t.Helper()
	if got != want {
		f.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// hasTold fails unless these notices went out, each once.
func (f *folder) hasTold(what string, want ...string) {
	f.t.Helper()
	slices.Sort(want)
	if got := f.all(); !slices.Equal(got, want) {
		f.t.Errorf("%s these were told:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// byEmail and byChat are the notices of messages of organization n.
func byEmail(n int, ids ...string) (all []string) {
	for _, id := range ids {
		all = append(all, fmt.Sprintf("email %d@people.example %s", n, id))
	}
	return all
}

func byChat(n int, ids ...string) (all []string) {
	for _, id := range ids {
		all = append(all, fmt.Sprintf("chat http://hook.example/%d %s", n, id))
	}
	return all
}

// both is what is told of messages of organization n.
func both(n int, ids ...string) []string { return append(byEmail(n, ids...), byChat(n, ids...)...) }

// welcomed is what is told to those who signed up.
func welcomed(ids ...string) (all []string) {
	for _, id := range ids {
		all = append(all, "email "+id+"@example.org Welcome")
	}
	return all
}

// running is one program of the service on a folder.
type running struct {
	*folder
	*hosted.Background
	base  *service.Main
	orgs  *orgs.Orgs
	work  *underway.Work
	life  *life
	files *hosted.Exports // nil unless the folder has them

	mu    sync.Mutex
	ready map[string]int // how many times each was opened
	most  int            // that were open at one moment
	asks  []*dbfail.Queries
	aside []*sql.DB          // of one that may be killed: the main database, and each organization's
	wrote string             // what written saw last
	own   map[string]*sql.DB // the program's own connections to each organization's
	may   sync.Map           // the Limits of each that is open
	owing func()             // done before a page notes that something stays owed, see meets
	wraps bool               // what a page sends by says more of an error around it
	signs sync.Once
	pages *hosted.Accounts // the one that the program has, see accountsOf
	end   sync.Once
}

// setup is what a test has otherwise than usual.
type setup struct {
	open    int // databases at most
	nightly []hosted.Nightly
	atOnce  int
	keeps   int // emails that wait to be counted, one by one of an organization, 0 is as usual
	noMail  bool
	emails  hosted.Emails // who sends those of the organizations, nil is the folder's own
	ends    int           // the step at which it is killed, -1 for one that counts them alone
	letters broadcaster.Mailer
	clock   func() time.Time // nil is the folder's
	polls   time.Duration    // how often a sender asks its queue by itself, 0 is as usual
	still   bool             // no sender asks its queue by itself, not even at first
	behind  int              // places of the work behind, as orgs.Limits.Behind
	till    hosted.Till      // Stripe, nil where it isn't set up
	opens   func(id string)  // called as a database is opened, which goes on when it returns
	until   context.Context  // the end of a stop, nil is never
	compare time.Duration    // how long a night's comparison with Stripe may go on, 0 is as usual
	turns   *twenty.Turns    // how Twenty is called, nil calls nobody
}

// starts is a start of the program. Nothing goes on by itself until the test says Start.
func (f *folder) starts(s setup) *running {
	f.t.Helper()
	r := &running{folder: f, work: new(underway.Work), ready: map[string]int{}, own: map[string]*sql.DB{}}
	if s.ends != 0 {
		if s.until == nil {
			s.until = context.Background()
		}
		until, over := context.WithCancel(s.until)
		f.t.Cleanup(over)
		s.until, r.life = until, &life{ends: max(s.ends, 0), over: over}
		for n := -1; n < len(f.ids); n++ {
			// One stays open, or closing the last would write the log back each time.
			aside, err := support.Open(f.file(n))
			f.must(err)
			aside.SetMaxOpenConns(1)
			f.must(aside.Ping())
			r.aside = append(r.aside, aside)
			f.t.Cleanup(func() { _ = aside.Close() })
			r.asks = append(r.asks, dbfail.WatchFile(f.t, f.file(n)))
		}
	}
	f.outside.mu.Lock()
	f.life = r.life
	f.outside.mu.Unlock()
	if s.clock == nil {
		s.clock = f.now
	}
	if s.till == nil {
		s.till = f.till
	}
	r.base = f.main()
	r.base.Work, r.base.Now = r.work, s.clock
	if s.open == 0 {
		s.open = 10
	}
	r.orgs = orgs.New(orgs.Options{Dir: f.dir, Limits: orgs.Limits{Open: s.open, Idle: 10 * time.Minute, Connections: 2, Behind: s.behind}, Now: s.clock, Work: r.work,
		IDs: func() ([]string, error) {
			all, err := r.base.Organizations()
			var ids []string
			for _, one := range all {
				ids = append(ids, one.ID)
			}
			return ids, err
		},
		Ready: func(o *orgs.Org) error {
			r.mu.Lock()
			r.ready[o.ID]++
			r.mu.Unlock()
			if s.opens != nil {
				s.opens(o.ID)
			}
			if r.life != nil { // so that each question can be refused
				o.Store.DB().SetMaxIdleConns(0)
				r.mu.Lock()
				r.own[o.ID] = o.Store.DB()
				r.mu.Unlock()
			}
			w := &broadcaster.Worker{Store: o.Store, Mailer: s.letters, Work: o.Work, BatchSize: 50, MaxAttempts: 3, Idle: s.polls}
			if s.letters == nil {
				w.Mailer = emails{f.outside}
			}
			if s.still {
				w.Work = stopped()
			}
			r.StartSender(o, w)
			return nil
		}})
	if r.life != nil {
		r.base.DB().SetMaxIdleConns(0)
	}
	var accounts *hosted.Accounts
	if f.tells {
		accounts = unswept(r.work, hosted.Options{Store: r.base, Mailer: owners{f.outside}, BaseURL: "https://forms.example/", Contact: f.asked, Now: s.clock})
	}
	if f.exports != nil {
		o := *f.exports
		o.Main, o.Orgs, o.Work, o.Dir, o.Accounts = r.base, r.orgs, r.work, f.dir, accounts
		r.files = hosted.NewExports(o)
	}
	r.Background = hosted.NewBackground(hosted.BackgroundOptions{Until: s.until, Main: r.base, Orgs: r.orgs, Work: r.work, Now: s.clock, Exports: r.files, Nightly: s.nightly, AtOnce: s.atOnce, Uncounted: s.keeps, Turns: s.turns, ComparingFor: s.compare,
		Webhook: chats{f.outside}, Accounts: accounts, Till: s.till, Texts: f.texts, Helpers: f.helpers,
		Emails: func(string) hosted.Emails {
			if s.noMail {
				return nil
			}
			if s.emails != nil {
				return s.emails
			}
			return emails{f.outside}
		}})
	f.t.Cleanup(r.stops)
	return r
}

// unswept are accounts that do all that they are asked, and sweep nothing away by themselves each hour:
// no test here looks for that, and in one that lets months go by it was most of what the test did.
func unswept(whole *underway.Work, o hosted.Options) *hosted.Accounts {
	o.Work = whole.Part()
	made := hosted.New(o)
	o.Work.Stop() // what they are asked for afterwards is done and counted, as during a stop
	return made
}

// stopped is the work of what does nothing by itself.
func stopped() *underway.Work {
	w := new(underway.Work)
	w.Stop()
	return w
}

// settled waits until what was begun is done.
func (r *running) settled() {
	r.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := r.work.Wait(ctx); len(left) > 0 {
		r.t.Errorf("after %v these are under way: %v", support.Hangs, left)
	}
}

// stops is the end of the program, when it is asked to end.
func (r *running) stops() {
	r.t.Helper()
	r.end.Do(func() {
		r.work.Stop()
		r.settled()
		if err := errors.Join(r.orgs.Close(), r.base.Close()); err != nil && r.life == nil {
			r.t.Error(err)
		}
	})
}

// round is the round of one night, with all that it began.
func (r *running) round() {
	r.t.Helper()
	r.Round(context.Background())
	r.settled()
}

// looks is what the service does each minute with what was changed.
func (r *running) looks() {
	r.t.Helper()
	r.LookAtChanges(context.Background())
	r.settled()
}

// opened is which organizations were opened, and how many times.
func (r *running) opened() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var all []string
	for n, id := range r.ids {
		if times := r.ready[id]; times > 0 {
			all = append(all, fmt.Sprint(n, "x", times))
		}
	}
	return strings.Join(all, " ")
}

// written says whether anything was written to a database since it was asked last.
func (r *running) written() bool {
	var is string
	for _, db := range r.aside {
		var version int // another one after each write of somebody else
		if err := db.QueryRow("PRAGMA data_version").Scan(&version); err != nil {
			r.t.Error(err)
		}
		is += fmt.Sprint(version, " ")
	}
	was := r.wrote
	r.wrote = is
	return is != was
}

// lives does something as a program that is killed at one of its steps, and says how many
// there were. What it leaves is what it wrote until then.
func (r *running) lives(do func()) (steps int) {
	r.t.Helper()
	inside := func() { do(); r.settled(); r.stops() }
	for _, q := range r.asks {
		deeper := inside
		inside = func() { _ = q.During(func(int) bool { return !r.life.step("") }, deeper) }
	}
	inside()
	r.life.mu.Lock()
	defer r.life.mu.Unlock()
	return r.life.at
}

// lastRound is when the service last did a whole round.
func (f *folder) lastRound() (at time.Time) {
	f.t.Helper()
	f.by(func(m *service.Main) (err error) { at, err = m.LastRound(); return err })
	return at
}

func (f *folder) roundWas(what string, want time.Time) {
	f.t.Helper()
	if got := f.lastRound(); !got.Equal(want) {
		f.t.Errorf("%s the last whole round was at %v, want %v", what, got, want)
	}
}

// TestNothingWaitsOnATestsClockButItsHelper: a test that counts too early fails once in a hundred runs.
func TestNothingWaitsOnATestsClockButItsHelper(t *testing.T) { // T15, review I1
	t.Parallel()
	all, err := filepath.Glob("*_test.go")
	if err != nil || len(all) < 10 {
		t.Fatalf("%d test files, %v", len(all), err)
	}
	for _, name := range all {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if n := bytes.Count(text, []byte("synctest.Wait"+"()")); n > 0 {
			t.Errorf("%s waits on a test's clock %d times by itself: support.Passes also lets SQLite have its lock", name, n)
		}
	}
}
