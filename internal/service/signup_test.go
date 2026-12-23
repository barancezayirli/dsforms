package service_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Accounts that wait for their email to be verified, and what a link in an email does (T7:
// ORG-R1 to R4). A link and what it does are one write, so what is said of it here holds
// for two tabs and for two programs.

const (
	day    = 24 * time.Hour
	hers   = "a passphrase of hers"
	theirs = "a passphrase of a stranger"
)

// waits signs somebody up who has not opened the link yet.
func (w *world) waits(email, password string, life time.Duration) (access.User, string) {
	w.t.Helper()
	u, link, err := w.SignUp(email, password, "2027-01", w.now.Add(life))
	w.must(err)
	if u.ID == "" || link == "" {
		w.t.Fatalf("%s signs up as %+v with the link %q", email, u, link)
	}
	return u, link
}

// tries says what somebody is told who signs in: "in", "waits", or "wrong".
func (w *world) tries(email, password string) string {
	w.t.Helper()
	switch _, err := w.CheckPassword(email, password); {
	case err == nil:
		return "in"
	case errors.Is(err, service.ErrNotVerified):
		return "waits"
	case errors.Is(err, access.ErrWrongPassword):
		return "wrong"
	default:
		w.t.Fatalf("%s signs in: %v", email, err)
		return ""
	}
}

// accounts are the emails of all there are.
func (w *world) accounts() (emails []string) {
	w.t.Helper()
	all, err := w.ListUsers()
	w.must(err)
	for _, u := range all {
		emails = append(emails, u.Username)
	}
	slices.Sort(emails)
	return emails
}

func TestAnAccountWaitsUntilItsEmailIsVerified(t *testing.T) { // ORG-AC1, ORG-AC2, ORG-R2
	t.Parallel()
	w := bare(t)
	made, link, err := w.SignUp(" Ada@X.example ", hers, "2027-04", noon.Add(day))
	w.must(err)
	same(t, "L3 the email is kept as", made.Username, "Ada@x.example")
	looked, err := w.LookAtLink(link, service.VerifyEmail)
	w.must(err)
	if looked.UserID != made.ID || looked.Email != made.Username || !looked.Until.Equal(noon.Add(day)) {
		t.Errorf("ORG-AC3 the link is %+v, want one for %s until a day later", looked, made.ID)
	}

	who, err := w.CheckPassword("ada@x.example", hers)
	is(t, "ORG-R2 the right password before the link was opened", err, service.ErrNotVerified)
	same(t, "ORG-R2 whom that password is of", who.ID, made.ID)
	if errors.Is(err, access.ErrWrongPassword) {
		t.Error("ORG-R2 the right password is told to be a wrong one")
	}
	same(t, "ORG-AC5 a wrong password before", w.tries("ada@x.example", theirs), "wrong")
	if session, err := w.CreateSession(who, time.Hour); err == nil {
		_, err := w.GetSession(session)
		t.Errorf("ORG-R2 whoever is not verified has a session (it is read with %v)", err)
	}

	w.now = noon.Add(time.Hour)
	verified, err := w.Verify(link)
	is(t, "ORG-AC1 the link", err, nil)
	same(t, "ORG-AC1 whose it is", verified.ID, made.ID)
	same(t, "ORG-AC1 the right password after", w.tries("ada@x.example", hers), "in")
	same(t, "ORG-AC1 a wrong password after", w.tries("ada@x.example", theirs), "wrong")
	if _, err := w.CreateSession(verified, time.Hour); err != nil {
		t.Errorf("ORG-AC1 who was just verified gets no session: %v", err)
	}
	terms, err := w.AcceptedTerms(made.ID)
	if err != nil || terms.Version != "2027-04" || !terms.At.Equal(noon) {
		t.Errorf("ORG-AC2 it accepted %+v, %v", terms, err)
	}
	_, err = w.Verify(link)
	is(t, "ORG-AC3 the link once more", err, service.ErrNotFound)
}

func TestWhatNoAccountIsMadeOfAtSignUp(t *testing.T) { // ORG-AC1, ORG-AC2
	t.Parallel()
	w := bare(t)
	for _, tc := range []struct {
		what, email, password, terms string
		want                         error
	}{
		{"a short password", "ada@x.example", "elevenchars", "2027-01", access.ErrPasswordTooShort},
		{"a long password", "ada@x.example", strings.Repeat("a", 73), "2027-01", access.ErrPasswordTooLong},
		{"no terms", "ada@x.example", hers, " \u00a0", service.ErrNoTerms},
		{"a domain of one word", "ada@boxworks", hers, "2027-01", service.ErrNotAnEmail}, // as auth.signup.2 is drawn
		{"a comma before the @", "ada,eve@x.example", hers, "2027-01", service.ErrNotAnEmail},
		{"brackets before the @", "ada<eve@x.example", hers, "2027-01", service.ErrNotAnEmail},
	} {
		_, link, err := w.SignUp(tc.email, tc.password, tc.terms, noon.Add(day))
		is(t, "ORG-AC2 "+tc.what, err, tc.want)
		same(t, "ORG-AC2 the link, with "+tc.what, link, "")
	}
	for _, email := range notOne {
		_, _, err := w.SignUp(email, hers, "2027-01", noon.Add(day))
		is(t, fmt.Sprintf("L3 %q signs up", email), err, service.ErrNotAnEmail)
	}
	if _, _, err := w.SignUp("ada@x.example", hers, "2027-01", time.Time{}); err == nil {
		t.Error("ORG-AC3 an account is made with a link that has no end")
	}
	same(t, "ORG-AC2 the accounts", len(w.accounts()), 0)
}

// TestTheNewestSignUpHolds: a stranger signs up with somebody's address, and then the real
// person does. What the stranger chose must not wait there for them to verify.
func TestTheNewestSignUpHolds(t *testing.T) { // ORG-AC1
	t.Parallel()
	for what, email := range map[string]string{"as it was typed": "ada@x.example", "in capitals": "ADA@X.Example", "with a name": "Ada <ada@x.example>"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			stranger, old := w.waits("ada@x.example", theirs, day)
			reset := w.link(stranger.ID, service.ResetPassword, time.Hour)
			w.now = noon.Add(time.Minute)
			ada, link, err := w.SignUp(email, hers, "2027-04", w.now.Add(day))
			w.must(err)
			same(t, "ORG-AC1 the accounts", len(w.accounts()), 1)
			same(t, "ORG-AC1 the stranger's password", w.tries("ada@x.example", theirs), "wrong")
			same(t, "ORG-AC1 her own", w.tries("ada@x.example", hers), "waits")
			_, err = w.Verify(old)
			is(t, "ORG-AC1 the stranger's link", err, service.ErrNotFound)
			_, err = w.SetPasswordByLink(reset, theirs+"!")
			is(t, "ORG-AC1 a link that was asked for the stranger's account", err, service.ErrNotFound)
			_, err = w.Verify(link)
			is(t, "ORG-AC1 her own link", err, nil)
			same(t, "ORG-AC1 signing in", []string{w.tries("ada@x.example", hers), w.tries("ada@x.example", theirs)}, []string{"in", "wrong"})
			terms, err := w.AcceptedTerms(ada.ID)
			if err != nil || terms.Version != "2027-04" || !terms.At.Equal(noon.Add(time.Minute)) {
				t.Errorf("ORG-AC2 she accepted %+v, %v; want what she saw herself", terms, err)
			}

			// From now on it is hers: another sign-up changes nothing.
			change := w.link(ada.ID, service.ChangeEmail, time.Hour)
			k := dbfail.Keep(t, w.DB())
			_, again, err := w.SignUp(email, theirs, "2027-05", w.now.Add(day))
			is(t, "ORG-AC34 a sign-up with an email that has an account", err, service.ErrEmailTaken)
			same(t, "ORG-AC34 its link", again, "")
			if changed := k.Changed(); changed != "" {
				t.Errorf("ORG-AC34 it changed\n%s", changed)
			}
			if _, err := w.LookAtLink(change, service.ChangeEmail); err != nil {
				t.Errorf("ORG-AC34 it ended a link of hers: %v", err)
			}
		})
	}
}

