package handler

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// The one box of every limit (T12 of phase 2), drawn by the part "notice" as each page draws
// it: what it says to each reader, and on which day.

var (
	aTag       = regexp.MustCompile(`<[^>]*>`)
	itsLink    = regexp.MustCompile(`<a class="([^"]*)" href="([^"]*)"[^>]*>([^<]*)</a>`)
	otherPlans = regexp.MustCompile(`(?i)\b(?:upgrad\w*|pric\w+|see plans|premium|per month|buy|pay\w*)\b|[$€£]\s*\d`)
	freesNone  = regexp.MustCompile(`(?i)\ba new month (?:does not|doesn['’]t) free\b`)
	goesSoon   = regexp.MustCompile(`(?i)\b(?:is|are) deleted (?:in \d+ days?|today|tomorrow)\b`)
)

// drawnBox is a box as the part of a notice draws it: its HTML, and what one reads.
func drawnBox(t *testing.T, box map[string]any) (page, words string) {
	t.Helper()
	var out strings.Builder
	if err := allTemplates(t)["tokens.html"].ExecuteTemplate(&out, "notice", box); err != nil {
		t.Fatalf("ORG-AC18 the part of a notice can't draw %v: %v", box, err)
	}
	drawn := strings.ReplaceAll(out.String(), "<wbr>", "") // where a line may end: nobody reads it
	words = html.UnescapeString(aTag.ReplaceAllString(drawn, " "))
	words = strings.NewReplacer("\u2068", "", "\u2069", "").Replace(strings.Join(strings.Fields(words), " "))
	return drawn, regexp.MustCompile(` ([,.])`).ReplaceAllString(words, "$1")
}

// asksRightly fails unless a box says all of that and leads whoever may change the plan, and
// nobody else, to an email about their organization.
func asksRightly(t *testing.T, item string, box map[string]any, changes bool, organization string, says ...string) (words string) {
	t.Helper()
	page, words := drawnBox(t, box)
	for _, want := range says {
		if !strings.Contains(words, want) {
			t.Errorf("%s: the box does not say %q, but %q", item, want, words)
		}
	}
	if found := otherPlans.FindString(words); found != "" {
		t.Errorf("ORG-R12 %s: the box speaks of %q: %q", item, found, words)
	}
	if !strings.Contains(page, "<strong>") {
		t.Errorf("%s: the box has no title: %s", item, page)
	}
	links := itsLink.FindAllStringSubmatch(page, -1)
	if !changes {
		if strings.Contains(page, "<a ") || strings.Contains(page, "hello@forms.example") || strings.Contains(words, "Ask us") {
			t.Errorf("ORG-AC18 %s: the box leads somebody who can't change the plan on: %s", item, page)
		}
		return words
	}
	if len(links) != 1 || links[0][1] != "btn btn-primary" || strings.TrimSpace(links[0][3]) != "Ask us for more" {
		t.Fatalf("ORG-AC18 %s: the box has not the one button \"Ask us for more\": %s", item, page)
	}
	to, err := url.Parse(html.UnescapeString(links[0][2]))
	if err != nil || to.Scheme != "mailto" || to.Opaque != "hello@forms.example" {
		t.Fatalf("ORG-AC18 %s: the button leads to %q, %v", item, links[0][2], err)
	}
	about := to.Query()
	if len(about) != 1 || len(about["subject"]) != 1 || about.Get("subject") != organization || strings.Contains(to.RawQuery, "+") {
		t.Errorf("ORG-AC18 %s: the email is about %q (%s), want the name %q and nothing else, with no + for a space", item, about, to.RawQuery, organization)
	}
	return words
}

func owner(organization string) Asking {
	return Asking{Changes: true, More: More{Organization: organization, Contact: "hello@forms.example", Owners: []string{"ada@example.com"}}}
}

func notOwner(owners ...string) Asking {
	return Asking{More: More{Organization: "Boxworks", Contact: "hello@forms.example", Owners: owners}}
}

