package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// Who writes to a form becomes a person in Twenty (T36 of phase 4; after-a-submit.md R8, R9 and
// AC16, design E18 to E23, E61, E63). What the client does with every state of a workspace is
// tested in internal/twenty; here is what the program gives it, and what it says of it.

// TestANewPersonIsOneContactWithANote: name, address, company and what they wrote.
func TestANewPersonIsOneContactWithANote(t *testing.T) { // ACT-AC16, E21, E23
	t.Parallel()
	const at = "email=ada@example.com"
	for name, tt := range map[string]struct {
		wrote       []string
		first, last string
		company     string
		note        string // "" is none
	}{
		"all of it":         {[]string{"name=Ada Lovelace", at, "company=Acme", "message=Hello."}, "Ada", "Lovelace", "Acme", "Hello."},
		"one word":          {[]string{"name=Ada", at, "message=Hello."}, "Ada", "", "", "Hello."},
		"three words":       {[]string{"name=  Ada King Lovelace ", at, "message=Hello."}, "Ada", "King Lovelace", "", "Hello."},
		"no name":           {[]string{at, "message=Hello."}, "", "", "", "Hello."},
		"an empty name":     {[]string{"name=  ", at, "message=Hello."}, "", "", "", "Hello."},
		"no message":        {[]string{"name=Ada Lovelace", at}, "Ada", "Lovelace", "", ""},
		"an empty message":  {[]string{"name=Ada Lovelace", at, "message="}, "Ada", "Lovelace", "", ""},
		"a blank message":   {[]string{"name=Ada Lovelace", at, "message= \r\n "}, "Ada", "Lovelace", "", ""},
		"lines":             {[]string{"name=Ada Lovelace", at, "message=One.\r\n\r\n  Two.\nThree."}, "Ada", "Lovelace", "", "One.\n\n  Two.\nThree."},
		"code":              {[]string{"name=<b>Ada</b> Lovelace", at, "message=[a](http://links.example) <img src=x> **b**"}, "<b>Ada</b>", "Lovelace", "", "[a](http://links.example) <img src=x> **b**"},
		"a name twice":      {[]string{"name=Ada", "name=Lovelace", at, "message=Hello."}, "Ada,", "Lovelace", "", "Hello."}, // the name is "Ada, Lovelace"
		"what is not known": {[]string{"name=Ada Lovelace", at, "size=4", "message=Hello."}, "Ada", "Lovelace", "", "Hello."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for version, is := range twentytest.Versions {
				c := newCRM(t, is).aConnected()
				id := c.tried("f1", tt.wrote...)
				c.saved("ACT-AC16 "+version+":", id)
				all := c.Live(twentytest.People)
				if len(all) != 1 {
					t.Fatalf("ACT-AC16 %s: Twenty has %q, want one person", version, c.people())
				}
				who, company := all[0], ""
				for _, one := range c.Live(twentytest.Companies) {
					if one.ID() == who.Text("companyId") {
						company = one.Text("name")
					}
				}
				if who.Text("name.firstName") != tt.first || who.Text("name.lastName") != tt.last || who.Text("emails.primaryEmail") != "ada@example.com" || company != tt.company {
					t.Errorf("ACT-AC16 %s: the person is %q %q <%s> at %q, want %q %q at %q", version, who.Text("name.firstName"), who.Text("name.lastName"), who.Text("emails.primaryEmail"), company, tt.first, tt.last, tt.company)
				}
				notes, links := c.Live(twentytest.Notes), c.Live(twentytest.NoteTargets)
				if tt.note == "" {
					if len(notes)+len(links) != 0 {
						t.Errorf("ACT-AC16 %s: of a message without a text there is the note %q", version, c.notes())
					}
					continue
				}
				if len(notes) != 1 || len(links) != 1 || notes[0].Text("title") != "Quote request" || c.NoteText(notes[0]) != tt.note {
					t.Errorf("ACT-AC16 %s: the notes are %q, want one, called %q, of %q", version, c.notes(), "Quote request", tt.note)
				}
			}
		})
	}
}