// TestAnAccountThatIsNeverVerifiedIsGone when no link of it works any more, whether or not
// somebody has cleaned up since.
func TestAnAccountThatIsNeverVerifiedIsGone(t *testing.T) { // ORG-AC1
	t.Parallel()
	w := bare(t)
	w.account("omar")
	eve, link := w.waits("eve@x.example", theirs, day)
	at := func(when time.Duration, want string) {
		t.Helper()
		w.now = noon.Add(when)
		same(t, fmt.Sprintf("ORG-AC1 after %s eve", when), w.tries("eve@x.example", theirs), want)
		w.must(w.DropUnverified())
		same(t, fmt.Sprintf("ORG-AC1 cleaned up after %s, eve", when), w.tries("eve@x.example", theirs), want)
	}
	at(day-time.Second, "waits")
	// Sent again, it lives as long as the new link does.
	link2 := w.link(eve.ID, service.VerifyEmail, day)
	_, err := w.Verify(link)
	is(t, "ORG-AC3 the older link, before its time is over", err, service.ErrNotFound)
	at(day, "waits")
	// A new password was asked for a moment before: that link works for its hour too.
	w.now = noon.Add(2*day - time.Minute)
	reset := w.link(eve.ID, service.ResetPassword, time.Hour)
	at(2*day+30*time.Minute, "waits")
	_, err = w.Verify(link2)
	is(t, "ORG-AC3 its link after its time", err, service.ErrNotFound)
	k := dbfail.Keep(t, w.DB())
	_, err = w.SetPasswordByLink(reset, hers)
	is(t, "ORG-AC4 a reset that was asked for in time", err, nil)
	same(t, "ORG-AC4 signing in after it", w.tries("eve@x.example", hers), "in")
	k.Back()

	w.now = noon.Add(2*day + time.Hour)
	same(t, "ORG-AC1 when the last link has ended", w.tries("eve@x.example", theirs), "wrong")
	_, err = w.GetUserByUsername("eve@x.example")
	is(t, "ORG-AC1 the account of an email that was never verified", err, service.ErrNotFound)
	w.must(w.DropUnverified())
	same(t, "ORG-AC1 the accounts, cleaned up", w.accounts(), []string{"omar@x.example"})
	var left int
	w.must(w.DB().QueryRow("SELECT (SELECT count(*) FROM email_links) + (SELECT count(*) FROM terms_accepted WHERE user_id = ?)", eve.ID).Scan(&left))
	same(t, "ORG-AC1 what is left of it", left, 0)
	w.waits("eve@x.example", hers, day)
	same(t, "ORG-AC1 the email signs up again", w.tries("eve@x.example", hers), "waits")
}

