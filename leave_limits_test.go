package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// What of leaving a waitlist and coming back is limited (T40 of phase 4, its review): how many
// confirmations one address gets in a day, and how many links of nobody one place may try.

// leavesAndIsBack takes somebody off a list by their link, and signs them up again.
func leavesAndIsBack(t *testing.T, r http.Handler, s *store.Store, n int, list, email string) {
	t.Helper()
	leavesByMail(t, "ACT-AC46", r, leaveLink(t, s, list, email))
	if a := writes(t, r, n, "/w/"+list, asJSON, "email="+email); a.status != http.StatusOK {
		t.Errorf("ACT-AC46 who comes back to %s is answered %d", list, a.status)
	}
	isOut(t, "ACT-AC46 who comes back", s, list, email, false)
}

// TestAnInstallConfirmsThreeListsThatSomebodyJoinsInADay: joining and coming back count alike, for the
// address and on whichever list, since a stranger can do both for somebody. The sign-up holds all the
// same, and what was left out does not come later.
func TestAnInstallConfirmsThreeListsThatSomebodyJoinsInADay(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		const lists, who = 8, "hannah@example.com"
		k := &thanks{}
		r, s := thanking(t, "", lists, k)
		joined, back := 0, 0
		joins := func(want int) {
			t.Helper()
			joined++
			list, email := fmt.Sprint("w", joined), []string{who, "Hannah@example.com"}[joined%2]
			if a := writes(t, r, joined, "/w/"+list, asJSON, "email="+email); a.status != http.StatusOK {
				t.Errorf("ACT-AC46 list %d is answered %d", joined, a.status)
			}
			isOut(t, "ACT-AC46 who joins", s, list, email, false)
			time.Sleep(time.Minute)
			k.went(t, fmt.Sprintf("ACT-AC46 list %d:", joined), map[string]int{who: want})
		}
		isBack := func(want int) {
			t.Helper()
			back++
			leavesAndIsBack(t, r, s, 20+back, "w1", "Hannah@example.com")
			time.Sleep(time.Minute)
			k.went(t, fmt.Sprintf("ACT-AC46 back for time %d:", back), map[string]int{who: want})
		}
		joins(1)
		joins(2)
		isBack(3)
		joins(3)
		isBack(3)
		joins(3)
		time.Sleep(24 * time.Hour)
		k.went(t, "ACT-AC46 a day later, what was left out:", map[string]int{who: 3})
		joins(4)
		isBack(5)
		joins(6)
		joins(6)
	})
}

// theThreeOf is which of the tries, each 61 minutes after the one before, send something, where
// three may be sent in any 24 hours: the first three, and then each as one of them is a day old.
var theThreeOf = []int{0, 1, 2, 24, 25, 26, 48, 49}

const triesOfTwoDays, betweenTries = 50, 61 * time.Minute

// TestThreeInAnyDayMeansTwentyFourHours, and not three at once and one more every eight hours.
func TestThreeInAnyDayMeansTwentyFourHours(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		const who = "hannah@example.com"
		k := &thanks{}
		r, s := thanking(t, "", 1, k)
		var went []int
		for n := range triesOfTwoDays {
			before := k.count(who)
			if n > 0 {
				leavesAndIsBack(t, r, s, 2+n, "w1", who)
			} else if a := writes(t, r, 1, "/w/w1", asJSON, "email="+who); a.status != http.StatusOK { // the first of the three
				t.Fatalf("the sign-up is answered %d", a.status)
			}
			time.Sleep(betweenTries)
			if k.count(who) > before {
				went = append(went, n)
			}
		}
		if !slices.Equal(went, theThreeOf) {
			t.Errorf("ACT-AC46 of %d times that somebody signs up or comes back, each 61 minutes after the one before, these are confirmed: %v, want %v", triesOfTwoDays, went, theThreeOf)
		}
	})
}

