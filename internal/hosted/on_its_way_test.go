package hosted

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a page says of a link while that link goes out or is refused (T17 of phase 2, from a trial
// of the program).

const outside = "sales@lind.example"

// slowToRead is the main database, where something else happens right after it was read how an
// address stands, and before whoever asked goes on.
type slowToRead struct {
	*people
	meanwhile  atomic.Pointer[func()] // once
	undoBreaks bool                   // a bug of the program, once a link was refused
}

func (s *slowToRead) NewNoticeLink(organization, key string, until time.Time, again bool, take func() (func(), bool)) (service.NoticeLink, error) {
	link, err := s.people.NewNoticeLink(organization, key, until, again, take)
	if s.undoBreaks {
		link.Undo = func() error { panic("a bug") }
	}
	return link, err
}

func (s *slowToRead) NoticeAddress(organization, key string) (service.NoticeAddress, error) {
	stands, err := s.people.NoticeAddress(organization, key)
	if do := s.meanwhile.Swap(nil); do != nil {
		(*do)()
	}
	return stands, err
}

// answers is a mail server that says that it was asked, and waits to be told what to answer.
type answers struct {
	asked chan struct{}
	says  chan error
	took  atomic.Int64
}

func (m *answers) SendLetter(string, string, letter.Letter) error {
	m.asked <- struct{}{}
	err := <-m.says
	if err == nil {
		m.took.Add(1)
	}
	return err
}

// asking is what the pages of an organization ask of an address, with both of these.
type asking struct {
	handler.Consents
	*pages
	store *slowToRead
	mail  *answers
	b     *Background
	id    string // the organization's
	by    string // who asks
}

func newAsking(t *testing.T) *asking {
	t.Helper()
	main, id, ada, _, _ := organizationOfMia(t)
	p := openOn(t, main)
	q := &asking{pages: p, store: &slowToRead{people: p.main}, id: id, by: ada.ID,
		mail: &answers{asked: make(chan struct{}, 1), says: make(chan error, 1)}}
	p.a.Store, p.a.Mailer = q.store, q.mail
	q.b = NewBackground(BackgroundOptions{Main: main, Work: p.work, Now: p.now, Accounts: p.a,
		Orgs: orgs.New(orgs.Options{Dir: t.TempDir(), Limits: orgs.Limits{Open: 1, Connections: 1}, Now: p.now, Work: p.work})})
	q.Consents = p.a.Consents(q.b, id)
	return q
}

// asks sends a link, which the mail server then has and has not answered.
func (q *asking) asks() {
	q.t.Helper()
	if answer, _ := q.Ask(outside, q.by, false); answer != handler.LinkSent {
		q.t.Fatalf("asking the address answers %d, so this tests nothing", answer)
	}
	<-q.mail.asked
}

// answered has the mail server answer, and waits until all that follows is done.
func (q *asking) answered(says error) {
	q.t.Helper()
	q.mail.says <- says
	q.waits()
}

func (q *asking) waits() {
	q.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := q.work.Wait(ctx); len(left) > 0 {
		q.t.Errorf("still under way: %v", left)
	}
}

// stands is how the address stands for the page.
func (q *asking) stands() handler.Consent {
	q.t.Helper()
	c, err := q.Of(outside)
	if err != nil || !c.Needed {
		q.t.Errorf("ORG-AC36 the address stands as %+v, %v; it needs a yes", c, err)
	}
	return c
}

var errRefused = errors.New("550 no such person")

// TestALinkThatArrivesWhileThePageIsMadeIsOut: the mail server takes it after the page has read
// that none was sent, and before it asks whether one is on its way.
func TestALinkThatArrivesWhileThePageIsMadeIsOut(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	q := newAsking(t)
	q.asks()
	arrives := func() { q.answered(nil) }
	q.store.meanwhile.Store(&arrives)
	if c := q.stands(); !c.LinkOut || c.Failed {
		t.Errorf("ORG-AC36 a page that is made while the link arrives says %+v, want that a link is out", c)
	}
	if c := q.stands(); !c.LinkOut || c.Failed {
		t.Errorf("ORG-AC36 the next page says %+v, want that a link is out", c)
	}
}

// TestALinkThatIsRefusedWhileThePageIsMade is told as one that could not be sent.
func TestALinkThatIsRefusedWhileThePageIsMade(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	q := newAsking(t)
	q.asks()
	fails := func() { q.answered(errRefused) }
	q.store.meanwhile.Store(&fails)
	if c := q.stands(); !c.LinkOut && !c.Failed {
		t.Errorf("ORG-AC36 a page that is made while the link is refused says %+v, want on its way or not sent", c)
	}
	if c := q.stands(); c.LinkOut || !c.Failed {
		t.Errorf("ORG-AC36 the next page says %+v, want that the link could not be sent", c)
	}
}

// TestALinkAskedForAgainWhileThePageIsMade: the one before was refused, which is forgotten as the
// next one begins.
func TestALinkAskedForAgainWhileThePageIsMade(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	q := newAsking(t)
	q.asks()
	q.answered(errRefused)
	again := q.asks
	q.store.meanwhile.Store(&again)
	if c := q.stands(); !c.LinkOut && !c.Failed {
		t.Errorf("ORG-AC36 a page that is made while another link goes out says %+v, want on its way or not sent", c)
	}
	q.answered(nil)
	if c := q.stands(); !c.LinkOut || c.Failed {
		t.Errorf("ORG-AC36 the next page says %+v, want that a link is out", c)
	}
}

// TestSavingWhileTheLinkArrivesSendsNoSecond, which nobody asked for.
func TestSavingWhileTheLinkArrivesSendsNoSecond(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	q := newAsking(t)
	q.asks()
	arrives := func() { q.answered(nil) }
	q.store.meanwhile.Store(&arrives)
	if answer, _ := q.Ask(outside, q.by, false); answer != handler.NoLink {
		t.Errorf("ORG-AC36 saved while the link arrives it answers %d, want that none is due", answer)
	}
	q.mail.says <- nil // to a second one, or to nobody
	q.waits()
	if n := q.mail.took.Load(); n != 1 {
		t.Errorf("ORG-AC36 %d links went, want one", n)
	}
}

// TestALinkIsOnItsWayOrNotSent at every moment, for whoever looks while one after the other is
// refused. A page looks by both of these; it reads the database besides, which takes so long
// that it would seldom look just then.
func TestALinkIsOnItsWayOrNotSent(t *testing.T) { // ORG-AC36, design E17
	t.Parallel()
	q := newAsking(t)
	q.asks()
	_, key, _ := askable(outside)
	key = noticeKey(q.id, key)
	var over atomic.Bool
	var turn atomic.Int64 // goes on as another is asked for, and once it is: a look over that says nothing
	var neither, looks atomic.Int64
	var all sync.WaitGroup
	defer all.Wait()
	defer over.Store(true)
	for range 4 {
		all.Go(func() {
			for !over.Load() {
				// In this order: one that is no longer on its way was refused by then.
				at, onItsWay := turn.Load(), q.a.linkOnItsWay(key)
				if _, failed := q.a.couldNotSend(key, false); !onItsWay && !failed && at%2 == 0 && at == turn.Load() {
					neither.Add(1)
				}
				looks.Add(1)
			}
		})
	}
	const many = 100 // the first few show it
	for n := range many {
		q.answered(errRefused)
		if n+1 < many {
			turn.Add(1)
			q.asks()
			turn.Add(1)
		}
	}
	if n := neither.Load(); n > 0 {
		t.Errorf("ORG-AC36 while %d links were refused, %d of %d looks said neither that one is on its way nor that it could not be sent", many, n, looks.Load())
	}
}

// TestASendThatBreaksIsOneThatFailed: a panic is a bug of the program, and whoever waits for the
// email is told as of any other that did not go. It is noted in the one step that ends "on its way".
func TestASendThatBreaksIsOneThatFailed(t *testing.T) { // ORG-AC36, ORG-AC11, ORG-AC7
	t.Parallel()
	q := newAsking(t)
	const key = "zz-key"
	var atItsEnd atomic.Bool
	<-q.a.sendKept(key, outside, q.now().Add(time.Hour), func() error { panic("a bug") }, func() { atItsEnd.Store(q.a.sent[key].failed) })
	if !atItsEnd.Load() {
		t.Error("ORG-AC36 as a send that broke is on its way no more, it is not noted as failed")
	}
	if to, failed := q.a.couldNotSend(key, false); !failed || to != outside {
		t.Errorf("ORG-AC11 of a send that broke it is told %q, %v, want that the email to %s could not be sent", to, failed, outside)
	}

	// The link of a form's address: the mail server refuses it, and then the program breaks.
	q.store.undoBreaks = true
	q.asks()
	q.answered(errRefused)
	if c := q.stands(); c.LinkOut || !c.Failed {
		t.Errorf("ORG-AC36 after a send that broke the page says %+v, want that the link could not be sent", c)
	}
}
