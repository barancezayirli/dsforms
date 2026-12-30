package hosted

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/legal"
)

// What the service keeps of who accepted the terms (T65 of phase 6). Every request of the app asks, so an acceptance is read
// once. Whatever else was read is asked for again: that nobody accepted, and that it couldn't be read. What a start with
// a copy, or with an account that was made again, makes of it is in hosted_terms_test.go of the root.

// acceptances is a store that has these alone, by person and version, and counts how often it is asked.
type acceptances struct {
	Store
	mu    sync.Mutex
	has   map[[2]string]bool
	told  time.Time
	fails error
	asked int
}

func (s *acceptances) ToldOfTerms(userID, version string) (accepted bool, told time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	if s.fails != nil {
		return false, time.Time{}, s.fails
	}
	if s.has[[2]string{userID, version}] {
		return true, time.Time{}, nil
	}
	return false, s.told, nil
}

func (s *acceptances) accept(userID, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.has[[2]string{userID, version}] = true
}

const (
	thisOne = "2027-01-15"
	aNewer  = "2027-02-15"
)

// afterTheDay is a service on which everybody was told of the terms long ago, and nobody has accepted them.
func afterTheDay() (*Accounts, *acceptances) {
	now := time.Date(2027, time.June, 1, 12, 0, 0, 0, time.UTC)
	s := &acceptances{has: map[[2]string]bool{}, told: now.AddDate(0, 0, -90)}
	return &Accounts{Store: s, Now: func() time.Time { return now }, Texts: theTermsOf(thisOne)}, s
}

func theTermsOf(version string) []legal.Page {
	from, _ := time.Parse(time.DateOnly, version)
	return []legal.Page{{Path: "/terms", Version: version, From: from}}
}

// isAsked fails unless somebody is asked now, or is not, without trouble.
func isAsked(t *testing.T, a *Accounts, when, who string, want bool) {
	t.Helper()
	if _, due, err := a.termsDue(who); due != want || err != nil {
		t.Errorf("LCH-R5 %s, %s is asked: %v, %v; want %v", when, who, due, err, want)
	}
}

func TestAnAcceptanceIsReadOnce(t *testing.T) { // LCH-R5
	t.Parallel()
	a, s := afterTheDay()
	s.accept("zz-ada", thisOne)
	for range 5 {
		isAsked(t, a, "having accepted", "zz-ada", false)
	}
	if s.asked != 1 {
		t.Errorf("for five requests the acceptance was read %d times, want once", s.asked)
	}
	isAsked(t, a, "of another person nothing is known, so", "zz-ben", true)
}

func TestAnAcceptanceIsOfOneVersion(t *testing.T) { // LCH-R5
	t.Parallel()
	a, s := afterTheDay()
	s.accept("zz-ada", thisOne)
	isAsked(t, a, "having accepted", "zz-ada", false)
	a.Texts = theTermsOf(aNewer)
	isAsked(t, a, "with a newer version", "zz-ada", true)
	s.accept("zz-ada", aNewer)
	isAsked(t, a, "having accepted that too", "zz-ada", false)
}

func TestThatNobodyAcceptedIsNotKept(t *testing.T) { // LCH-AC5
	t.Parallel()
	a, s := afterTheDay()
	isAsked(t, a, "at first", "zz-ada", true)
	s.accept("zz-ada", thisOne)
	isAsked(t, a, "right after accepting", "zz-ada", false)
}

func TestAFailedReadOfAnAcceptanceIsNotKept(t *testing.T) { // LCH-AC5
	t.Parallel()
	a, s := afterTheDay()
	s.accept("zz-ada", thisOne)
	s.fails = errors.New("the disk is away")
	for _, who := range []string{"zz-ada", "zz-ben"} {
		if _, due, err := a.termsDue(who); err == nil || due {
			t.Errorf("LCH-AC5 while nothing can be read %s is asked %v, with the error %v", who, due, err)
		}
	}
	s.fails = nil
	isAsked(t, a, "once it can be read, having accepted", "zz-ada", false)
	isAsked(t, a, "once it can be read, having accepted nothing", "zz-ben", true)
}

// TestManyAskAtTheSameMomentWhoAccepted, while one of them does: nobody gets the answer of another.
func TestManyAskAtTheSameMomentWhoAccepted(t *testing.T) { // LCH-R5
	t.Parallel()
	a, s := afterTheDay()
	s.accept("zz-ada", thisOne)
	begin, accepted := make(chan struct{}), make(chan struct{})
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			<-begin
			for range 50 {
				isAsked(t, a, "among many", "zz-ada", false)
				isAsked(t, a, "among many", "zz-ben", true)
				_, _, _ = a.termsDue("zz-cleo")
			}
			<-accepted
			isAsked(t, a, "once she accepted among many", "zz-cleo", false)
		})
	}
	all.Go(func() { <-begin; s.accept("zz-cleo", thisOne); close(accepted) })
	close(begin)
	all.Wait()
}
