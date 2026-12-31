package service_test

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// mailboxes is one mailbox in each group, as people type it, with how that is kept: the
// address alone, with its domain in small letters.
var mailboxes = [][][2]string{
	{
		{"ada@x.example", "ada@x.example"},
		{" ada@x.example\t", "ada@x.example"},
		{"\uFEFFada@x.example\u00a0", "ada@x.example"}, // blanks that come with what is pasted
		{"ADA@X.example", "ADA@x.example"},
		{"Ada <ada@x.example>", "ada@x.example"},
		{"<ada@X.EXAMPLE>", "ada@x.example"},
		{"ada@x.example (Ada)", "ada@x.example"},
		{"ada@x.example.", "ada@x.example"},
		{`"ada"@x.example`, "ada@x.example"},
	},
	{
		{"jo@münchen.example", "jo@münchen.example"},
		{"jo@MÜNCHEN.example", "jo@münchen.example"},
		{"Jo <JO@MÜnchen.Example>", "JO@münchen.example"},
	},
	{
		{"иван@почта.example", "иван@почта.example"},
		{"иван@ПОЧТА.EXAMPLE", "иван@почта.example"},
	},
}

// notOne is what names no mailbox, or more than one, or one that no email reaches.
var notOne = []string{"", " ", "no address", "new", "new@", "@x.example", "new@x example", "new@x..example",
	"new@x.example, eve@x.example", "Ada <new@x.example> eve", "new@eve@x.example", "new@x.example\r\nBcc: eve@x.example",
	"new,eve@x.example", "new;eve@x.example", "new:eve@x.example", "new<eve@x.example", "new>eve@x.example", "new(eve@x.example", "new[eve@x.example",
	`new\eve@x.example`, "new\reve@x.example", "new\neve@x.example", "new@boxworks", // the last as auth.signup is drawn
	"n\u202eew@x.example", "n\u2066ew@x.example", "ne\u200bw@x.example", "new@x\u200ey.example", "n\u00adew@x.example", // turned, or not seen
	"new one@x.example", `"new one"@x.example`, "new\u00a0one@x.example", "new\x00one@x.example", "\"new\"@x.example\xff",
	// More bytes than a mail server takes: 64 before the "@", 254 in all.
	strings.Repeat("n", 65) + "@x.example", strings.Repeat("é", 33) + "@x.example", "new@" + strings.Repeat("x.", 122) + "example", strings.Repeat("n", 3500) + "@x.example"}

// longest are as long as an email can be.
var longest = []string{strings.Repeat("n", 64) + "@x.example", strings.Repeat("é", 32) + "@x.example", "new@" + strings.Repeat("x.", 121) + "example" + "e"}

// against is what the way at n is compared with: the first way with each, and each with the first.
func against(group [][2]string, n int) [][2]string {
	if n == 0 {
		return group
	}
	return group[:1]
}

func (w *world) signsUp(email string) (access.User, error) {
	return w.CreateAccount(email, passphrase, "2027-01")
}

func TestOneMailboxIsOneAccountHoweverItIsTyped(t *testing.T) { // ORG-AC2, L3
	t.Parallel()
	for _, group := range mailboxes {
		for n, first := range group {
			w := bare(t)
			made, err := w.signsUp(first[0])
			if err != nil || made.Username != first[1] {
				t.Errorf("L3 %q signs up as %q, %v; want %q", first[0], made.Username, err, first[1])
				continue
			}
			for _, again := range against(group, n) {
				_, err := w.signsUp(again[0])
				is(t, fmt.Sprintf("L3 %q signs up after %q", again[0], first[0]), err, service.ErrEmailTaken)
				if u, err := w.GetUserByUsername(again[0]); err != nil || u.ID != made.ID || u.Username != first[1] {
					t.Errorf("L3 %q finds %q, %v; want the account of %q", again[0], u.Username, err, first[0])
				}
				if u, err := w.CheckPassword(again[0], passphrase); err != nil || u.ID != made.ID || u.Username != first[1] {
					t.Errorf("L3 %q signs in as %q, %v; want the account of %q", again[0], u.Username, err, first[0])
				}
			}
			_, err = w.CheckPassword(first[0], "another passphrase")
			is(t, "L3 another password", err, access.ErrWrongPassword)
			people, err := w.ListUsers()
			w.must(err)
			same(t, "L3 the accounts", len(people), 1)
		}
	}
}

