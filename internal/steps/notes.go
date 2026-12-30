package steps

import "time"

// NotesTries is a Limits of a data file that keeps note that a step of a message is due, for a
// data file that nobody may open by then.
type NotesTries interface {
	// StepsDue notes that a run is to be tried again then.
	StepsDue(at time.Time)
	// Coming notes it before a step is made to wait, and keeps the note until over is called:
	// once that is stored, or is not.
	Coming(at time.Time) (over func())
	// Ran takes the note away where nothing waits any more.
	Ran()
}

// firstTry is how long after a step is made to wait the note says that something is to be done,
// in case nobody lived to do it.
const firstTry = time.Minute

// Coming has it noted, before a step is made to wait, where keeps is one that notes it. The
// caller defers over. It is the one way to say so: a message that is let in, and a tag.
func Coming(keeps any, now func() time.Time) (over func()) {
	if notes, is := keeps.(NotesTries); is {
		return notes.Coming(now().Add(firstTry))
	}
	return func() {}
}
