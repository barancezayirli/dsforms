package handler

import (
	"cmp"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// The one box that says a limit of an organization of the hosted service, for the part
// "notice" of parts.html: which limit, what still works, and whom to ask for more. Every page
// has it from here. An install has no limit and none of this.

// PlanAsked is what the pages of an organization ask of its plan, read at each question. An
// install has none.
type PlanAsked interface {
	// More is whom to ask for more than the plan has.
	More() (More, error)
	// Room is how one limit and what is used of it stand to each other now.
	Room(plan.Limit) (plan.Room, error)
	// InForce is what the plan and its exception allow now.
	InForce() (plan.InForce, error)
	// Now is the moment that the plan is read at, by the service's clock.
	Now() time.Time
	// Joined is since when the person has been in the organization.
	Joined(userID string) (time.Time, error)
}

// Asking is somebody who meets a limit.
type Asking struct {
	More         // whom to ask, and for which organization
	Changes bool // may change the plan: an owner, who has the button
	// button is what the button to Plans.At says, "" for SeePlans.
	button string
}

// AddEmail is the button that leads to where more emails are added.
const AddEmail = "Add email"

// ForEmail is who meets a limit of emails. Where emails can be added to the plan that they
// have, the button leads there; but once those of a month are spent, or nearly, and a plan has
// more of them, it leads to the plans.
func (a Asking) ForEmail(spent bool) (of Asking, helps bool) {
	if a.Plans.AddEmail == "" || spent && a.Plans.Emails {
		return a, a.Plans.Emails
	}
	a.Plans.At, a.button = a.Plans.AddEmail, AddEmail
	return a, true
}

// asking is whoever sent r, as somebody who meets a limit. Where whom to ask can't be read,
// the Asking still says whether they may change the plan.
func (b *Base) asking(r *http.Request) (a Asking, err error) {
	a.Changes = b.Can(r, roles.ChangePlan)
	if !isNil(b.Plan) {
		a.More, err = b.Plan.More()
	}
	return a, err
}

// noRoom is the box of a limit that is full, for whoever sent r, and nil where there is room
// or no plan. With an error beside a box, whom to ask could not be read, and the box stands
// without it.
func (b *Base) noRoom(r *http.Request, limit plan.Limit) (map[string]any, error) {
	if isNil(b.Plan) {
		return nil, nil
	}
	room, err := b.Plan.Room(limit)
	if err != nil || !room.Full() {
		return nil, err
	}
	a, err := b.asking(r)
	return a.Reached(room), err
}

// mostNamed is how many owners a box names, before it counts the rest.
const mostNamed = 3

// What a limit's button says, and what whoever can't change the plan is told of who can. Each
// is written here alone: pages, emails and agents read it.
const (
	SeePlans  = "See plans"
	askUs     = "Ask us for more"
	canChange = " can change the plan."
)

// Way is where the button of whoever may change the plan leads from a limit, and what it says:
// the plans, where helps says that one that is sold has more of it, and else an email to us.
// Both are "" for no button.
func (a Asking) Way(helps bool) (words, to string) {
	switch {
	case !a.Changes:
	case helps && a.Plans.At != "":
		return cmp.Or(a.button, SeePlans), a.Plans.At
	case a.Mail() != "":
		return askUs, a.Mail()
	}
	return "", ""
}

// ForAgent is what an agent is told after the words of a limit, and "" where no plan that is
// sold has more of it. It holds no address.
func (a Asking) ForAgent(helps bool) string {
	if !helps || a.Plans.At == "" {
		return ""
	}
	if a.Changes {
		return SeePlans + " on the plan page of this organization, in the app, shows a plan with more."
	}
	var out strings.Builder
	for _, piece := range a.WhoChanges() {
		if piece.Strong {
			piece.Text = Isolate(piece.Text)
		}
		out.WriteString(piece.Text)
	}
	return out.String()
}

// Mail is where the button of whoever may change the plan leads: an email about their
// organization. It is "" for anybody else, and where there is no address to write to.
func (a Asking) Mail() string {
	switch {
	case !a.Changes || a.Contact == "":
		return ""
	case a.Organization == "":
		return "mailto:" + a.Contact
	}
	// QueryEscape writes a space as "+", which an email reads as itself.
	return "mailto:" + a.Contact + "?subject=" + strings.ReplaceAll(url.QueryEscape(a.Organization), "+", "%20")
}

// Whom is the sentence that tells anybody else which owner to ask: nil for whoever may
// change the plan, and where no owner is known.
func (a Asking) Whom() []Piece { return a.owners("Ask ", " or ", ", an owner,", " for more.") }

// Happened tells anybody but an owner of a suspended organization whom to ask about it.
func (a Asking) Happened() []Piece { return a.owners("Ask ", " or ", ", an owner,", " what happened.") }

// WhoChanges is Whom where owners change the plan themselves.
func (a Asking) WhoChanges() []Piece { return a.owners("", " and ", ", the owners,", canChange) }

func (a Asking) owners(before, last, several, after string) []Piece {
	if a.Changes || len(a.Owners) == 0 {
		return nil
	}
	words := named(a.Owners, last)
	if len(a.Owners) > mostNamed {
		words = append(named(a.Owners[:mostNamed], ", "), Piece{Text: " and " + sender.Count(len(a.Owners)-mostNamed) + " more"})
	}
	who := ", the owner,"
	if len(a.Owners) > 1 {
		who = several
	}
	if before != "" {
		words = append([]Piece{{Text: before}}, words...)
	}
	return append(words, Piece{Text: who + after})
}

// Box is the one shape: a title, what still works, and where to get more. helps says that a
// plan that is sold has more of it. Whoever may change the plan has the button; anybody else is
// told which owner to ask, or who can change the plan.
func (a Asking) Box(helps bool, icon, title, still string) map[string]any {
	box := MoreBox(icon, title, still, "")
	if words, to := a.Way(helps); to != "" {
		box["Link"], box["LinkText"], box["Button"] = to, words, true
	}
	words := a.Whom()
	if helps && a.Plans.At != "" {
		words = a.WhoChanges()
	}
	if words != nil {
		if still != "" {
			box["Text"] = still + " "
		} else {
			box["Text"] = ""
		}
		box["Words"] = words
	}
	return box
}

// organization is its name, set apart from the sentence it stands in, and "" where it
// could not be read: then no sentence that would name it is said.
func (a Asking) organization() string {
	if a.Organization == "" {
		return ""
	}
	return Isolate(a.Organization)
}

// Reached is the box of a limit that is full or over, and nil for one that is not.
func (a Asking) Reached(room plan.Room) map[string]any {
	if !room.Full() {
		return nil
	}
	used := sender.Count(room.Used) + " of " + sender.Count(room.Of)
	uses := "You use "
	if !a.Changes && a.organization() != "" {
		uses = a.organization() + " uses "
	}
	switch room.Limit {
	case plan.Forms:
		whose := ""
		if !a.Changes {
			whose = a.organization()
		}
		why := setup.FormsUsedUp(room, whose)
		return a.Box(a.Plans.Forms, "tray", why.Title, why.Text)
	case plan.Users:
		return a.Box(a.Plans.Users, "users", uses+used+" "+noun(room.Of, "user", "users"), "No place is free for another one. The people you have keep their place.")
	case plan.Messages:
		return a.Box(a.Plans.Messages, "envelope", used+" "+noun(room.Of, "submission", "submissions")+" this month", "New messages are kept for a month.")
	case plan.Held:
		// Said in place of each message that can't be read: Hidden.
		return nil
	}
	return nil
}

// Hidden is the box in place of a held message that came over the allowance of month: held is
// how many of that month can be read, and days for how long it is kept, 0 where that is not
// known. A held of 0 is a number that can't be read, and none is claimed.
func (a Asking) Hidden(month time.Time, held, days int) map[string]any {
	why := plan.HiddenWhy
	if held > 0 && days > 0 && a.organization() != "" {
		why = a.organization() + " held " + Counted(held, "message", "messages") + " in " + month.UTC().Format("January") +
			". Later ones are kept for " + Counted(days, "day", "days") + ", but only their score is shown. " +
			`"Not spam" moves it to the inbox if a place is left this month. If not, it waits.`
	}
	return a.Box(a.Plans.Messages, "lock-key", "Text and sender are hidden", why)
}

// Released is what became of held messages that were given back with no room for all of them.
type Released struct {
	In, Waiting int
	Took        int       // of those In, how many took a place of the month: one held by hand has none
	Until       time.Time // the day on which the first of those that wait is deleted
	Of, Used    int       // the messages of a month and how many of them are used, where Known
	Known       bool      // Of and Used could be read
}

// Released is the box of what "Not spam" left to wait.
func (a Asking) Released(r Released) map[string]any {
	// One that begins to wait is kept into the next month (store.ReleaseHeld).
	month := waitsFrom(r.Until).Format("January")
	until := Day(r.Until)
	if r.In > 0 {
		title := Counted(r.In, "message", "messages") + " moved to the inbox, " + sender.Count(r.Waiting) + " " + noun(r.Waiting, "waits", "wait") + " for room"
		return a.Box(a.Plans.Messages, clockIcon, title, tookPlaces(r, month)+stillWaits(r)+" kept until "+until+".")
	}
	title, it, kept := "This message waits for room", "It is", "it is kept until "+until+" and moves"
	if r.Waiting > 1 {
		title, it, kept = Counted(r.Waiting, "message", "messages")+" wait for room", "They are", "they are kept until "+until+" and move"
	}
	why := it + " not spam any more. "
	switch {
	// Nothing that can't be read is claimed, nor a month that has room by now.
	case !r.Known || a.organization() == "" || r.Of > 0 && r.Used < r.Of:
		why += strings.ToUpper(kept[:1]) + kept[1:]
	case r.Of == 0:
		why += "But " + a.organization() + " has no submissions in its plan, so " + kept
	default:
		why += "But " + a.organization() + " used " + usedUp(month, r.Used, r.Of) + ", so " + kept
	}
	return a.Box(a.Plans.Messages, clockIcon, title, why+" to the inbox when there is more room.")
}

// tookPlaces is the sentence about those that took the last places of month, "" for none:
// one held by hand was counted when it came.
func tookPlaces(r Released, month string) string {
	if r.Took == 0 {
		return ""
	}
	who := "The oldest"
	switch {
	case r.Took < r.In:
		who = sender.Count(r.Took) + " of them"
	case r.Took > 1:
		who = "The " + sender.Count(r.Took) + " oldest"
	}
	return who + " took the last " + noun(r.Took, "place", "places") + " of " + month + ". "
}

// stillWaits names those that wait, beside those that were moved.
func stillWaits(r Released) string {
	if r.Took < r.In {
		return noun(r.Waiting, "The one that waits is", "Those that wait are")
	}
	return noun(r.Waiting, "The other is", "The others are")
}

// usedUp is what was used of a month that is full. The number of the plan is today's: it is
// said only where it is what was used.
func usedUp(month string, used, of int) string {
	if used > of {
		return "all its submissions of " + month
	}
	return "its " + Counted(of, "submission", "submissions") + " of " + month
}

// logged says in the log that something of a plan could not be read, and whether it could not.
func logged(what string, err error) bool {
	if err != nil {
		log.Printf("%s: %v", what, err)
	}
	return err != nil
}

// WaitingNow is what waits at one moment, in one place or in the whole organization.
type WaitingNow struct {
	Days []store.WaitingDay
	Now  time.Time
	// Rooms is the room for messages by plan.Month: of this month, and of each in which one of
	// these began to wait. A month that can't be read is left out.
	Rooms map[string]plan.Room
	Mail  bool // an email that was missed is sent once there is room
}

// waitsFrom is a moment of the month in which one began to wait that is kept until until:
// what begins to wait is kept into the next month (store.TakeSubmission, store.ReleaseHeld).
func waitsFrom(until time.Time) time.Time {
	until = until.UTC()
	return until.AddDate(0, 0, -until.Day())
}

// soon is from how many days before the last one a box says how many go.
const soon = 7

// daysLeft is how many days of UTC are left from now to the day until.
func daysLeft(now, until time.Time) int {
	day := func(t time.Time) int64 {
		return t.UTC().Truncate(24*time.Hour).Unix() / int64((24 * time.Hour).Seconds())
	}
	return int(day(until) - day(now))
}

// inDays is when something goes that goes in that many days, or "" for later than a box says.
func inDays(days int) string {
	switch {
	case days > soon:
		return ""
	case days <= 0:
		return "today"
	case days == 1:
		return "tomorrow"
	}
	return "in " + Counted(days, "day", "days")
}

// Waited is what waits, summed up.
type Waited struct {
	Messages, SignUps int
	First             time.Time      // when the first of them is deleted
	Months            map[string]int // how many of them began to wait in each plan.Month
}

// SumWaiting sums up the days of those that wait.
func SumWaiting(days []store.WaitingDay) Waited {
	sum := Waited{Months: map[string]int{}}
	for _, day := range days {
		if day.FormID != "" {
			sum.Messages += day.Count
		} else {
			sum.SignUps += day.Count
		}
		if sum.First.IsZero() || day.Until.Before(sum.First) {
			sum.First = day.Until
		}
		sum.Months[plan.Month(waitsFrom(day.Until))] += day.Count
	}
	return sum
}

// HowMany is so many messages and sign-ups, in words.
func HowMany(messages, signUps int) string {
	var said []string
	if messages > 0 {
		said = append(said, Counted(messages, "message", "messages"))
	}
	if signUps > 0 {
		said = append(said, Counted(signUps, "sign-up", "sign-ups"))
	}
	return strings.Join(said, " and ")
}

// noun is one for one, and many for any other number.
func noun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Waits is the box of what waits, or nil where nothing does. Its title says how many wait, and
// its text why they do, what becomes of them and when the first are deleted. From a week before
// that, the title says how many are deleted and when, the text begins with how many wait, and no
// date follows.
func (a Asking) Waits(w WaitingNow) map[string]any {
	sum := SumWaiting(w.Days)
	messages, signUps, first := sum.Messages, sum.SignUps, sum.First
	old := 0
	for month, n := range sum.Months {
		if month < plan.Month(w.Now) {
			old += n
		}
	}
	all := messages + signUps
	if all == 0 {
		return nil
	}
	icon := clockIcon
	if messages > 0 {
		icon = "tray"
	}
	title := HowMany(messages, signUps) + " " + noun(all, "waits", "are waiting")

	// Those whose day has passed and that are still there go with today's.
	last := max(daysLeft(w.Now, first), 0)
	when := inDays(last)
	var said []string
	if when != "" {
		var goMessages, goSignUps int
		for _, day := range w.Days {
			switch {
			case daysLeft(w.Now, day.Until) > last:
			case day.FormID != "":
				goMessages += day.Count
			default:
				goSignUps += day.Count
			}
		}
		said = []string{title + "."}
		icon = clockIcon
		title = HowMany(goMessages, goSignUps) + " " + noun(goMessages+goSignUps, "is", "are") + " deleted " + when
	}

	if why := a.why(sum.Months, w.Rooms); why != "" {
		said = append(said, why)
	}
	if old > 0 {
		said = append(said, "A new month does not free the old "+noun(old, "one", "ones")+".")
	}
	said = append(said, becomes(messages, signUps, w.Mail)...)

	switch {
	case when != "":
	case all == 1 && messages == 0:
		said = append(said, "The sign-up is deleted on "+Day(first)+".")
	case all == 1:
		said = append(said, "It is deleted on "+Day(first)+".")
	default:
		said = append(said, "The first is deleted on "+Day(first)+".")
	}
	return a.Box(a.Plans.Messages, icon, title, strings.Join(said, " "))
}

// becomes is what happens to all that wait once there is room. mail says that the emails
// which were held back are sent then.
func becomes(messages, signUps int, mail bool) []string {
	const room = " when there is more room"
	email := ""
	switch {
	case signUps == 0:
		if mail {
			email = ", and the " + noun(messages, "email you missed is", "emails you missed are") + " sent"
		}
		return []string{"The " + noun(messages, "message moves", "messages move") + " to the inbox" + room + email + "."}
	case messages == 0:
		if mail {
			email = ", and they get their email"
		}
		places := "The person got their place in line."
		if signUps > 1 {
			places = "The " + sender.Count(signUps) + " people got their place in line."
		}
		return []string{places, "You see them" + room + email + "."}
	}
	return []string{"The " + noun(messages, "message moves", "messages move") + " to the inbox and the " +
		noun(signUps, "sign-up", "sign-ups") + " to the waitlist" + room + "."}
}

// why names, of each month in which one began to wait, the number that was used up, where
// it was; rooms are those months that could be read.
func (a Asking) why(months map[string]int, rooms map[string]plan.Room) string {
	var used []string
	none := false
	for _, month := range slices.Sorted(maps.Keys(months)) {
		room, read := rooms[month]
		if !read || !room.Full() {
			continue
		}
		name, err := time.Parse("2006-01", month)
		if err != nil {
			continue
		}
		none = none || room.Of == 0
		used = append(used, usedUp(name.Format("January"), room.Used, room.Of))
	}
	switch {
	case a.organization() == "" || len(used) == 0:
		return ""
	case none:
		return a.organization() + " has no submissions in its plan."
	}
	return a.organization() + " used " + strings.Join(used, " and ") + "."
}

// Waiting is the box of what waits in days for whoever sent r, as each page has it, and
// whether all that it says could be read. tallyOf is what a month counted.
func (b *Base) Waiting(r *http.Request, tallyOf func(month string) (store.Tally, error), days []store.WaitingDay) (map[string]any, bool) {
	return b.waits(r, tallyOf, days, nil)
}

// WaitingFor is Waiting for a page that has worked out already who meets the limit.
func (b *Base) WaitingFor(a Asking, tallyOf func(month string) (store.Tally, error), days []store.WaitingDay) (map[string]any, bool) {
	return b.waitsOf(func() (Asking, error) { return a, nil }, tallyOf, days, nil)
}

// waits is the box of days for whoever sent r, or nil where none wait, and whether all that
// it says could be read. tallyOf is what a month counted, of the organization's own file. mail says by the plan whether an email that was missed is sent.
func (b *Base) waits(r *http.Request, tallyOf func(month string) (store.Tally, error), days []store.WaitingDay, mail func(plan.InForce) bool) (map[string]any, bool) {
	return b.waitsOf(func() (Asking, error) { return b.asking(r) }, tallyOf, days, mail)
}

// waitsOf is waits, with who meets the limit asked for only where something waits.
func (b *Base) waitsOf(asking func() (Asking, error), tallyOf func(month string) (store.Tally, error), days []store.WaitingDay, mail func(plan.InForce) bool) (map[string]any, bool) {
	if len(days) == 0 || isNil(b.Plan) {
		return nil, true
	}
	w := WaitingNow{Days: days, Now: b.Plan.Now(), Rooms: map[string]plan.Room{}}
	may, err := b.Plan.InForce()
	whole := !logged("waiting: the plan", err)
	if whole {
		if mail != nil {
			w.Mail = mail(may) && b.emailsLeft(1)
		}
		months := map[string]bool{}
		for _, day := range days {
			months[plan.Month(waitsFrom(day.Until))] = true
		}
		for month := range months {
			tally, err := tallyOf(month)
			if logged("waiting: the count of "+month, err) {
				whole = false
				continue
			}
			w.Rooms[month] = may.Room(plan.Messages, plan.Usage{Messages: tally.Accepted})
		}
	}
	a, err := asking()
	whole = !logged("waiting: whom to ask", err) && whole
	return a.Waits(w), whole
}

// WaitingRow is one day of those that wait for a form.
type WaitingRow struct {
	Came, Many, Until string
	Soon              string // how soon that day is, from a week before
}

// waitingRows are those days of a form, the newest first.
func (b *Base) waitingRows(days []store.WaitingDay) (rows []WaitingRow) {
	if isNil(b.Plan) {
		return nil
	}
	days = slices.Clone(days)
	slices.SortStableFunc(days, func(x, y store.WaitingDay) int { return y.Came.Compare(x.Came) })
	for _, day := range days {
		rows = append(rows, WaitingRow{Came: Day(day.Came), Many: Counted(day.Count, "message", "messages"),
			Until: Day(day.Until), Soon: inDays(daysLeft(b.Plan.Now(), day.Until))})
	}
	return rows
}