// TestAnInviteReachesTheMailboxHoweverItIsTyped, by the account of whoever has it.
func TestAnInviteReachesTheMailboxHoweverItIsTyped(t *testing.T) { // ORG-AC14, L3
	t.Parallel()
	for _, group := range mailboxes {
		for n, signedUp := range group {
			w := newWorld(t)
			owner := w.account("owner")
			id := w.organization("Boxworks", owner)
			who, err := w.signsUp(signedUp[0])
			w.must(err)
			invited := func(email string) (string, service.Invite, error) {
				return w.CreateInvite(service.Invite{Organization: id, Email: email, Role: service.Member, By: owner.ID, Until: noon.Add(time.Hour)})
			}
			var raw string
			for _, typed := range against(group, n) {
				var made service.Invite
				raw, made, err = invited(typed[0])
				w.must(err)
				same(t, fmt.Sprintf("L3 the answer to an invite for %q", typed[0]), made.Email, typed[1])
				same(t, "L3 those that wait", w.waiting(id), []string{typed[1]})
				looked, err := w.LookAtInvite(raw)
				w.must(err)
				same(t, "L3 the invite", looked, made)
				_, err = w.Join(raw, who.ID)
				is(t, fmt.Sprintf("L3 %q joins by an invite for %q", signedUp[0], typed[0]), err, nil)
				_, _, err = invited(typed[0])
				is(t, fmt.Sprintf("L3 the member %q is invited as %q", signedUp[0], typed[0]), err, service.ErrAlreadyMember)
				if err := w.RemoveMember(id, who.ID, who.ID); err != nil {
					t.Errorf("L3 %v", err)
				}
			}
		}
	}
}

func TestALinkGoesToTheMailbox(t *testing.T) { // ORG-AC29, L3
	t.Parallel()
	w := bare(t)
	ada := w.account("ada")
	for _, group := range mailboxes {
		for _, typed := range group {
			raw, err := w.CreateLink(service.Link{UserID: ada.ID, For: service.ChangeEmail, Email: typed[0], Until: noon.Add(time.Hour)})
			w.must(err)
			l, err := w.LookAtLink(raw, service.ChangeEmail)
			w.must(err)
			same(t, fmt.Sprintf("L3 a link for %q goes to", typed[0]), l.Email, typed[1])
			u, _, err := w.SetEmailByLink(raw)
			w.must(err)
			same(t, fmt.Sprintf("L3 with the link for %q the account is", typed[0]), u.Username, typed[1])
		}
	}
}

// TestWhatIsNoEmailIsRefused: nothing is made for it, and who signs in with it is told what
// anybody is whose email has no account.
func TestWhatIsNoEmailIsRefused(t *testing.T) { // ORG-AC2, L3
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	for _, email := range notOne {
		what := fmt.Sprintf("L3 with %.80q ", email)
		_, err := w.signsUp(email)
		is(t, what+"somebody signs up", err, service.ErrNotAnEmail)
		_, _, err = w.CreateInvite(service.Invite{Organization: id, Email: email, Role: service.Member, By: ada.ID, Until: noon.Add(time.Hour)})
		is(t, what+"somebody is invited", err, service.ErrNotAnEmail)
		_, err = w.CreateLink(service.Link{UserID: ada.ID, For: service.ChangeEmail, Email: email, Until: noon.Add(time.Hour)})
		is(t, what+"a link is made", err, service.ErrNotAnEmail)
		_, err = w.GetUserByUsername(email)
		is(t, what+"an account is looked up", err, service.ErrNotFound)
		_, err = w.CheckPassword(email, passphrase)
		is(t, what+"somebody signs in", err, access.ErrWrongPassword)
	}
	people, err := w.ListUsers()
	w.must(err)
	same(t, "L3 the accounts", len(people), 1)
	for _, email := range longest {
		u, err := w.signsUp(email)
		is(t, fmt.Sprintf("L3 with the %d bytes %q somebody signs up", len(email), email), err, nil)
		same(t, "L3 the email", u.Username, email)
	}
	same(t, "L3 the invites", w.waiting(id), []string{})
}