// TestTheBoxOfAFullLimit names the limit with its numbers, one or many, and what still works,
// where there is any.
func TestTheBoxOfAFullLimit(t *testing.T) { // ORG-AC18, ORG-R11, ORG-R12, limit.reached.shapes
	t.Parallel()
	room := func(limit plan.Limit, used, of int) plan.Room {
		return plan.InForce{Plan: plan.Plan{Forms: of, Users: of, Messages: of}}.Room(limit, plan.Usage{Forms: used, Users: used, Messages: used})
	}
	const (
		forms    = " The forms you have keep working."
		users    = " No place is free for another one. The people you have keep their place."
		messages = " New messages are kept for a month."
	)
	for _, c := range []struct {
		room         plan.Room
		owner, other string // the titles
		still        string
	}{
		{room(plan.Forms, 5, 5), "You use 5 of 5 forms", "Boxworks uses 5 of 5 forms", forms},
		{room(plan.Forms, 6, 5), "You use 6 of 5 forms", "Boxworks uses 6 of 5 forms", forms},
		{room(plan.Forms, 1, 1), "You use 1 of 1 form", "Boxworks uses 1 of 1 form", forms},
		{room(plan.Forms, 2, 1), "You use 2 of 1 form", "Boxworks uses 2 of 1 form", forms},
		{room(plan.Forms, 0, 0), "You use 0 of 0 forms", "Boxworks uses 0 of 0 forms", ""},
		{room(plan.Forms, 1, 0), "You use 1 of 0 forms", "Boxworks uses 1 of 0 forms", forms},
		{room(plan.Users, 3, 3), "You use 3 of 3 users", "Boxworks uses 3 of 3 users", users},
		{room(plan.Users, 1, 1), "You use 1 of 1 user", "Boxworks uses 1 of 1 user", users},
		{room(plan.Users, 1204, 1200), "You use 1,204 of 1,200 users", "Boxworks uses 1,204 of 1,200 users", users},
		{room(plan.Messages, 1000, 1000), "1,000 of 1,000 submissions this month", "1,000 of 1,000 submissions this month", messages},
		{room(plan.Messages, 1, 1), "1 of 1 submission this month", "1 of 1 submission this month", messages},
		{room(plan.Messages, 0, 0), "0 of 0 submissions this month", "0 of 0 submissions this month", messages},
	} {
		if words := asksRightly(t, c.owner, owner("Boxworks").Reached(c.room), true, "Boxworks"); words != c.owner+c.still+" Ask us for more" {
			t.Errorf("ORG-AC18 an owner reads %q, want %q", words, c.owner+c.still+" Ask us for more")
		}
		if words, want := asksRightly(t, c.other, notOwner("ada@example.com").Reached(c.room), false, ""), c.other+c.still+" Ask ada@example.com, the owner, for more."; words != want {
			t.Errorf("ORG-AC18 a colleague reads %q, want %q", words, want)
		}
	}
	for what, r := range map[string]plan.Room{"a place left": room(plan.Forms, 4, 5), "an install": plan.NoLimits{}.Room(plan.Forms, plan.Usage{Forms: 9})} {
		if box := owner("Boxworks").Reached(r); box != nil {
			t.Errorf("ORG-AC29 with %s there is the box %v", what, box)
		}
	}
}

// TestTheBoxNamesWhomToAsk: each owner, set apart from the sentence; from the fourth on a number.
func TestTheBoxNamesWhomToAsk(t *testing.T) { // ORG-AC18, ORG-R12
	t.Parallel()
	full := plan.InForce{Plan: plan.Plan{Forms: 5}}.Room(plan.Forms, plan.Usage{Forms: 5})
	for says, owners := range map[string][]string{
		"Ask a@example.com, the owner, for more.":                                          {"a@example.com"},
		"Ask a@example.com or b@example.com, an owner, for more.":                          {"a@example.com", "b@example.com"},
		"Ask a@example.com, b@example.com or c@example.com, an owner, for more.":           {"a@example.com", "b@example.com", "c@example.com"},
		"Ask a@example.com, b@example.com, c@example.com and 1 more, an owner, for more.":  {"a@example.com", "b@example.com", "c@example.com", "d@example.com"},
		"Ask a@example.com, b@example.com, c@example.com and 2 more, an owner, for more.":  {"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"},
		"Ask a@example.com, b@example.com, c@example.com and 97 more, an owner, for more.": append([]string{"a@example.com", "b@example.com", "c@example.com"}, make([]string, 97)...),
	} {
		box := notOwner(owners...).Reached(full)
		asksRightly(t, says, box, false, "", says)
		page, _ := drawnBox(t, box)
		for _, email := range owners[:min(3, len(owners))] {
			if !strings.Contains(page, `dir="auto">`+email+`<`) {
				t.Errorf("ORG-AC18 %s is not set apart in %s", email, page)
			}
		}
	}
}

// TestAHostileNameStaysAName: in the title it is text, and it adds nothing to the email.
func TestAHostileNameStaysAName(t *testing.T) { // ORG-AC18, ORG-R12
	t.Parallel()
	full := plan.InForce{Plan: plan.Plan{Users: 3}}.Room(plan.Users, plan.Usage{Users: 3})
	for _, name := range []string{"Salt & Pepper", "a?subject=b&bcc=eve@example.org&body=c", "1 + 1 = 100%", `"><b>Bold</b>`, "شركة الصناديق", "O'Neil #1 / Söhne"} {
		asksRightly(t, name, owner(name).Reached(full), true, name)
		ask := notOwner("ada@example.com")
		ask.Organization = name
		page, words := drawnBox(t, ask.Reached(full))
		if !strings.Contains(words, name+" uses 3 of 3 users") && !strings.Contains(name, "<") {
			t.Errorf("ORG-AC18 %q is not in the title: %q", name, words)
		}
		if strings.Contains(page, "<b>") {
			t.Errorf("ORG-AC18 the name is HTML in %s", page)
		}
		read := html.UnescapeString(page)
		if !strings.Contains(read, "\u2068"+name+"\u2069") && !regexp.MustCompile(`(?:<bdi>|dir="auto">)\s*`+regexp.QuoteMeta(name)).MatchString(read) {
			t.Errorf("ORG-AC18 the name %q is not set apart: its direction turns the numbers beside it: %s", name, page)
		}
	}
}

