package store

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
)

// The postal address in every email to a waitlist, as the database keeps it (T72 of phase 6). What is
// expected comes from LCH-R17, LCH-AC16 and E21. The addresses are made up.

const (
	streetOne = "1 Sample Street\n00000 Exampletown"
	streetTwo = "PO Box 12\n00000 Otherville"
)

// writesWith is an email to everyone on w1, with what was typed beside it.
func (b *box) writesWith(id string, typed *string, needs bool) error {
	b.t.Helper()
	_, err := b.BroadcastToWaitlist(Broadcast{ID: id, WaitlistID: "w1", Subject: "News", Body: "Soon.", Postal: typed, NeedsPostal: needs}, nil)
	return err
}

// keeps fails unless this is the address that is kept, and there are so many emails to a waitlist.
func (b *box) keeps(when, address string, emails int) {
	b.t.Helper()
	got, err := b.Postal()
	b.must(err)
	var made int
	b.must(b.DB().QueryRow("SELECT count(*) FROM broadcasts").Scan(&made))
	b.want(when, fmt.Sprintf("%q, %d emails", got, made), fmt.Sprintf("%q, %d emails", address, emails))
}

// TestAnAddressIsKeptWithTheEmailItWasTypedFor: each way it stands before, what is typed and whether it is
// needed. nil is a page that has no field for it.
func TestAnAddressIsKeptWithTheEmailItWasTypedFor(t *testing.T) { // LCH-R17, LCH-AC16, LCH-R16
	t.Parallel()
	typed := func(s string) *string { return &s }
	for _, tt := range []struct {
		name  string
		had   string
		typed *string
		needs bool
		keeps string
		wrong error
	}{
		{"the first one", "", typed(streetOne), true, streetOne, nil},
		{"another one", streetOne, typed(streetTwo), true, streetTwo, nil},
		{"the same again", streetOne, typed(streetOne), true, streetOne, nil},
		{"no field, and one is kept", streetOne, nil, true, streetOne, nil},
		{"no field, and none is kept", "", nil, true, "", ErrNoPostal},
		{"left empty, and none is kept", "", typed(""), true, "", ErrNoPostal},
		{"emptied", streetOne, typed(""), true, streetOne, ErrNoPostal},
		{"not needed: the first one", "", typed(streetOne), false, streetOne, nil},
		{"not needed: no field", streetOne, nil, false, streetOne, nil},
		{"not needed: none at all", "", nil, false, "", nil},
		{"not needed: left empty", "", typed(""), false, "", nil},
		{"not needed: emptied", streetOne, typed(""), false, "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.onTheList("ada@x.example", "ben@x.example")
			had := 0
			if tt.had != "" {
				b.must(b.writesWith("b0", &tt.had, false))
				had = 1
			}
			b.keeps("LCH-R17 before", tt.had, had)
			err := b.writesWith("b1", tt.typed, tt.needs)
			if !errors.Is(err, tt.wrong) || (err == nil) != (tt.wrong == nil) {
				t.Errorf("LCH-AC16 the email is made with %v, want %v", err, tt.wrong)
			}
			if tt.wrong == nil {
				had++
			}
			b.keeps("LCH-R17 after", tt.keeps, had)
			var waits int
			b.must(b.DB().QueryRow("SELECT count(*) FROM deliveries").Scan(&waits))
			b.want("LCH-AC16 it waits to go to", waits, 2*had)
		})
	}
}

// TestAnAddressGoesWithAnEmailThatIsNotMade: both are kept, or neither.
func TestAnAddressGoesWithAnEmailThatIsNotMade(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList("ada@x.example", "ben@x.example")
	one, two, three := streetOne, streetTwo, 3
	b.must(b.writesWith("b0", &one, true))
	b.must(b.CreateWaitlist(Waitlist{ID: "zz-none", Name: "Nobody yet"}))
	for what, does := range map[string]func() error{
		"to nobody": func() error {
			_, err := b.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "zz-none", Postal: &two, NeedsPostal: true}, nil)
			return err
		},
		"to another number of people than was shown": func() error {
			_, err := b.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Postal: &two, NeedsPostal: true}, &three)
			return err
		},
		"of which the data refuses the people": func() error {
			_, err := b.DB().Exec("CREATE TRIGGER no BEFORE INSERT ON deliveries BEGIN SELECT RAISE(ABORT, 'zz-refused'); END")
			b.must(err)
			defer func() { _, err := b.DB().Exec("DROP TRIGGER no"); b.must(err) }()
			return b.writesWith("b1", &two, true)
		},
		"of which the data refuses the address": func() error {
			for _, when := range []string{"INSERT", "UPDATE"} {
				_, err := b.DB().Exec("CREATE TRIGGER no_" + when + " BEFORE " + when + " ON settings BEGIN SELECT RAISE(ABORT, 'zz-refused'); END")
				b.must(err)
				defer func() { _, err := b.DB().Exec("DROP TRIGGER no_" + when); b.must(err) }()
			}
			return b.writesWith("b1", &two, true)
		},
	} {
		if err := does(); err == nil {
			t.Errorf("LCH-R17 an email %s is made", what)
		}
		b.keeps("LCH-R17 after an email "+what, streetOne, 1)
	}
}

// TestTwoAddressesAtOnce: each email is made, and the address that is kept is one of them, whole.
func TestTwoAddressesAtOnce(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	s := fileStore(t)
	if err := s.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeEntry(WaitlistEntry{ID: "ada", WaitlistID: "w1", Email: "ada@x.example", RawData: "{}"}, NoLimit()); err != nil {
		t.Fatal(err)
	}
	both := []string{streetOne, streetTwo}
	var under sync.WaitGroup
	wrong := make([]error, len(both))
	for i, address := range both {
		under.Go(func() {
			_, wrong[i] = s.BroadcastToWaitlist(Broadcast{ID: fmt.Sprint("b", i), WaitlistID: "w1", Postal: &address, NeedsPostal: true}, nil)
		})
	}
	under.Wait()
	if err := errors.Join(wrong...); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Postal(); err != nil || !slices.Contains(both, got) {
		t.Errorf("LCH-R17 of two addresses typed at once %q is kept (%v), want one of them", got, err)
	}
}

// TestAnAddressIsBesideTheOtherSetting: neither writes over the other.
func TestAnAddressIsBesideTheOtherSetting(t *testing.T) { // LCH-R17, ACT-AC40
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList("ada@x.example")
	one := streetOne
	b.must(b.writesWith("b0", &one, true))
	b.must(b.ChooseName(false))
	b.keeps("LCH-R17 after the name was chosen", streetOne, 1)
	two := streetTwo
	b.must(b.writesWith("b1", &two, true))
	on, chosen, err := b.NameChosen()
	b.want("ACT-AC40 after another address", fmt.Sprint(on, chosen, err), "false true <nil>")
	none := ""
	b.must(b.writesWith("b2", &none, false))
	b.keeps("LCH-R17 taken away", "", 3)
	on, chosen, err = b.NameChosen()
	b.want("ACT-AC40 after the address was taken away", fmt.Sprint(on, chosen, err), "false true <nil>")
}
