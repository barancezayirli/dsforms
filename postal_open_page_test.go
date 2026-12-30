package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// A page to write to a waitlist that was open while somebody else gave another postal address (T72 of phase 6). What is
// expected comes from LCH-R17, LCH-AC16 and the decision on the strict review of T72: a field that nobody changed says
// nothing, whatever is kept by then. How a page says what it showed is its own: these send what stands in its form.

const thirdPostal = "Flat 3\n1 Sample Street\n00000 Exampletown"

// aWriter is a page to write to w1, on an install or for an organization, with somebody else who may write too.
type aWriter struct {
	hosted bool
	v      *visitor
	path   string
	gives  func(postal string) // the other one's email, with this address
	kept   func() string
	sql    func(statement string)
}

// eachWriter runs a test on an install and on the service.
func eachWriter(t *testing.T, do func(t *testing.T, w func(t *testing.T) *aWriter)) {
	given := func(t *testing.T, other *visitor, path string) func(string) {
		return func(postal string) {
			t.Helper()
			must(t, sendsLetter(t, other, other.get(path), writtenOn("zz-other", postal)), http.StatusFound)
		}
	}
	keptIn := func(t *testing.T, s *store.Store) string {
		t.Helper()
		got, err := s.Postal()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	runs := func(t *testing.T, s *store.Store, statement string) {
		t.Helper()
		if _, err := s.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("on an install", func(t *testing.T) {
		t.Parallel()
		do(t, func(t *testing.T) *aWriter {
			l := lettersAt(t, site, 1)
			return &aWriter{v: admin(t, l.r), path: writeTo, gives: given(t, admin(t, l.r), writeTo), kept: func() string { return keptIn(t, l.s) }, sql: func(q string) { runs(t, l.s, q) }}
		})
	})
	t.Run("on the service", func(t *testing.T) {
		t.Parallel()
		do(t, func(t *testing.T) *aWriter {
			h, _, _ := goesOut(t, 1000)
			h.letterIsOver()
			h.spring("hannah@example.org")
			h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
			w := &aWriter{hosted: true, v: h.as(h.ada, h.acme), path: rootOf(h.acme) + "/admin" + toSpring}
			w.gives = given(t, h.as(h.jon, h.acme), w.path)
			w.kept = func() (got string) { h.in(h.acme, func(s *store.Store) { got = keptIn(t, s) }); return got }
			w.sql = func(q string) { h.in(h.acme, func(s *store.Store) { runs(t, s, q) }) }
			return w
		})
	})
}

// sends posts what a page has, with these changes. A browser ends each line of a field with "\r\n", and of what a page
// has hidden too; a script may leave that as it is.
func (w *aWriter) sends(t *testing.T, page answer, changes url.Values, hiddenToo bool) answer {
	t.Helper()
	form := merged(filled(t, page, w.path), changes)
	for name, values := range form {
		text := strings.ReplaceAll(values[0], "\r\n", "\n") // as a browser reads the page
		if hiddenToo || name == "postal" {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		form[name] = []string{text}
	}
	return w.v.post(w.path, form)
}

// TestAnOpenPageRevertsNoAddress: the page is opened, somebody else gives an address, and then it is sent.
func TestAnOpenPageRevertsNoAddress(t *testing.T) { // LCH-R17, LCH-AC16, T72
	t.Parallel()
	const untouched = "zz-untouched"
	const one, two, three = aPostalAddress, anotherPostal, thirdPostal
	for name, tt := range map[string]struct {
		shown, between, typed string
		install, service      string // what is kept then; "refused" is that nothing goes, and it stays
	}{
		"none was there, one is now":                        {"", two, untouched, two, two},
		"none was there, one is now, and a third is typed":  {"", two, three, three, three},
		"none was there, nor is one":                        {"", "", untouched, "", "refused"},
		"none was there, and one is typed":                  {"", "", one, one, one},
		"an old one was there, another is now":              {one, two, untouched, two, two},
		"an old one was there, and a third is typed":        {one, two, three, three, three},
		"an old one was there, and the new one is typed":    {one, two, two, two, two},
		"an old one was there, and it is emptied":           {one, two, "", "", "refused"},
		"an old one was there, and only blanks are left":    {one, two, " \n ", "", "refused"},
		"it is there still":                                 {one, "", untouched, one, one},
		"it is there still, and is emptied":                 {one, "", "", "", "refused"},
		"it is there still, and a line of it is taken away": {thirdPostal, "", "Flat 3\n1 Sample Street", "Flat 3\n1 Sample Street", "Flat 3\n1 Sample Street"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
				for _, hiddenToo := range []bool{true, false} {
					w := writer(t)
					if tt.shown != "" {
						w.gives(tt.shown)
					}
					page := must(t, w.v.get(w.path), http.StatusOK)
					if tt.between != "" {
						w.gives(tt.between)
					}
					before := w.kept()
					letter := url.Values(writtenOn("zz-mine"))
					if tt.typed != untouched {
						letter.Set("postal", tt.typed)
					}
					a := w.sends(t, page, letter, hiddenToo)
					want := tt.install
					if w.hosted {
						want = tt.service
					}
					if want == "refused" {
						want = before
						saysWhy(t, "LCH-AC16", must(t, a, http.StatusOK), map[string]string{"postal": typeAnAddress})
					} else {
						must(t, a, http.StatusFound)
					}
					if got := w.kept(); got != want {
						t.Errorf("LCH-R17 (line ends in what is hidden: %v) %q is kept, want %q", hiddenToo, got, want)
					}
				}
			})
		})
	}
}