// aDay is the start of a day in UTC.
func aDay(t *testing.T, day string) time.Time {
	t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func messagesOf(months map[string][2]int) map[string]plan.Room {
	rooms := map[string]plan.Room{}
	for month, n := range months {
		rooms[month] = plan.InForce{Plan: plan.Plan{Messages: n[1]}}.Room(plan.Messages, plan.Usage{Messages: n[0]})
	}
	return rooms
}

// TestTheBoxOfWhatWaits says how many, of which month, and when the first of them goes.
func TestTheBoxOfWhatWaits(t *testing.T) { // ORG-AC20, ORG-R13, ORG-D3, limit.waiting.some, .close, .waitlist
	t.Parallel()
	day := func(form, list, came, until string, n int) store.WaitingDay {
		return store.WaitingDay{FormID: form, WaitlistID: list, Came: aDay(t, came), Until: aDay(t, until), Count: n}
	}
	december := map[string][2]int{"2026-12": {1000, 1000}}
	for what, c := range map[string]struct {
		days       []store.WaitingDay
		now        string
		months     map[string][2]int
		mail       bool
		says, none []string // regular expressions
	}{
		"some of one form": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 18), day("f", "", "2026-12-21", "2027-01-21", 24)},
			now:  "2026-12-22T09:00:00Z", months: december, mail: true,
			says: []string{`^42 messages are waiting`, `Boxworks used its 1,000 submissions of December`, `\bJanuary 20\b`, `(?i)\bemails?\b`},
			none: []string{`sign-up`, goesSoon.String(), `January 21`},
		},
		"no email goes out in this plan": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 2)},
			now:  "2026-12-22T09:00:00Z", months: december,
			says: []string{`^2 messages are waiting`}, none: []string{`(?i)\bemails? (?:you|they|goes|go)\b|\btheir emails?\b`},
		},
		"one": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 1)},
			now:  "2026-12-22T09:00:00Z", months: december,
			says: []string{`^1 message waits\b`, `\bJanuary 20\b`}, none: []string{`1 messages`, `\b1 message are\b`},
		},
		"sign-ups alone": {
			days: []store.WaitingDay{day("", "w", "2026-12-18", "2027-01-18", 7)},
			now:  "2026-12-22T09:00:00Z", months: december, mail: true,
			says: []string{`^7 sign-ups are waiting`, `Boxworks used its 1,000 submissions of December`, `\bJanuary 18\b`}, none: []string{`7 messages`},
		},
		"both kinds, a thousand": {
			days: []store.WaitingDay{day("", "w", "2026-12-18", "2027-01-18", 1), day("f", "", "2026-12-19", "2027-01-19", 1234)},
			now:  "2026-12-22T09:00:00Z", months: december,
			says: []string{`^1,234 messages and 1 sign-up are waiting`, `\bJanuary 18\b`}, none: []string{`1 sign-ups`},
		},
		"a new month, nearly empty": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 42)},
			now:  "2027-01-02T09:00:00Z", months: map[string][2]int{"2026-12": {1000, 1000}, "2027-01": {3, 1000}},
			says: []string{`^42 messages are waiting`, `1,000 submissions of December`, freesNone.String()}, none: []string{`submissions of January`},
		},
		"of two months": {
			days: []store.WaitingDay{day("f", "", "2026-12-30", "2027-01-30", 5), day("f", "", "2027-01-09", "2027-02-09", 6)},
			now:  "2027-01-10T09:00:00Z", months: map[string][2]int{"2026-12": {1000, 1000}, "2027-01": {1000, 1000}},
			says: []string{`^11 messages are waiting`, `\bDecember\b`, `\bJanuary\b`, `\bJanuary 30\b`, freesNone.String()},
		},
		"given back in January, though they came in December": {
			days: []store.WaitingDay{day("f", "", "2026-12-10", "2027-02-03", 2)},
			now:  "2027-01-05T09:00:00Z", months: map[string][2]int{"2026-12": {4, 1000}, "2027-01": {1000, 1000}},
			says: []string{`1,000 submissions of January`, `\bFebruary 3\b`}, none: []string{`\bDecember\b`},
		},
		"with room, as the plan could not be read when they came": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 2)},
			now:  "2026-12-22T09:00:00Z", months: map[string][2]int{"2026-12": {4, 1000}},
			says: []string{`^2 messages are waiting`, `\bJanuary 20\b`}, none: []string{`\bused (?:its|your)\b`, `\breached\b`},
		},
		"the number of the month can't be read": {
			days: []store.WaitingDay{day("f", "", "2026-12-20", "2027-01-20", 2)},
			now:  "2026-12-22T09:00:00Z",
			says: []string{`^2 messages are waiting`, `\bJanuary 20\b`}, none: []string{`\b0\b`, `\breached\b`, `\bused (?:its|your)\b`},
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			now, err := time.Parse(time.RFC3339, c.now)
			if err != nil {
				t.Fatal(err)
			}
			w := WaitingNow{Days: c.days, Now: now, Rooms: messagesOf(c.months), Mail: c.mail}
			for who, words := range map[string]string{
				"an owner":    asksRightly(t, "ORG-AC20 "+what, owner("Boxworks").Waits(w), true, "Boxworks"),
				"a colleague": asksRightly(t, "ORG-AC20 "+what, notOwner("ada@example.com").Waits(w), false, "", "Ask ada@example.com, the owner, for more."),
			} {
				for _, want := range c.says {
					if !regexp.MustCompile(want).MatchString(words) {
						t.Errorf("ORG-AC20 %s is not told %s: %q", who, want, words)
					}
				}
				for _, not := range c.none {
					if found := regexp.MustCompile(not).FindString(words); found != "" {
						t.Errorf("ORG-AC20 %s is told %q: %q", who, found, words)
					}
				}
			}
		})
	}
	if box := owner("Boxworks").Waits(WaitingNow{Now: time.Now()}); box != nil {
		t.Errorf("ORG-AC20 nothing waits, and there is the box %v", box)
	}
}