// TestASignUpThatWaitsKeepsNobodyOut: only whoever reads the mail of an address has it.
func TestASignUpThatWaitsKeepsNobodyOut(t *testing.T) { // ORG-AC1, ORG-AC6
	t.Parallel()
	for what, comes := range map[string]func(w *world) error{
		"by an invite that was sent there": func(w *world) error {
			return second(w.CreateAccount("new@x.example", passphrase, "2027-01"))
		},
		"by a change of email": func(w *world) error {
			raw, err := w.CreateLink(service.Link{UserID: w.account("ada").ID, For: service.ChangeEmail, Email: "new@x.example", Until: w.now.Add(day)})
			w.must(err)
			return third(w.SetEmailByLink(raw))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			_, link := w.waits("new@x.example", theirs, day)
			is(t, "ORG-AC1 whoever has the address comes", comes(w), nil)
			same(t, "ORG-AC1 the accounts", w.accounts(), []string{"new@x.example"})
			same(t, "ORG-AC1 signing in", []string{w.tries("new@x.example", passphrase), w.tries("new@x.example", theirs)}, []string{"in", "wrong"})
			_, err := w.Verify(link)
			is(t, "ORG-AC1 the link of the sign-up that waited", err, service.ErrNotFound)
		})
	}
}

func TestANewPasswordByALink(t *testing.T) { // ORG-AC4, ORG-D16
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	token := w.token(id, ada)
	_, app := w.app(id, ada)
	var sessions []string
	for _, who := range []access.User{ada, ada, omar} {
		s, err := w.CreateSession(who, time.Hour)
		w.must(err)
		sessions = append(sessions, s)
	}
	open := func() (n []bool) {
		for _, s := range sessions {
			_, err := w.GetSession(s)
			n = append(n, err == nil)
		}
		return n
	}
	verify, change := w.link(ada.ID, service.VerifyEmail, time.Hour), w.link(ada.ID, service.ChangeEmail, time.Hour)
	his := w.link(omar.ID, service.ChangeEmail, time.Hour)
	reset := w.link(ada.ID, service.ResetPassword, time.Hour)

	k := dbfail.Keep(t, w.DB())
	for password, want := range map[string]error{"": access.ErrPasswordTooShort, "elevenchars": access.ErrPasswordTooShort, strings.Repeat("a", 73): access.ErrPasswordTooLong} {
		_, err := w.SetPasswordByLink(reset, password)
		is(t, fmt.Sprintf("ORG-AC4 a new password of %d letters", len(password)), err, want)
	}
	if changed := k.Changed(); changed != "" {
		t.Errorf("ORG-AC4 a password that was refused changed\n%s", changed)
	}

	u, err := w.SetPasswordByLink(reset, "twelve chars")
	is(t, "ORG-AC4 a new password", err, nil)
	same(t, "ORG-AC4 whose it is", u.ID, ada.ID)
	same(t, "ORG-AC4 signing in", []string{w.tries("ada@x.example", "twelve chars"), w.tries("ada@x.example", passphrase)}, []string{"in", "wrong"})
	same(t, "ORG-AC4 both of her sessions, and his", open(), []bool{false, false, true})
	for what, raw := range map[service.LinkFor]string{service.VerifyEmail: verify, service.ChangeEmail: change, service.ResetPassword: reset} {
		_, err := w.LookAtLink(raw, what)
		is(t, "ORG-AC4 her link to "+string(what), err, service.ErrNotFound)
	}
	_, err = w.LookAtLink(his, service.ChangeEmail)
	is(t, "ORG-AC4 his link", err, nil)
	for what, raw := range map[string]string{"her token": token, "her app": app.Access} {
		if at, ok := w.lives(raw); !ok || at != id {
			t.Errorf("ORG-D16 %s ended with the password", what)
		}
	}
	if _, err := w.CreateSession(u, time.Hour); err != nil {
		t.Errorf("ORG-AC4 with the account it gives nobody signs in: %v", err)
	}
	if _, err := w.CreateSession(ada, time.Hour); err == nil {
		t.Error("ORG-AC4 whoever typed the old password a moment before gets a session")
	}
}