// TestTheServiceCountsTwentyFourHoursToo: three of one organization, and ten of all together.
func TestTheServiceCountsTwentyFourHoursToo(t *testing.T) { // ORG-AC30, E16
	t.Parallel()
	ten := func() (all []int) { // each as one of the ten is a day old
		for n := range triesOfTwoDays {
			if n%24 < 10 {
				all = append(all, n)
			}
		}
		return all
	}
	for what, tc := range map[string]struct {
		whose int // organizations in turn
		want  []int
	}{
		"of one organization": {1, theThreeOf},
		"of four together":    {4, ten()},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box, _ := goesOut(t, 1000)
			whose, j := h.four()[:tc.whose], &joining{hosted: h}
			var went []int
			for n := range triesOfTwoDays {
				before := welcomes(box, fern)
				thanked(t, fmt.Sprint("sign-up ", n+1), j.signsUp(whose[n%len(whose)], fern, chrome))
				h.settled()
				if welcomes(box, fern) > before {
					went = append(went, n)
				}
				h.later(betweenTries)
			}
			if !slices.Equal(went, tc.want) {
				t.Errorf("ORG-AC30 of %d sign-ups of one address, each 61 minutes after the one before, these are confirmed: %v, want %v", triesOfTwoDays, went, tc.want)
			}
		})
	}
}

// TestAConfirmationLeftOutForTheLimitIsLogged, without whose it is and without the key.
func TestAConfirmationLeftOutForTheLimitIsLogged(t *testing.T) { // ACT-AC46, ACT-R20
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	l := lettersAt(t, site, 0, &postbox.Box{})
	const who = "hannah@example.com"
	_ = l.signsUp(1, who, "Hannah")
	l.settled()
	link := leaveLink(t, l.s, "w1", who)
	for n := range 2 {
		leavesAndIsBack(t, l.r, l.s, 2+n, "w1", who)
		l.settled()
	}
	l.got("ACT-AC46 signed up, and back twice", who, 3)
	said.Reset()
	leavesAndIsBack(t, l.r, l.s, 9, "w1", who)
	l.settled()
	l.got("ACT-AC46 back once more", who, 3)
	keptOut(t, "a confirmation that is left out", said.String(), "confirmation", link)
	if strings.Contains(strings.ToLower(said.String()), who) {
		t.Errorf("ACT-AC46 the log has the address:\n%.2000s", said.String())
	}
}

// TestLinksOfNobodyUseUpNoSignUp, and what is sent uses up none of the links: each has a limit of
// its own on an install, as large as the other.
func TestLinksOfNobodyUseUpNoSignUp(t *testing.T) { // ACT-AC44, E40
	t.Parallel()
	const most = 5
	for first, tc := range map[string]struct{ linksFirst bool }{"links first": {true}, "sign-ups first": {false}} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				r, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = most, 1 })
				from := func(path, body string) int {
					return newVisitor(t, r).sendsFrom("203.0.113.9", path, chrome, urlencoded, strings.NewReader(body)).status
				}
				links := func() (all []int) {
					for n := range most + 1 {
						all = append(all, from(fmt.Sprintf("/w/w1/leave/nobody%d", n), oneClick))
					}
					return all
				}
				sent := func() (all []int) {
					for n := range most + 1 {
						all = append(all, from([]string{"/w/w1", "/f/f1"}[n%2], fmt.Sprintf("email=n%d@example.com&message=hello", n)))
					}
					return all
				}
				var ofLinks, ofSent []int
				if tc.linksFirst {
					ofLinks = links()
					ofSent = sent()
				} else {
					ofSent = sent()
					ofLinks = links()
				}
				for what, all := range map[string]struct {
					got  []int
					each int
				}{"links of nobody": {ofLinks, http.StatusNotFound}, "sign-ups and messages": {ofSent, http.StatusFound}} {
					if want := append(slices.Repeat([]int{all.each}, most), http.StatusTooManyRequests); !slices.Equal(all.got, want) {
						t.Errorf("ACT-AC44 %s from one address are answered %v, want %v", what, all.got, want)
					}
				}
			})
		})
	}
}
