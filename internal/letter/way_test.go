package letter_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
)

// TestAnEmailToAWaitlistRunsItsOwnWay: the owner's words take their own direction, and our line at the foot reads from left to
// right with the waitlist's name in it.
func TestAnEmailToAWaitlistRunsItsOwnWay(t *testing.T) { // T10-S1, LCH-R17
	t.Parallel()
	const list, subject, body = "מאפייה 24!", "ברוכים הבאים", "כל טוב"
	of, l := letter.ForWaitlist(list, subject, body, letter.Person{Name: "Ada", Email: "ada@people.example"})
	l.Leave, l.Postal = "https://forms.example/leave", "רחוב הדוגמה 12"
	e := render(t, l)
	e.Subject = of
	e.RunsRight(t, "T10-S1", list, subject, body, l.Postal)
}
