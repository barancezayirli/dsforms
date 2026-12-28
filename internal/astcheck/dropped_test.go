package astcheck

import (
	"strings"
	"testing"
)

// step is made by a helper that says whether anybody looks at what it returns.
type step struct {
	t    *testing.T
	seen []string
}

func (s *step) post(string) int {
	s.t.Helper()
	s.asks()
	return 0
}

func (s *step) asks() { s.t.Helper(); s.seen = append(s.seen, Dropped(s.t, 1)) }

func (s *step) press(name string) int { return s.post(name) }

func (s *step) lands(int) int { return s.press("lands") }

func plainly(n int) int { return n }

func (s *step) comes() int { return plainly(s.press("comes")) }

func (s *step) looksAtIt() { _ = s.press("it") + 1 }

// TestAnAnswerThatNobodyLooksAtIsSeen: in each way in which a test calls a step.
func TestAnAnswerThatNobodyLooksAtIsSeen(t *testing.T) {
	t.Parallel()
	all := func(do func()) { do() }
	for what, tc := range map[string]struct {
		do      func(s *step)
		dropped int
	}{
		"a statement by itself":        {func(s *step) { s.post("a") }, 1},
		"handed on, and dropped there": {func(s *step) { s.press("a") }, 1},
		"in a function without a name": {func(s *step) { all(func() { s.press("a") }) }, 1},
		"by a function without a name": {func(s *step) { press := func() int { return s.press("a") }; press() }, 1},
		"over several lines":           {func(s *step) { s.press(strings.Join([]string{"a", "b"}, "")) }, 1},
		"at the end":                   {func(s *step) { defer s.press("a") }, 1},
		"what another one was given":   {func(s *step) { s.lands(s.press("a")) }, 1}, // the outer one
		"through one that hands it on": {func(s *step) { plainly(s.press("a")) }, 1},
		"handed on through such a one": {func(s *step) { s.comes() }, 1},
		"looked at after such a one":   {func(s *step) { _ = s.comes() }, 0},
		"compared": {func(s *step) {
			if s.press("a") != 0 {
				t.Error("not 0")
			}
		}, 0},
		"kept":                            {func(s *step) { a := s.press("a"); _ = a }, 0},
		"any answer will do":              {func(s *step) { _ = s.press("a") }, 0},
		"looked at by whoever it is from": {func(s *step) { s.looksAtIt() }, 0},
	} {
		s := &step{t: t}
		tc.do(s)
		n := 0
		for _, at := range s.seen {
			if at != "" {
				n++
				if !strings.HasPrefix(at, "dropped_test.go:") {
					t.Errorf("%s is dropped at %q, want a line of this file", what, at)
				}
			}
		}
		if len(s.seen) == 0 || n != tc.dropped {
			t.Errorf("%s: of %d answers %d are dropped, want %d (%q)", what, len(s.seen), n, tc.dropped, s.seen)
		}
	}
}
