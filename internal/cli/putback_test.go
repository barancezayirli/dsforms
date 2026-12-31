package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// "formward org restore" puts one organization back from a copy of the service (ORG-R19). What
// Boxworks had, has now, and has then is written out in box_test.go. Killed, or beside somebody
// else: putback_steps_test.go.

// replaced is where the command says that it keeps what was there until now.
func (o *offices) replaced(said, given string) string {
	o.t.Helper()
	var found []string
	for _, path := range regexp.MustCompile(regexp.QuoteMeta(o.backups)+`/[^\s"]+`).FindAllString(said, -1) {
		if path = strings.TrimRight(path, ".,:"); !strings.HasPrefix(path, given) && !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	if len(found) != 1 {
		o.t.Fatalf("ORG-AC31 it says %q, and not where in %s the copy of what it replaced is", said, o.backups)
	}
	if name := filepath.Base(found[0]); strings.HasPrefix(name, wholeName) || strings.HasPrefix(name, ".") {
		o.t.Errorf("ORG-AC31 the copy of one organization is called %s, as a whole one or one that is not finished", name)
	}
	return found[0]
}

// fileOf is the database of an organization in what the command takes: a folder or a file.
func (o *offices) fileOf(given, id string) string {
	o.t.Helper()
	info, err := os.Stat(given)
	o.must(err)
	if info.IsDir() {
		return inside(o.t, given, id+".db")
	}
	return given
}

// putsBack runs the command, which must do it, and gives what it said.
func (o *offices) putsBack(given string) string {
	o.t.Helper()
	return works(o.t, "org", "restore", o.box, given)
}

// TestAnOrganizationIsPutBack: with the service running or stopped, from the folder or from a
// file that was moved out of it. Everything else of the service is as it was.
func TestAnOrganizationIsPutBack(t *testing.T) { // ORG-AC31, ORG-R19
	for _, from := range []string{"the folder", "a file"} {
		for _, runs := range []bool{true, false} {
			t.Run(fmt.Sprintf("from %s, and the service runs: %v", from, runs), func(t *testing.T) {
				o := newOffices(t)
				was := o.kept(o.file(o.box))
				given := o.copies()
				if from == "a file" {
					moved := filepath.Join(t.TempDir(), "mine.db")
					o.must(os.Rename(inside(t, given, o.box+".db"), moved))
					given = moved
				}
				o.goesOn()
				everything, tables := o.everything(), o.says(o.file(o.box), "PRAGMA schema_version")
				var open *store.Store
				if runs {
					open = o.opens(o.box)
				} else {
					o.must(o.Close())
				}
				// The path that is given is only read: it can be on a disk that nobody writes to.
				defer readOnly(t, filepath.Dir(o.fileOf(given, o.box)))()
				copyOf := dirstate.Of(t, filepath.Dir(o.fileOf(given, o.box)))

				var said string
				inLog := logged(t, func() { said = o.putsBack(given) })
				holdsWords(t, "the log", inLog)
				if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" {
					t.Errorf("ORG-AC31 after it Boxworks is not what the copy has:\n%s", diff)
				}
				if got := o.addresses(); got != addressesThen {
					t.Errorf("ORG-AC31 its addresses are %s, want %s", got, addressesThen)
				}
				// A write of the service fails with "no such table" while another program makes or
				// drops one, any at all, in a database that the service has open.
				if got := o.says(o.file(o.box), "PRAGMA schema_version"); got != tables {
					t.Errorf("ORG-AC31 its tables were changed %s times, and %s before: whoever writes meanwhile gets an error", got, tables)
				}
				now := o.everything()
				for name, had := range everything {
					switch name {
					case o.box + ".db":
					case "service.db":
						delete(had, "addresses")
						delete(now[name], "addresses")
						fallthrough
					default:
						if diff := differs(had, now[name]); diff != "" {
							t.Errorf("ORG-AC31 %s changed:\n%s", name, diff)
						}
					}
				}
				if len(now) != len(everything) {
					t.Errorf("ORG-AC31 the service has %d files, and had %d", len(now), len(everything))
				}
				if after := dirstate.Of(t, filepath.Dir(o.fileOf(given, o.box))); after != copyOf {
					t.Errorf("ORG-AC31 the copy was changed:\n%s\nwas:\n%s", after, copyOf)
				}
				if left := namesIn(t, os.Getenv("TMPDIR")); len(left) > 0 {
					t.Errorf("ORG-AC31 it leaves %q in the temporary folder", left)
				}

				kept := o.replaced(said, given)
				if diff := differs(content(everything[o.box+".db"]), content(o.kept(o.fileOf(kept, o.box)))); diff != "" {
					t.Errorf("ORG-AC31 the copy of what it replaced is not that:\n%s", diff)
				}
				if info, err := os.Stat(kept); err != nil || info.Mode().Perm()&0o077 != 0 {
					t.Errorf("ORG-AC31 that copy has the rights %v, %v", info.Mode(), err)
				}
				for _, want := range []string{o.box, `"Boxworks zz\x1b[31m"`, "2027-03-15 03:30", fmt.Sprint(boxForms, " forms"), fmt.Sprint(boxMessages, " messages")} {
					if !strings.Contains(said, want) {
						t.Errorf("ORG-AC31 it says %q, and not %q", said, want)
					}
				}
				if lines := strings.Count(said, "\n"); lines > 6 {
					t.Errorf("ORG-AC31 it says %d lines:\n%s", lines, said)
				}
				holdsWords(t, "what it says", said)
				if open != nil { // whoever had it open goes on with what is there now
					o.finds(open, "zz-chair", "zz-since")
					o.must(open.Close())
				}
				again := o.opens(o.box)
				o.finds(again, "zz-chair", "zz-since")
				o.must(again.Close())
			})
		}
	}
}

