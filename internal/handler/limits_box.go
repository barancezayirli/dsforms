package handler

import (
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// The one box that says a limit of an organization of the hosted service, for the part
// "notice" of parts.html: which limit, what still works, and whom to ask for more. Every page
// has it from here. An install has no limit and none of this.

// Asking is somebody who meets a limit.
type Asking struct {
	More         // whom to ask, and for which organization
	Changes bool // may change the plan: an owner, who has the button
}

// Reached is the box of a limit that is full or over, and nil for one that is not.
func (a Asking) Reached(room plan.Room) map[string]any { panic("todo") }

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