// TestWhatWaitsReadsAsEnglish: whole, as it is read. First why they wait, then what becomes of
// them, then when the first are deleted (plan.usage.over, limit.waiting.waitlist). In the last
// seven days the title says what is deleted and when, as it is drawn, and the text begins with
// how many wait in all.
func TestWhatWaitsReadsAsEnglish(t *testing.T) { // ORG-AC20, ORG-R13, ORG-D3, plan.usage.over, limit.waiting.some, .close, .waitlist
	t.Parallel()
	full := map[string][2]int{"2026-12": {1000, 1000}, "2027-01": {1000, 1000}}
	const (
		december = " Boxworks used its 1,000 submissions of December."
		old      = december + " A new month does not free the old ones."
		theOne   = december + " A new month does not free the old one."
	)
	message := func(until string, n int) store.WaitingDay {
		return store.WaitingDay{FormID: "f", Came: aDay(t, until).AddDate(0, -1, 0), Until: aDay(t, until), Count: n}
	}
	signUp := func(until string, n int) store.WaitingDay {
		return store.WaitingDay{WaitlistID: "w", Came: aDay(t, until).AddDate(0, -1, 0), Until: aDay(t, until), Count: n}
	}
	for _, c := range []struct {
		what   string
		days   []store.WaitingDay
		on     string
		months map[string][2]int
		mail   bool
		want   string
	}{
		{"messages, and some go soon", []store.WaitingDay{message("2027-01-10", 9), message("2027-01-30", 33)}, "2027-01-05", full, true,
			"9 messages are deleted in 5 days 42 messages are waiting." + old + " The messages move to the inbox when there is more room, and the emails you missed are sent."},
		{"messages, with no emails in the plan", []store.WaitingDay{message("2027-01-10", 9), message("2027-01-30", 33)}, "2027-01-05", full, false,
			"9 messages are deleted in 5 days 42 messages are waiting." + old + " The messages move to the inbox when there is more room."},
		{"messages of this month", []store.WaitingDay{message("2027-01-20", 2), message("2027-01-21", 3)}, "2026-12-22", full, true,
			"5 messages are waiting" + december + " The messages move to the inbox when there is more room, and the emails you missed are sent. The first is deleted on January 20."},
		{"one of a thousand goes today", []store.WaitingDay{message("2027-01-10", 1), message("2027-01-30", 1233)}, "2027-01-10", full, false,
			"1 message is deleted today 1,234 messages are waiting." + old + " The messages move to the inbox when there is more room."},
		{"one message", []store.WaitingDay{message("2027-01-20", 1)}, "2026-12-22", full, true,
			"1 message waits" + december + " The message moves to the inbox when there is more room, and the email you missed is sent. It is deleted on January 20."},
		{"more came than the plan has now", []store.WaitingDay{message("2027-01-20", 2)}, "2026-12-22", map[string][2]int{"2026-12": {1204, 1000}}, false,
			"2 messages are waiting Boxworks used all its submissions of December. The messages move to the inbox when there is more room. The first is deleted on January 20."},
		{"more came in one of two months", []store.WaitingDay{message("2027-01-30", 2), message("2027-02-03", 5)}, "2027-01-05", map[string][2]int{"2026-12": {1204, 1000}, "2027-01": {1000, 1000}}, false,
			"7 messages are waiting Boxworks used all its submissions of December and its 1,000 submissions of January. A new month does not free the old ones. The messages move to the inbox when there is more room. The first is deleted on January 30."},
		{"none in the plan, of two months", []store.WaitingDay{message("2027-01-30", 2), message("2027-02-03", 5)}, "2027-01-05", map[string][2]int{"2026-12": {1000, 0}, "2027-01": {0, 0}}, false,
			"7 messages are waiting Boxworks has no submissions in its plan. A new month does not free the old ones. The messages move to the inbox when there is more room. The first is deleted on January 30."},
		{"from the last day of a short month", []store.WaitingDay{message("2027-03-31", 2)}, "2027-03-01", map[string][2]int{"2027-02": {1, 1}, "2027-03": {0, 1}}, false,
			"2 messages are waiting Boxworks used its 1 submission of February. A new month does not free the old ones. The messages move to the inbox when there is more room. The first is deleted on March 31."},
		{"one message, soon", []store.WaitingDay{message("2027-01-10", 1)}, "2027-01-05", full, false,
			"1 message is deleted in 5 days 1 message waits." + theOne + " The message moves to the inbox when there is more room."},
		{"one message, tomorrow", []store.WaitingDay{message("2027-01-10", 1)}, "2027-01-09", nil, false,
			"1 message is deleted tomorrow 1 message waits. A new month does not free the old one. The message moves to the inbox when there is more room."},
		{"one is old, and more are not", []store.WaitingDay{message("2027-01-30", 1), message("2027-02-03", 5)}, "2027-01-05", full, false,
			"6 messages are waiting Boxworks used its 1,000 submissions of December and its 1,000 submissions of January. A new month does not free the old one. The messages move to the inbox when there is more room. The first is deleted on January 30."},
		{"sign-ups", []store.WaitingDay{signUp("2027-01-18", 7)}, "2026-12-22", full, true,
			"7 sign-ups are waiting" + december + " The 7 people got their place in line. You see them when there is more room, and they get their email. The first is deleted on January 18."},
		{"sign-ups, with no emails in the plan, and some go soon", []store.WaitingDay{signUp("2027-01-10", 2), signUp("2027-01-18", 5)}, "2027-01-08", full, false,
			"2 sign-ups are deleted in 2 days 7 sign-ups are waiting." + old + " The 7 people got their place in line. You see them when there is more room."},
		{"one sign-up", []store.WaitingDay{signUp("2027-01-18", 1)}, "2026-12-22", full, true,
			"1 sign-up waits" + december + " The person got their place in line. You see them when there is more room, and they get their email. The sign-up is deleted on January 18."},
		{"one sign-up, soon", []store.WaitingDay{signUp("2027-01-10", 1)}, "2027-01-05", full, false,
			"1 sign-up is deleted in 5 days 1 sign-up waits." + theOne + " The person got their place in line. You see them when there is more room."},
		{"all of them go soon", []store.WaitingDay{message("2027-01-10", 9)}, "2027-01-08", full, false,
			"9 messages are deleted in 2 days 9 messages are waiting." + old + " The messages move to the inbox when there is more room."},
		{"in seven days", []store.WaitingDay{message("2027-01-10", 9), message("2027-01-30", 33)}, "2027-01-03", full, false,
			"9 messages are deleted in 7 days 42 messages are waiting." + old + " The messages move to the inbox when there is more room."},
		{"in eight days", []store.WaitingDay{message("2027-01-10", 9), message("2027-01-30", 33)}, "2027-01-02", full, false,
			"42 messages are waiting" + old + " The messages move to the inbox when there is more room. The first is deleted on January 10."},
		{"both", []store.WaitingDay{message("2027-01-20", 3), signUp("2027-01-18", 2)}, "2026-12-22", full, false,
			"3 messages and 2 sign-ups are waiting" + december + " The messages move to the inbox and the sign-ups to the waitlist when there is more room. The first is deleted on January 18."},
		{"both, and one of each goes soon", []store.WaitingDay{message("2027-01-10", 1), signUp("2027-01-10", 1), message("2027-01-30", 4)}, "2027-01-05", full, false,
			"1 message and 1 sign-up are deleted in 5 days 5 messages and 1 sign-up are waiting." + old + " The messages move to the inbox and the sign-up to the waitlist when there is more room."},
		{"one of each", []store.WaitingDay{message("2027-01-20", 1), signUp("2027-01-20", 1)}, "2026-12-22", nil, false,
			"1 message and 1 sign-up are waiting The message moves to the inbox and the sign-up to the waitlist when there is more room. The first is deleted on January 20."},
		{"one message and more sign-ups", []store.WaitingDay{message("2027-01-20", 1), signUp("2027-01-20", 2)}, "2026-12-22", nil, false,
			"1 message and 2 sign-ups are waiting The message moves to the inbox and the sign-ups to the waitlist when there is more room. The first is deleted on January 20."},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			w := WaitingNow{Days: c.days, Now: aDay(t, c.on).Add(9 * time.Hour), Rooms: messagesOf(c.months), Mail: c.mail}
			for whom, one := range map[string]struct {
				asking Asking
				after  string
			}{
				"an owner":    {owner("Boxworks"), " Ask us for more"},
				"a colleague": {notOwner("ada@example.com"), " Ask ada@example.com, the owner, for more."},
			} {
				if _, words := drawnBox(t, one.asking.Waits(w)); words != c.want+one.after {
					t.Errorf("ORG-AC20 %s reads\n%s\nwant\n%s", whom, words, c.want+one.after)
				}
			}
		})
	}
}

