package hosted

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the pages of an organization's people say of what was done, when it was done before,
// when it was not done yet, and when there is much of it.

func (o *team) must(err error) {
	o.t.Helper()
	if err != nil {
		o.t.Fatal(err)
	}
}

// places gives the organization of this team so many places for people.
func (o *team) places(n int) {
	o.t.Helper()
	o.must(o.main.SetException(service.Exception{Organization: o.id, Exception: plan.Exception{Change: plan.Change{Users: &n}, LastDay: o.now().AddDate(1, 0, 0)}, Why: "a test"}))
}

// tells adds a form, the newest there is, whose new messages go to an address.
func (o *team) tells(name, to string) {
	o.t.Helper()
	id := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	id = id[:min(14, len(id))]
	o.must(o.forms.CreateForm(store.Form{ID: id, Name: name, EmailTo: to}))
	// Newer than the one before, so that a list is in the order of the names only where it is put in it.
	_, err := o.forms.DB().Exec("UPDATE forms SET created_at = datetime('now', '+' || rowid || ' minutes') WHERE id = ?", id)
	o.must(err)
}

// beside gives what somebody else does meanwhile, and whether that was done. A connection of its
// own does it, as another program would, for a test to call right before each of the queries of
// a request in turn, until the request is first: while that writes the other can't, and it does
// not wait for it here.
func (o *team) beside(does string) func() bool {
	o.t.Helper()
	var file string
	o.must(o.main.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file))
	other, err := sql.Open("sqlite", sqlfile.Address(file, "mode=rw&_pragma=busy_timeout(0)&_pragma=foreign_keys(1)"))
	o.must(err)
	o.t.Cleanup(func() { other.Close() })
	other.SetMaxOpenConns(1)
	o.must(other.Ping())
	return func() bool {
		done, err := other.Exec(does)
		if err != nil {
			return false
		}
		rows, err := done.RowsAffected()
		return err == nil && rows > 0
	}
}

// joined is somebody new in the organization, with a role.
func (o *team) joined(email string, role service.Role) access.User {
	o.t.Helper()
	one, err := o.main.CreateAccount(email, theirPassword, "2027-01")
	o.must(err)
	o.must(joins(o.main.Main, o.id, o.ada, one))
	o.must(o.main.SetRole(o.id, one.ID, role, o.ada.ID))
	return one
}

// TestAQuestionNeverWrites: whoever sends the form of a question that nobody asked yet gets the
// question, or is refused; also when what kept them from it changes at that moment.
func TestAQuestionNeverWrites(t *testing.T) { // ORG-AC33, ORG-AC13, ORG-AC12
	t.Parallel()
	const role = "UPDATE members SET role = '%s' WHERE user_id = (SELECT id FROM users WHERE username = '%s@people.example' COLLATE NOCASE)"
	for what, tc := range map[string]struct {
		as        func(o *team) access.User
		path      func(o *team) string
		meanwhile string
	}{
		"the only owner leaves, and gets a second one": {func(o *team) access.User { return o.ada }, func(*team) string { return "/organization/leave" }, fmt.Sprintf(role, "owner", "mia")},
		"by the row of the only owner too":             {func(o *team) access.User { return o.ada }, func(o *team) string { return "/members/" + o.ada.ID + "/remove" }, fmt.Sprintf(role, "owner", "mia")},
		"an admin removes an owner, who is made an admin": {func(o *team) access.User { return o.mia }, func(o *team) string {
			return "/members/" + o.joined("jon@people.example", service.Owner).ID + "/remove"
		}, fmt.Sprintf(role, "admin", "jon")},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			who := tc.as(o)
			path := o.at(tc.path(o))
			if who.ID == o.mia.ID {
				o.must(o.main.SetRole(o.id, o.mia.ID, service.Admin, o.ada.ID))
			}
			o.as(who)
			there := func() (n int) {
				o.must(o.main.DB().QueryRow("SELECT count(*) FROM members WHERE organization_id = ?", o.id).Scan(&n))
				return n
			}
			before, does := there(), o.beside(tc.meanwhile)
			kept, q := dbfail.Keep(t, o.main.DB()), dbfail.Watch(t, o.main.DB())
			n := 0
			for did := true; did && n < 20; n++ {
				q.Unwatched(kept.Back)
				did = n == 0 && does() // before the request came
				var got *httptest.ResponseRecorder
				_ = q.During(func(query int) bool {
					if query == n {
						did = does()
					}
					return false
				}, func() { got = o.sends("203.0.113.1", "POST", path, url.Values{"ask": {"first"}}) })
				q.Unwatched(func() {
					if after := there(); after != before {
						t.Errorf("ORG-AC33 changed before its query %d, a question took somebody out: %d people, and %d before", n, after, before)
					}
				})
				if asked := got.Code == http.StatusOK; !asked && got.Code != http.StatusSeeOther {
					t.Errorf("ORG-AC33 changed before its query %d, it is answered %d, want the question or the refusal", n, got.Code)
				}
			}
			if n < 5 {
				t.Errorf("ORG-AC33 it was changed %d times before the request: this test looks past the rest", n-1)
			}
		})
	}
}