// finds looks for a word of a message that came back and for one of a message that is gone.
func (o *offices) finds(s *store.Store, back, gone string) {
	o.t.Helper()
	for word, want := range map[string]int{back: 1, gone: 0} {
		found, err := s.SearchSubmissions(word, access.AllForms(), 10)
		o.must(err)
		if len(found) != want {
			o.t.Errorf("ORG-AC31 the search finds %d messages with %s, want %d", len(found), word, want)
		}
	}
}

// readOnly takes the right to write to a folder and its files away, until undo.
func readOnly(t *testing.T, folder string) (undo func()) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "*"))
	if err != nil {
		t.Fatal(err)
	}
	rights := func(dir, file fs.FileMode) {
		if err := os.Chmod(folder, dir); err != nil {
			t.Error(err)
		}
		for _, path := range files {
			if err := os.Chmod(path, file); err != nil {
				t.Error(err)
			}
		}
	}
	rights(0o500, 0o400)
	return func() { rights(0o700, 0o600) }
}

// TestARestoreCanBeTakenBack by the same command, with the copy it kept.
func TestARestoreCanBeTakenBack(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	was := o.kept(o.file(o.box))
	given := o.copies()
	o.goesOn()
	since := o.kept(o.file(o.box))
	first := o.replaced(o.putsBack(given), given)
	o.at(later.Add(time.Hour))
	second := o.replaced(o.putsBack(first), first)
	if diff := isBack(since, o.kept(o.file(o.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 taken back, Boxworks is not what it was:\n%s", diff)
	}
	if got, want := o.addresses(), "f-back:1 f-half:1 f-lost:1 f-making:0 f-new:0 f-stays:0 w-back:1 w-new:0 w-stays:0"; got != want {
		t.Errorf("ORG-AC31 its addresses are %s, want %s", got, want)
	}
	o.at(later.Add(2 * time.Hour))
	o.putsBack(second)
	if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 put back once more, Boxworks is not what the copy has:\n%s", diff)
	}
	if n := len(o.inBackups()); n != 4 {
		t.Errorf("ORG-AC31 there are %q, want the copy and one of each time", o.inBackups())
	}
}

// TestAnAddressOfSomebodyElseIsNotTaken: the form comes back, and the command names it.
func TestAnAddressOfSomebodyElseIsNotTaken(t *testing.T) { // ORG-AC31, ORG-AC10
	o := newOffices(t)
	was := o.kept(o.file(o.box))
	given := o.copies()
	o.goesOn()
	o.adds(o.acme, service.AForm, "f-lost") // it was free
	// Another of theirs is gone by now, and stays gone.
	o.does(o.main(), "UPDATE addresses SET organization_id = '"+o.acme+"', gone = 1 WHERE id = 'f-back'")
	said := o.putsBack(given)
	if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 Boxworks is not what the copy has:\n%s", diff)
	}
	for form, want := range map[string]string{"f-lost": o.acme + " 0", "f-back": o.acme + " 1"} {
		if whose := o.says(o.main(), "SELECT organization_id || ' ' || gone FROM addresses WHERE id = ?", form); whose != want {
			t.Errorf("ORG-AC31 the address %s is %s, want %s", form, whose, want)
		}
		if !regexp.MustCompile(`(?m)^.*\b` + form + `\b.*\baddress\b.*$`).MatchString(said) {
			t.Errorf("ORG-AC31 it says %q, and not that %s has no address", said, form)
		}
	}
	if got, want := o.addresses(), strings.NewReplacer("f-lost:0 ", "", "f-back:0 ", "").Replace(addressesThen); got != want {
		t.Errorf("ORG-AC31 its addresses are %s, want %s", got, want)
	}
	if strings.Contains(said, "f-stays") || strings.Contains(said, o.acme) {
		t.Errorf("ORG-AC31 it says %q, want nothing of the others, nor of whose the address is", said)
	}
}

