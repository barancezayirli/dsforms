package store

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// A link that an agent set waits until a person turns it on, beside what the form gives until then
// (T52; TAG-R6, design E9 and E12). It is put there past the store: an agent's tools come with T53.

const (
	oldLink = "https://boxworks.example/old"
	newLink = "https://files.example.net/lists/2027?of=boxes#prices"
	// priceName is what visitors read for the new one.
	priceName = "Box prices"
)

// givesBefore are the things a form can give while a link waits.
var givesBefore = map[string]func(b *box){
	"nothing": func(b *box) {
		b.givesLink("f1", oldLink)
		b.must(second(b.DB().Exec("UPDATE freebies SET link = '', name = '' WHERE form_id = 'f1'")))
	},
	"a link": func(b *box) { b.givesLink("f1", oldLink) },
	"a file": func(b *box) { b.gives("f1", "old.pdf", aFile(3, 3<<20)) },
}

func (b *box) givesLink(form, link string) {
	b.t.Helper()
	b.must(b.SaveFreebie(Freebie{FormID: form, Link: link, Name: "The guide", Subject: "Your price list", Text: "Hello {{name}}", Since: b.now}, nil))
}

// linkWaits has an agent set a link for a form that has a row for it, and gives what a page shows.
func (b *box) linkWaits(form, link string) Freebie {
	b.t.Helper()
	b.must(second(b.DB().Exec("UPDATE freebies SET link_waits = ?, link_name = ?, link_by = ?, link_at = ? WHERE form_id = ?", link, priceName, anAgent, stamp(b.now), form)))
	f, err := b.Freebie(form)
	b.must(err)
	if f.LinkName != priceName || !f.LinkAt.Equal(b.now) {
		b.t.Errorf("TAG-R6 the link that waits is called %q, from %v; want %q, from %v", f.LinkName, f.LinkAt, priceName, b.now)
	}
	return f
}

func TestALinkThatWaitsIsGivenOnceAPersonTurnsItOn(t *testing.T) { // TAG-R6, E12
	t.Parallel()
	for before, first := range givesBefore {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			first(b)
			b.gives("f2", "theirs.pdf", []byte("theirs"))
			b.linkWaits("f2", "https://zz.example/theirs")
			shown := b.linkWaits("f1", newLink)
			b.comes("m1", 9)
			b.must(b.SaveFreebie(Freebie{FormID: "f2", Name: "theirs.pdf", Subject: "S", Text: "T"}, strings.NewReader("theirs, again")))
			if f, err := b.Freebie("f2"); err != nil || f.LinkWaits == "" || f.LinkBy != anAgent || f.LinkName != priceName || f.LinkAt.IsZero() || f.Name != "theirs.pdf" {
				t.Errorf("TAG-R6 a person saves a file while one waits: %+v, %v; want it to wait still", f, err)
			}
			theirs := b.holds("f2")

			if turned, err := b.TurnOnLink(shown); !turned || err != nil {
				t.Fatalf("TAG-R6 it is turned on: %v, %v", turned, err)
			}
			now, err := b.Freebie("f1")
			b.must(err)
			if now.Link != newLink || now.LinkWaits != "" || now.LinkBy != "" || now.LinkName != "" || !now.LinkAt.IsZero() || now.ID != shown.ID || now.Size != 0 || now.Subject != shown.Subject || now.Text != shown.Text {
				t.Errorf("TAG-R6 turned on it is %+v; want the link that waited, and the rest of %+v", now, shown)
			}
			if now.Name != priceName {
				t.Errorf("E12 the link is called %q, want %q, which was given for it", now.Name, priceName)
			}
			b.nothingIsLeft("once the link is given")
			b.want("TAG-R6 the other form", b.holds("f2"), theirs)
			b.comes("m2", 9)
			if g, err := b.GiftOf("m2"); err != nil || !now.Gives(g) {
				t.Errorf("TAG-R6 who writes after gets %+v, %v; want the link", g, err)
			}

			is := b.holds("f1")
			for range 2 { // the page that is open somewhere else
				if turned, err := b.TurnOnLink(shown); turned || err != nil {
					t.Errorf("TAG-R6 the second press: %v, %v; want nothing done", turned, err)
				}
			}
			b.want("TAG-R6 after the second press", b.holds("f1"), is)
		})
	}
}

