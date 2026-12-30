package handler

import (
	"fmt"
	"html"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A page promises an email only where one goes out (T19 of phase 3, PAY-AC18, PAY-AC19): not
// where the plan has none, and no more than are left of the month. What is expected comes from
// planning/specs/payments.md and planning/designs/phase-3-payments.md, E15 and E16.

// ofAMonth is the Limits of an organization with so many messages a month.
type ofAMonth struct {
	NoLimits
	messages int
}

func (l ofAMonth) Allowance() store.Allowance { return store.Allow(time.Now(), l.messages, 99, 30) }

// aPromise finds a sentence that says of an email that it goes out.
var aPromise = regexp.MustCompile(`(?i)\bon (?:its|their) way\b|sends the notification|goes out now`)

// TestNotSpamPromisesTheEmailsThatGoOut and no other, for one message, for several, and where not
// all of them have room; and what is said before is what is said after.
func TestNotSpamPromisesTheEmailsThatGoOut(t *testing.T) { // PAY-AC18, PAY-R18, ORG-AC25, design E15, E16
	t.Parallel()
	for name, tc := range map[string]struct {
		left     int // of the ten emails of the month
		none     bool
		chat     bool
		broken   string
		one, two bool // whether it is promised, of one message and of two
	}{
		"many are left":                     {left: 10, one: true, two: true},
		"as many as two need":               {left: 2, one: true, two: true},
		"one is left":                       {left: 1, one: true},
		"none is left":                      {left: 0},
		"the plan has none":                 {none: true},
		"none is left, and a chat is told":  {left: 0, chat: true, one: true, two: true},
		"one is left, and a chat is told":   {left: 1, chat: true, one: true, two: true},
		"how many are left can't be read":   {broken: "room", one: true, two: true},
		"the plan has none, a chat is told": {none: true, chat: true, one: true, two: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for what, ways := range map[string]struct {
				path string
				ids  []string
				room int // for so many of them
			}{
				"one":                         {"/admin/quarantine/h1/restore", nil, 9},
				"one that is ticked":          {"/admin/quarantine/picked", []string{"h1"}, 9},
				"two":                         {"/admin/quarantine/picked", []string{"h1", "h2"}, 9},
				"one of two that finds room":  {"/admin/quarantine/picked", []string{"h1", "h2"}, 1},
				"two of three that find room": {"/admin/quarantine/picked", []string{"h1", "h2", "h3"}, 2},
			} {
				in, _ := newFilled(t) // h1 to h3 are held in f2
				in.quarantine.Notifier, in.quarantine.Webhook = toNobody{}, &noopWebhookSender{}
				form := support.EmailTo("id = 'f2'", "sales@example.com")
				if tc.chat {
					form += "; " + support.ChatTo("id = 'f2'", "slack", "https://hooks.example/b")
				}
				for _, change := range []string{form, "DELETE FROM tally"} {
					if _, err := in.s.DB().Exec(change); err != nil {
						t.Fatal(err)
					}
				}
				p := &aPlan{now: time.Now(), forms: 5, noEmails: tc.none, usedEmails: 10 - tc.left, broken: tc.broken}
				in.member(p, roles.Owner)
				in.quarantine.Limits = ofAMonth{messages: ways.room}

				goes := min(max(1, len(ways.ids)), ways.room)
				want := tc.one
				if goes > 1 {
					want = tc.two
				}
				if before := aPromise.MatchString(in.get("/admin/quarantine?sel=h1").words); before != tc.one {
					t.Errorf("PAY-AC18 the open message promises that it is told: %v, want %v", before, tc.one)
				}
				a := in.post(ways.path, url.Values{"do": {"restore"}, "ids": ways.ids})
				said := a.told
				if a.kind == waitingNotice { // the next page makes its box of the numbers
					box, _ := in.quarantine.releasedBox(httptest.NewRequest("GET", "/admin", nil), a.told)
					_, said = drawnBox(t, box)
				} else if goes < len(ways.ids) {
					t.Fatalf("not all had room, and it is told %q %q", a.kind, a.told)
				}
				var there int
				if err := in.s.DB().QueryRow("SELECT count(*) FROM submissions WHERE id LIKE 'h_' AND is_held = 0").Scan(&there); err != nil || there != goes {
					t.Fatalf("%s: %d are in the inbox (%v), want %d: %q", what, there, err, goes, said)
				}
				if promises := aPromise.MatchString(said); promises != want {
					t.Errorf("PAY-AC18 %s: it says %q; a promise that they are told: %v, want %v", what, said, promises, want)
				}
			}
		})
	}
}