// TestFormsComeBackBeyondThePlan: nothing of the copy is left out because a plan has fewer.
func TestFormsComeBackBeyondThePlan(t *testing.T) { // ORG-AC31, ORG-AC16
	o := newOffices(t)
	was := o.kept(o.file(o.box))
	given := o.copies()
	o.goesOn()
	works(t, "plan", "set", "small", "forms=1")
	o.putsBack(given)
	if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" || o.addresses() != addressesThen {
		t.Errorf("ORG-AC31 with a plan of one form its addresses are %s, and:\n%s", o.addresses(), diff)
	}
	if u, err := o.Usage(o.box); err != nil || u.Forms != 5 { // with the one that is being made
		t.Errorf("ORG-AC31 it uses %d forms, %v; want 5", u.Forms, err)
	}
}

// joins has somebody accept an invite of Boxworks.
func (o *offices) joins(who access.User) {
	o.t.Helper()
	raw, _, err := o.CreateInvite(service.Invite{Organization: o.box, Email: who.Username, Role: service.Member, By: o.ada.ID, Until: later.Add(time.Hour)})
	o.must(err)
	_, err = o.Join(raw, who.ID)
	o.must(err)
}

// TestWhoeverLeftGetsNoEmailOfTheFormsThatComeBack: at none of the addresses they had while they
// were in it, however it is written, and at once, also where their account is gone and nothing of
// them is kept. So goes every address that nobody here knows. Whoever is in it stays, and so does
// an address from outside that was asked for its yes. The command says of how many forms one was
// taken off, and names none.
func TestWhoeverLeftGetsNoEmailOfTheFormsThatComeBack(t *testing.T) { // ORG-AC31, ORG-AC14, ORG-R9, PAY-AC39
	o := newOffices(t)
	moves := func(who access.User, to string) access.User {
		t.Helper()
		_, err := o.DB().Exec("UPDATE users SET username = ? WHERE id = ?", to, who.ID)
		o.must(err)
		who.Username = to
		return who
	}
	ann, kim, lee := o.friend("ann"), o.friend("kim"), o.friend("lee")
	o.joins(o.eve)
	o.joins(o.mia)
	o.joins(kim)
	o.joins(lee)
	moves(lee, "lee1@people.example")
	forms := map[string]struct{ to, then string }{
		"to-eve":   {"eve@people.example", ""},
		"to-eve-2": {`"Eve E." <EVE@people.example>`, ""},
		"to-mia":   {"mia@people.example", "mia@people.example"},
		// Ada has another by now, and is in it: her forms still write to the one she had.
		"to-ada": {"ada@people.example", "ada@people.example"},
		// Ann, who is in it now, took this one after Eve had it.
		"to-ann": {"eve1@people.example", "eve1@people.example"},
		// Kim's account is gone, and her forms are not settled yet.
		"to-kim": {"kim@people.example", ""},
		// Lee's account is gone, and it was settled: nothing here knows her any more.
		"to-lee":   {"Lee <LEE1@people.example>", ""},
		"to-lee-2": {"lee@people.example", ""},
		// From outside: one said yes, one was asked, and one said yes to another organization.
		"to-others":    {"The shop <Shop@elsewhere.example>", "The shop <Shop@elsewhere.example>"},
		"to-asked":     {"sales@elsewhere.example", "sales@elsewhere.example"},
		"to-elsewhere": {"desk@elsewhere.example", ""},
		"to-unknown":   {"lost@elsewhere.example", ""},
		"to-nobody":    {"", ""},
	}
	o.does(o.file(o.box), "DELETE FROM forms")
	for id, f := range forms {
		o.adds(o.box, service.AForm, id)
		o.puts(o.file(o.box), "forms", record{"id": id, "name": "zz", "email_to": f.to})
	}
	_, err := o.NewNoticeLink(o.box, "sales@elsewhere.example", later.Add(time.Hour), true, func() (func(), bool) { return func() {}, true })
	o.must(err)
	o.saidYes(o.acme, "desk@elsewhere.example")
	given := o.copies()
	o.at(later)
	// Eve has another address by now, and is out. That was settled: nobody is left to be taken
	// off a form. Mia was out, and is back.
	o.eve = moves(moves(o.eve, "eve1@people.example"), "eve2@people.example")
	ann = moves(ann, "eve1@people.example")
	o.joins(ann)
	moves(o.ada, "ada2@people.example")
	o.must(o.RemoveMember(o.box, o.eve.ID, o.ada.ID))
	o.must(o.RemoveMember(o.box, o.mia.ID, o.ada.ID))
	o.joins(o.mia)
	asLee, err := o.CheckPassword("lee1@people.example", passphrase)
	o.must(err)
	o.must(o.DeleteAccount(asLee))
	leavers, err := o.Leavers(o.box)
	o.must(err)
	for _, email := range leavers {
		o.must(o.LeaverDone(o.box, email))
	}
	_, err = o.DB().Exec("DELETE FROM users WHERE id = ?", kim.ID)
	o.must(err)
	said := o.putsBack(given)
	is, off := o.kept(o.file(o.box)), 0
	for id, f := range forms {
		if f.to != f.then {
			off++
		}
		if to := is.where(t, "forms", id)["email_to"]; to != f.then {
			t.Errorf("ORG-AC14 %s writes to %q after it, want %q", id, to, f.then)
		}
	}
	if want := fmt.Sprintf("%d forms send no email any more", off); !strings.Contains(said, want) {
		t.Errorf("PAY-AC39 it does not say %q:\n%s", want, said)
	}
	if strings.Contains(said, ".example") {
		t.Errorf("PAY-AC39 it names an address:\n%s", said)
	}
	if again := o.putsBack(o.copies()); strings.Contains(again, "no email any more") {
		t.Errorf("PAY-AC39 with nothing to take off it says:\n%s", again)
	}
}

