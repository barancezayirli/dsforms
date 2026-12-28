package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// No page, header or cookie, and nothing that takes time, says whether an address has an
// account (ORG-AC34, ORG-D12); and nothing is said that was not done, whatever can't be read.
// Time is compared by what makes it: what is asked of the database, of the mail server and of
// the function that keeps passwords.

// The addresses that are compared are of one length: with an account, never verified, without.
const (
	known      = "ada@people.example"
	unverified = "wen@people.example"
	unknown    = "nob@people.example"
)

var threeKinds = []string{known, unverified, unknown}

// told is an answer with X in the place of an address, and of each cookie what anybody can
// see of it without its secret: its name, how long it is and what it is kept for.
func told(a answer, email string) answer {
	put := func(text string) string {
		return strings.ReplaceAll(strings.ReplaceAll(text, url.QueryEscape(email), "X"), email, "X")
	}
	a.path, a.to, a.body, a.words = put(a.path), put(a.to), put(a.body), put(a.words)
	a.header = a.header.Clone()
	a.header.Del("Set-Cookie")
	for _, c := range a.cookies {
		a.header.Add("Set-Cookie", fmt.Sprintf("%s, %d letters, path %q, for %d seconds, http only %v, secure %v, same site %v", c.Name, len(c.Value), c.Path, c.MaxAge, c.HttpOnly, c.Secure, c.SameSite))
	}
	return a
}

// asksOfAnAddress is all that somebody can ask who only knows an address. Each gives every
// answer on its way.
var asksOfAnAddress = map[string]func(h *hosted, email string) []answer{
	"signing up": func(h *hosted, email string) []answer {
		v := h.browser()
		first := v.press(must(h.t, v.get("/signup"), http.StatusOK), "Create account", typing{"Email": email, "Password": theirs, terms: "on"})
		return []answer{first, v.lands(first)}
	},
	"signing up, and once more": func(h *hosted, email string) []answer {
		v := h.browser()
		page := v.signsUp(email, theirs)
		h.settled()
		again := v.press(page, "Send it again", nil)
		return []answer{page, again, v.lands(again)}
	},
	"a new password": func(h *hosted, email string) []answer {
		v := h.browser()
		first := v.press(must(h.t, v.get("/forgot"), http.StatusOK), "Send the link", typing{"Email": email})
		return []answer{first, v.lands(first)}
	},
	"signing in": func(h *hosted, email string) []answer {
		v := h.browser()
		first := v.signsIn(email, "a passphrase that is nobody's")
		return []answer{first, v.lands(first)}
	},
	"signing up, and signing in with that password": func(h *hosted, email string) []answer {
		v := h.browser()
		up := v.signsUp(email, theirs)
		first := v.signsIn(email, theirs)
		return []answer{up, first, v.lands(first)}
	},
	"signing up, and signing in with that password in another browser": func(h *hosted, email string) []answer {
		up := h.browser().signsUp(email, theirs)
		v := h.browser()
		first := v.signsIn(email, theirs)
		return []answer{up, first, v.lands(first)}
	},
	"another email": func(h *hosted, email string) []answer {
		v := h.as(h.mia, h.box)
		first := v.press(must(h.t, v.get(v.root+"/admin/account"), http.StatusOK), "Change email", typing{"Email": email, "Current password": theirPassphrase})
		return []answer{first, v.lands(first)}
	},
}

// alike asks for each kind of address, and fails when an answer says which it is.
func alike(t *testing.T, item string, h *hosted, ask func(h *hosted, email string) []answer) {
	t.Helper()
	alikeAre(t, item, h, threeKinds, ask)
}

// alikeAre is alike for other addresses of one length, the last of them without an account.
func alikeAre(t *testing.T, item string, h *hosted, kinds []string, ask func(h *hosted, email string) []answer) {
	t.Helper()
	unknown := kinds[len(kinds)-1]
	all := map[string][]answer{}
	for _, email := range kinds {
		for _, a := range ask(h, email) {
			all[email] = append(all[email], told(a, email))
		}
	}
	for _, email := range kinds[:len(kinds)-1] {
		if len(all[email]) != len(all[unknown]) {
			t.Fatalf("%s: %s gets %d answers, an address without an account %d", item, email, len(all[email]), len(all[unknown]))
		}
		for n, a := range all[email] {
			if is := sameAnswer(a, all[unknown][n]); is != "" {
				t.Errorf("%s: answer %d says that %s has an account: %s", item, n+1, email, is)
			}
		}
	}
}