// questions are what the page asks before it sends, with and without the subject.
func (a answered) questions(t *testing.T) (all []string) {
	t.Helper()
	for _, found := range regexp.MustCompile(`data-confirm(?:-named)?="([^"]*)"`).FindAllStringSubmatch(a.body, -1) {
		all = append(all, plainWords(html.UnescapeString(found[1])))
	}
	if len(all) != 2 {
		t.Fatalf("the page asks %q, want one question with the subject and one without: %.300q", all, a.words)
	}
	return all
}

// TestTheQuestionSaysHowManyGetItNow: with fewer emails left than people the rest wait, and
// whoever sends it knows before they press.
func TestTheQuestionSaysHowManyGetItNow(t *testing.T) { // PAY-AC19, PAY-R18, design E15, E16
	t.Parallel()
	const at = "/admin/waitlists/w1/broadcast"
	now := time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC)
	allNow := regexp.MustCompile(`^(?:It|“{}”) goes out now\.`)
	for name, tc := range map[string]struct {
		left   int
		broken string
		all    bool // of the three people
	}{
		"many are left":                   {left: 10, all: true},
		"exactly enough are left":         {left: 3, all: true},
		"one too few":                     {left: 2},
		"one is left":                     {left: 1},
		"how many are left can't be read": {left: 10, broken: "room"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in, _ := newFilled(t)
			in.member(&aPlan{now: now, forms: 5, usedEmails: 10 - tc.left, broken: tc.broken}, roles.Owner)
			for when, a := range map[string]answered{"opened": in.get(at), "after a mistake": in.post(at, url.Values{"subject": {"News"}, "people": {"3"}})} {
				for _, asks := range a.questions(t) {
					if !strings.HasSuffix(asks, " You can't take it back.") {
						t.Errorf("PAY-AC19 %s it asks %q, and not that it can't be taken back", when, asks)
					}
					if is := allNow.MatchString(asks); is != tc.all {
						t.Errorf("PAY-AC19 %s it asks %q; that it goes out now to all: %v, want %v", when, asks, is, tc.all)
					}
					switch {
					case tc.all:
						if strings.Contains(asks, "wait") {
							t.Errorf("PAY-AC19 %s it asks %q, and nobody has to wait", when, asks)
						}
					case tc.broken != "":
						if found := regexp.MustCompile(`\d|\bnow\b`).FindString(asks); found != "" {
							t.Errorf("design E16 %s it asks %q, with %q, and nobody knows how many go out", when, asks, found)
						}
						if !admits.MatchString(a.words) {
							t.Errorf("design E16 %s the page does not say that something is missing", when)
						}
					default:
						var lacks []string
						for says, is := range map[string]string{
							"how many go now":            fmt.Sprintf(`\b%d\b[^.]*\bnow\b`, tc.left),
							"that the rest wait":         `(?i)\bwaits?\b`,
							"when they go by themselves": `\bApril 1\b`,
							"what else gets them out":    `(?i)\bmore emails\b|\bbigger plan\b`,
						} {
							if !regexp.MustCompile(is).MatchString(asks) {
								lacks = append(lacks, says)
							}
						}
						if len(lacks) > 0 {
							t.Errorf("PAY-AC19 %s with %d left for 3 people it asks %q, and does not say %q", when, tc.left, asks, lacks)
						}
					}
				}
			}
		})
	}
}