// TestTheMarkOfWhatWaits: an inbox where messages wait, and a clock once some of them are
// deleted soon, and for sign-ups, as each is drawn.
func TestTheMarkOfWhatWaits(t *testing.T) { // ORG-AC20, plan.usage.over, limit.waiting.some, .close, .waitlist
	t.Parallel()
	const inbox, clock = "#ph-tray", "#ph-clock"
	of := func(form, list string) store.WaitingDay {
		return store.WaitingDay{FormID: form, WaitlistID: list, Came: aDay(t, "2026-12-18"), Until: aDay(t, "2027-01-18"), Count: 3}
	}
	message, signUp := of("f", ""), of("", "w")
	for _, c := range []struct {
		what string
		days []store.WaitingDay
		on   string
		want string
	}{
		{"messages", []store.WaitingDay{message}, "2027-01-10", inbox},
		{"messages, seven days before", []store.WaitingDay{message}, "2027-01-11", clock},
		{"messages, on the last day", []store.WaitingDay{message}, "2027-01-18", clock},
		{"messages and sign-ups", []store.WaitingDay{signUp, message}, "2027-01-10", inbox},
		{"messages and sign-ups, soon", []store.WaitingDay{signUp, message}, "2027-01-17", clock},
		{"sign-ups", []store.WaitingDay{signUp}, "2027-01-10", clock},
		{"sign-ups, soon", []store.WaitingDay{signUp}, "2027-01-17", clock},
	} {
		page, words := drawnBox(t, owner("Boxworks").Waits(WaitingNow{Days: c.days, Now: aDay(t, c.on)}))
		if marks := regexp.MustCompile(`#ph-[a-z-]+`).FindAllString(page, -1); len(marks) != 1 || marks[0] != c.want {
			t.Errorf("ORG-AC20 %s: the box %q has the marks %q, want %s", c.what, words, marks, c.want)
		}
	}
}