func TestNobodyIsToldWhoHasAnAccount(t *testing.T) { // ORG-AC34, ORG-AC4, ORG-AC5, ORG-D12
	t.Parallel()
	for what, ask := range asksOfAnAddress {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			t.Run("all is well", func(t *testing.T) {
				h, box := withMail(t)
				h.waiting(box, unverified, hers)
				h.later(2 * time.Minute)
				alike(t, "ORG-AC34", h, ask)
			})
			if what == "signing up, and once more" {
				return // that waits for the first email, and begins with something that is read
			}
			t.Run("the mail server is slow", func(t *testing.T) {
				if strings.HasPrefix(what, "signing up, and signing in") {
					return // TestSigningInBeforeTheLinkWasOpened has these: each page to wait on takes its five seconds here
				}
				var slow atomic.Bool
				h, box := withMail(t, &postbox.Box{Answer: func(postbox.Mail) string {
					if slow.Load() {
						return "hold"
					}
					return ""
				}})
				h.waiting(box, unverified, hers)
				h.later(2 * time.Minute)
				slow.Store(true)
				got := map[string]chan []answer{}
				for _, email := range threeKinds { // at once, as each waits a while for the server
					one := make(chan []answer, 1)
					got[email] = one
					go func() { one <- ask(h, email) }()
				}
				alike(t, "ORG-AC34", h, func(_ *hosted, email string) []answer {
					return support.Within(t, answersSoon, got[email], "an answer, while the mail server says nothing")
				})
			})
			if what == "another email" {
				return // that begins with something that is read
			}
			t.Run("nothing can be read", func(t *testing.T) {
				h, box := withMail(t)
				h.waiting(box, unverified, hers)
				h.later(2 * time.Minute)
				h.settled()
				q := dbfail.Watch(t, h.main.DB())
				alike(t, "ORG-AC34", h, func(h *hosted, email string) (all []answer) {
					q.During(func(int) bool { return true }, func() { all = ask(h, email); h.settled() })
					return all
				})
			})
		})
	}
}

// TestANewPasswordIsAskedForWithoutAWrite: a link is made for some addresses alone, so
// whoever asks doesn't wait for it.
func TestANewPasswordIsAskedForWithoutAWrite(t *testing.T) { // ORG-AC4, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	f := must(t, h.browser().get("/forgot"), http.StatusOK).buttonOf("Send the link")
	letGo := dbfail.HoldTurn(t, filepath.Join(h.dir, "service.db"))
	for _, email := range []string{known, unknown} {
		v := h.browser()
		f.values.Set(f.fields["Email"], email)
		sent := soonAnswered(t, "whoever forgot a password, while another program writes", func() answer { return v.post("/forgot", f.values) })
		v.lands(sent).saysAll(t, "ORG-AC4", checkMail)
	}
	letGo()
	mailTo(t, box, known, 1)
}