// TestWhatWasDoneAlreadyIsNoError: Leave, Remove and Take back are pressed twice, or by two at
// once. Whoever is second is led on as the first was, whenever the first was done.
func TestWhatWasDoneAlreadyIsNoError(t *testing.T) { // M1, ORG-AC13, ORG-AC11
	t.Parallel()
	const herOut, inviteOut = "DELETE FROM members WHERE user_id = (SELECT id FROM users WHERE username = 'mia@people.example' COLLATE NOCASE)", "DELETE FROM invites"
	for what, tc := range map[string]struct {
		as   func(o *team) access.User
		path func(o *team) string
		done string // what somebody else does, in the database
	}{
		"Leave":     {func(o *team) access.User { return o.mia }, func(o *team) string { return "/organization/leave" }, herOut},
		"Remove":    {func(o *team) access.User { return o.ada }, func(o *team) string { return "/members/" + o.mia.ID + "/remove" }, herOut},
		"Take back": {func(o *team) access.User { return o.ada }, func(o *team) string { return "/members/invites/" + o.waiting("ivy@people.example") + "/back" }, inviteOut},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			_, _, err := o.main.CreateInvite(service.Invite{Organization: o.id, Email: "ivy@people.example", Role: service.Member, By: o.ada.ID, Until: o.now().Add(inviteLife)})
			o.must(err)
			o.as(tc.as(o))
			path := o.at(tc.path(o))
			isDone := o.beside(tc.done)
			kept, q := dbfail.Keep(t, o.main.DB()), dbfail.Watch(t, o.main.DB())
			var first *httptest.ResponseRecorder
			q.During(nil, func() { first = o.sends("203.0.113.1", "POST", path, nothing) })
			if first.Code != http.StatusSeeOther {
				t.Fatalf("M1 the first is answered %d", first.Code)
			}
			n := 0
			for did := true; did && n < 20; n++ {
				q.Unwatched(kept.Back)
				did = n == 0 && isDone() // before the request came
				var second *httptest.ResponseRecorder
				_ = q.During(func(query int) bool {
					if query == n {
						did = isDone()
					}
					return false
				}, func() { second = o.sends("203.0.113.1", "POST", path, nothing) })
				if to := second.Header().Get("Location"); second.Code != first.Code || to != first.Header().Get("Location") {
					t.Errorf("M1 done before its query %d, it is answered %d and led to %q; the first is led to %q", n, second.Code, to, first.Header().Get("Location"))
				}
			}
			if n < 5 {
				t.Errorf("M1 it was done %d times before the request: this test looks past the rest", n-1)
			}
			q.Unwatched(kept.Back)
			isDone()
			code, _ := o.ask("POST", path, nothing)
			after := o.at("/members")
			if what == "Leave" {
				after = "/first"
			}
			if _, page := o.ask("GET", after, nil); code != http.StatusSeeOther || strings.Contains(page, "notice-error") {
				t.Errorf("M1 done already it answers %d, and the page after it says that something is wrong: %s", code, mainOf.FindString(page))
			}
		})
	}
}