// TestWhatWasGivenBackReadsAsEnglish: "Not spam" with no room for all. Only those that took a
// place of the month took one: what a person had put among the held was counted when it came.
func TestWhatWasGivenBackReadsAsEnglish(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.one, .many
	t.Parallel()
	const (
		again = " when there is more room."
		plain = " It is not spam any more. It is kept until January 22 and moves to the inbox" + again
	)
	for what, c := range map[string]struct {
		is   Released
		want string
	}{
		"the oldest took the last place": {Released{In: 1, Took: 1, Waiting: 1, Of: 1000, Used: 1000, Known: true},
			"1 message moved to the inbox, 1 waits for room The oldest took the last place of December. The other is kept until January 22."},
		"three took the last": {Released{In: 3, Took: 3, Waiting: 1234, Of: 1000, Used: 1000, Known: true},
			"3 messages moved to the inbox, 1,234 wait for room The 3 oldest took the last places of December. The others are kept until January 22."},
		"held by hand, so it took none": {Released{In: 1, Waiting: 1, Of: 1000, Used: 1000, Known: true},
			"1 message moved to the inbox, 1 waits for room The one that waits is kept until January 22."},
		"held by hand, and more wait": {Released{In: 2, Waiting: 3, Of: 1000, Used: 1000, Known: true},
			"2 messages moved to the inbox, 3 wait for room Those that wait are kept until January 22."},
		"one of them took a place": {Released{In: 3, Took: 1, Waiting: 2, Of: 1000, Used: 1000, Known: true},
			"3 messages moved to the inbox, 2 wait for room 1 of them took the last place of December. Those that wait are kept until January 22."},
		"two of them took places": {Released{In: 3, Took: 2, Waiting: 1, Of: 1000, Used: 1000, Known: true},
			"3 messages moved to the inbox, 1 waits for room 2 of them took the last places of December. The one that waits is kept until January 22."},
		"one waits": {Released{Waiting: 1, Of: 1000, Used: 1000, Known: true},
			"This message waits for room It is not spam any more. But Boxworks used its 1,000 submissions of December, so it is kept until January 22 and moves to the inbox" + again},
		"three wait, in a plan of one": {Released{Waiting: 3, Of: 1, Used: 1, Known: true},
			"3 messages wait for room They are not spam any more. But Boxworks used its 1 submission of December, so they are kept until January 22 and move to the inbox" + again},
		"more came than the plan has now": {Released{Waiting: 1, Of: 1000, Used: 1204, Known: true},
			"This message waits for room It is not spam any more. But Boxworks used all its submissions of December, so it is kept until January 22 and moves to the inbox" + again},
		"no messages in the plan": {Released{Waiting: 1, Known: true},
			"This message waits for room It is not spam any more. But Boxworks has no submissions in its plan, so it is kept until January 22 and moves to the inbox" + again},
		"the plan has room by now":   {Released{Waiting: 1, Of: 2000, Used: 1000, Known: true}, "This message waits for room" + plain},
		"the plan could not be read": {Released{Waiting: 1}, "This message waits for room" + plain},
	} {
		c.is.Until = aDay(t, "2027-01-22")
		if words := asksRightly(t, "limit.release, "+what, owner("Boxworks").Released(c.is), true, "Boxworks"); words != c.want+" Ask us for more" {
			t.Errorf("ORG-AC21 %s: an owner reads\n%s\nwant\n%s", what, words, c.want+" Ask us for more")
		}
		const ask = " Ask ada@example.com, the owner, for more."
		if words := asksRightly(t, "limit.release, "+what, notOwner("ada@example.com").Released(c.is), false, ""); words != c.want+ask {
			t.Errorf("ORG-AC21 %s: a colleague reads\n%s\nwant\n%s", what, words, c.want+ask)
		}
	}
}

