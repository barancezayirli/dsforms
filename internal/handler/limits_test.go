package handler

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// unread is the Limits of a plan that can't be read.
type unread struct{}

func (unread) Allowance() store.Allowance                 { return store.Allowance{} }
func (unread) Now() time.Time                             { return time.Now() }
func (unread) Counted()                                   {}
func (unread) HeldDays(int) (int, bool)                   { return 0, false }
func (unread) Make(bool, string, func() error) error      { return errors.New("the plan can't be read") }
func (unread) Delete(_ string, remove func() error) error { return remove() }

// TestWithoutLimitsNothingComesIn: a handler that was given no limits, or those of a plan
// that can't be read, lets nothing into an inbox and makes nothing, whichever way is asked.
func TestWithoutLimitsNothingComesIn(t *testing.T) { // ORG-AC19, ORG-AC29, E15
	t.Parallel()
	const comeIn = `SELECT (SELECT count(*) FROM submissions WHERE is_held = 0 AND waits_until = '') || ' messages, ' ||
		(SELECT count(*) FROM waitlist_entries WHERE waits_until = '') || ' sign-ups, ' ||
		(SELECT count(*) FROM forms) || ' forms, ' || (SELECT count(*) FROM waitlists) || ' waitlists'`
	ways := []struct {
		what, path string
		form       url.Values
	}{
		{"a message", "/f/f1", url.Values{"message": {"zz-in"}}},
		{"a sign-up", "/w/w1", url.Values{"email": {"zz-in@example.com"}}},
		{"one given back", "/admin/quarantine/h1/restore", nil},
		{"several given back", "/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"h1", "h2"}}},
		{"a form", "/admin/forms/new", url.Values{"name": {"zz-in"}}},
		{"a waitlist", "/admin/waitlists/new", url.Values{"name": {"zz-in"}}},
	}
	for what, limits := range map[string]Limits{"none": nil, "unread": unread{}, "an install's": NoLimits{}} {
		for _, way := range ways {
			t.Run(what+"/"+way.what, func(t *testing.T) {
				t.Parallel()
				in, _ := newFilled(t)
				in.submit.Limits, in.signup.Limits, in.quarantine.Limits, in.forms.Limits, in.waitlists.Limits = limits, limits, limits, limits, limits
				count := func() (n string) {
					t.Helper()
					if err := in.s.DB().QueryRow(comeIn).Scan(&n); err != nil {
						t.Fatal(err)
					}
					return n
				}
				before := count()
				func() {
					defer func() {
						if r := recover(); r != nil && limits != nil { // the program answers 500 then
							t.Errorf("it panics: %v", r)
						}
					}()
					_ = in.post(way.path, way.form) // a page, a word or a 500: what counts is what is there after it
				}()
				after := count()
				if _, all := limits.(NoLimits); all {
					if after == before {
						t.Errorf("an install has %s before and after, so this way leads nowhere", after)
					}
					return
				}
				if after != before {
					t.Errorf("ORG-AC29 there were %s, and now there are %s", before, after)
				}
			})
		}
	}
}

// TestTheSpamSectionNamesNoDaysThatCanNotBeRead: a number that may be wrong is worse than none.
func TestTheSpamSectionNamesNoDaysThatCanNotBeRead(t *testing.T) { // ACT-R12, ORG-AC23
	t.Parallel()
	in, _ := newFilled(t)
	in.forms.Limits = unread{}
	a := in.get("/admin/forms/f1/spam")
	if a.code != 200 || !strings.Contains(a.words, "Messages at or over this score wait in") {
		t.Fatalf("ACT-R12 the section answers %d: %.300q", a.code, a.words)
	}
	if days := regexp.MustCompile(`\b\d+ days?\b`).FindString(a.words); days != "" {
		t.Errorf("ACT-R12 the days of the plan can't be read, and the section says %q", days)
	}
}

// TestTheSpamSectionSaysThatTheDaysCanNotBeRead, by the notice that every page has for that, as the
// quarantine does. A page that shows no days, or that knows them, has nothing to say.
func TestTheSpamSectionSaysThatTheDaysCanNotBeRead(t *testing.T) { // ACT-R12, ORG-AC23
	t.Parallel()
	const notLoaded = "Some data could not be loaded, so counts here may be wrong or missing."
	in, _ := newFilled(t)
	for _, tc := range []struct {
		what   string
		limits Limits
		path   string
		says   bool
	}{
		{"the days can't be read", unread{}, "/admin/forms/f1/spam", true},
		{"the days can't be read", unread{}, "/admin/forms/f1/edit", false},
		{"the days are known", NoLimits{}, "/admin/forms/f1/spam", false},
	} {
		in.forms.Limits = tc.limits
		a := in.get(tc.path)
		if a.code != 200 {
			t.Fatalf("ACT-R12 %s answers %d: %.300q", tc.path, a.code, a.words)
		}
		if says := strings.Contains(a.words, notLoaded); says != tc.says {
			t.Errorf("ACT-R12 %s, and %s says so: %v, want %v", tc.what, tc.path, says, tc.says)
		}
	}
}