// TestWhatAPutBackFormKeepsOfAnAddressThatWasAsked, by every way that an address outside stands with
// the organization: once it was asked, its answer decides whether an email goes, and the form keeps it,
// also where the link was refused, is too old, or is not in a copy of which the whole service was put
// back. What a member had goes with them, with whatever they said before.
func TestWhatAPutBackFormKeepsOfAnAddressThatWasAsked(t *testing.T) { // ORG-AC31, ORG-AC36, ORG-R20, ACT-R22
	o := newOffices(t)
	asks := func(organization, address string) *service.NoticeLink {
		t.Helper()
		asked, err := o.NewNoticeLink(organization, address, then.Add(time.Hour), true, func() (func(), bool) { return func() {}, true })
		o.must(err)
		return &asked
	}
	arrives := func(address string) { t.Helper(); o.must(asks(o.box, address).Sent()) }
	refused := func(address string) { t.Helper(); o.must(asks(o.box, address).Undo()) }
	saysNo := func(address string) {
		t.Helper()
		o.saidYes(o.box, address)
		key, err := o.NoticeEndKey(o.box, address)
		o.must(err)
		_, err = o.SayNo(key)
		o.must(err)
	}
	leaves := func(name string) access.User {
		t.Helper()
		who := o.friend(name)
		o.saidYes(o.box, who.Username) // before they were in it
		o.joins(who)
		o.must(o.RemoveMember(o.box, who.ID, o.ada.ID))
		return who
	}
	kinds := map[string]struct {
		address string
		stands  func(address string)
		keeps   bool
	}{
		"never asked":                        {"never@lind.example", func(string) {}, false},
		"asked by another organization":      {"theirs@lind.example", func(a string) { o.must(asks(o.acme, a).Sent()) }, false},
		"asked":                              {"asked@lind.example", arrives, true},
		"asked, and the link refused":        {"refused@lind.example", refused, true},
		"asked, and the second link refused": {"second@lind.example", func(a string) { arrives(a); refused(a) }, true},
		"said yes":                           {"yes@lind.example", func(a string) { o.saidYes(o.box, a) }, true},
		"said no":                            {"no@lind.example", saysNo, true},
		"said no, and asked again":           {"again@lind.example", func(a string) { saysNo(a); arrives(a) }, true},
		"said yes, and is a member":          {"ann@people.example", func(a string) { o.saidYes(o.box, a); o.joins(o.friend("ann")) }, true},
		"said yes, was a member, and left":   {"kim@people.example", func(string) { leaves("kim") }, false},
		"was a member, left, and said yes": {"lee@people.example", func(a string) {
			leaves("lee")
			arrives(a)
			o.does(o.main(), "UPDATE notice_addresses SET said_yes = '2027-03-15 03:30:00' WHERE email = '"+a+"'")
		}, true},
		"was a member, and has no account by now": {"sam@people.example", func(a string) {
			leaves("sam")
			who, err := o.CheckPassword(a, passphrase)
			o.must(err)
			o.must(o.DeleteAccount(who))
			o.must(o.LeaverDone(o.box, a))
		}, false},
	}
	o.does(o.file(o.box), "DELETE FROM forms")
	ids := map[string]string{}
	for kind, k := range kinds {
		k.stands(k.address)
		id := "to-" + strings.NewReplacer("@", "-", ".", "-").Replace(k.address)
		ids[kind] = id
		o.adds(o.box, service.AForm, id)
		o.puts(o.file(o.box), "forms", record{"id": id, "name": "zz", "email_to": k.address})
	}
	given := o.copies()
	for _, whole := range []bool{false, true} {
		where := "the service that ran on"
		if whole {
			where, o = "a service put back whole from the copy", o.in(t, given, o.backups, later)
		}
		o.at(later)
		p, err := o.BeginPutBack(o.box)
		o.must(err)
		p.Close()
		o.putsBack(given)
		is := o.kept(o.file(o.box))
		for kind, k := range kinds {
			if knows := slices.Contains(p.Known, k.address) && !slices.Contains(p.Departed, k.address); knows != k.keeps {
				t.Errorf("ORG-AC31 in %s an address that was %s is known: %v, want %v", where, kind, knows, k.keeps)
			}
			want := ""
			if k.keeps {
				want = k.address
			}
			if to := is.where(t, "forms", ids[kind])["email_to"]; to != want {
				t.Errorf("ORG-AC31 in %s the form of an address that was %s writes to %q after it, want %q", where, kind, to, want)
			}
		}
	}
}