// TestEveryAddressTakesTheSameWork, in the program as it is released: a password is kept or
// compared as often for one kind of address as for another.
func TestEveryAddressTakesTheSameWork(t *testing.T) { // ORG-AC34, ORG-AC5
	t.Parallel()
	p := newProgram(t, watchedBuild(t))
	work := filepath.Join(p.dir, "work.log")
	aFolderOfTwo(t, p.data())
	hash, err := bcrypt.GenerateFromPassword([]byte(theirPassphrase), 12) // as a release keeps it
	if err != nil {
		t.Fatal(err)
	}
	p.last = append(p.hosting(), "WATCH_BCRYPT="+work)
	db := openShared(t, p.data("service.db"))
	if _, err := db.Exec("UPDATE users SET password = ?", string(hash)); err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(p.start(t))
	if err != nil {
		t.Fatal(err)
	}
	browser := func(n int) *visitor {
		return newVisitor(t, from{fmt.Sprint("203.0.113.", n), httputil.NewSingleHostReverseProxy(at)})
	}
	// signs is a sign-up to its end: nothing is sent, and the page says so when it was tried.
	signs := func(v *visitor, email string) {
		v.signsUp(email, theirs)
		if err := support.Until("the sign-up of "+email+" to end", func() (bool, string, error) {
			a := v.lands(v.get("/verify"))
			return strings.Contains(a.reads(), "could not be sent"), a.reads(), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	signs(browser(1), unverified)
	made := bcryptWork(t, work)
	if !slices.Contains(made, "generate at 12") {
		t.Fatalf("a sign-up keeps its password with %q", made)
	}
	n := 1
	// Signing in with the password of a sign-up, in its browser and in another.
	after := map[string][]string{}
	for i, email := range []string{known, "fay@people.example"} {
		v := browser(200 + 2*i)
		signs(v, email)
		before := len(bcryptWork(t, work))
		_ = v.signsIn(email, theirs)
		_ = browser(201+2*i).signsIn(email, theirs)
		after[email] = bcryptWork(t, work)[before:]
	}
	if a := after[known]; !slices.Equal(a, after["fay@people.example"]) || len(a) == 0 {
		t.Errorf("ORG-AC34 signing in after a sign-up takes the work %q", after)
	}
	for what, does := range map[string]func(v *visitor, email string){
		"signing up": signs,
		"signing in": func(v *visitor, email string) { _ = v.signsIn(email, "a passphrase that is nobody's") },
		// The sign-in after it comes when the other has been answered.
		"a new password": func(v *visitor, email string) {
			v.asksForReset(email)
			_ = v.signsIn(unknown, "a passphrase that is nobody's")
		},
	} {
		took := map[string][]string{}
		for _, email := range threeKinds {
			if what == "signing up" && email == unknown {
				took[email] = made // the first of all was one
				continue
			}
			n++
			before := len(bcryptWork(t, work))
			does(browser(n), email)
			took[email] = bcryptWork(t, work)[before:]
		}
		for _, email := range threeKinds {
			if !slices.Equal(took[email], took[unknown]) || len(took[email]) == 0 {
				t.Errorf("ORG-AC34 %s takes the work %q for %s, and %q without an account", what, took[email], email, took[unknown])
			}
		}
	}
}

// TestSigningInBeforeTheLinkWasOpened: the browser that signed up is led to the page it waits
// on, and any other gets the words of a wrong password, whether or not an account was made.
func TestSigningInBeforeTheLinkWasOpened(t *testing.T) { // ORG-AC1, ORG-AC34
	t.Parallel()
	for _, email := range []string{unknown, known} {
		t.Run(email, func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			v, _ := h.waiting(box, email, theirs)
			for what, typed := range map[string][2]string{"its password": {email, theirs}, "another one": {email, hers}, "none": {email, ""},
				"capitals and blanks": {" " + strings.ToUpper(email) + " ", theirs}} {
				for _, root := range []string{"", rootOf(h.acme)} {
					h.later(time.Hour) // or it is one try too often
					v.root = root
					a := v.lands(v.signsIn(typed[0], typed[1]))
					a.saysAll(t, "ORG-AC34 with "+what, checkMail, "We sent a link to "+email+".")
					if a.path != "/verify" || a.buttonOf("Send it again") == nil {
						t.Errorf("ORG-AC34 with %s it leads to %s", what, a.path)
					}
					v.root = ""
					if reachesApp(v) {
						t.Fatalf("ORG-AC1 with %s somebody is in before the link was opened", what)
					}
				}
			}
			h.later(time.Hour)
			for who, one := range map[string]struct {
				v     *visitor
				email string
			}{"another browser": {h.browser(), email}, "the browser that signed up, with another email": {v, "eve@people.example"}} {
				first := one.v.signsIn(one.email, theirs)
				if first.path != "/admin/login" || first.to != "" || len(first.cookies) > 0 {
					t.Errorf("ORG-AC34 %s is led to %q, with %v", who, first.to, first.cookies)
				}
				a := one.v.lands(first)
				a.saysAll(t, "ORG-AC34 "+who, wrongOne, justSignedUp)
				a.saysNone(t, "ORG-AC34 "+who, checkMail)
			}
			// Whoever has the right password of an account that is verified is let in there as well.
			if email == known {
				h.later(time.Hour)
				if v.signsIn(known, theirPassphrase); !reachesApp(v) {
					t.Error("ORG-AC5 after a sign-up with her own address she does not get in with her password")
				}
			}
			h.later(24*time.Hour + time.Second)
			late, _ := h.waiting(box, email, theirs)
			h.later(24*time.Hour + time.Second)
			late.lands(late.signsIn(email, theirs)).saysAll(t, "ORG-AC34 a day later", wrongOne, justSignedUp)
		})
	}
}

// TestSigningInMakesNoOtherSignUpOnesOwn: a browser whose sign-up was followed by a newer one
// of that address is asked for the password by the link of that, whatever it tried in between.
func TestSigningInMakesNoOtherSignUpOnesOwn(t *testing.T) { // ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	older, _ := h.waiting(box, unknown, theirs)
	_, link := h.waiting(box, unknown, hers)
	for _, password := range []string{theirs, "a passphrase that is nobody's", ""} {
		older.lands(older.signsIn(unknown, password)).saysAll(t, "ORG-AC34", checkMail)
		page := must(t, older.get(link), http.StatusOK)
		if f := page.buttonOf("Confirm"); f == nil || f.fields["Password"] == "" {
			t.Fatalf("ORG-AC34 the link of a newer sign-up is not asking for its password: %.300s", page.reads())
		}
	}
}

// ---- trouble ----

// TestNothingIsPromisedThatWasNotDone: with any query of the main database refused, whoever
// signs up is told of an email that was sent, or of trouble.
func TestNothingIsPromisedThatWasNotDone(t *testing.T) { // ORG-AC7, ORG-AC34
	t.Parallel()
	h, box := withMail(t)
	form := must(t, h.browser().get("/signup"), http.StatusOK)
	kept := dbfail.Keep(t, h.main.DB())
	q := dbfail.Watch(t, h.main.DB())
	q.WithWhatIsLeft() // the email is written and sent beside the answer
	for _, email := range []string{unknown, known} {
		var v *visitor
		var first answer
		had := 0
		do := func() {
			h.later(4 * time.Hour) // or it is one address too often
			had, v = len(lettersTo(box, email)), h.browser()
			first = v.press(form, "Create account", typing{"Email": email, "Password": theirs, terms: "on"})
			h.settled()
		}
		check := func(when string) {
			q.Unwatched(func() {
				came := len(lettersTo(box, email)) - had
				if first.status < 500 {
					a := v.lands(first)
					if says := strings.Contains(a.reads(), checkMail); says != (came == 1) {
						t.Errorf("ORG-AC7 %s, %s: %d emails were sent, and the page says %.200q", email, when, came, a.reads())
					}
				}
				if strings.Contains(first.body, dbfail.Word) {
					t.Errorf("E15 %s, %s: the page says why", email, when)
				}
				if first.status >= 500 && came != 0 {
					t.Errorf("ORG-AC7 %s, %s: %d emails were sent for a sign-up that failed", email, when, came)
				}
				kept.Back()
			})
		}
		q.Each(t, do, check)
		do()
		if came := len(lettersTo(box, email)) - had; came != 1 {
			t.Errorf("ORG-AC7 with all well %d emails were sent", came)
		}
		check("with all well")
	}
}

// TestALinkIsNotCalledOldWhenItCouldNotBeRead: who is told so asks for another, and the one
// they have is good.
func TestALinkIsNotCalledOldWhenItCouldNotBeRead(t *testing.T) { // ORG-AC3, ORG-AC4, ORG-AC6, E15
	t.Parallel()
	for what, button := range buttonFor {
		t.Run(string(what), func(t *testing.T) {
			t.Parallel()
			h, box := withMail(t)
			_, link := h.aLink(box, what)
			// A browser that knows nothing, so that each try begins as the first did.
			page := must(t, h.browser().get(link), http.StatusOK)
			does := map[service.LinkFor]typing{service.VerifyEmail: {"Password": hers}, service.ChangeEmail: {"Password": theirPassphrase},
				service.ResetPassword: {"New password": hers, "The same password again": hers}}[what]
			h.settled()
			kept, secret := dbfail.Keep(t, h.main.DB()), secretOf(t, link)
			q := dbfail.Watch(t, h.main.DB())
			var a answer
			fair := func(when string) {
				if a.status < 500 && (strings.Contains(a.reads(), tooOld) || strings.Contains(a.to, "/login")) || strings.Contains(a.body, dbfail.Word) {
					t.Errorf("E15 %s: %d to %q, %.200q", when, a.status, a.to, a.reads())
				}
			}
			q.Each(t, func() { a = h.browser().get(link) }, fair)
			pressed := func() { a = h.browser().press(page, button, does); h.settled() }
			q.Each(t, pressed, func(when string) {
				fair(when)
				q.Unwatched(func() {
					if _, err := h.main.LookAtLink(secret, what); err == nil && a.status < 500 {
						t.Errorf("E15 %s: nothing was done, and the answer is %d to %q", when, a.status, a.to)
					}
					kept.Back()
				})
			})
			kept.Back()
			pressed()
			if _, err := h.main.LookAtLink(secret, what); !errors.Is(err, service.ErrNotFound) || a.status >= 400 {
				t.Errorf("E15 with all well the answer is %d, and the link: %v", a.status, err)
			}
		})
	}
}

// TestNoSecretIsInTheLog, neither when all is well nor when nothing can be read or sent.
func TestNoSecretIsInTheLog(t *testing.T) { // ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	var secrets []string
	said := ownprocess.Logged(func() {
		h, box := withMail(t)
		q := dbfail.Watch(t, h.main.DB())
		// The email last: with it ada is another address.
		for _, what := range []service.LinkFor{service.VerifyEmail, service.ResetPassword, service.ChangeEmail} {
			v, link := h.aLink(box, what)
			secrets = append(secrets, secretOf(t, link))
			page := must(t, v.get(link), http.StatusOK)
			does := typing{}
			if what == service.ResetPassword {
				does = typing{"New password": hers, "The same password again": hers}
			}
			h.settled()
			must(t, v.post(link, url.Values{"password": {strings.Repeat("a", 3<<20)}}), http.StatusRequestEntityTooLarge) // more than is read
			q.During(func(int) bool { return true }, func() {
				_ = v.get(link)
				_ = v.press(page, buttonFor[what], does)
				_ = h.browser().signsIn(known, theirPassphrase)
				_ = h.browser().asksForReset(known)
				h.settled()
			})
			if what == service.ResetPassword {
				continue // or ada has another password after it
			}
			v.uses(what, link)
			v.get(link)
		}
		h.settled()
	})
	if !strings.Contains(said, dbfail.Word) || strings.Count(said, "read form of") != 3 {
		t.Fatalf("the trouble is not in the log, so this reads another one: %.300q", said)
	}
	for _, secret := range append(secrets, hers, theirs, theirPassphrase, url.QueryEscape(hers), url.QueryEscape(theirPassphrase)) {
		if strings.Contains(said, secret) {
			t.Errorf("ORG-AC34 the log has %q in it", secret)
		}
	}
}

// ---- notices, and what an install has not ----

// TestANoticeOfTheServicesOwnPagesStaysThere: shown there once, and on no page of an
// organization that is open in the same browser; and the other way round.
func TestANoticeOfTheServicesOwnPagesStaysThere(t *testing.T) { // ORG-AC10
	t.Parallel()
	h, box := withMail(t)
	v := h.as(h.mia, h.box)
	page := v.signsUp("new@people.example", hers)
	mailTo(t, box, "new@people.example", 1)
	h.later(2 * time.Minute)
	const own = "Sent again."
	sent := v.press(page, "Send it again", nil) // its page is not looked at yet
	made := v.post(v.root+"/admin/forms/zz-box-f/submissions/bulk-delete", url.Values{"ids": {"zz-box-1"}})
	for _, a := range []answer{sent, made} {
		for _, c := range a.cookies {
			if c.Name == "formward_flash" && !strings.HasPrefix(c.Path, "/o/") {
				t.Errorf("ORG-AC10 a notice is kept for every page, at %q", c.Path)
			}
		}
	}
	h.settled()
	for _, path := range []string{"/signup", "/forgot"} {
		if a := must(t, v.get(path), http.StatusOK); deletedLine.MatchString(a.words) {
			t.Errorf("ORG-AC10 %s has a notice of the organization: %.300s", path, a.reads())
		}
	}
	first := must(t, v.get(v.root+"/admin/forms/zz-box-f"), http.StatusOK)
	first.saysNone(t, "ORG-AC10", own)
	if n := len(deletedLine.FindAllString(first.words, -1)); n != 1 {
		t.Errorf("ORG-AC10 the page of the organization has its notice %d times", n)
	}
	v.lands(v.get(sent.to)).saysAll(t, "ORG-AC10", own)
	v.lands(v.get("/verify")).saysNone(t, "ORG-AC10 once more", own)
	must(t, v.get(v.root+"/admin/forms"), http.StatusOK).saysNone(t, "ORG-AC10", own)
}
