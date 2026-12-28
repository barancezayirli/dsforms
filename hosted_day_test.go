package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
)

// Accounts over a day and more, by the clock of the service: what somebody may ask with an
// email of their choice leaves nothing that says whose it is, and while somebody asks or tries
// all the time, whoever the account belongs to gets in at any moment.

// story is every answer on a way, which has to read the same for every address.
type story struct {
	email string
	hide  []string // what is another in each: the secrets of links
	all   []answer
	when  []string
}

func (s *story) add(when string, answers ...answer) {
	for _, a := range answers {
		a = told(a, s.email)
		for n, secret := range s.hide {
			a.path, a.body, a.words = strings.ReplaceAll(a.path, secret, fmt.Sprint("secret", n)), strings.ReplaceAll(a.body, secret, fmt.Sprint("secret", n)), strings.ReplaceAll(a.words, secret, fmt.Sprint("secret", n))
		}
		s.all, s.when = append(s.all, a), append(s.when, when)
	}
}

// oneStory tells it of an address with an account and of one without, each in a service of its
// own, and fails at the first answer that is another.
func oneStory(t *testing.T, item string, tell func(h *hosted, box *postbox.Box, s *story)) {
	t.Helper()
	both := make([]*story, 2)
	for n, email := range []string{known, unknown} {
		h, box := withMail(t)
		both[n] = &story{email: email}
		tell(h, box, both[n])
	}
	with, without := both[0], both[1]
	for n := range min(len(with.all), len(without.all)) {
		if with.when[n] != without.when[n] {
			t.Fatalf("%s: with an account it goes on with %q, without with %q", item, with.when[n], without.when[n])
		}
		if is := sameAnswer(with.all[n], without.all[n]); is != "" {
			t.Fatalf("%s: %s says who has an account: %s\nwith:    %.300q\nwithout: %.300q", item, with.when[n], is, with.all[n].reads(), without.all[n].reads())
		}
	}
	if len(with.all) != len(without.all) || len(with.all) == 0 {
		t.Fatalf("%s: with an account there are %d answers, without %d", item, len(with.all), len(without.all))
	}
}

// TestWhatIsLeftAfterAskingIsTheSame: whoever has links of their own and then asks something
// with another address finds those links, the page to wait on and what may still be asked the
// same, whether or not that address has an account.
func TestWhatIsLeftAfterAskingIsTheSame(t *testing.T) { // ORG-AC34, ORG-AC6, ORG-D12
	t.Parallel()
	for what, ask := range asksOfAnAddress {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			oneStory(t, "ORG-AC34", func(h *hosted, box *postbox.Box, s *story) {
				v := h.as(h.mia, h.box) // whoever asks: her links are of the account that asks, too
				v.asksForEmail("mine@people.example", theirPassphrase)
				v.asksForReset(h.mia.Username)
				v.signsUp("mina@people.example", hers)
				links := []string{linkIn(h.t, mailTo(h.t, box, "mine@people.example", 1)), linkIn(h.t, mailTo(h.t, box, h.mia.Username, 1)), linkIn(h.t, mailTo(h.t, box, "mina@people.example", 1))}
				for _, link := range links {
					s.hide = append(s.hide, secretOf(h.t, link))
				}
				look := func(when string) {
					h.settled()
					for n, link := range links {
						s.add(fmt.Sprint(when, ", her link ", n+1), v.get(link))
					}
					s.add(when+", the page to wait on", v.get("/verify"))
					s.add(when+", her account", v.get(v.root+"/admin/account"))
				}
				for n := range 5 {
					when := fmt.Sprint("asked ", n+1, " times")
					if what == "signing up, and once more" && n == 1 {
						return // by then nothing can be pressed
					}
					s.add(when, ask(h, s.email)...)
					look(when)
				}
				h.later(31 * time.Minute)
				look("half an hour later")
				s.add("half an hour later, asked again", ask(h, s.email)...)
				look("half an hour later, asked again")
			})
		})
	}
}