// TestAHiddenMessageHasOnlyNumbersThatAreKnown: how many of its month can be read, and how long
// it is kept. Without one of the two neither is claimed, and the box says what works all the same.
func TestAHiddenMessageHasOnlyNumbersThatAreKnown(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.hidden
	t.Parallel()
	const (
		title = "Text and sender are hidden "
		goes  = ` "Not spam" moves it to the inbox if a place is left this month. If not, it waits. Ask us for more`
		plain = title + "It was kept this way to stay within your plan." + goes
	)
	for _, c := range []struct {
		held, days int
		want       string
	}{
		{1200, 14, title + "Boxworks held 1,200 messages in December. Later ones are kept for 14 days, but only their score is shown." + goes},
		{1, 1, title + "Boxworks held 1 message in December. Later ones are kept for 1 day, but only their score is shown." + goes},
		{0, 14, plain},
		{1200, 0, plain},
		{0, 0, plain},
	} {
		if words := asksRightly(t, "limit.release.hidden", owner("Boxworks").Hidden(aDay(t, "2026-12-31"), c.held, c.days), true, "Boxworks"); words != c.want {
			t.Errorf("ORG-AC21 with %d held and %d days it reads\n%s\nwant\n%s", c.held, c.days, words, c.want)
		}
	}
}

// nameless is a sentence with a hole in it where the name of an organization stands.
var nameless = regexp.MustCompile(`\x{2068}\s*\x{2069}|(?:^|\. |But )\s*(?:uses?d?|held|has)\b`)

