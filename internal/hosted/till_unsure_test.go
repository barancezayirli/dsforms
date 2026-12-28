package hosted_test

import "testing"

// TestAnEmailAboutAMistakeThatMayHaveArrivedIsNotSentAgain, also after a restart.
func TestAnEmailAboutAMistakeThatMayHaveArrivedIsNotSentAgain(t *testing.T) { // PAY-AC3
	t.Parallel()
	s := newShop(t, 0)
	s.sets("small", "forms=abc")
	s.unheard()
	s.answers(func(string) error { return unsure{} })
	r := s.opens()
	r.catchesUp()
	r.catchesUp() // still there, so now it is told
	r.stops()
	s.answers(nil)
	r = s.opens()
	r.catchesUp()
	r.catchesUp()
	s.hasWritten("after one that may have arrived", 0)
}