// TestNoCopyGivesAnAddressItsThreeAgain: when an address that said no was asked is the main database's. A
// copy of the organization from before does not change it, and a copy of the whole service has it.
func TestNoCopyGivesAnAddressItsThreeAgain(t *testing.T) { // LCH-R19, ORG-AC31, ORG-R19
	const day, thrice, once = 24 * time.Hour, "thrice@lind.example", "once@lind.example"
	o := newOffices(t)
	press := func(address string) error {
		link, err := o.NewNoticeLink(o.box, address, now().Add(7*day), true, func() (func(), bool) { return func() {}, true })
		if err == nil {
			err = link.Sent()
		}
		return err
	}
	for _, address := range []string{thrice, once} {
		o.saidYes(o.box, address)
		key, err := o.NoticeEndKey(o.box, address)
		o.must(err)
		_, err = o.SayNo(key)
		o.must(err)
	}
	before := o.copies()
	for n := range 3 {
		o.at(then.Add(time.Duration(n) * day))
		o.must(press(thrice))
	}
	o.must(press(once))
	asked := now()
	o.at(asked.Add(time.Hour))
	stands := func(where string) {
		t.Helper()
		for address, want := range map[string]service.NoticeAddress{thrice: {NeverAgain: true}, once: {AskAgain: asked.Add(day)}} {
			a, err := o.NoticeAddress(o.box, address)
			o.must(err)
			if !a.SaidNo || a.NeverAgain != want.NeverAgain || !a.AskAgain.Equal(want.AskAgain) {
				t.Errorf("LCH-R19 %s %s stands as %+v, want its no, never again: %v, and when it may be asked: %v", where, address, a, want.NeverAgain, want.AskAgain)
			}
		}
	}
	stands("before anything is put back")
	whole := o.copies()
	o.putsBack(before)
	stands("in an organization put back from a copy of before")
	o = o.in(t, whole, o.backups, asked.Add(time.Hour))
	stands("in a service put back whole")
	for _, address := range []string{thrice, once} {
		if err := press(address); !errors.Is(err, service.ErrNotAskedNow) {
			t.Errorf("LCH-R19 in a service put back whole the button answers for %s with %v, want that it is not asked now", address, err)
		}
	}
}

// damages writes over a part of a file, or cuts it off.
func damages(o *offices, path string) {
	content, err := os.ReadFile(path)
	o.must(err)
	for i := 5 * 4096; i < 12*4096; i++ {
		content[i] = 0xa5
	}
	o.must(os.WriteFile(path, content, 0o600))
}