// TestAPageThatWasRefusedStillKnowsWhatItShowed: the address that comes in between is not what this page showed.
func TestAPageThatWasRefusedStillKnowsWhatItShowed(t *testing.T) { // LCH-R17, LCH-AC16, T72
	t.Parallel()
	const one, two, three, bad = aPostalAddress, anotherPostal, thirdPostal, "boxworks.example"
	typed := func(subject string, postal ...string) url.Values { return writtenOn(subject, postal...) }
	for name, tt := range map[string]struct {
		shown         string
		first, second url.Values // the refused post and the next one, before which somebody else gives two
		noField       bool       // the first is of a page from before the update, which has no field
		install       string
		service       string
	}{
		"nothing was changed":                             {shown: one, first: typed(""), second: typed("zz-mine"), install: two, service: two},
		"nothing was there, and nothing was changed":      {shown: "", first: typed(""), second: typed("zz-mine"), install: two, service: two},
		"a wrong one was typed, and the old one put back": {shown: one, first: typed("zz-mine", bad), second: typed("zz-mine", one), install: two, service: two},
		"a wrong one was typed, and taken away again":     {shown: "", first: typed("zz-mine", bad), second: typed("zz-mine", ""), install: two, service: two},
		"a third was typed the first time":                {shown: one, first: typed("", three), second: typed("zz-mine"), install: three, service: three},
		"a third was typed the first time, none before":   {shown: "", first: typed("", three), second: typed("zz-mine"), install: three, service: three},
		"a third is typed the second time":                {shown: one, first: typed(""), second: typed("zz-mine", three), install: three, service: three},
		"it was emptied the first time":                   {shown: one, first: typed("", ""), second: typed("zz-mine"), install: "", service: "refused"},
		"the first was of a page without the field":       {shown: one, first: typed(""), second: typed("zz-mine"), noField: true, install: two, service: two},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
				w := writer(t)
				if tt.shown != "" {
					w.gives(tt.shown)
				}
				var page answer
				if tt.noField {
					page = must(t, w.v.post(w.path, merged(tt.first, url.Values{"people": {"1"}})), http.StatusOK)
				} else {
					page = must(t, w.sends(t, must(t, w.v.get(w.path), http.StatusOK), tt.first, true), http.StatusOK)
				}
				w.gives(two)
				a := w.sends(t, page, tt.second, true)
				want := tt.install
				if w.hosted {
					want = tt.service
				}
				if want == "refused" {
					want = two
					saysWhy(t, "LCH-AC16", must(t, a, http.StatusOK), map[string]string{"postal": typeAnAddress})
				} else {
					must(t, a, http.StatusFound)
				}
				if got := w.kept(); got != want {
					t.Errorf("LCH-R17 %q is kept, want %q", got, want)
				}
			})
		})
	}
}