// TestAnInviteThatLostItsPlaceIsNotSent: "Send again" is pressed on an invite that somebody
// else takes back at that moment, and the last place goes to another. "Invite sent" is said
// where one went out, and only there; or else that no place is left.
func TestAnInviteThatLostItsPlaceIsNotSent(t *testing.T) { // ORG-AC11, ORG-AC18, org.members.limit
	t.Parallel()
	refused, n := 0, 0
	for did := true; did && n < 20; n++ {
		o := newTeam(t)
		_, _, err := o.main.CreateInvite(service.Invite{Organization: o.id, Email: "ivy@people.example", Role: service.Member, By: o.ada.ID, Until: o.now().Add(inviteLife)})
		o.must(err)
		o.places(3)
		o.as(o.ada)
		path := o.at("/members/invites/" + o.waiting("ivy@people.example") + "/again")
		var file string
		o.must(o.main.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file))
		beside, err := sql.Open("sqlite", sqlfile.Address(file, "mode=rw&_pragma=busy_timeout(0)&_pragma=foreign_keys(1)"))
		o.must(err)
		defer beside.Close()
		o.must(beside.Ping())
		// Another program gives the place to eve, right before one of the queries of the request.
		given := func() bool {
			_, err := beside.Exec("UPDATE invites SET id = 'zz-other', email = 'eve@people.example', link_hash = 'zz-other'")
			return err == nil
		}
		var code int
		asked := dbfail.Watch(t, o.main.DB()).During(func(query int) bool {
			if query == n+1 {
				did = given()
			}
			return false
		}, func() { code, _ = o.ask("POST", path, nothing) })
		if did = did && asked > n; !did {
			break
		}
		o.mail.mu.Lock()
		went := len(o.mail.all) > 0
		o.mail.mu.Unlock()
		_, page := o.ask("GET", o.at("/members"), nil)
		words := readable(mainOf.FindString(page))
		said, full := strings.Contains(words, "Invite sent"), strings.Contains(words, "You use 3 of 3 users")
		if code != http.StatusSeeOther && code != http.StatusNotFound || said != went || !full {
			t.Errorf("ORG-AC11 taken over before query %d, it is answered %d; an email went out: %v, the page says so: %v, and that every place is taken: %v: %s", n+1, code, went, said, full, words)
		}
		if !went && code == http.StatusSeeOther {
			refused++
		}
	}
	if refused == 0 {
		t.Errorf("in %d tries the invite never lost its place under the request, so this tests nothing", n)
	}
}

// TestTheNoticeOfManyFormsFitsACookie, and tells what matters however long their names are.
func TestTheNoticeOfManyFormsFitsACookie(t *testing.T) { // M2, ORG-AC14
	t.Parallel()
	for size, more := range map[string]string{"of twelve": "", "of twelve with endless names": strings.Repeat(" \u2068שלום\u2069", 400)} {
		for how, who := range map[string]string{"removed": "", "left": "mia"} {
			for what, tc := range map[string]struct {
				words   string
				hinders string
			}{
				"taken off":   {"address was taken off", ""},
				"not yet off": {"address could not be taken off", "CREATE TRIGGER refuses BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT, 'no room on the disk'); END"},
			} {
				t.Run(size+", "+how+", "+what, func(t *testing.T) {
					t.Parallel()
					o := newTeam(t)
					var names []string
					for n := range 10 { // beside the two of the driver
						names = append(names, fmt.Sprintf("a quote %c", 'a'+n))
						o.tells(names[n]+more, o.mia.Username)
					}
					names = append(names, "hers", "too") // the last of them in the alphabet
					if tc.hinders != "" {
						_, err := o.forms.DB().Exec(tc.hinders)
						o.must(err)
					}
					page := "/first"
					if who == "" {
						o.then(o.at("/members/"+o.mia.ID+"/remove"), nothing, 303)
						page = o.at("/members")
					} else {
						o.as(o.mia)
						o.then(o.at("/organization/leave"), nothing, 303)
					}
					_, body := o.ask("GET", page, nil)
					said := plainly(strings.Join(aNotice.FindAllString(body, -1), " "))
					for _, words := range []string{tc.words, " and 9 others"} {
						if !strings.Contains(said, words) {
							t.Errorf("M2 the notice does not say %q: %.400q", words, said)
						}
					}
					if named := namedIn(said, names); !slices.Equal(named, names[:3]) {
						t.Errorf("M2 the notice names %q, want the first three", named)
					}
				})
			}
		}
	}
}