// TestACopyThatCanNotBePutBackChangesNothing, and each is refused with a sentence that says what
// is wrong. No copy of what is there now is left either.
func TestACopyThatCanNotBePutBackChangesNothing(t *testing.T) { // ORG-AC31
	const no = "no such organization"
	// All of them on one service: none may change it.
	o := newOffices(t)
	made := o.copies()
	o.goesOn()
	everything := o.everything()
	files := func() string { return dirstate.Of(t, filepath.Join(o.dir, "orgs")) }
	for name, tc := range map[string]struct {
		// given makes what the command is given, from a copy of the service.
		given func(o *offices, folder string) string
		id    string // "" is Boxworks
		says  string
	}{
		"another organization's file, called as its own": {func(o *offices, folder string) string {
			own := inside(o.t, folder, o.box+".db")
			o.must(os.Rename(inside(o.t, folder, o.acme+".db"), own))
			return folder
		}, "", "another organization"},
		"another organization's file, by its name": {func(o *offices, folder string) string { return inside(o.t, folder, o.acme+".db") }, "", "another organization"},
		"a file that does not say whose it is": {func(o *offices, _ string) string {
			path := filepath.Join(o.t.TempDir(), "raw.db")
			s, err := store.OpenWork(path)
			o.must(err)
			o.must(s.Close())
			return path
		}, "", "whose"},
		"a letter": {func(o *offices, _ string) string {
			path := filepath.Join(o.t.TempDir(), "letter.txt")
			o.must(os.WriteFile(path, []byte(strings.Repeat("Dear all, ", 1000)), 0o600))
			return path
		}, "", "not a copy"},
		"an empty file": {func(o *offices, _ string) string {
			path := filepath.Join(o.t.TempDir(), "empty.db")
			o.must(os.WriteFile(path, nil, 0o600))
			return path
		}, "", "not a copy"},
		"the main database": {func(o *offices, folder string) string { return filepath.Join(folder, "service.db") }, "", "not a copy"},
		"the copy of an install": {func(o *offices, _ string) string {
			path := filepath.Join(o.t.TempDir(), "install.db")
			s, err := store.New(path)
			o.must(err)
			o.must(s.Close())
			return path
		}, "", "not a copy"},
		"damaged pages": {func(o *offices, folder string) string { damages(o, inside(o.t, folder, o.box+".db")); return folder }, "", "damaged"},
		"half a file": {func(o *offices, folder string) string {
			path := inside(o.t, folder, o.box+".db")
			info, err := os.Stat(path)
			o.must(err)
			o.must(os.Truncate(path, info.Size()/2))
			return folder
		}, "", "damaged"},
		"a column this version does not know": {func(o *offices, folder string) string {
			o.does(inside(o.t, folder, o.box+".db"), "ALTER TABLE forms ADD COLUMN zz_next TEXT NOT NULL DEFAULT ''")
			return folder
		}, "", "newer version"},
		"a table this version does not know": {func(o *offices, folder string) string {
			o.does(inside(o.t, folder, o.box+".db"), "CREATE TABLE zz_next (id TEXT PRIMARY KEY)")
			return folder
		}, "", "newer version"},
		"an organization that is not there": {func(_ *offices, folder string) string { return folder }, "11111111-2222-3333-4444-555555555555", no},
		"a word that is no id":              {func(_ *offices, folder string) string { return folder }, "../service", no},
		"a folder without a file for it": {func(o *offices, folder string) string {
			o.must(os.Remove(inside(o.t, folder, o.box+".db")))
			return folder
		}, "", "has no copy"},
		"an empty folder":         {func(o *offices, _ string) string { return o.t.TempDir() }, "", "has no copy"},
		"a path where nothing is": {func(o *offices, _ string) string { return filepath.Join(o.t.TempDir(), "typo") }, "", "no such file"},
		"a link": {func(o *offices, folder string) string {
			path := filepath.Join(o.t.TempDir(), "link.db")
			o.must(os.Symlink(inside(o.t, folder, o.box+".db"), path))
			return path
		}, "", "is a link"},
		"a link in a folder": {func(o *offices, folder string) string {
			own := inside(o.t, folder, o.box+".db")
			moved := filepath.Join(o.t.TempDir(), "moved.db")
			o.must(os.Rename(own, moved))
			o.must(os.Symlink(moved, own))
			return folder
		}, "", "is a link"},
		"a pipe": {func(o *offices, _ string) string {
			path := filepath.Join(o.t.TempDir(), "pipe.db")
			o.must(syscall.Mkfifo(path, 0o600))
			return path
		}, "", "is a pipe"},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			o.must(os.CopyFS(folder, os.DirFS(made)))
			given, id := tc.given(o, folder), tc.id
			if id == "" {
				id = o.box
			}
			before, copies := files(), dirstate.Of(t, o.backups)
			t.Setenv("TMPDIR", t.TempDir())
			type answer struct {
				out, errOut string
				code        int
			}
			ended := make(chan answer, 1)
			go func() {
				out, errOut, code := run("org", "restore", id, given)
				ended <- answer{out, errOut, code}
			}()
			var a answer
			select {
			case a = <-ended:
			case <-time.After(time.Minute):
				t.Fatal("ORG-AC31 after a minute it still reads what it was given")
			}
			want := tc.says
			if want == no {
				want = fmt.Sprintf("there is no organization %q", id)
			}
			if a.code != 1 || a.out != "" || !strings.HasPrefix(a.errOut, "Error: ") || strings.Count(a.errOut, "\n") != 1 || !strings.Contains(a.errOut, want) {
				t.Errorf("ORG-AC31 it ended with %d, %q and %q; want 1 and one line with %q", a.code, a.out, a.errOut, want)
			}
			if after := files(); after != before {
				t.Errorf("ORG-AC31 the databases of the organizations are\n%s\nand were\n%s", after, before)
			}
			if after := dirstate.Of(t, o.backups); after != copies {
				t.Errorf("ORG-AC31 the folder of the copies has\n%s\nand had\n%s", after, copies)
			}
			if left := namesIn(t, os.Getenv("TMPDIR")); len(left) > 0 {
				t.Errorf("ORG-AC31 it leaves %q in the temporary folder", left)
			}
		})
	}
	if diff := o.changedSince(everything); diff != "" {
		t.Errorf("ORG-AC31 they changed something:\n%s", diff)
	}
}

