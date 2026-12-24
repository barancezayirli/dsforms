package handler

import (
	"log"
	"net/http"
	"net/url"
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

// box is the one shape: a title, what still works, and whom to ask. Whoever may change the
// plan has the button, an email about their organization; anybody else is told which owner
// to ask.
func (a Asking) box(icon, title, still string) map[string]any {
	if a.Changes {
		box := MoreBox(icon, title, still, a.Contact)
		if a.Contact != "" && a.Organization != "" {
			// QueryEscape writes a space as "+", which an email reads as itself.
			box["Link"] = "mailto:" + a.Contact + "?subject=" + strings.ReplaceAll(url.QueryEscape(a.Organization), "+", "%20")
		}
		return box
	}
	box := MoreBox(icon, title, still, "")
	if len(a.Owners) == 0 {
		return box
	}
	words := named(a.Owners, " or ")
	if len(a.Owners) > mostNamed {
		words = append(named(a.Owners[:mostNamed], ", "), Piece{Text: " and " + sender.Count(len(a.Owners)-mostNamed) + " more"})
	}
	who := ", the owner,"
	if len(a.Owners) > 1 {
		who = ", an owner,"
	}
	ask := "Ask "
	if still != "" {
		ask = still + " Ask "
	}
	box["Text"], box["Words"] = ask, append(words, Piece{Text: who + " for more."})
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
		return a.box("users", uses+used+" users", "No place is free for another one. Nothing changes for you.")
	case plan.Messages:
		return a.box("envelope", used+" submissions this month", "New messages are kept for a month.")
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
	Until       time.Time // the day on which the first of those that wait is deleted
	Of          int       // the messages of a month, where Known
	Known       bool      // Of could be read
}

// Released is the box of what "Not spam" left to wait.
func (a Asking) Released(r Released) map[string]any {
	// One that begins to wait is kept into the next month (store.ReleaseHeld).
	month := r.Until.UTC().AddDate(0, 0, -r.Until.UTC().Day()).Format("January")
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

// Waits is the box of what waits, or nil where nothing does.
func (a Asking) Waits(w WaitingNow) map[string]any { panic("todo") }