// TestEveryRefusalKeepsWhatThePageShowed: whatever stopped the email, what the form carries beside what is typed is as it was.
func TestEveryRefusalKeepsWhatThePageShowed(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	carried := func(t *testing.T, a answer, path string) url.Values {
		t.Helper()
		out := filled(t, a, path)
		maps.DeleteFunc(out, func(name string, _ []string) bool {
			return slices.Contains([]string{"subject", "body", "postal", "people"}, name)
		})
		return out
	}
	for name, tt := range map[string]struct {
		change url.Values
		before string
		status int
	}{
		"a mistake":                    {writtenOn("", thirdPostal), "", 200},
		"other people than were shown": {merged(writtenOn("zz-mine", thirdPostal), url.Values{"people": {"9"}}), "", 200},
		"nobody to send it to":         {writtenOn("zz-mine", thirdPostal), "UPDATE waitlist_entries SET left_at = '2027-01-01 00:00:00'", 200},
		"the data refuses it":          {writtenOn("zz-mine", thirdPostal), "CREATE TRIGGER no BEFORE INSERT ON broadcasts BEGIN SELECT RAISE(ABORT, 'zz-refused'); END", 500},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
				w := writer(t)
				w.gives(aPostalAddress)
				page := must(t, w.v.get(w.path), http.StatusOK)
				first := carried(t, page, w.path)
				if !strings.Contains(fmt.Sprint(first), "1 Sample Street") {
					t.Fatalf("LCH-R17 the form carries %q beside what is typed, and not the address that it showed", first)
				}
				if tt.before != "" {
					w.sql(tt.before)
				}
				a := must(t, w.sends(t, page, tt.change, true), tt.status)
				if got := strings.ReplaceAll(fmt.Sprintf("%q", carried(t, a, w.path)), `\r\n`, `\n`); got != fmt.Sprintf("%q", first) {
					t.Errorf("LCH-R17 after it the form carries %s, want as it was: %q", got, first)
				}
			})
		})
	}
}

// TestAnAddressFromAPageThatSaysNothingOfWhatItShowed: no released version has a field for it, so whoever sends an address
// alone, such as a script, gives it.
func TestAnAddressFromAPageThatSaysNothingOfWhatItShowed(t *testing.T) { // LCH-R17, LCH-R16, T72
	t.Parallel()
	eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
		w := writer(t)
		w.gives(aPostalAddress)
		posts := func(postal ...string) answer {
			t.Helper()
			return w.v.post(w.path, merged(writtenOn("zz-mine", postal...), url.Values{"people": {"1"}}))
		}
		is := func(when, want string) {
			t.Helper()
			if got := w.kept(); got != want {
				t.Errorf("LCH-R17 %s %q is kept, want %q", when, got, want)
			}
		}
		must(t, posts(), http.StatusFound)
		is("without the field", aPostalAddress)
		must(t, posts(anotherPostal), http.StatusFound)
		is("with another one", anotherPostal)
		if w.hosted {
			must(t, posts(""), http.StatusOK)
			is("with an empty one", anotherPostal)
			return
		}
		must(t, posts(""), http.StatusFound)
		is("with an empty one", "")
	})
}

// TestAnAddressThatWentIsGivenByThePageThatShowsIt: the page is opened with an address, which then goes, as when a copy
// from before it is put back. The service refuses the first send, and takes what stands in the field with the next.
func TestAnAddressThatWentIsGivenByThePageThatShowsIt(t *testing.T) { // LCH-R17, LCH-AC16, T72
	t.Parallel()
	eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
		w := writer(t)
		w.gives(aPostalAddress)
		page := must(t, w.v.get(w.path), http.StatusOK)
		w.sql("DELETE FROM settings WHERE name LIKE '%postal%'")
		if got := w.kept(); got != "" {
			t.Fatalf("%q is kept still", got)
		}
		a := w.sends(t, page, writtenOn("zz-mine"), true)
		if !w.hosted { // where it may be left out, nothing is said of it
			must(t, a, http.StatusFound)
			return
		}
		saysWhy(t, "LCH-AC16", must(t, a, http.StatusOK), map[string]string{"postal": typeAnAddress})
		must(t, w.sends(t, a, writtenOn("zz-mine"), true), http.StatusFound)
		if got := w.kept(); got != aPostalAddress {
			t.Errorf("LCH-R17 %q is kept, want %q", got, aPostalAddress)
		}
	})
}

// TestTheServiceSaysOfNoEmailThatItWaitsForTheAddress: where the address can't be read, nothing is sent there at all.
func TestTheServiceSaysOfNoEmailThatItWaitsForTheAddress(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	eachWriter(t, func(t *testing.T, writer func(t *testing.T) *aWriter) {
		w := writer(t)
		w.gives(aPostalAddress)
		w.sql("ALTER TABLE settings RENAME TO zz_settings")
		page := must(t, w.v.get(w.path), http.StatusOK)
		if waits := strings.Contains(page.body, "The email waits until the postal address can be read."); waits == w.hosted {
			t.Errorf("LCH-R17 on the service (%v) it is asked that the email waits: %v", w.hosted, waits)
		}
	})
}