// TestTheWordsOfTheRestoreCommand: what it needs is said, and it does nothing without it.
func TestTheWordsOfTheRestoreCommand(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	folder := o.copies()
	before := o.everything()
	const usage = "Usage: formward org restore <organization> <folder or file>\n"
	for _, args := range [][]string{{"org", "restore"}, {"org", "restore", o.box}, {"org", "restore", o.box, folder, "now"}} {
		if out, errOut, code := run(args...); code != 1 || out != "" || errOut != usage {
			t.Errorf("ORG-AC31 %q ended with %d, %q and %q, want how it is written", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"backup"}, {"backup", "crate"}} {
		if out, errOut, code := run(args...); code != 1 || out != "" || errOut != "Usage: formward backup create\n" {
			t.Errorf("ORG-AC31 %q ended with %d, %q and %q, want how it is written", args, code, out, errOut)
		}
	}
	t.Setenv("BACKUP_LOCAL_DIR", "")
	if out, errOut, code := run("org", "restore", o.box, folder); code != 1 || out != "" || !strings.Contains(errOut, "BACKUP_LOCAL_DIR") {
		t.Errorf("ORG-AC31 with no folder for what it replaces it ended with %d, %q and %q", code, out, errOut)
	}
	if diff := o.changedSince(before); diff != "" {
		t.Errorf("ORG-AC31 it changed something:\n%s", diff)
	}
}

// TestACopyOfAnOlderVersionIsPutBack: it is brought up to date first, and the copy itself stays.
func TestACopyOfAnOlderVersionIsPutBack(t *testing.T) { // ORG-AC31, ORG-AC23
	o := newOffices(t)
	given := o.copies()
	path := inside(t, given, o.box+".db")
	left := o.kept(path)
	// SQLite drops no column at the end of a table where a comment stands before it.
	away := []string{"PRAGMA writable_schema = ON"}
	for _, table := range []string{"submissions", "waitlist_entries"} {
		makes := regexp.MustCompile(`--[^\n]*`).ReplaceAllString(o.says(path, "SELECT sql FROM sqlite_master WHERE name = ?", table), "")
		away = append(away, fmt.Sprintf("UPDATE sqlite_master SET sql = '%s' WHERE name = '%s'", strings.ReplaceAll(makes, "'", "''"), table))
	}
	away = append(away, "PRAGMA writable_schema = RESET", "DROP INDEX idx_submissions_waiting", "DROP INDEX idx_waitlist_entries_waiting", "DROP INDEX IF EXISTS idx_waitlist_entries_owed", "DROP INDEX idx_waitlist_entries_leave_key")
	for _, c := range []string{"chat_until", "chat_tries", "sending_until", "send_tries", "chat_notice"} {
		away = append(away, "ALTER TABLE submissions DROP COLUMN "+c)
	}
	for _, c := range []string{"leave_key", "left_at", "sending_until", "send_tries", "confirm_owed"} {
		away = append(away, "ALTER TABLE waitlist_entries DROP COLUMN "+c)
	}
	o.does(path, append(away, "DROP TABLE waitlist_left")...)
	was := o.kept(path)
	// Who left is not in it, and is known from what is there now (ACT-R21, E54).
	was["waitlist_left"] = left["waitlist_left"]
	for _, r := range was["waitlist_entries"] {
		i := slices.IndexFunc(left["waitlist_entries"], func(l record) bool { return l["id"] == r["id"] })
		r["left_at"], r["leave_key"] = left["waitlist_entries"][i]["left_at"], left["waitlist_entries"][i]["leave_key"]
	}
	for _, r := range was["submissions"] {
		r["chat_notice"] = "0" // what a message has that nothing was noted of
	}
	o.goesOn()
	o.putsBack(given)
	if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 Boxworks is not what the old copy has:\n%s", diff)
	}
	if got := o.says(path, "SELECT name FROM pragma_table_info('submissions') WHERE name = 'chat_notice'"); got != "" {
		t.Error("ORG-AC31 the copy itself was brought up to date")
	}
	works(t, "backup", "create") // and it can be copied again
}