// TestAMessageOfNobodySavesNobody: it has neither a name nor an address, which no try changes.
func TestAMessageOfNobodySavesNobody(t *testing.T) { // ACT-AC16
	t.Parallel()
	c := newCRM(t).aConnected()
	id := c.tried("f1", "message=Hello.", "company=Acme")
	c.failed("ACT-AC16", id, "name", "address")
	if n := c.writesThere(); n != 0 {
		t.Errorf("ACT-AC16 of a message without a name and an address %d requests asked for a change", n)
	}
}

// TestAPersonWhoWritesAgainIsNotMadeAnew, whichever form they write to, and what somebody wrote in
// Twenty stays.
func TestAPersonWhoWritesAgainIsNotMadeAnew(t *testing.T) { // ACT-R8, E18
	t.Parallel()
	c := newCRM(t).aConnected()
	c.saved("ACT-R8", c.tried("f1", "name=Ada", "email=Ada@Example.com", "message=First."))
	ada := c.Live(twentytest.People)[0].ID()
	c.Change(twentytest.People, ada, twentytest.Record{"name": twentytest.Record{"firstName": "Augusta Ada", "lastName": "King"}})
	aForm(t, c.s, "f2", "Contact")
	c.savesPeople("f2")
	c.saved("ACT-R8", c.tried("f2", "name=Ada Lovelace", "email=ada@example.com", "company=Acme", "message=Second."))
	c.hasPeople("ACT-R8", "Augusta Ada King <ada@example.com> at Acme")
	c.hasNotes("ACT-R8", "Quote request: First. (Augusta Ada King <ada@example.com> at Acme)", "Contact: Second. (Augusta Ada King <ada@example.com> at Acme)")
}

// TestAValueThatTwentyRefusesStandsInTheNote, and the page of the message says which it was.
func TestAValueThatTwentyRefusesStandsInTheNote(t *testing.T) { // ACT-R9, E63
	t.Parallel()
	for name, tt := range map[string]struct {
		phone, address string
		inNote         []string
		line           string // what the page of the message names
	}{
		"both taken":       {"+31 6 1234 5678", "ada@example.com", nil, ""},
		"a phone":          {"after six", "ada@example.com", []string{"telephone", "after six"}, "telephone"},
		"an address":       {"+31 6 1234 5678", "ada at example", []string{"reach me at", "ada at example"}, "reach me at"},
		"an empty phone":   {"", "ada@example.com", nil, ""},
		"only the phone's": {"+31 6 1234 5678", "", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCRM(t)
			// Not called "email", which the form itself refuses where it is none.
			c.accepts("f1", "name", "reach me at", "telephone", "message")
			c.aConnected("telephone to Phones", "reach me at to Email")
			id := c.tried("f1", "name=Ada Lovelace", "reach me at="+tt.address, "telephone="+tt.phone, "message=Hello.")
			c.saved("ACT-R9", id)
			all := c.Live(twentytest.People)
			if len(all) != 1 || len(c.Live(twentytest.Notes)) != 1 {
				t.Fatalf("ACT-R9 Twenty has %q and %q, want one person with one note", c.people(), c.notes())
			}
			if got := all[0].Text("phones.primaryPhoneNumber"); (got == "612345678") != strings.HasPrefix(tt.phone, "+31") {
				t.Errorf("ACT-R9 the phone %q is kept as %q", tt.phone, got)
			}
			note := c.NoteText(c.Live(twentytest.Notes)[0])
			for _, one := range tt.inNote {
				if !strings.Contains(note, one) {
					t.Errorf("E63 the note is %q, without %q", note, one)
				}
			}
			if tt.inNote == nil && note != "Hello." {
				t.Errorf("E63 with nothing refused the note is %q", note)
			}
			if line := c.line(id).words; tt.line != "" && (!strings.Contains(line, tt.line) || !strings.Contains(line, "note")) {
				t.Errorf("E63 the page of the message says %q, want that %s stands in the note", line, tt.line)
			}
		})
	}
}