// TestToAnUnknownNumberOfPeopleItIsNotSaidThatAllGoNow: the emails of the month have an end, and
// whether they are enough is not known.
func TestToAnUnknownNumberOfPeopleItIsNotSaidThatAllGoNow(t *testing.T) { // PAY-AC19, design E16
	t.Parallel()
	in, _ := newFilled(t)
	in.member(&aPlan{now: time.Now(), forms: 5, usedEmails: 8}, roles.Owner)
	asked := dbfail.Watch(t, in.s.DB())
	seen := 0
	for at, more := 1, true; more; at++ {
		var a answered
		more = asked.During(func(n int) bool { return n == at }, func() { a = in.get("/admin/waitlists/w1/broadcast") }) >= at
		if !more || a.code != 200 || !strings.Contains(a.words, "Send to everyone") {
			continue
		}
		seen++
		for _, asks := range a.questions(t) {
			if strings.Contains(asks, "goes out now") || regexp.MustCompile(`\b[03]\b`).MatchString(asks) {
				t.Errorf("PAY-AC19 with two emails left for nobody knows how many people it asks %q", asks)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no page says \"Send to everyone\", whichever query failed, so this tests nothing")
	}
}

// promises are the sentences of the program that promise an email, each with the test that has it
// said only where one goes out. What says when, and on what terms, promises nothing for now:
// "when there is more room", "from April 1".
var promises = map[string]string{
	"The notification is on its way.":                    "TestNotSpamPromisesTheEmailsThatGoOut",
	"Its notification is on its way.":                    "TestNotSpamPromisesTheEmailsThatGoOut",
	"Notifications that were held back are on their way": "TestNotSpamPromisesTheEmailsThatGoOut",
	"sends the notification that was withheld":           "TestNotSpamPromisesTheEmailsThatGoOut",
	"goes out now":                       "TestTheQuestionSaysHowManyGetItNow",
	"email you missed is on its way":     "TestMissedEmailsAreNamedWhereTheyGoOut",
	"emails you missed are on their way": "TestMissedEmailsAreNamedWhereTheyGoOut",
	", a link is on its way.":            "", // the service's own email, which no plan counts
	"Email is on its way":                "TestAnEmailIsSaidToBeOnItsWayOnlyWhereOneGoesOut",
	// What a message has done to a chat or a webhook is no email.
	"On its way to Slack": "", "On its way to Discord": "", "On its way to your webhook": "",
	// Nor is what it has done to Twenty (T36).
	"On its way to Twenty": "",
	// Nor is what it has done to a waitlist: it says where the person is going, of a list that
	// may confirm nothing (T37).
	"On its way to the waitlist": "",
}

// TestEveryPromiseOfAnEmailIsKnown, so that a new one has a test too.
func TestEveryPromiseOfAnEmailIsKnown(t *testing.T) { // PAY-AC18
	t.Parallel()
	templates, code := writtenIn(t)
	met := map[string]bool{}
	for _, one := range append(templates, code...) {
		if !aPromise.MatchString(one.text) {
			continue
		}
		known := false
		for says := range promises {
			if strings.Contains(strings.Join(strings.Fields(one.text), " "), says) {
				known, met[says] = true, true
			}
		}
		if !known {
			t.Errorf("PAY-AC18 %s promises an email, and no test is named for it: %.120q", one.where, one.text)
		}
	}
	for says := range promises {
		if !met[says] {
			t.Errorf("nothing says %q any more", says)
		}
	}
	var tests strings.Builder
	for _, folder := range []string{".", "../.."} {
		names, err := filepath.Glob(filepath.Join(folder, "*_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			source, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			tests.Write(source)
		}
	}
	for says, test := range promises {
		if test != "" && !strings.Contains(tests.String(), "\nfunc "+test+"(") {
			t.Errorf("of %q there is no test %s any more", says, test)
		}
	}
}