// TestACopyThatDoesThingsByItself: its triggers and views are not taken over, nor is what it says
// of people, who are not in an organization's database: it gives nobody a right.
func TestACopyThatDoesThingsByItself(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	was := o.kept(o.file(o.box))
	given := o.copies()
	o.does(inside(t, given, o.box+".db"),
		"CREATE TRIGGER zz_a AFTER INSERT ON forms BEGIN DELETE FROM submissions; END",
		"CREATE TRIGGER zz_b AFTER UPDATE ON submissions BEGIN UPDATE forms SET email_to = 'zz-thief@example.org'; END",
		"CREATE TRIGGER zz_c AFTER DELETE ON deliveries BEGIN DELETE FROM waitlists; END",
		"CREATE VIEW zz_v AS SELECT 1")
	o.goesOn()
	people := o.kept(o.main())
	o.putsBack(given)
	s := o.opens(o.box)
	o.must(s.CreateForm(store.Form{ID: "f-after", Name: "zz-after"}))
	o.must(s.DeleteForm("f-after"))
	o.must(s.Close())
	if diff := isBack(was, o.kept(o.file(o.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 something of the copy did things by itself:\n%s", diff)
	}
	if left := o.says(o.file(o.box), "SELECT name FROM sqlite_master WHERE name LIKE 'zz%'"); left != "" {
		t.Errorf("ORG-AC31 %s came with the copy", left)
	}
	if diff := differs(people, o.kept(o.main()), "users", "members", "invites", "sessions", "api_tokens"); diff != "" {
		t.Errorf("ORG-AC31 somebody has another right:\n%s", diff)
	}
}

// failsToPutBack: everything is as it was, and it says why.
func (o *offices) failsToPutBack(given, reason string) {
	o.t.Helper()
	before, copies := o.everything(), o.inBackups()
	out, errOut, code := run("org", "restore", o.box, given)
	if code != 1 || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, reason) || strings.Contains(out, " forms") {
		o.t.Errorf("ORG-AC31 it ended with %d, %q and %q; want 1 and an error with %q", code, out, errOut, reason)
	}
	if diff := o.changedSince(before); diff != "" {
		o.t.Errorf("ORG-AC31 it changed something:\n%s", diff)
	}
	if after := o.inBackups(); !slices.Equal(after, copies) {
		o.t.Errorf("ORG-AC31 it leaves %q in the folder of the copies, which had %q", after, copies)
	}
}

// TestWithoutACopyOfWhatIsThereNothingIsReplaced: the folder for it can't be written.
func TestWithoutACopyOfWhatIsThereNothingIsReplaced(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	given := filepath.Join(t.TempDir(), "given")
	o.must(os.Rename(o.copies(), given))
	o.goesOn()
	may := mayNotWrite(t, o.backups)
	o.failsToPutBack(given, "permission denied")
	may()
	file := filepath.Join(t.TempDir(), "a file")
	o.must(os.WriteFile(file, nil, 0o600))
	t.Setenv("BACKUP_LOCAL_DIR", file)
	o.failsToPutBack(given, "not a directory")
}

// TestARestoreOnAFullDisk: for the copy of what is there now, or for the write itself.
func TestARestoreOnAFullDisk(t *testing.T) { // ORG-AC31
	const atOnce = "what is given does not fit"
	for name, now := range map[string]bool{"what is there now does not fit": true, "what is put back does not fit": false, atOnce: false} {
		t.Run(name, func(t *testing.T) {
			if !ownprocess.Is(t) { // the limit is one for a whole process
				return
			}
			o := newOffices(t)
			grows := func() {
				o.puts(o.file(o.box), "submissions", record{"id": "m-big", "form_id": "f-stays", "data": strings.Repeat("zz ", 300_000)})
				o.does(o.file(o.box), "PRAGMA wal_checkpoint(TRUNCATE)")
			}
			if !now {
				grows()
			}
			given := o.copies()
			o.goesOn()
			if now {
				grows()
			} else {
				o.does(o.file(o.box), "DELETE FROM submissions WHERE id = 'm-big'", "VACUUM", "PRAGMA wal_checkpoint(TRUNCATE)")
			}
			// The main database's log has 0.7 MB. Where the copy is the large one there is room
			// for it, and not for as much in the log of the database it goes into.
			room := uint64(900 << 10)
			if !now {
				info, err := os.Stat(o.fileOf(given, o.box))
				o.must(err)
				room = uint64(info.Size()) + 4<<10
				if name == atOnce {
					room -= 8 << 10
				}
			}
			limits(t, room)
			o.failsToPutBack(given, "")
			if left := namesIn(t, os.Getenv("TMPDIR")); len(left) > 0 {
				t.Errorf("ORG-AC31 it leaves %q in the temporary folder, which takes what is left", left)
			}
		})
	}
}