func TestOnlyTheLinkThatWasShownIsTurnedOn(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	for before, first := range givesBefore {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			first(b)
			shown := b.linkWaits("f1", newLink)
			now := b.linkWaits("f1", newLink+"x")
			was := b.holds("f1")
			but := func(change func(f *Freebie)) Freebie {
				f := now
				change(&f)
				return f
			}
			for what, one := range map[string]Freebie{
				"the one from before":         shown,
				"none":                        {FormID: "f1"},
				"the one that is given":       but(func(f *Freebie) { f.LinkWaits = oldLink }),
				"it, in capitals of the path": but(func(f *Freebie) { f.LinkWaits = strings.Replace(newLink, "/lists", "/LISTS", 1) + "x" }),
				"it, with another name":       but(func(f *Freebie) { f.LinkName = "The guide" }),
				"it, with no name":            but(func(f *Freebie) { f.LinkName = "" }),
				"it, with another subject":    but(func(f *Freebie) { f.Subject += "!" }), // T58: a person said yes to the email too
				"it, with no subject":         but(func(f *Freebie) { f.Subject = "" }),
				"it, with another text":       but(func(f *Freebie) { f.Text += "\n" }),
				"it, with no text":            but(func(f *Freebie) { f.Text = "" }),
			} {
				if turned, err := b.TurnOnLink(one); turned || !errors.Is(err, ErrLinkChanged) {
					t.Errorf("TAG-R6 %s was shown: %v, %v; want that it was changed", what, turned, err)
				}
				b.want("TAG-R6 after "+what, b.holds("f1"), was)
			}
			b.must(b.RemoveFreebie("f1"))
			for what, form := range map[string]string{"its freebie is gone": "f1", "the form has none": "f2", "there is no such form": "zz-none"} {
				shown.FormID = form
				if turned, err := b.TurnOnLink(shown); turned || !errors.Is(err, ErrNotFound) {
					t.Errorf("TAG-R6 %s: %v, %v; want that there is none", what, turned, err)
				}
			}
			b.want("TAG-R6 the form without one", b.holds("f1"), "nothing")
		})
	}
}

func TestSaysNoToALinkThatWaits(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	for before, first := range givesBefore {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			first(b)
			want := b.holds("f1")
			if before == "nothing" {
				want = "nothing"
			}
			shown := b.linkWaits("f1", newLink)
			b.must(b.DropLink("f1"))
			b.want("E12 what the form gives", b.holds("f1"), want)
			for form, what := range map[string]string{"f1": "none waits any more", "f2": "the form gives nothing", "zz-none": "there is no such form"} {
				if err := b.DropLink(form); !errors.Is(err, ErrNotFound) {
					t.Errorf("E12 %s: %v, want that there is none", what, err)
				}
			}
			b.want("E12 after the second no", b.holds("f1"), want)
			if turned, err := b.TurnOnLink(shown); turned || before == "nothing" && !errors.Is(err, ErrNotFound) || before != "nothing" && err != nil {
				t.Errorf("TAG-R6 who has it open turns it on after: %v, %v", turned, err)
			}
			b.want("TAG-R6 after that", b.holds("f1"), want)
		})
	}
}

// TestTwoTurnOnALinkAtOnce, in two programs, and a third says no: one of them does it.
func TestTwoTurnOnALinkAtOnce(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	b, path := inFile(t)
	b.givesLink("f1", oldLink)
	other := openWork(t, path)
	seen := map[string]int{}
	for n := range 30 {
		shown := b.linkWaits("f1", fmt.Sprint(newLink, n))
		var all sync.WaitGroup
		var turned [2]bool
		var errs [3]error
		for i, s := range []*Store{b.Store, other} {
			all.Go(func() { turned[i], errs[i] = s.TurnOnLink(shown) })
		}
		all.Go(func() { errs[2] = other.DropLink("f1") })
		all.Wait()
		b.must(errors.Join(errs[0], errs[1]))
		f, err := b.Freebie("f1")
		b.must(err)
		done := 0
		for _, one := range []bool{turned[0], turned[1], errs[2] == nil} {
			if one {
				done++
			}
		}
		if errs[2] != nil && !errors.Is(errs[2], ErrNotFound) || done != 1 || f.LinkWaits != "" || (f.Link == shown.LinkWaits) != (errs[2] != nil) {
			t.Fatalf("TAG-R6 round %d: turned on %v, the no says %v, and it gives %+v", n, turned, errs[2], f)
		}
		seen[fmt.Sprint(errs[2] == nil)]++
	}
	t.Log(seen)
}

func TestNoHalfOfALinkIsTurnedOn(t *testing.T) { // TAG-R6
	t.Parallel()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	b := &box{Store: s, t: t, now: noon}
	b.must(s.CreateForm(Form{ID: "f1", Name: "Form f1"}))
	b.gives("f1", "old.pdf", aFile(4, 1<<20))
	shown := b.linkWaits("f1", newLink)
	was := b.holds("f1")
	b.must(second(s.DB().Exec("CREATE TRIGGER zz_full BEFORE DELETE ON freebie_files BEGIN SELECT RAISE(ABORT, 'zz-full'); END")))
	if turned, err := b.TurnOnLink(shown); turned || err == nil || !strings.Contains(err.Error(), "zz-full") {
		t.Errorf("TAG-R6 the old file can't be deleted, and it says %v, %v", turned, err)
	}
	b.want("TAG-R6 what the form gives after it", b.holds("f1"), was)
}