// namedIn are the names that a sentence has as words of their own, in its order: "others" is no "hers".
func namedIn(said string, names []string) []string {
	at := map[string]int{}
	named := slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		found := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).FindStringIndex(said)
		if found != nil {
			at[name] = found[0]
		}
		return found == nil
	})
	slices.SortFunc(named, func(a, b string) int { return at[a] - at[b] })
	return named
}

// aNotice is what an action left for the page after it.
var aNotice = regexp.MustCompile(`(?s)<div class="notice notice-(?:info|error).*?</div>`)

// TestAFewFormsAreAllNamed: up to three, there are no others.
func TestAFewFormsAreAllNamed(t *testing.T) { // M2, ORG-AC14
	t.Parallel()
	all := []string{"hers", "too", "third", "fourth"}
	for n := 2; n <= len(all); n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			for _, name := range all[2:n] {
				o.tells(name, o.mia.Username)
			}
			o.then(o.at("/members/"+o.mia.ID+"/remove"), nothing, 303)
			said := plainly(strings.Join(aNotice.FindAllString(o.sees(o.at("/members")), -1), " "))
			want := slices.Sorted(slices.Values(all[:n]))[:min(3, n)]
			if named := namedIn(said, all); !slices.Equal(named, want) || strings.Contains(said, " and 1 other,") != (n == 4) {
				t.Errorf("M2 of %d forms the notice says %q", n, said)
			}
		})
	}
}

// letGo is a mail server that answers each letter when the test tells it to, and how.
type letGo struct {
	*mailbox
	mu      sync.Mutex
	letters []chan error
}

func (l *letGo) SendLetter(to, subject string, what letter.Letter) error {
	answer := make(chan error, 1)
	l.mu.Lock()
	l.letters = append(l.letters, answer)
	l.mu.Unlock()
	return <-answer
}