// TestAnEmailHasNoSignThatNobodySees, and none that turns what stands after it: it would be read
// as another address than the one an email goes to. Every such sign there is, on both sides.
func TestAnEmailHasNoSignThatNobodySees(t *testing.T) { // I1, ORG-AC2
	t.Parallel()
	var let []string
	signs := 0
	for r := rune(1); r <= unicode.MaxRune; r++ {
		if !sender.Hidden(r) && !unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		signs++
		for _, email := range []string{"a" + string(r) + "da@x.example", "ada@x" + string(r) + "y.example"} {
			if kept, err := service.ReadEmail(email); !errors.Is(err, service.ErrNotAnEmail) {
				let = append(let, fmt.Sprintf("%+q as %+q", email, kept))
			}
		}
	}
	if len(let) > 0 {
		t.Errorf("I1 of the addresses with one of %d such signs %d are taken, as %s", signs, len(let), let[:min(3, len(let))])
	}
	if signs < 200 {
		t.Errorf("I1 %d signs were tried: this test looks past them", signs)
	}
	// A letter of another script is one that is seen.
	for _, email := range []string{"иван@почта.example", "שלום@x.example", "ada+news@x.example"} {
		if kept, err := service.ReadEmail(email); err != nil || kept != email {
			t.Errorf("I1 %q is kept as %q, %v", email, kept, err)
		}
	}
}

// TestTheDatabaseTakesNoEmailThatIsNone, whoever writes to it, wherever an email is kept.
func TestTheDatabaseTakesNoEmailThatIsNone(t *testing.T) { // ORG-AC2, L3
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	w.invites(id, ada, "eve@x.example", service.Member)
	w.link(ada.ID, service.ChangeEmail, time.Hour)
	when := "2027-03-14 12:00:00"
	ways := map[string]func(tx *sql.Tx, email string) error{
		"a new account": func(tx *sql.Tx, email string) error {
			if _, err := tx.Exec("INSERT INTO terms_accepted (user_id, version, accepted_at) VALUES ('new', '1', ?)", when); err != nil {
				t.Fatal(err)
			}
			_, err := tx.Exec("INSERT INTO users (id, username, password, is_default_password) VALUES ('new', ?, 'x', 0)", email)
			return err
		},
		"an account's email": func(tx *sql.Tx, email string) error {
			_, err := tx.Exec("UPDATE users SET username = ? WHERE id = ?", email, omar.ID)
			return err
		},
		"a new invite": func(tx *sql.Tx, email string) error {
			_, err := tx.Exec("INSERT INTO invites (id, organization_id, email, role, invited_by, link_hash, sent_at, until) VALUES ('new', ?, ?, 'member', ?, 'new', ?, ?)", id, email, ada.ID, when, when)
			return err
		},
		"an invite's email": func(tx *sql.Tx, email string) error {
			_, err := tx.Exec("UPDATE invites SET email = ?", email)
			return err
		},
		"a new link": func(tx *sql.Tx, email string) error {
			_, err := tx.Exec("INSERT INTO email_links (link_hash, user_id, purpose, email, until) VALUES ('new', ?, 'verify', ?, ?)", omar.ID, email, when)
			return err
		},
		"a link's email": func(tx *sql.Tx, email string) error {
			_, err := tx.Exec("UPDATE email_links SET email = ?", email)
			return err
		},
	}
	tries := func(email string, way func(tx *sql.Tx, email string) error) error {
		tx, err := w.DB().Begin()
		w.must(err)
		defer tx.Rollback() //nolint:errcheck // nothing here is to stay
		return way(tx, email)
	}
	for what, way := range ways {
		for _, email := range []string{"new@x.example", "o'brien+a=1@x.example", "jÜrgen@münchen.example"} {
			if err := tries(email, way); err != nil {
				t.Errorf("L3 the database refuses %q as %s: %v", email, what, err)
			}
		}
		for _, email := range []string{"", "new", "x.example", " new@x.example", "new@x.example ", "new one@x.example", "new@x.example\n",
			"new\t@x.example", "new@x.example\r", "new\x00@x.example", "new@x.example\x00", "new\x1b[2J@x.example", "new\x7f@x.example", "new\u0085@x.example", "new\u00a0@x.example"} {
			if err := tries(email, way); err == nil {
				t.Errorf("L3 the database takes %q as %s", email, what)
			} else {
				is(t, fmt.Sprintf("L3 %q as %s is refused", email, what), service.Named(err), service.ErrNotAnEmail)
			}
		}
	}
}

// TestAnAddressThatIsNoTextIsNone: a database doesn't find it again, so it would be asked at each save.
func TestAnAddressThatIsNoTextIsNone(t *testing.T) { // LCH-R19
	t.Parallel()
	for typed, want := range map[string]bool{"jane@x.example": true, "jörg@x.example": true, "a\xffb@x.example": false, "Jane \xff <jane@x.example>": true} {
		if _, ok := service.Written(typed); ok != want {
			t.Errorf("LCH-R19 %q names an address: %v, want %v", typed, ok, want)
		}
	}
}