// TestACompanyThatCantBeSettledIsNamedAsTheFormDoes: it costs the link alone, and the page of the
// message says so.
func TestACompanyThatCantBeSettledIsNamedAsTheFormDoes(t *testing.T) { // ACT-R8, ACT-R9, E22
	t.Parallel()
	tw := twentytest.New(t)
	tw.Before = func(r twentytest.Request) http.HandlerFunc {
		if r.Path != "/rest/companies" || r.Writes() || r.Query.Get("filter") == "" {
			return nil
		}
		return twentytest.Page(200, "application/json; charset=utf-8", `{"data":{"companies":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
	}
	c := startCRM(t, tw, routerWith, serverDeps{})
	c.accepts("f1", "name", "email", "your firm", "message")
	c.aConnected("your firm to Company")
	id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "your firm=Acme", "message=Hello.")
	c.saved("ACT-R8", id)
	c.hasPeople("ACT-R8", "Ada Lovelace <ada@example.com>")
	if all := c.Live(twentytest.Notes); len(all) != 1 || !strings.Contains(c.NoteText(all[0]), "your firm: Acme") {
		t.Errorf("ACT-R9 the notes are %q, want one that has the company behind the name of its field", c.notes())
	}
	if line := c.line(id).words; !strings.Contains(strings.ToLower(line), "company") && !strings.Contains(line, "your firm") {
		t.Errorf("ACT-R8 the page of the message says %q, and nothing of the company", line)
	}
}

// TestAPersonIsSavedOnceWhateverIsCutOff: the answer to each request in turn is lost, or the request
// itself, and the next try goes on. Nobody is doubled, nothing is missing, and nothing is begun
// again that a colleague changed since.
func TestAPersonIsSavedOnceWhateverIsCutOff(t *testing.T) { // ACT-AC18, ACT-AC20, ACT-R8, E6
	t.Parallel()
	for how, before := range map[string]bool{"the request is lost": true, "the answer is lost": false} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				const most = 40
				n := 1
				for ; n <= most; n++ {
					tw := twentytest.New(t)
					var asked, on atomic.Int64
					cut := func(when bool) func(twentytest.Request) http.HandlerFunc {
						return func(twentytest.Request) http.HandlerFunc {
							if when == before && on.Load() == 1 && asked.Add(1) == int64(n) {
								return twentytest.Lost
							}
							return nil
						}
					}
					tw.Before, tw.After = cut(true), cut(false)
					c := startCRM(t, tw, withItsRounds, serverDeps{})
					c.aConnected()
					on.Store(1)
					id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "company=Acme", "message=Hello.")
					c.inTime(10*time.Minute, "the person to be saved", func() (string, bool) { return c.stood(id), !strings.HasPrefix(c.stood(id), "waits") })
					c.saved(fmt.Sprintf("ACT-AC18 cut off at request %d:", n), id)
					c.hasPeople(fmt.Sprintf("ACT-AC18 cut off at request %d:", n), "Ada Lovelace <ada@example.com> at Acme")
					c.hasNotes(fmt.Sprintf("ACT-AC18 cut off at request %d:", n), "Quote request: Hello. (Ada Lovelace <ada@example.com> at Acme)")
					if all := len(c.Live(twentytest.Companies)); all != 1 {
						t.Errorf("ACT-AC18 cut off at request %d: there are %d companies", n, all)
					}
					if asked.Load() < int64(n) {
						break // it was not cut off any more
					}
				}
				if n < 5 || n > most {
					t.Errorf("ACT-AC18 %d requests were cut off, so this tests little", n-1)
				}
			})
		})
	}
}

// TestAMessageThatIsSpamIsNotSaved: held at once, or marked before its turn. Taken back into the
// inbox, it is.
func TestAMessageThatIsSpamIsNotSaved(t *testing.T) { // ACT-R4, GRD-R2
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, away := twentytest.New(t), new(atomic.Bool)
		tw.Before = func(twentytest.Request) http.HandlerFunc {
			if away.Load() {
				return twentytest.Lost
			}
			return nil
		}
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		away.Store(true)
		id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		c.isSpam(id)
		away.Store(false)
		c.Forget()
		time.Sleep(time.Hour)
		if n := len(c.Requests()); n != 0 || len(c.people()) != 0 {
			t.Errorf("ACT-R4 of a message that became spam Twenty was asked %d times, and has %q", n, c.people())
		}
	})
}