// TestAnEmailThatDidNotGoOutIsToldOfThatOneAlone: of the last one that was sent for an invite
// that waits, in whatever order the mail server answers.
func TestAnEmailThatDidNotGoOutIsToldOfThatOneAlone(t *testing.T) { // M4, ORG-AC11
	t.Parallel()
	const sends, again, back, refused, accepted = "sends", "again", "back", "refused", "accepted"
	type step struct {
		does string
		n    int // the letter that is answered, from 1
	}
	for what, tc := range map[string]struct {
		steps []step
		told  bool
	}{
		"refused":                                     {[]step{{sends, 0}, {refused, 1}}, true},
		"refused, and sent again":                     {[]step{{sends, 0}, {refused, 1}, {again, 0}, {accepted, 2}}, false},
		"sent again before the first is refused":      {[]step{{sends, 0}, {again, 0}, {accepted, 2}, {refused, 1}}, false},
		"the first is refused before the second goes": {[]step{{sends, 0}, {again, 0}, {refused, 1}, {accepted, 2}}, false},
		"the second is refused":                       {[]step{{sends, 0}, {again, 0}, {accepted, 1}, {refused, 2}}, true},
		"the second is refused, then the first goes":  {[]step{{sends, 0}, {again, 0}, {refused, 2}, {accepted, 1}}, true},
		"taken back, and invited anew":                {[]step{{sends, 0}, {back, 0}, {sends, 0}, {accepted, 2}, {refused, 1}}, false},
		"taken back when it was refused, then anew":   {[]step{{sends, 0}, {refused, 1}, {back, 0}, {sends, 0}, {accepted, 2}}, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			server := &letGo{mailbox: o.mail}
			o.a.Mailer = server
			posts := func(path string, form url.Values) {
				t.Helper()
				// The answer comes before the letter is sent, so nothing is waited for here.
				if w := o.sends("203.0.113.1", "POST", path, form); w.Code != http.StatusSeeOther {
					t.Fatalf("%s answers %d", path, w.Code)
				}
			}
			answered := map[int]bool{}
			for _, s := range tc.steps {
				invite := func() string { return o.at("/members/invites/" + o.waiting("ivy@people.example") + "/") }
				server.mu.Lock()
				before := len(server.letters)
				server.mu.Unlock()
				switch s.does {
				case sends:
					posts(o.at("/members/invite"), url.Values{"email": {"ivy@people.example"}, "role": {"member"}})
				case again:
					posts(invite()+"again", nothing)
				case back:
					posts(invite()+"back", nothing)
				default:
					var err error
					if s.does == refused {
						err = errors.New("refused")
					}
					server.mu.Lock()
					its := server.letters[s.n-1]
					server.mu.Unlock()
					its <- err
					answered[s.n] = true
					o.until("the letter is done with", func() bool { return o.sending() == before-len(answered) })
					continue
				}
				if s.does != back {
					o.until("the letter is at the mail server", func() bool {
						server.mu.Lock()
						defer server.mu.Unlock()
						return len(server.letters) == before+1
					})
				}
			}
			page := o.sends("203.0.113.1", "GET", o.at("/members"), nil).Body.String()
			if told := strings.Contains(page, "could not be sent"); told != tc.told {
				t.Errorf("M4 the page says that it could not be sent: %v, want %v", told, tc.told)
			}
		})
	}
}

// sending is how many letters are under way.
func (o *team) sending() int {
	at, stop := context.WithCancel(context.Background())
	stop() // as things are: nothing is waited for
	return o.work.Wait(at)["email"]
}

// until waits for something that is about to be, and says what never was.
func (o *team) until(what string, is func() bool) {
	o.t.Helper()
	o.must(support.Until(what, func() (bool, string, error) { return is(), fmt.Sprint(o.sending(), " letters are under way"), nil }))
}

// TestTheMembersAreInOneOrder: owners first, then by the day they joined, then by email.
func TestTheMembersAreInOneOrder(t *testing.T) { // L3, ORG-AC8
	t.Parallel()
	o := newTeam(t)
	o.places(20)
	day := func(n int) string { return o.now().AddDate(0, 0, n).UTC().Format("2006-01-02 15:04:05") }
	for _, one := range []struct {
		name string
		role service.Role
		day  int
	}{{"zoe", service.Owner, -1}, {"kim", service.Member, -30}, {"lea", service.Admin, -20}, {"tom", service.Member, -20}, {"Eve", service.Member, -20}, {"bob", service.Owner, -1}, {"dan", service.Member, -20}} {
		u := o.account(one.name + "@people.example")
		o.must(joins(o.main.Main, o.id, o.ada, u))
		o.must(o.main.SetRole(o.id, u.ID, one.role, o.ada.ID))
		_, err := o.main.DB().Exec("UPDATE members SET since = ? WHERE user_id = ?", day(one.day), u.ID)
		o.must(err)
	}
	_, err := o.main.DB().Exec("UPDATE members SET since = ? WHERE user_id = ?", day(-2), o.ada.ID)
	o.must(err)
	_, err = o.main.DB().Exec("UPDATE members SET since = ? WHERE user_id = ?", day(-25), o.mia.ID)
	o.must(err)
	inARow := regexp.MustCompile(`(?s)<tr>.*?class="person-name"[^>]*>(.*?)<`)
	for range 2 {
		var got []string
		for _, row := range inARow.FindAllStringSubmatch(o.sees(o.at("/members")), -1) {
			name, _, _ := strings.Cut(strings.TrimSpace(row[1]), "@")
			got = append(got, name)
		}
		if want := []string{"ada", "bob", "zoe", "kim", "Mia", "dan", "Eve", "lea", "tom"}; !slices.Equal(got, want) {
			t.Errorf("L3 the people are listed as %q, want %q", got, want)
		}
	}
}