// TestWithoutANameTheRestOfABoxStands: whom to ask and for which organization can't be read, or
// one of the two.
func TestWithoutANameTheRestOfABoxStands(t *testing.T) { // ORG-AC18, ORG-AC20, ORG-AC21, ORG-R12
	t.Parallel()
	full := func(limit plan.Limit) plan.Room {
		return plan.InForce{Plan: plan.Plan{Forms: 5, Users: 5, Messages: 5}}.Room(limit, plan.Usage{Forms: 5, Users: 5, Messages: 5})
	}
	until := aDay(t, "2027-01-20")
	boxes := map[string]struct {
		of   func(a Asking) map[string]any
		says []string // whoever asks
	}{
		"forms":    {func(a Asking) map[string]any { return a.Reached(full(plan.Forms)) }, []string{"5 of 5 forms", "The forms you have keep working."}},
		"users":    {func(a Asking) map[string]any { return a.Reached(full(plan.Users)) }, []string{"5 of 5 users", "The people you have keep their place."}},
		"messages": {func(a Asking) map[string]any { return a.Reached(full(plan.Messages)) }, []string{"5 of 5 submissions this month", "New messages are kept for a month."}},
		"what waits": {func(a Asking) map[string]any {
			return a.Waits(WaitingNow{Days: []store.WaitingDay{{FormID: "f", Came: until.AddDate(0, -1, 0), Until: until, Count: 2}}, Now: aDay(t, "2027-01-02"), Rooms: messagesOf(map[string][2]int{"2026-12": {5, 5}})})
		}, []string{"2 messages are waiting", "The messages move to the inbox when there is more room.", "The first is deleted on January 20.", "A new month does not free the old ones."}},
		"what waits, with none in the plan": {func(a Asking) map[string]any {
			return a.Waits(WaitingNow{Days: []store.WaitingDay{{FormID: "f", Came: until.AddDate(0, -1, 0), Until: until, Count: 2}}, Now: aDay(t, "2027-01-02"), Rooms: messagesOf(map[string][2]int{"2026-12": {5, 0}})})
		}, []string{"2 messages are waiting", "The first is deleted on January 20."}},
		"given back": {func(a Asking) map[string]any {
			return a.Released(Released{Waiting: 1, Of: 5, Used: 5, Known: true, Until: until})
		}, []string{"This message waits for room", "It is not spam any more. It is kept until January 20 and moves to the inbox when there is more room."}},
		"given back, with none in the plan": {func(a Asking) map[string]any { return a.Released(Released{Waiting: 1, Known: true, Until: until}) },
			[]string{"This message waits for room", "It is not spam any more. It is kept until January 20 and moves to the inbox when there is more room."}},
	}
	for whom, a := range map[string]struct {
		Asking
		asks string
	}{
		"an owner, and nothing could be read":     {Asking{Changes: true}, ""},
		"a colleague, and nothing could be read":  {Asking{}, ""},
		"an owner, of an organization of no name": {Asking{Changes: true, More: More{Contact: "hello@forms.example"}}, "mailto:hello@forms.example"},
		"a colleague who knows whom to ask":       {Asking{More: More{Owners: []string{"ada@example.com"}}}, "Ask ada@example.com, the owner, for more."},
	} {
		for what, box := range boxes {
			page, words := drawnBox(t, box.of(a.Asking))
			if hole := nameless.FindString(words + page); hole != "" || strings.Contains(words, "\u2068") {
				t.Errorf("ORG-AC18 %s, %s: a sentence has no name in it: %q", what, whom, words)
			}
			for _, want := range box.says {
				if !strings.Contains(words, want) {
					t.Errorf("ORG-AC18 %s, %s: the box does not say %q, but %q", what, whom, want, words)
				}
			}
			switch links := itsLink.FindAllStringSubmatch(page, -1); {
			case a.asks == "" && (len(links) > 0 || strings.Contains(words, "Ask")):
				t.Errorf("ORG-R12 %s, %s: nobody is known to ask, and the box says %q", what, whom, words)
			case strings.HasPrefix(a.asks, "mailto:") && (len(links) != 1 || links[0][2] != a.asks):
				t.Errorf("ORG-R12 %s, %s: the button leads to %q, want %q", what, whom, links, a.asks)
			case strings.HasPrefix(a.asks, "Ask ") && !strings.Contains(words, a.asks):
				t.Errorf("ORG-R12 %s, %s: the box does not say %q, but %q", what, whom, a.asks, words)
			}
		}
	}
}

// TestTheLastDaysAreCountedInUTC: from seven days before, at whatever hour one looks, and
// wherever the clock that is read stands.
func TestTheLastDaysAreCountedInUTC(t *testing.T) { // ORG-AC20, ORG-D3, limit.waiting.close
	t.Parallel()
	days := []store.WaitingDay{
		{FormID: "f", Came: aDay(t, "2027-01-28"), Until: aDay(t, "2027-02-28"), Count: 4},
		{FormID: "f", Came: aDay(t, "2027-01-31"), Until: aDay(t, "2027-02-28"), Count: 5}, // the same last day: February is short
		{FormID: "g", Came: aDay(t, "2027-02-01"), Until: aDay(t, "2027-03-01"), Count: 30},
	}
	rooms := messagesOf(map[string][2]int{"2027-01": {1000, 1000}, "2027-02": {1000, 1000}})
	east, west := time.FixedZone("east", 14*3600), time.FixedZone("west", -11*3600)
	for now, want := range map[string]string{
		"2027-02-20T00:00:00Z": "",
		"2027-02-20T23:59:59Z": "",
		"2027-02-21T00:00:00Z": `\b9 messages are deleted in 7 days\b`,
		"2027-02-26T00:00:00Z": `\b9 messages are deleted in 2 days\b`,
		"2027-02-26T23:59:59Z": `\b9 messages are deleted in 2 days\b`,
		"2027-02-27T12:00:00Z": `\b9 messages are deleted (?:in 1 day|tomorrow)\b`,
		"2027-02-28T23:59:59Z": `\b9 messages are deleted today\b`,
		"2027-03-02T00:30:00Z": `\b(?:9|39) messages are deleted today\b`, // the round that deletes is late
	} {
		at, err := time.Parse(time.RFC3339, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range []time.Time{at, at.In(east), at.In(west)} {
			_, words := drawnBox(t, owner("Boxworks").Waits(WaitingNow{Days: days, Now: in, Rooms: rooms}))
			begins := `^39 messages are waiting Boxworks used` // the title, and then the text
			if want != "" {
				begins = "^" + want + ` 39 messages are waiting\. Boxworks used`
			}
			if want == "" && goesSoon.MatchString(words) || !regexp.MustCompile(begins).MatchString(words) {
				t.Errorf("ORG-D3, ORG-AC20 at %s the box says %q, want %q", in, words, begins)
			}
		}
	}
}
