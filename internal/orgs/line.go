package orgs

import (
	"slices"
	"time"
)

// line is who wants the one place of the work behind for what goes on long, the next first.
// It knows no organization and no database. A wish is its maker's, a list of emails or a run
// of a step, of one organization, and it is taken back for that one alone. The line is kept in
// memory alone: after a start the next look makes it anew.
type line struct {
	now    func() time.Time
	wishes []wish
}

type wish struct {
	by    wisher
	asked time.Time // when it last asked
}

type wisher struct {
	kind kind
	id   string // of the organization
}

type kind int

const (
	aList kind = iota
	aRun
)

// wishStands is how long one stays in the line who does not ask again: whoever looks for what
// is due does so within a minute, and one who went without a word never asks.
const wishStands = 2 * time.Minute

func (l *line) waiting() []wish {
	now := l.now()
	l.wishes = slices.DeleteFunc(l.wishes, func(w wish) bool { return now.Sub(w.asked) > wishStands })
	return l.wishes
}

// ask has by stand in the line: where it stood, or at the end.
func (l *line) ask(by wisher) {
	for i, w := range l.waiting() {
		if w.by == by {
			l.wishes[i].asked = l.now()
			return
		}
	}
	l.wishes = append(l.wishes, wish{by, l.now()})
}

// takeBack takes the wish of by out, and says whether it had one.
func (l *line) takeBack(by wisher) bool {
	before := len(l.wishes)
	l.wishes = slices.DeleteFunc(l.wishes, func(w wish) bool { return w.by == by })
	return len(l.wishes) < before
}

// turnOf says whether nobody of another organization is before this one. usual says who needs
// no turn just now: it keeps where it stands, and is stepped over.
func (l *line) turnOf(id string, usual func(string) bool) bool {
	for _, w := range l.waiting() {
		if w.by.id == id || !usual(w.by.id) {
			return w.by.id == id
		}
	}
	return true
}

// othersThan says whether somebody of another organization waits who needs a turn.
func (l *line) othersThan(id string, usual func(string) bool) bool {
	return slices.ContainsFunc(l.waiting(), func(w wish) bool { return w.by.id != id && !usual(w.by.id) })
}