func TestANewPasswordByALinkVerifiesToo(t *testing.T) { // ORG-AC4
	t.Parallel()
	w := bare(t)
	ada, link := w.waits("ada@x.example", theirs, day)
	_, err := w.SetPasswordByLink(w.link(ada.ID, service.ResetPassword, time.Hour), hers)
	is(t, "ORG-AC4 a new password for who is not verified", err, nil)
	same(t, "ORG-AC4 signing in", []string{w.tries("ada@x.example", hers), w.tries("ada@x.example", theirs)}, []string{"in", "wrong"})
	_, err = w.Verify(link)
	is(t, "ORG-AC4 the link of the sign-up", err, service.ErrNotFound)
	w.now = noon.Add(3 * day)
	w.must(w.DropUnverified())
	same(t, "ORG-AC4 days later", w.tries("ada@x.example", hers), "in")
}

func TestANewEmailCountsAfterItsLink(t *testing.T) { // ORG-AC6
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	asks := func(email string) string {
		t.Helper()
		raw, err := w.CreateLink(service.Link{UserID: ada.ID, For: service.ChangeEmail, Email: email, Until: w.now.Add(day)})
		w.must(err)
		return raw
	}
	older, raw := asks("ada@first.example"), asks("ada@New.example")
	same(t, "ORG-AC6 before the link is opened", []string{w.tries("ada@x.example", passphrase), w.tries("ada@new.example", passphrase)}, []string{"in", "wrong"})
	_, _, err := w.SetEmailByLink(older)
	is(t, "ORG-AC3 the link to the address before", err, service.ErrNotFound)

	w.now = noon.Add(day - time.Second)
	reset, his := w.link(ada.ID, service.ResetPassword, time.Hour), w.link(omar.ID, service.ResetPassword, time.Hour)
	u, before, err := w.SetEmailByLink(raw)
	if err != nil || u.ID != ada.ID || u.Username != "ada@new.example" || before != "ada@x.example" {
		t.Errorf("ORG-AC6 the link gives %+v, before %q, %v", u, before, err)
	}
	same(t, "ORG-AC6 after it", []string{w.tries("ada@x.example", passphrase), w.tries("ada@new.example", passphrase)}, []string{"wrong", "in"})
	_, err = w.LookAtLink(reset, service.ResetPassword)
	is(t, "ORG-AC6 a link that was sent to the old address", err, service.ErrNotFound)
	_, err = w.LookAtLink(his, service.ResetPassword)
	is(t, "ORG-AC6 somebody else's", err, nil)
	same(t, "ORG-AC6 her organization", w.people(id), "ada=owner")

	// The address she left is free, and leads to nothing of hers.
	_, link := w.waits("ada@x.example", theirs, day)
	_, err = w.Verify(link)
	is(t, "ORG-AC6 somebody else signs up with the address from before", err, nil)
	same(t, "ORG-AC6 the people", w.people(id), "ada=owner")

	// Her own address in other letters is no address of somebody else.
	u, _, err = w.SetEmailByLink(asks("ADA@new.example"))
	is(t, "ORG-AC6 the same address in capitals", err, nil)
	same(t, "ORG-AC6 the same address in capitals", u.Username, "ADA@new.example")
}