// waitsOn looks at what the browser that signed up sees, and does what it may.
func (s *story) waitsOn(h *hosted, v *visitor, when string) {
	h.t.Helper()
	page := v.get("/verify")
	s.add(when+", the page to wait on", page, v.lands(page))
	// Whoever is told to look for an email has an account that is still to be verified.
	if page = v.lands(page); s.email == unknown && strings.Contains(page.reads(), checkMail) {
		if _, err := h.main.GetUserByUsername(unknown); err != nil {
			h.t.Errorf("ORG-AC1 %s the page says %q, and there is no account: %v", when, checkMail, err)
		}
	}
	if b := page.buttonOf("Send it again"); b != nil && !b.disabled {
		again := v.press(page, "Send it again", nil)
		h.settled()
		s.add(when+", sent again", again, v.lands(again))
	}
	in := v.signsIn(s.email, theirs)
	s.add(when+", signing in", in, v.lands(in))
	other := h.browser()
	in = other.signsIn(s.email, theirs)
	s.add(when+", signing in elsewhere", in, other.lands(in))
	h.settled()
}

// TestTheDayOfASignUpIsTheSame at each moment of it and after it, whatever is pressed.
func TestTheDayOfASignUpIsTheSame(t *testing.T) { // ORG-AC34, ORG-AC1, ORG-AC3
	t.Parallel()
	for what, moments := range map[string][]time.Duration{
		"looked at all day":    {0, time.Minute, 29 * time.Minute, 4 * time.Hour, 8 * time.Hour, 20 * time.Hour, 23 * time.Hour, 24*time.Hour - time.Second, 24*time.Hour + time.Second, 25 * time.Hour, 31 * time.Hour, 43 * time.Hour, 45 * time.Hour, 49 * time.Hour},
		"looked at late":       {23*time.Hour + 59*time.Minute, 24*time.Hour + time.Second, 47 * time.Hour, 48 * time.Hour},
		"looked at a day late": {24*time.Hour + time.Second, 25 * time.Hour},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			oneStory(t, "ORG-AC34", func(h *hosted, _ *postbox.Box, s *story) {
				v := h.browser()
				s.add("signing up", v.signsUp(s.email, theirs))
				h.settled()
				gone := time.Duration(0)
				for _, at := range moments {
					h.later(at - gone)
					gone = at
					if err := h.main.DropUnverified(); err != nil { // as the hourly round does
						h.t.Fatal(err)
					}
					s.waitsOn(h, v, fmt.Sprint("after ", at))
				}
			})
		})
	}
	t.Run("sent again when no more may be asked for", func(t *testing.T) {
		t.Parallel()
		oneStory(t, "ORG-AC34", func(h *hosted, _ *postbox.Box, s *story) {
			at := from{"198.51.100.7", h}
			v := newVisitor(h.t, at)
			s.add("signing up", v.signsUp(s.email, theirs))
			h.settled()
			h.later(23 * time.Hour)
			slowed(h.t, "one place", func(n int) answer {
				o := newVisitor(h.t, at)
				return o.press(must(h.t, o.get("/forgot"), http.StatusOK), "Send the link", typing{"Email": fmt.Sprint("eve", n, "@people.example")})
			})
			refused := v.press(v.lands(v.get("/verify")), "Send it again", nil)
			if refused.status != http.StatusTooManyRequests {
				h.t.Fatalf("the place may ask on: %d", refused.status)
			}
			s.add("refused", refused)
			h.settled()
			// The next look is after the end of the link there is: what was refused made no other.
			for _, later := range []time.Duration{61 * time.Minute, time.Hour, 21 * time.Hour} {
				h.later(later)
				if err := h.main.DropUnverified(); err != nil {
					h.t.Fatal(err)
				}
				s.waitsOn(h, v, fmt.Sprint(later, " after that"))
			}
		})
	})
}

// ---- a day in which somebody asks all the time ----

// allDay asks every ten minutes of a day, from another place and browser each time, and does
// what else there is to do at each.
func (h *hosted) allDay(ask func() answer, at func(minute int)) {
	h.t.Helper()
	for minute := 0; minute < 24*60; minute += 10 {
		if a := ask(); a.status != http.StatusOK && a.status != http.StatusFound && a.status != http.StatusTooManyRequests {
			h.t.Fatalf("after %d minutes it is answered %d", minute, a.status)
		}
		h.settled() // so that the emails arrive in their order
		if at != nil {
			at(minute)
		}
		h.later(10 * time.Minute)
	}
}

// posts sends the form of a page of the service from a browser of its own each time.
func (h *hosted) posts(path, button string, what typing) func() answer {
	h.t.Helper()
	to, form := h.browser().fills(must(h.t, h.browser().get(path), http.StatusOK), button, what)
	return func() answer { return h.browser().post(to, form) }
}

