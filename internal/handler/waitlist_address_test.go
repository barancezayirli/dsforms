package handler

import (
	"fmt"
	"net/http"
	netmail "net/mail"
	"net/url"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// lists is one store for every test that only needs a waitlist of its own: to make a
// store takes far longer than what these tests ask of it.
var lists = sync.OnceValues(func() (*store.Store, error) { return store.New(":memory:") })

var listsMade atomic.Int64

// aList makes a waitlist that no other test knows, and gives its store and its id.
func aList(t *testing.T, wl store.Waitlist) (*store.Store, string) {
	t.Helper()
	s, err := lists()
	if err != nil {
		t.Fatal(err)
	}
	wl.ID = fmt.Sprintf("wl%d", listsMade.Add(1))
	if err := s.CreateWaitlist(wl); err != nil {
		t.Fatal(err)
	}
	return s, wl.ID
}

// onTheList has people join one waitlist with these addresses as they typed them,
// and gives the addresses on it. Whoever isn't taken is told that the address is
// wrong.
func onTheList(t *testing.T, typed ...string) (shown []string) {
	t.Helper()
	s, id := aList(t, store.Waitlist{Name: "Places"})
	r := chi.NewRouter()
	r.Post("/w/{waitlistID}", (&WaitlistSubmitHandler{Limits: NoLimits{}, Store: s, BaseURL: "https://forms.example.com"}).Handle)
	taken := 0
	for _, address := range typed {
		switch w := postWaitlist(r, id, url.Values{"email": {address}}, "application/json"); w.Code {
		case http.StatusOK:
			taken++
		case http.StatusBadRequest:
		default:
			t.Errorf("T10-N4 joining as %q answers %d: %s", address, w.Code, w.Body)
		}
	}
	people, err := s.ListEntries(id)
	if err != nil || len(people) > taken || taken > 0 && len(people) == 0 {
		t.Fatalf("T10-N4 %d people are on the list and %d were taken (%v)", len(people), taken, err)
	}
	for _, p := range people {
		shown = append(shown, p.Email)
	}
	return shown
}

// reached sends an email to each address on a list, the way every email leaves,
// and gives the mailboxes the server was told, as a server reads them.
func reached(t *testing.T, box *postbox.Box, list []string) (mailboxes []string) {
	t.Helper()
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>"}
	for _, address := range list {
		before := len(box.Got())
		if err := m.SendLetter(address, "Hello", letter.Letter{Title: "Hello"}); err != nil {
			t.Errorf("T10-N4 %q is on the list, and no email reaches it: %v", address, err)
			continue
		}
		for _, got := range box.Got()[before:] {
			for _, to := range got.To {
				a, err := netmail.ParseAddress("<" + to + ">")
				if err != nil {
					t.Errorf("T10-N4 for %q the server was told %q: %v", address, to, err)
					continue
				}
				mailboxes = append(mailboxes, a.Address)
			}
		}
	}
	return mailboxes
}

// addresses are what people type to join, and what the list shows of it. "" is not
// taken.
var addresses = map[string]string{
	`ada@b.example`:                 `ada@b.example`,
	` <ada@b.example> `:             `ada@b.example`,
	`Ada <ada@b.example>`:           `ada@b.example`,
	`"ada"@b.example`:               `ada@b.example`,
	`"\a\d\a"@b.example`:            `ada@b.example`,
	`ada+1@b.example`:               `ada+1@b.example`,
	`o'brien/x=1@b.example`:         `o'brien/x=1@b.example`,
	`adá@b.example`:                 `adá@b.example`,
	`ada@münchen.example`:           `ada@münchen.example`,
	`"john doe"@b.example`:          `john doe@b.example`,
	`Ada <"john doe"@b.example>`:    `john doe@b.example`,
	`"john, doe"@b.example`:         `john, doe@b.example`,
	`"john \"jo\" doe"@b.example`:   `john "jo" doe@b.example`,
	`"john\\doe"@b.example`:         `john\doe@b.example`,
	`"\"ada"@b.example`:             `"ada@b.example`, // one quote, which is part of it
	`"\"ada\""@b.example`:           ``,
	`"\"\\\"ada\\\"\""@b.example`:   ``,
	`"\"\\a\\d\\a\""@b.example`:     ``,
	`"\"john doe\""@b.example`:      ``,
	`Ada <"\"ada\""@b.example>`:     ``,
	`" ada"@b.example`:              ``,
	"\"ada\teve\"@b.example":        ``, // no email can be sent to these
	`"ada@home"@b.example`:          ``,
	`"Ada <ada@b.example>"@c.exam`:  ``,
	`ada@b.example, eve@b.example`:  ``,
	`ada`:                           ``,
	`Ada, Boxworks <ada@b.example>`: ``, // only an owner may leave out the quotes (T10-F3)
	`Ada ada@b.example`:             ``,
	`"ada@b.example" <eve@c.exam>`:  `eve@c.exam`,
	`ada@b.example (Ada, Boxworks)`: `ada@b.example`,
	`ada@b.example.`:                `ada@b.example`, // F4-1: of a whole domain name
	` <ada@b.example.> `:            `ada@b.example`,
	`Ada <ada@b.example.>`:          `ada@b.example`,
	`"john doe"@b.example.`:         `john doe@b.example`,
	`ada.@b.example.`:               ``, // no address without the dot at the end either
	`ada@b.example..`:               ``,
	`ada@b.example .`:               `ada@b.example`,
	`Ada <ada@b.example. >`:         `ada@b.example`,
	`ada@b.example. (Ada)`:          `ada@b.example`,
	`ada@b..example`:                ``,
	`ada@.`:                         ``,
}

// T10-N4: the address on the list is the one an email goes to. One that would be
// read as another is no address to join with.
func TestTheAddressOnTheListIsTheOneThatGetsTheEmail(t *testing.T) {
	t.Parallel()
	box := postbox.Open(t)
	var typed, want []string
	for address, shown := range addresses {
		typed = append(typed, address)
		var alone []string
		if shown != "" {
			alone = []string{shown}
			want = append(want, shown)
		}
		got := onTheList(t, address)
		if !slices.Equal(got, alone) {
			t.Errorf("T10-N4 who joins as %q is on the list as %q, want %q", address, got, alone)
		}
		if to := reached(t, box, got); !slices.Equal(to, got) {
			t.Errorf("T10-N4 who joins as %q is on the list as %q, and the email goes to %q", address, got, to)
		}
	}
	// All of them on one list: each mailbox is there once.
	slices.Sort(want)
	got := onTheList(t, typed...)
	slices.Sort(got)
	if !slices.Equal(got, slices.Compact(want)) {
		t.Errorf("T10-N4 the list has %q, want %q", got, slices.Compact(want))
	}
	to := reached(t, box, got)
	slices.Sort(to)
	if !slices.Equal(to, slices.Compact(slices.Clone(to))) {
		t.Errorf("T10-N4 one mailbox gets more than one email: %q", to)
	}
}

// everyday is an address that nobody could read in two ways.
var everyday = regexp.MustCompile(`^[A-Za-z0-9+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)

// T10-N4: whatever two people type, everyone on the list gets their email at the
// address it shows, and no two of them share a mailbox.
func FuzzTheAddressOnTheListIsTheOneThatGetsTheEmail(f *testing.F) {
	for address, shown := range addresses {
		f.Add(address, shown)
		f.Add(address, `"ada"@b.example`)
	}
	for _, address := range []string{`"ada "@b.example`, `"(x)ada"@b.example`, `"ada(x)"@b.example`, `"ada\\"@b.example`, `"<ada"@b.example`, `"ada.@"@b.example`, `ada@[127.0.0.1]`, "\"a\u2028b\"@b.example", "\"a\u0085\"@b.example", `"\"a"@b.example`, `"=?utf-8?q?x?="@b.example`, `"a>"@b.example`} {
		f.Add(address, address)
	}
	box := postbox.Open(f)
	f.Fuzz(func(t *testing.T, one, two string) {
		list := onTheList(t, one, two)
		list = slices.DeleteFunc(list, everyday.MatchString) // saves the connection
		if to := reached(t, box, list); !slices.Equal(to, list) {
			t.Errorf("T10-N4 with %q and %q the list shows %q, and the emails go to %q", one, two, list, to)
		}
	})
}