// TestTheRolesAreOfferedInOneOrder: that of "What each role can do", which is on the same page.
func TestTheRolesAreOfferedInOneOrder(t *testing.T) { // L5, ORG-AC12
	t.Parallel()
	o := newTeam(t)
	jon := o.account("jon@people.example")
	o.must(joins(o.main.Main, o.id, o.ada, jon))
	o.must(o.main.SetRole(o.id, jon.ID, service.Admin, o.ada.ID))
	offered := regexp.MustCompile(`<(?:option|input type="radio" name="role") value="(\w+)"`)
	for who, want := range map[access.User]string{o.ada: "owner admin member", jon: "admin member"} {
		o.as(who)
		for _, path := range []string{"/members", "/members/invite"} {
			var got []string
			for _, m := range offered.FindAllStringSubmatch(o.sees(o.at(path)), -1) {
				if got = append(got, m[1]); len(got) == strings.Count(want, " ")+1 {
					break // the choice for the next one begins
				}
			}
			if strings.Join(got, " ") != want {
				t.Errorf("L5 %s offers %s the roles %q, want %q", path, who.Username, got, want)
			}
		}
	}
	facts := regexp.MustCompile(`<span class="field-key">(\w+)</span>`).FindAllStringSubmatch(o.sees(o.at("/members")), -1)
	if len(facts) != 3 || facts[0][1] != "Owner" || facts[1][1] != "Admin" || facts[2][1] != "Member" {
		t.Errorf("L5 what each role can do stands in the order %q", facts)
	}
}

// TestAWaitingInviteHasAnInitial, as each member has.
func TestAWaitingInviteHasAnInitial(t *testing.T) { // L2, ORG-AC8
	t.Parallel()
	o := newTeam(t)
	o.invited("ivy@people.example", service.Member)
	_, waiting, found := strings.Cut(o.sees(o.at("/members")), "Invites waiting")
	if !found || !regexp.MustCompile(`(?s)class="person-face[^>]*>\s*I\s*<.*ivy@`).MatchString(plainly(waiting)) {
		t.Errorf("L2 the invite of ivy stands without an I: %.600q", waiting)
	}
}

// TestTheFormsStopAtEveryAddressOfWhoeverIsOut: before it is done the page names the forms of
// all of them, and after it too. Which addresses somebody had before is nobody else's to read.
func TestTheFormsStopAtEveryAddressOfWhoeverIsOut(t *testing.T) { // S1, ORG-AC14
	t.Parallel()
	const old, now = "mia@people.example", "mia3@people.example"
	for how, who := range map[string]string{"removed": "", "left": "mia"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			for _, to := range []string{"mia2@people.example", now} {
				raw, err := o.main.CreateLink(service.Link{UserID: o.mia.ID, For: service.ChangeEmail, Email: to, Until: o.now().Add(time.Hour)})
				o.must(err)
				_, _, err = o.main.SetEmailByLink(raw)
				o.must(err)
			}
			o.tells("middle", "Mia <MIA2@people.example>")
			o.tells("newest", now)
			if err := SettleLeavers(o.main.Main, o.id, o.forms); err != nil {
				t.Fatal(err)
			}
			if to := writesTo(t, o.forms); strings.Count(strings.ToLower(to), "mia") != 6 { // the name in two of four
				t.Errorf("S1 she is a member, and the forms write to %s", to)
			}
			before, does, after := o.at("/members"), o.at("/members/"+o.mia.ID+"/remove"), o.at("/members")
			if who != "" {
				before, does, after = o.at("/organization"), o.at("/organization/leave"), "/first"
				o.as(o.mia)
			}
			page := plainly(o.sees(before))
			asks := regexp.MustCompile(`data-confirm="([^"]*)"`).FindStringSubmatch(page)
			if asks == nil {
				t.Fatal("the page asks nothing before")
			}
			o.then(does, nothing, 303)
			done := plainly(o.sees(after))
			for where, says := range map[string]string{"asked before": asks[1], "told after": strings.Join(aNotice.FindAllString(done, -1), " ")} {
				for _, name := range []string{"hers", "too", "middle", "newest"} {
					if named, few := strings.Contains(says, name), strings.Contains(says, "and 1 other"); !named && !(where == "told after" && few) {
						t.Errorf("S1 %s, %q is not named: %q", where, name, says)
					}
				}
				if strings.Contains(says, "adas") {
					t.Errorf("S1 %s, a form is named that goes on as before: %q", where, says)
				}
			}
			if who == "" {
				for _, address := range []string{old, "mia2@people.example"} {
					if strings.Contains(strings.ToLower(page+done), address) {
						t.Errorf("S1 another reads that she had the address %s", address)
					}
				}
			}
			if to := writesTo(t, o.forms); to != "adas=ada@people.example "+forms("hers", "middle", "newest", "none", "too") {
				t.Errorf("S1 she is out, and the forms write to %s", to)
			}
		})
	}
}

