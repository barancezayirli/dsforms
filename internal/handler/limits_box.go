package handler

import (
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
}

// Asking is somebody who meets a limit.
type Asking struct {
	More         // whom to ask, and for which organization
	Changes bool // may change the plan: an owner, who has the button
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
// or no plan.
func (b *Base) noRoom(r *http.Request, limit plan.Limit) (map[string]any, error) {
	if isNil(b.Plan) {
		return nil, nil
	}
	room, err := b.Plan.Room(limit)
	if err != nil || !room.Full() {
		return nil, err
	}
	a, err := b.asking(r)
	if err != nil {
		return nil, err
	}
	return a.Reached(room), nil
}

// mostNamed is how many owners a box names, before it counts the rest.
const mostNamed = 3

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
func (a Asking) Whom() []Piece {
	if a.Changes || len(a.Owners) == 0 {
		return nil
	}
	words := named(a.Owners, " or ")
	if len(a.Owners) > mostNamed {
		words = append(named(a.Owners[:mostNamed], ", "), Piece{Text: " and " + sender.Count(len(a.Owners)-mostNamed) + " more"})
	}
	who := ", the owner,"
	if len(a.Owners) > 1 {
		who = ", an owner,"
	}
	return append(append([]Piece{{Text: "Ask "}}, words...), Piece{Text: who + " for more."})
}

// box is the one shape: a title, what still works, and whom to ask. Whoever may change the
// plan has the button; anybody else is told which owner to ask.
func (a Asking) box(icon, title, still string) map[string]any {
	contact := ""
	if a.Changes {
		contact = a.Contact
	}
	box := MoreBox(icon, title, still, contact)
	if link := a.Mail(); link != "" {
		box["Link"] = link
	}
	if words := a.Whom(); words != nil {
		if still != "" {
			box["Text"] = still + " "
		} else {
			box["Text"] = ""
		}
		box["Words"] = words
	}
	return box
}

// organization is its name, set apart from the sentence it stands in.
func (a Asking) organization() string { return Isolate(a.Organization) }

// Reached is the box of a limit that is full or over, and nil for one that is not.
func (a Asking) Reached(room plan.Room) map[string]any {
	if !room.Full() {
		return nil
	}
	used := sender.Count(room.Used) + " of " + sender.Count(room.Of)
	uses := "You use "
	if !a.Changes {
		uses = a.organization() + " uses "
	}
	switch room.Limit {
	case plan.Forms:
		still := ""
		if room.Used > 0 {
			still = "The forms you have keep working."
		}
		return a.box("tray", uses+used+" forms", still)
	case plan.Users:
		return a.box("users", uses+used+" users", "No place is free for another one. The people you have keep their place.")
	case plan.Messages:
		noun := " submissions this month"
		if room.Of == 1 {
			noun = " submission this month"
		}
		return a.box("envelope", used+noun, "New messages are kept for a month.")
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
	if held > 0 && days > 0 {
		why = a.organization() + " held " + counted(held, "message", "messages") + " in " + month.UTC().Format("January") +
			". Later ones are kept for " + counted(days, "day", "days") + ", but only their score is shown. " +
			`"Not spam" moves it to the inbox if a place is left this month. If not, it waits.`
	}
	return a.box("lock-key", "Text and sender are hidden", why)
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
	until := keptTo(r.Until)
	if r.In > 0 {
		took := "The oldest took the last place of " + month + "."
		if r.In > 1 {
			took = "The " + sender.Count(r.In) + " oldest took the last places of " + month + "."
		}
		others, waits := " The other is kept until ", " waits for room"
		if r.Waiting > 1 {
			others, waits = " The others are kept until ", " wait for room"
		}
		title := counted(r.In, "message", "messages") + " moved to the inbox, " + sender.Count(r.Waiting) + waits
		return a.box(clockIcon, title, took+others+until+".")
	}
	title, it, kept := "This message waits for room", "It is", "it is kept until "+until+" and moves"
	if r.Waiting > 1 {
		title, it, kept = counted(r.Waiting, "message", "messages")+" wait for room", "They are", "they are kept until "+until+" and move"
	}
	why := it + " not spam any more. "
	switch {
	case !r.Known:
		why += strings.ToUpper(kept[:1]) + kept[1:]
	case r.Of == 0:
		why += "But " + a.organization() + " has no messages in its plan, so " + kept
	default:
		why += "But " + a.organization() + " used its " + counted(r.Of, "message", "messages") + " of " + month + ", so " + kept
	}
	return a.box(clockIcon, title, why+" to the inbox when there is more room.")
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
	return "in " + counted(days, "day", "days")
}

// howMany is so many messages and sign-ups, in words.
func howMany(messages, signUps int) string {
	var said []string
	if messages > 0 {
		said = append(said, counted(messages, "message", "messages"))
	}
	if signUps > 0 {
		said = append(said, counted(signUps, "sign-up", "sign-ups"))
	}
	return strings.Join(said, " and ")
}

// verb is one for one, and several for more.
func verb(n int, one, several string) string {
	if n == 1 {
		return one
	}
	return several
}

// Waits is the box of what waits, or nil where nothing does.
func (a Asking) Waits(w WaitingNow) map[string]any {
	var messages, signUps int
	var first time.Time
	months := map[string]bool{}
	for _, day := range w.Days {
		if day.FormID != "" {
			messages += day.Count
		} else {
			signUps += day.Count
		}
		if first.IsZero() || day.Until.Before(first) {
			first = day.Until
		}
		months[plan.Month(waitsFrom(day.Until))] = true
	}
	all := messages + signUps
	if all == 0 {
		return nil
	}
	var said []string

	// Of each month in which one began to wait, the number that was used up, where it was.
	var used []string
	before := false
	for _, month := range slices.Sorted(maps.Keys(months)) {
		before = before || month < plan.Month(w.Now)
		room, read := w.Rooms[month]
		if !read || !room.Full() {
			continue
		}
		name, err := time.Parse("2006-01", month)
		if err != nil {
			continue
		}
		used = append(used, "its "+counted(room.Of, "message", "messages")+" of "+name.Format("January"))
	}
	if len(used) > 0 {
		said = append(said, a.organization()+" used "+strings.Join(used, " and ")+".")
	}

	// From a week before the first of them go: how many, and when. Those whose day has passed
	// and that are still there go with today's.
	last := max(daysLeft(w.Now, first), 0)
	when := inDays(last)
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
		n := goMessages + goSignUps
		said = append(said, howMany(goMessages, goSignUps)+" "+verb(n, "is", "are")+" deleted "+when+".")
	}

	email := ""
	if messages == 0 {
		if signUps == 1 {
			said = append(said, "The person got their place in line.")
		} else {
			said = append(said, "The "+sender.Count(signUps)+" people got their place in line.")
		}
		if w.Mail {
			email = ", and they get their email"
		}
		said = append(said, "You see them when there is more room"+email+".")
	} else {
		if w.Mail {
			email = ", and the " + verb(all, "email you missed is", "emails you missed are") + " sent"
		}
		said = append(said, verb(all, "It moves", "They move")+" to the inbox when there is more room"+email+".")
	}
	if when == "" {
		said = append(said, verb(all, "It is", "The first is")+" deleted on "+keptTo(first)+".")
	}
	if before {
		said = append(said, "A new month does not free the old ones.")
	}
	return a.box(clockIcon, howMany(messages, signUps)+" "+verb(all, "waits", "are waiting"), strings.Join(said, " "))
}

// Waiting is the box of what waits in days for whoever sent r, as each page has it, and
// whether all that it says could be read. tallyOf is what a month counted.
func (b *Base) Waiting(r *http.Request, tallyOf func(month string) (store.Tally, error), days []store.WaitingDay) (map[string]any, bool) {
	return b.waits(r, tallyOf, days, nil)
}

// waits is the box of days for whoever sent r, or nil where none wait, and whether all that
// it says could be read. tallyOf is what a month counted, of the organization's own file. mail says by the plan whether an email that was missed is sent.
func (b *Base) waits(r *http.Request, tallyOf func(month string) (store.Tally, error), days []store.WaitingDay, mail func(plan.InForce) bool) (map[string]any, bool) {
	if len(days) == 0 || isNil(b.Plan) {
		return nil, true
	}
	w := WaitingNow{Days: days, Now: b.Plan.Now(), Rooms: map[string]plan.Room{}}
	may, err := b.Plan.InForce()
	whole := !logged("waiting: the plan", err)
	if whole {
		if mail != nil {
			w.Mail = mail(may)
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
	a, err := b.asking(r)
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
		rows = append(rows, WaitingRow{Came: day.Came.UTC().Format("January 2"), Many: counted(day.Count, "message", "messages"),
			Until: keptTo(day.Until), Soon: inDays(daysLeft(b.Plan.Now(), day.Until))})
	}
	return rows
}