func newestTo(t *testing.T, box *postbox.Box, who string) (link string, n int) {
	t.Helper()
	all := lettersTo(box, who)
	if len(all) == 0 {
		t.Fatalf("%s has no email", who)
	}
	return linkIn(t, all[len(all)-1].Open(t)), len(all)
}

// TestSheGetsInWhileSomebodyAsksForHerAddressAllDay: the newest link has always half an hour
// left, or the ten minutes less that pass between two asks, and her mailbox gets three emails
// at once and then one more every half an hour.
func TestSheGetsInWhileSomebodyAsksForHerAddressAllDay(t *testing.T) { // ORG-AC7, ORG-AC4
	t.Parallel()
	h, box := withMail(t)
	chosen, used := 0, ""
	h.allDay(h.posts("/forgot", "Send the link", typing{"Email": known}), func(minute int) {
		link, _ := newestTo(t, box, known)
		if minute%180 != 90 { // else she comes by, whatever the other one has just asked for
			l, err := h.main.LookAtLink(secretOf(t, link), service.ResetPassword)
			if left := l.Until.Sub(h.now()); link != used && (err != nil || left < 20*time.Minute) {
				t.Fatalf("ORG-AC7 after %d minutes the newest link works for %v more: %v", minute, left, err)
			}
			return
		}
		v := h.browser()
		page := v.asksForReset(known)
		if page.status == http.StatusTooManyRequests {
			page.saysAll(t, "ORG-AC7", "Too many emails were asked for. If there is an account, the newest one still works.")
		}
		h.settled()
		link, _ = newestTo(t, box, known)
		used = link
		chosen++
		password := fmt.Sprint("her passphrase number ", chosen)
		v.resets(link, password).saysAll(t, fmt.Sprintf("ORG-AC7 after %d minutes, with the newest link,", minute), "Password saved")
		if v.signsIn(known, password); !reachesApp(v) {
			t.Fatalf("ORG-AC7 after %d minutes she does not get in", minute)
		}
	})
	if _, n := newestTo(t, box, known); chosen != 8 || n > 3+2*24 || n < 2*20 {
		t.Errorf("ORG-AC7 in a day she got %d emails, want one every half an hour, and three at once: 51 or fewer; she came by %d times", n, chosen)
	}
}

// TestADayOfSignUpsFillsNoMailbox: three emails at once, and then one more every four hours,
// for a sign-up and for a change of email, each for itself, and whoever has the address gets in
// at the end of it.
func TestADayOfSignUpsFillsNoMailbox(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	const atMost = 3 + 24/4
	for _, email := range []string{known, unknown} {
		t.Run("signing up with "+email, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			ask := h.posts("/signup", "Create account", typing{"Email": email, "Password": theirs, terms: "on"})
			h.allDay(ask, nil)
			if n := len(lettersTo(box, email)); n > atMost || n < atMost-2 {
				t.Errorf("ORG-AC7 in a day %s got %d emails, want %d", email, n, atMost)
			}
			ask()       // the day is over, and one more may be asked for
			h.settled() // its email is there before that of the new password
			v := h.browser()
			refused := v.signsUp(email, hers)
			if refused.status != http.StatusTooManyRequests {
				t.Fatalf("the address may be asked for on: %d", refused.status)
			}
			refused.saysAll(t, "ORG-AC7", "Too many emails were asked for. The newest one still works.")
			// A new password is another kind of email.
			v.asksForReset(email).saysAll(t, "ORG-AC7", checkMail)
			h.settled()
			link, _ := newestTo(t, box, email)
			v.resets(link, hers).saysAll(t, "ORG-AC7", "Password saved")
			if v.signsIn(email, hers); !reachesApp(v) || h.getsIn(email, theirs) {
				t.Error("ORG-AC7 whoever has the address does not get in, or somebody else does")
			}
		})
	}
	t.Run("a change of email", func(t *testing.T) {
		t.Parallel()
		h, box := withMail(t)
		v := newVisitor(t, h)
		h.allDay(func() answer {
			v = h.as(h.mia, h.box)
			page := must(t, v.get(v.root+"/admin/account"), http.StatusOK)
			return v.press(page, "Change email", typing{"Email": unknown, "Current password": theirPassphrase})
		}, nil)
		link, n := newestTo(t, box, unknown)
		if n > atMost || n < atMost-2 {
			t.Errorf("ORG-AC7 in a day %s got %d emails, want %d", unknown, n, atMost)
		}
		if a := v.get(link); a.buttonOf(buttonFor[service.ChangeEmail]) == nil {
			t.Errorf("ORG-AC7 the newest link does not work: %.200s", a.reads())
		}
		// Somebody who has the address signs up with it: that is another kind.
		h.waiting(box, unknown, hers)
	})
}