// forms is what writesTo gives of forms that write to nobody.
func forms(names ...string) string { return strings.Join(names, "= ") + "=" }

// TestARefusedInviteUsesUpNothing: neither what an organization nor what a person has in a day.
func TestARefusedInviteUsesUpNothing(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	const often = "ivy@people.example"
	p := open(t)
	for i := range atOnceToOne {
		p.invited("to one address", fmt.Sprint("org", i), fmt.Sprint("person", i), often, true)
	}
	for range 2 * aDay {
		p.invited("one more to it", "org", "person", often, false)
	}
	for i := range aDay { // all of a day are left to the organization, and to the person
		p.invited("after them, by the organization", "org", fmt.Sprint("another", i), fmt.Sprintf("a%d@people.example", i), true)
	}
	for i := range aDay {
		p.invited("after them, by the person", fmt.Sprint("another", i), "person", fmt.Sprintf("b%d@people.example", i), true)
	}
	// What the person is refused for is not taken off the organization either.
	for range 2 * aDay {
		p.invited("by whoever has none left", "a further one", "person", "c@people.example", false)
	}
	for i := range aDay {
		p.invited("after them, by that organization", "a further one", fmt.Sprint("a third", i), fmt.Sprintf("d%d@people.example", i), true)
	}
}

// TestAFullOrganizationUsesUpNoInvite: what is refused for want of a place is not counted.
func TestAFullOrganizationUsesUpNoInvite(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	o := newTeam(t)
	o.places(2)
	for i := range 2 * aDay {
		o.then(o.at("/members/invite"), url.Values{"email": {fmt.Sprintf("a%d@people.example", i%2)}, "role": {"member"}}, 200, "You use 2 of 2 users", "The people you have keep their place.")
	}
	for i := range aDay {
		if _, said := o.a.takeInvite(o.id, o.ada.ID, fmt.Sprintf("a%d@people.example", i)); said != "" {
			t.Fatalf("ORG-AC11 number %d of the day is refused with %q", i+1, said)
		}
	}
}

// TestNoInviteLeadsToWhereOneIsAlready: the email of a member can become the invited one.
func TestNoInviteLeadsToWhereOneIsAlready(t *testing.T) { // ORG-AC10
	t.Parallel()
	x := newTabs(t)
	x.link(x.id, "mia2@people.example")
	x.link(x.other, "mia2@people.example")
	_, err := x.main.DB().Exec("UPDATE users SET username = 'mia2@people.example' WHERE id = ?", x.mia.ID)
	x.must(err)
	got, err := Places(x.main.Main, x.id, x.mia.ID)
	x.must(err)
	var menu []string
	for _, one := range got {
		menu = append(menu, fmt.Sprintf("%s invite=%v", one.Name, one.Invite))
	}
	if want := []string{"Acme invite=false", "Harbour invite=true"}; !slices.Equal(menu, want) {
		t.Errorf("ORG-AC10 the menu has %q, want %q", menu, want)
	}
}
