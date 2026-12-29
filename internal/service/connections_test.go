package service_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The main database has one pool for the whole service, and each connection costs memory. So
// there are only so many, and nobody who has one may wait for a second. Every other test of this
// package runs with one connection alone and is red where somebody does (world.opened).

// TestTheMainDatabaseHasAMostOfConnections: as many read at once as there may be, one more waits
// for them, and gets in as soon as one of them is done.
func TestTheMainDatabaseHasAMostOfConnections(t *testing.T) { // T32, E12
	t.Parallel()
	const most = 64
	w := newWorld(t)
	id := w.organization("Acme", w.account("ada"))
	w.must(w.AddAddress(id, service.AForm, "f1"))
	m, err := service.Open(w.dir) // as the program has it, and not as the tests here do
	w.must(err)
	defer m.Close()

	ctx, done := context.WithTimeout(t.Context(), support.Hangs)
	defer done()
	var readers []*sql.Conn
	defer func() {
		for _, one := range readers {
			_ = one.Close() // a second time it does nothing
		}
	}()
	for n := range most {
		// Fewer than there are to be: the next one would wait for ever.
		if may := m.DB().Stats().MaxOpenConnections; may > 0 && n >= may {
			t.Fatalf("E12 the main database has at most %d connections, want %d", may, most)
		}
		one, err := m.DB().Conn(ctx)
		if err != nil {
			t.Fatalf("E12 reader %d of %d at once: %v", n+1, most, err)
		}
		readers = append(readers, one)
		var forms int
		w.must(one.QueryRowContext(ctx, "SELECT count(*) FROM addresses").Scan(&forms))
	}
	if n := m.DB().Stats().WaitCount; n != 0 {
		t.Errorf("E12 %d of %d readers had to wait", n, most)
	}

	type answer struct {
		whose string
		err   error
	}
	in := make(chan answer, 1)
	go func() {
		whose, err := m.OrganizationAt("f1")
		in <- answer{whose, err}
	}()
	support.Comes(t, "one more than there may be to wait for a connection (E12)", func() (any, bool) {
		select {
		case got := <-in:
			t.Fatalf("E12 with %d readers of the main database one more gets in at once, with a connection of its own: %+v", most, got)
		default:
		}
		now := m.DB().Stats()
		return now, now.WaitCount == 1
	})
	if n := m.DB().Stats().OpenConnections; n != most {
		t.Errorf("E12 %d connections are open, want %d", n, most)
	}
	w.must(readers[0].Close())
	select {
	case got := <-in:
		if got.err != nil || got.whose != id {
			t.Errorf("E12 who waited is answered %q, %v; want %q", got.whose, got.err, id)
		}
	case <-time.After(support.Hangs):
		t.Error("E12 one reader is done, and who waited for a connection has none")
	}
}

// handed are the methods of the main database that call what somebody else gave them. Each has a
// test that this takes no connection beside the one that the method holds: TestWhatIsAskedOfALostAddress
// here, those of internal/hosted (TestAnAddressThatIsLostIsLookedAtWithOneConnection and
// TestALinkIsMadeWithOneConnection), and of internal/handler, whose database has one alone. Only what is
// handed straight to a method is seen here: not a function in a struct or behind an interface, nor one that
// a function of a package takes, as access.CreateUserWith does, whose callback has the tx and which the
// tests of this package run with one connection.
var handed = []string{"AddressLost", "ExchangeAuthCode", "NewNoticeLink"}

func TestWhoIsHandedWorkIsKnown(t *testing.T) { // T32, E12
	t.Parallel()
	var got []string
	main := reflect.TypeFor[*service.Main]()
	for i := range main.NumMethod() {
		m := main.Method(i)
		for n := 1; n < m.Type.NumIn(); n++ { // the first is the database itself
			if m.Type.In(n).Kind() == reflect.Func {
				got = append(got, m.Name)
				break
			}
		}
	}
	if slices.Sort(got); !slices.Equal(got, handed) {
		t.Errorf("E12 these call what they are given: %q, want %q. A new one needs a test that this takes no second connection", got, handed)
	}
}

// TestWhatIsAskedOfALostAddress is asked with no connection held, so it may read the main database.
func TestWhatIsAskedOfALostAddress(t *testing.T) { // T32, E12, ORG-AC31
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Acme", w.account("ada"))
	for name, says := range map[string]struct {
		lost bool
		err  error
	}{"f-lost": {true, nil}, "f-back": {false, nil}, "f-unread": {false, errors.New("zz-unread")}} {
		w.must(w.AddAddress(id, service.AForm, name))
		asked := 0
		err := w.AddressLost(id, name, func() (bool, error) {
			asked++
			if whose, err := w.OrganizationAt(name); err != nil || whose != id {
				t.Errorf("%s is of %q, %v", name, whose, err)
			}
			return says.lost, says.err
		})
		if asked != 1 || !errors.Is(err, says.err) {
			t.Errorf("%s was asked for %d times, and %v is answered; want once, and %v", name, asked, err, says.err)
		}
	}
	gone, err := w.GoneAddresses(id)
	if w.must(err); !slices.Equal(gone, []string{"f-lost"}) {
		t.Errorf("ORG-AC31 these are gone: %q, want the one that is lost", gone)
	}
}