// ---- a day in which somebody tries passwords all the time ----

// signsOut presses the button of the app.
func (v *visitor) signsOut() {
	v.t.Helper()
	v.press(v.get(v.root+"/admin/forms"), "Sign out", nil)
	if reachesApp(v) {
		v.t.Fatal("whoever signed out is in")
	}
}

// TestSheGetsInWhileSomebodyTriesAllTheTime: the browser that signed in to an account rightly,
// or chose its password through an email, has a count of its own for that account.
func TestSheGetsInWhileSomebodyTriesAllTheTime(t *testing.T) { // ORG-AC7
	t.Parallel()
	for what, comes := range map[string]func(h *hosted, box *postbox.Box, v *visitor) (password string){
		"a browser that signed in": func(_ *hosted, _ *postbox.Box, v *visitor) string { return theirPassphrase },
		"a browser that chose the password": func(h *hosted, box *postbox.Box, v *visitor) string {
			v.asksForReset(known)
			v.resets(linkIn(h.t, mailTo(h.t, box, known, 1)), hers).saysAll(h.t, "ORG-AC4", "Password saved")
			return hers
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			office := from{"198.51.100.7", h}
			v := newVisitor(t, office)
			v.root = rootOf(h.acme)
			password := comes(h, box, v)
			if v.signsIn(known, password); !reachesApp(v) {
				t.Fatal("she is not in")
			}
			v.signsOut()
			tries := func() {
				t.Helper()
				slowed(t, "her email", func(int) answer { return h.browser().signsIn(known, theirs) })
				slowed(t, "her office", func(n int) answer {
					return newVisitor(t, office).signsIn(fmt.Sprint("eve", n, "@people.example"), theirs)
				})
			}
			for hour := 0; hour < 24; hour += 2 {
				tries()
				if v.signsIn(known, password); !reachesApp(v) {
					t.Fatalf("ORG-AC7 after %d hours of tries she does not get in", hour)
				}
				v.signsOut()
				h.later(2 * time.Hour)
			}
			h.later(28 * 24 * time.Hour)
			tries()
			if v.signsIn(known, password); !reachesApp(v) {
				t.Error("ORG-AC7 four weeks later she does not get in")
			}
			v.signsOut()

			// It is a count too, and of that one account.
			if a := v.signsIn(h.ben.Username, theirPassphrase); a.status != http.StatusTooManyRequests {
				t.Errorf("ORG-AC7 her browser tries on at another account: %d", a.status)
			}
			if after, _ := slowed(t, "her browser", func(int) answer { return v.signsIn(known, theirs) }); after > 5 {
				t.Errorf("ORG-AC7 her browser is slowed down after %d wrong ones, want 5", after)
			}
			if a := v.signsIn(known, password); a.status != http.StatusTooManyRequests {
				t.Errorf("ORG-AC7 slowed down, her browser is answered %d", a.status)
			}
			h.later(15 * time.Minute)
			if v.signsIn(known, password); !reachesApp(v) {
				t.Error("ORG-AC7 a quarter of an hour later she does not get in")
			}
		})
	}
}

// TestOneWrongTryDoesNotShutOutForLonger: when the wait is over the count begins at nothing.
func TestOneWrongTryDoesNotShutOutForLonger(t *testing.T) { // ORG-AC7
	t.Parallel()
	h := theService(t, nil)
	slowed(t, "her email", func(int) answer { return h.browser().signsIn(known, theirs) })
	for n := range 8 {
		h.later(15 * time.Minute)
		if a := h.browser().signsIn(known, theirs); a.status == http.StatusTooManyRequests {
			t.Fatalf("ORG-AC7 wait %d is not over in time", n+1)
		}
		if !h.getsIn(known, theirPassphrase) {
			t.Fatalf("ORG-AC7 one wrong password after wait %d shuts her out", n+1)
		}
	}
}