// TestANewEmailThatSomebodyHasByNow, also in other letters: nobody's account is touched.
func TestANewEmailThatSomebodyHasByNow(t *testing.T) { // ORG-AC6
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	raw, err := w.CreateLink(service.Link{UserID: ada.ID, For: service.ChangeEmail, Email: "new@x.example", Until: noon.Add(day)})
	w.must(err)
	_, link := w.waits("NEW@x.example", hers, day)
	_, err = w.Verify(link)
	w.must(err)
	before := w.accounts()
	u, _, err := w.SetEmailByLink(raw)
	is(t, "ORG-AC6 the address has an account by now", err, service.ErrEmailTaken)
	same(t, "ORG-AC6 the account it gives", u, access.User{})
	same(t, "ORG-AC6 the accounts", w.accounts(), before)
	same(t, "ORG-AC6 signing in", []string{w.tries("ada@x.example", passphrase), w.tries("new@x.example", hers), w.tries("new@x.example", passphrase)}, []string{"in", "in", "wrong"})
}

// ---- at the same moment ----

func TestOneEmailSignsUpAndWaitsTwiceAtTheSameMoment(t *testing.T) { // ORG-AC1
	t.Parallel()
	w := bare(t)
	var links [3]string
	signs := func(n int, email string) func(m *service.Main) error {
		return func(m *service.Main) (err error) {
			_, links[n], err = m.SignUp(email, fmt.Sprint("passphrase number ", n), "2027-01", noon.Add(day))
			return err
		}
	}
	for n, err := range w.atOnce(signs(0, "ada@x.example"), signs(1, "Ada@x.example"), signs(2, "ADA@X.EXAMPLE")) {
		is(t, fmt.Sprint("ORG-AC1 sign-up ", n), err, nil)
	}
	same(t, "ORG-AC1 the accounts", len(w.accounts()), 1)
	newest := -1
	for n, link := range links {
		if _, err := w.LookAtLink(link, service.VerifyEmail); err == nil {
			if newest >= 0 {
				t.Errorf("ORG-AC1 the links of %d and of %d both work", newest, n)
			}
			newest = n
		}
	}
	for n := range links {
		want := "wrong"
		if n == newest {
			want = "waits"
		}
		same(t, fmt.Sprint("ORG-AC1 the password of sign-up ", n, ", where the newest is ", newest), w.tries("ada@x.example", fmt.Sprint("passphrase number ", n)), want)
	}
}