// TestThePageOfTheAccountWorksWhileSomebodyTries: the browser is hers, so others' tries say
// nothing of it.
func TestThePageOfTheAccountWorksWhileSomebodyTries(t *testing.T) { // ORG-AC5, ORG-AC6, ORG-AC7
	t.Parallel()
	h, box := withMail(t)
	v := h.browser()
	if v.signsIn(known, theirPassphrase); !reachesApp(v) {
		t.Fatal("she is not in")
	}
	v.root = rootOf(h.acme)
	slowed(t, "her email", func(int) answer { return h.browser().signsIn(known, theirs) })
	v.asksForEmail(hersNext, theirPassphrase).saysAll(t, "ORG-AC6", "Open the link we sent to "+hersNext+" to finish.")
	h.settled()
	if n := len(lettersTo(box, hersNext)); n != 1 {
		t.Errorf("ORG-AC6 the new address got %d emails, want 1", n)
	}
	page := must(t, v.get(v.root+"/admin/account"), http.StatusOK)
	v.lands(v.press(page, "Save password", typing{"Current password": theirPassphrase, "New password": hers, "The same password again": hers}))
	h.later(15 * time.Minute)
	if !h.getsIn(known, hers) {
		t.Error("ORG-AC5 while somebody tries passwords she can't change hers")
	}
}

// ---- the page after a post ----

// TestAnEmailThatIsRefusedIsToldAtOnce: the page to wait on says so without being opened again.
// It waits five seconds for the mail server, which is that of a clock that stands here: for as
// long as this server takes.
func TestAnEmailThatIsRefusedIsToldAtOnce(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	box := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { return "550 not today" }})
	onAHeldClock(t, func(t *testing.T) {
		h := withBox(t, site, box)
		alike(t, "ORG-AC34", h, func(h *hosted, email string) []answer {
			v := h.browser()
			page := v.signsUp(email, theirs)
			again := v.press(page, "Send it again", nil)
			all := []answer{page, v.lands(again)}
			for _, a := range all {
				a.saysAll(t, "ORG-AC7 "+email, "The email was not sent", "could not be sent")
				a.saysNone(t, "ORG-AC7 "+email, checkMail)
			}
			return all
		})
	})
}

// TestSavePasswordIsPressedTwice: the second time finds the link used, and says what the first
// did, to whoever typed the password that is the account's now.
func TestSavePasswordIsPressedTwice(t *testing.T) { // ORG-AC4, ORG-AC7
	t.Parallel()
	h, box := withMail(t)
	v, link := h.aLink(box, service.ResetPassword)
	page := must(t, v.get(link), http.StatusOK)
	sends := func(v *visitor, password string) answer {
		return v.press(page, "Save password", typing{"New password": password, "The same password again": password})
	}
	first, second := both(func() answer { return sends(v, hers) }, func() answer { return sends(v, hers) })
	for _, a := range []answer{first, second, sends(v, hers), sends(h.browser(), hers)} {
		if a.to != "/reset/done" {
			t.Errorf("ORG-AC4 pressed twice it answers %d to %q: %.200s", a.status, a.to, a.reads())
		}
	}
	v.lands(sends(v, hers)).saysAll(t, "ORG-AC4", "Password saved")
	if !h.getsIn(known, hers) {
		t.Error("ORG-AC4 the password does not sign in")
	}
	h.settled()
	before := h.people()
	sends(h.browser(), theirs).saysAll(t, "ORG-AC4 with another password", tooOld)
	if h.people() != before {
		t.Error("ORG-AC4 a used link changed the account")
	}
	// Whoever has a used link finds out no password with it: it is counted as at the sign-in.
	guesser := from{"198.51.100.7", h}
	after, _ := slowed(t, "a used link", func(int) answer { return sends(newVisitor(t, guesser), theirs) })
	if after != 5 {
		t.Errorf("ORG-AC7 at a used link one place is slowed down after %d, want 5", after)
	}
	if a := newVisitor(t, guesser).signsIn(known, hers); a.status != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 after them the place signs in: %d", a.status)
	}
	h.later(time.Hour + time.Second)
	sends(h.browser(), hers).saysAll(t, "ORG-AC4 an hour later", tooOld)
}