// TestAStrangerSignsUpAsTheLinkIsUsed: whichever comes first, the password that was chosen
// with the link is the one that signs in.
func TestAStrangerSignsUpAsTheLinkIsUsed(t *testing.T) { // ORG-AC1
	t.Parallel()
	for what, uses := range map[string]func(m *service.Main, link, reset string) error{
		"to verify":        func(m *service.Main, link, _ string) error { return second(m.Verify(link)) },
		"for a new secret": func(m *service.Main, _, reset string) error { return second(m.SetPasswordByLink(reset, hers)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			ada, link := w.waits("ada@x.example", hers, day)
			reset := w.link(ada.ID, service.ResetPassword, time.Hour)
			got := w.atOnce(func(m *service.Main) error { return uses(m, link, reset) },
				func(m *service.Main) error { return third(m.SignUp("ada@x.example", theirs, "2027-01", noon.Add(day))) })
			state := []string{w.tries("ada@x.example", hers), w.tries("ada@x.example", theirs)}
			switch {
			case got[0] == nil && errors.Is(got[1], service.ErrEmailTaken):
				same(t, "ORG-AC1 she was first", state, []string{"in", "wrong"})
			case errors.Is(got[0], service.ErrNotFound) && got[1] == nil:
				same(t, "ORG-AC1 the stranger was first", state, []string{"wrong", "waits"})
			default:
				t.Errorf("ORG-AC1 she gets %v, and the stranger %v", got[0], got[1])
			}
		})
	}
}

func TestTwoTabsWithOneResetLink(t *testing.T) { // ORG-AC4
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	raw := w.link(ada.ID, service.ResetPassword, time.Hour)
	passwords := []string{"the passphrase of one tab", "the passphrase of the other"}
	var tabs []func(m *service.Main) error
	for _, one := range passwords {
		tabs = append(tabs, func(m *service.Main) error { return second(m.SetPasswordByLink(raw, one)) })
	}
	got := w.atOnce(tabs...)
	oneOf(t, "ORG-AC4 two tabs", got, service.ErrNotFound)
	for n, err := range got {
		want := "wrong"
		if err == nil {
			want = "in"
		}
		same(t, fmt.Sprintf("ORG-AC4 the password of the tab that was told %v", err), w.tries("ada@x.example", passwords[n]), want)
	}
}

func TestTwoPeopleTakeOneNewEmailAtTheSameMoment(t *testing.T) { // ORG-AC6
	t.Parallel()
	w := newWorld(t)
	var both []func(m *service.Main) error
	for _, who := range []access.User{w.account("ada"), w.account("omar")} {
		raw, err := w.CreateLink(service.Link{UserID: who.ID, For: service.ChangeEmail, Email: "new@x.example", Until: noon.Add(day)})
		w.must(err)
		both = append(both, func(m *service.Main) error { return third(m.SetEmailByLink(raw)) })
	}
	oneOf(t, "ORG-AC6 one address for two", w.atOnce(both...), service.ErrEmailTaken)
	all := w.accounts()
	if len(all) != 2 || !slices.Contains(all, "new@x.example") {
		t.Errorf("ORG-AC6 the accounts are %q", all)
	}
}
