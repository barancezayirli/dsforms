package store

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// Leaving a waitlist, as the database keeps it (T40 of phase 4). What is expected comes from the
// epic's T40, from ACT-R20, R21, AC42 to AC46 of planning/specs/after-a-submit.md, and from E24,
// E37 to E40 and E53 to E57 of the design.

// signsUp is a sign-up to w1 a minute later, on a list without a limit.
func (b *box) signsUp(email string) Joined {
	b.t.Helper()
	b.later()
	return b.signsUpWith(email, NoLimit(), ThePerson)
}

func (b *box) signsUpWith(email string, a Allowance, by JoinedBy) Joined {
	b.t.Helper()
	j, err := b.TakeEntry(b.typedBy(email, by), a)
	b.must(err)
	return j
}

func (b *box) typedBy(email string, by JoinedBy) WaitlistEntry {
	return WaitlistEntry{ID: "of " + email + " at " + b.now.Format(time.TimeOnly), WaitlistID: "w1", Email: email,
		IP: visitor, CreatedAt: b.now, RawData: fmt.Sprintf(`{"name":"typed at %s"}`, b.now.Format("15:04")), By: by}
}

// onTheList puts these on w1, in this order.
func (b *box) onTheList(emails ...string) {
	b.t.Helper()
	for i, email := range emails {
		if j := b.signsUp(email); j != (Joined{Position: i + 1}) {
			b.t.Fatalf("%s signs up as number %d and is told %+v", email, i+1, j)
		}
	}
}

func (b *box) keyOf(email string) string {
	b.t.Helper()
	key, err := b.LeaveKey("w1", email)
	b.must(err)
	return key
}

// leaves has somebody leave w1 by their link, a minute later, and gives its key.
func (b *box) leaves(email string) (key string) {
	b.t.Helper()
	key = b.keyOf(email)
	b.must(b.Leave("w1", key, b.later()))
	return key
}

// getIt is who an email to everyone on w1 would go to now, in the order in which they joined.
// Nothing of it stays.
func (b *box) getIt() string {
	b.t.Helper()
	n, err := b.BroadcastToWaitlist(Broadcast{ID: "zz-asked", WaitlistID: "w1"}, nil)
	if errors.Is(err, ErrNobody) {
		return "nobody"
	}
	b.must(err)
	ds, err := b.NextPendingDeliveries(1000)
	b.must(err)
	var all []string
	for _, d := range ds {
		if d.BroadcastID == "zz-asked" {
			all = append(all, d.Email)
		}
	}
	slices.Reverse(all)
	if n != len(all) {
		b.t.Errorf("it says that it goes to %d, and there are %q", n, all)
	}
	b.must2("DELETE FROM broadcasts WHERE id = 'zz-asked'")
	return strings.Join(all, " ")
}

// onIt are the people that the page of w1 lists: "1 ada@x.example", and "2 ben@x.example left".
func (b *box) onIt() string {
	b.t.Helper()
	people, err := b.ListEntriesPaged("w1", 1000, 0)
	b.must(err)
	var all []string
	for _, e := range people {
		one := fmt.Sprint(e.Position, " ", e.Email)
		if !e.LeftAt.IsZero() {
			one += " left"
		}
		all = append(all, one)
	}
	return strings.Join(all, ", ")
}

func (b *box) hasLeft(email string) bool {
	b.t.Helper()
	left, err := b.Left("w1", email)
	b.must(err)
	return left
}

const (
	ada, ben, cem    = "ada@x.example", "ben@x.example", "cem@x.example"
	Hannah, inSmalls = "Hannah@x.example", "hannah@x.example"
)

func TestWhoLeavesStaysInTheListAndGetsNothingMore(t *testing.T) { // ACT-AC42, ACT-AC44, ACT-R21, E38, E57
	t.Parallel()
	b := inMemoryBox(t)
	for n := 1; n <= 54; n++ {
		b.signsUp(fmt.Sprintf("p%d@x.example", n))
	}
	when := map[int]time.Time{}
	for _, n := range []int{2, 17, 54} {
		b.leaves(fmt.Sprintf("p%d@x.example", n))
		when[n] = b.now
	}

	people, err := b.ListEntriesPaged("w1", 100, 0)
	b.must(err)
	if len(people) != 54 {
		t.Fatalf("ACT-AC42 the list has %d people, want all 54", len(people))
	}
	for i, e := range people {
		n := i + 1
		if e.Email != fmt.Sprintf("p%d@x.example", n) || e.Position != n || !e.LeftAt.Equal(when[n]) {
			t.Errorf("ACT-AC42 number %d is %s at %d, who left at %v; want when they left to be %v", n, e.Email, e.Position, e.LeftAt, when[n])
		}
	}
	all, err := b.ListEntries("w1")
	b.must(err)
	if len(all) != 54 || !all[0].LeftAt.Equal(when[54]) || !all[1].LeftAt.IsZero() {
		t.Errorf("ACT-AC42 what a download is made of has %d people, and doesn't say who left", len(all))
	}
	signups, err := b.CountEntries("w1")
	b.want("ACT-AC42 signups, as the page counts them", fmt.Sprint(signups, err), "54 <nil>")
	lists, err := b.ListWaitlists()
	b.must(err)
	for _, one := range lists {
		if one.ID == "w1" && one.EntryCount != 54 {
			t.Errorf("ACT-AC42 the waitlists say %d signups, want 54", one.EntryCount)
		}
	}
	nav, err := b.NavCounts(access.AllForms())
	b.must(err)
	b.want("ACT-AC42 the menu and agents count", nav.Waitlist, 54)

	b.want("ACT-AC42 an email goes to", len(strings.Fields(b.getIt())), 51)
	for _, shown := range []int{54, 52, 50} {
		n, err := b.BroadcastToWaitlist(Broadcast{ID: "b", WaitlistID: "w1"}, &shown)
		if n != 51 || !errors.Is(err, ErrCountChanged) {
			t.Errorf("ACT-AC45 a send to %d people says %d, %v; want 51 and that the number has changed", shown, n, err)
		}
	}
	shown := 51
	n, err := b.BroadcastToWaitlist(Broadcast{ID: "b", WaitlistID: "w1"}, &shown)
	b.want("ACT-AC42 a send to the 51", fmt.Sprint(n, err), "51 <nil>")

	next, err := b.NextPosition("w1")
	b.want("ACT-AC42 the next number is", fmt.Sprint(next, err), "55 <nil>")
	b.want("ACT-AC42 and who comes next gets it", b.signsUp("next@x.example"), Joined{Position: 55})
}

func TestLeavingTwiceIsLeavingOnce(t *testing.T) { // ACT-AC44, ACT-AC43
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, ben)
	key := b.leaves(ada)
	first := b.now
	b.must(b.Leave("w1", key, b.later()))
	b.now = b.now.AddDate(1, 0, 0)
	b.must(b.Leave("w1", key, b.now))
	people, err := b.ListEntriesPaged("w1", 9, 0)
	b.must(err)
	if len(people) != 2 || !people[0].LeftAt.Equal(first) {
		t.Errorf("ACT-AC44 after three times it is %+v, want that they left at %v", people, first)
	}
	b.want("ACT-AC44 an email goes to", b.getIt(), ben)

	// Two at the same moment, each from a program of its own.
	c, path := inFile(t)
	c.onTheList(ada, ben)
	key, at := c.keyOf(ada), c.later()
	leave := func(s *Store) error { return s.Leave("w1", key, at) }
	atOnce(c, path, leave, leave, leave, leave)
	c.want("ACT-AC44 after four at once", c.onIt(), "1 "+ada+" left, 2 "+ben)
}

func TestALinkIsMadeOnceAndForOnePerson(t *testing.T) { // ACT-R20, design §2
	t.Parallel()
	b, path := inFile(t)
	b.onTheList(ada, ben)
	_, err := b.TakeEntry(WaitlistEntry{ID: "elsewhere", WaitlistID: "w2", Email: ada}, NoLimit())
	b.must(err)

	// Two emails at the same moment, each from a program of its own.
	keys := make([]string, 6)
	var things []func(s *Store) error
	for i := range keys {
		things = append(things, func(s *Store) (err error) { keys[i], err = s.LeaveKey("w1", ada); return err })
	}
	atOnce(b, path, things...)
	for _, key := range keys {
		if key != keys[0] || key != b.keyOf(ada) {
			t.Fatalf("ACT-R20 emails at one moment have the links %q, want one", keys)
		}
	}
	other, err := b.LeaveKey("w2", ada)
	b.must(err)
	seen := map[string]bool{}
	for _, key := range []string{keys[0], b.keyOf(ben), other} {
		// 128 bits are 22 signs of an address at least, and none of them has to be written otherwise there.
		if !regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`).MatchString(key) {
			t.Errorf("ACT-R20 a key is %q, want 128 bits as an address takes them", key)
		}
		if seen[key] {
			t.Errorf("ACT-R20 two have the key %q", key)
		}
		seen[key] = true
	}

	b.leaves(ben)
	for _, who := range []string{ben, "nobody@x.example", ""} {
		if key, err := b.LeaveKey("w1", who); !errors.Is(err, ErrNotFound) || key != "" {
			t.Errorf("ACT-AC45 %q gets no email, and has the link %q (%v)", who, key, err)
		}
	}
	if _, err := b.LeaveKey("gone", ada); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-R20 a link of no list: %v", err)
	}
}

// TestWhoWaitsHasNoLink until they are let in: no email goes to them before.
func TestWhoWaitsHasNoLink(t *testing.T) { // ACT-R20
	t.Parallel()
	b := inMemoryBox(t)
	b.want("one over the limit", b.signsUpWith(ada, b.limits(0, 0), ThePerson), Joined{Position: 1, Waits: true})
	if key, err := b.LeaveKey("w1", ada); !errors.Is(err, ErrNotFound) || key != "" {
		t.Errorf("ACT-R20 who waits has the link %q (%v)", key, err)
	}
	b.letIn(1)
	b.leaves(ada)
	b.want("ACT-R20 let in, and left", b.onIt(), "1 "+ada+" left")
}

// wrongKeys is what is no link to leave w1, beside the key of somebody there.
func wrongKeys(b *box, key string) map[string][2]string {
	b.t.Helper()
	changed := key[:len(key)-1] + "a"
	if changed == key {
		changed = key[:len(key)-1] + "b"
	}
	return map[string][2]string{
		"cut": {"w1", key[:len(key)-1]}, "longer": {"w1", key + "a"}, "changed": {"w1", changed}, "none": {"w1", ""},
		"in the other letters": {"w1", strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r - 32
			} else if r >= 'A' && r <= 'Z' {
				return r + 32
			}
			return r
		}, key)},
		"signs that stand for any": {"w1", "%"}, "as many of them": {"w1", strings.Repeat("_", len(key))}, "a star": {"w1", "*"},
		"a query": {"w1", "' OR '1'='1"}, "of another list": {"w2", key}, "of no list": {"gone", key}, "without a list": {"", key},
	}
}

func TestAWrongLinkLeavesNothing(t *testing.T) { // ACT-AC43, E40
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, ben, cem)
	_, err := b.TakeEntry(WaitlistEntry{ID: "elsewhere", WaitlistID: "w2", Email: ada}, NoLimit())
	b.must(err)
	key := b.keyOf(ada)
	b.keyOf(ben) // cem has none yet: an empty key is nobody's
	for what, wrong := range wrongKeys(b, key) {
		if err := b.Leave(wrong[0], wrong[1], b.later()); !errors.Is(err, ErrNotFound) {
			t.Errorf("ACT-AC43 a link that is %s: %v, want that nobody has it", what, err)
		}
	}
	b.want("ACT-AC43 after them an email goes to", b.getIt(), ada+" "+ben+" "+cem)

	b.must(b.Leave("w1", key, b.later()))
	for what, wrong := range wrongKeys(b, key) {
		if err := b.JoinAgain(wrong[0], wrong[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("ACT-AC43 joining again by a link that is %s: %v, want that nobody has it", what, err)
		}
	}
	b.want("ACT-AC43 after them an email goes to", b.getIt(), ben+" "+cem)

	// Of somebody removed, and of a list that is gone.
	bens := b.keyOf(ben)
	people, err := b.ListEntriesPaged("w1", 9, 0)
	b.must(err)
	b.must(b.DeleteEntry("w1", people[1].ID))
	if err := b.Leave("w1", bens, b.later()); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-AC43 the link of somebody removed: %v", err)
	}
	cems := b.keyOf(cem)
	b.must(b.DeleteWaitlist("w1"))
	if err := errors.Join(b.Leave("w1", cems, b.later()), b.JoinAgain("w1", key)); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-AC43 the links of a list that is gone: %v", err)
	}
}

// bothSpellings is a list from before the two were one person: Hannah@ is number 1 and hannah@
// number 3.
func bothSpellings(b *box) {
	b.t.Helper()
	b.onTheList(Hannah, ben)
	b.must2("INSERT INTO waitlist_entries (id, waitlist_id, email, data) VALUES ('second', 'w1', '" + inSmalls + "', '{}')")
	b.want("the old list", b.onIt(), "1 "+Hannah+", 2 "+ben+", 3 "+inSmalls)
}

func TestTwoSpellingsLeaveTogetherAndTheOlderComesBack(t *testing.T) { // ACT-R21, E38, E39
	t.Parallel()
	for _, link := range []string{Hannah, inSmalls} {
		for way, back := range map[string]func(b *box, keys [2]string){
			"signing up as typed first":   func(b *box, _ [2]string) { b.want("told", b.signsUp(Hannah), Joined{Position: 1, Back: true}) },
			"signing up in small letters": func(b *box, _ [2]string) { b.want("told", b.signsUp(inSmalls), Joined{Position: 1, Back: true}) },
			"signing up in capitals": func(b *box, _ [2]string) {
				b.want("told", b.signsUp(strings.ToUpper(Hannah)), Joined{Position: 1, Back: true})
			},
			"joining again, the older link": func(b *box, keys [2]string) { b.must(b.JoinAgain("w1", keys[0])) },
			"joining again, the newer link": func(b *box, keys [2]string) { b.must(b.JoinAgain("w1", keys[1])) },
		} {
			t.Run(way+" after "+link, func(t *testing.T) {
				t.Parallel()
				b := inMemoryBox(t)
				bothSpellings(b)
				keys := [2]string{b.keyOf(Hannah), b.keyOf(inSmalls)}
				if keys[0] == keys[1] { // or it ends with whichever row the owner removes
					t.Error("ACT-R21 the two spellings have one link between them")
				}
				b.leaves(link)
				b.want("ACT-R21 one link is used, and an email goes to", b.getIt(), ben)
				for _, spelled := range []string{Hannah, inSmalls, strings.ToUpper(Hannah)} {
					b.want("ACT-R21 "+spelled+" has left", b.hasLeft(spelled), true)
				}
				back(b, keys)
				b.want("ACT-R21 they are back, and an email goes to", b.getIt(), Hannah+" "+ben)
				b.want("ACT-R21 in the list are", b.onIt(), "1 "+Hannah+", 2 "+ben+", 3 "+inSmalls+" left")
				for _, spelled := range []string{Hannah, inSmalls} {
					b.want("ACT-R21 "+spelled+" has left", b.hasLeft(spelled), false)
				}
				b.want("ACT-R21 on it already", b.signsUp(inSmalls), Joined{Position: 1, Already: true})
				// The email that has the newer link is still in somebody's mailbox.
				b.must(b.Leave("w1", keys[1], b.later()))
				b.want("ACT-R21 left by the link of the newer, and an email goes to", b.getIt(), ben)
			})
		}
	}
	// Nothing but A to Z is folded.
	b := inMemoryBox(t)
	b.onTheList("jürgen@x.example", "JÜRGEN@x.example")
	b.leaves("jürgen@x.example")
	b.want("ACT-R21 with a letter that is another one", b.getIt(), "JÜRGEN@x.example")
}

func TestWhatWaitsToGoToWhoLeavesGoesWithThem(t *testing.T) { // ACT-AC45, E53, E38
	t.Parallel()
	fill := func(t *testing.T) (b *box, key string) {
		b = inMemoryBox(t)
		bothSpellings(b)
		_, err := b.TakeEntry(WaitlistEntry{ID: "elsewhere", WaitlistID: "w2", Email: Hannah}, NoLimit())
		b.must(err)
		for id, list := range map[string]string{"going": "w1", "started": "w1", "tried": "w1", "over": "w1", "other": "w2"} {
			_, err := b.BroadcastToWaitlist(Broadcast{ID: id, WaitlistID: list}, nil)
			b.must(err)
		}
		b.must2("UPDATE deliveries SET status = 'sent' WHERE broadcast_id = 'over'")
		b.must2("UPDATE deliveries SET error = '451 later', attempts = 1 WHERE broadcast_id = 'tried'")
		for _, id := range idsWhere(b, "broadcast_id = 'started'") {
			ok, err := b.StartDelivery(id)
			b.must(err)
			b.want("the start of an email", ok, true)
		}
		return b, b.keyOf(Hannah)
	}
	b, key := fill(t)
	started := idsWhere(b, "broadcast_id = 'started' AND email <> '"+ben+"'")
	b.must(b.Leave("w1", key, b.later()))
	if got, want := strings.Join(emailsOf(t, b.Store), ", "), strings.Join([]string{
		"going " + ben + " pending", "other " + Hannah + " pending",
		"over " + Hannah + " sent", "over " + ben + " sent", "over " + inSmalls + " sent",
		"started " + ben + " failed", "tried " + ben + " pending",
	}, ", "); got != want {
		t.Errorf("ACT-AC45 after one left the emails are\n%s\nwant\n%s", got, want)
	}
	for id, total := range map[string]int{"going": 1, "tried": 1, "over": 3} {
		sum, err := b.GetBroadcastSummary(id)
		b.must(err)
		b.want("ACT-AC45 people that "+id+" is for", sum.Total, total)
	}

	// The mail server had theirs. Whatever it answers then, nothing is tried again.
	for i, answer := range []func(id string) error{
		func(id string) error { return b.MarkDeliveryFailed(id, "451 later", 3, time.Time{}) }, b.ReturnDelivery,
	} {
		b.must(answer(started[i]))
	}
	b.must(b.MarkDeliverySent(started[0]))
	pending, err := b.NextPendingDeliveries(100)
	b.must(err)
	for _, d := range pending {
		if d.BroadcastID != "other" && d.Email != ben {
			t.Errorf("ACT-AC45 %s left while the mail server had it, and it goes there again", d.Email)
		}
	}

	// All of it, or nothing: whichever of the tables can't be written.
	for table, refuse := range map[string]string{"waitlist_entries": "UPDATE", "deliveries": "DELETE"} {
		b, key := fill(t)
		before, list := emailsOf(t, b.Store), b.onIt()
		b.must2(fmt.Sprintf("CREATE TRIGGER refuses BEFORE %s ON %s BEGIN SELECT raise(ABORT, 'refused'); END", refuse, table))
		if err := b.Leave("w1", key, b.later()); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("ACT-AC44 %s can't be written, and leaving says %v", table, err)
		}
		if got := emailsOf(t, b.Store); !slices.Equal(got, before) || b.onIt() != list {
			t.Errorf("ACT-AC44 %s can't be written, and the emails are %q", table, got)
		}
		b.must2("DROP TRIGGER refuses")
		b.must(b.Leave("w1", key, b.later()))
		b.want("ACT-AC44 the same later, and an email goes to", b.getIt(), ben)
	}
}

// idsWhere are the deliveries of which this is true.
func idsWhere(b *box, is string) []string {
	b.t.Helper()
	all := value(b.t, b.Store, "SELECT coalesce(group_concat(id, ' '), '') FROM (SELECT id FROM deliveries WHERE "+is+" ORDER BY rowid)")
	return strings.Fields(all)
}

func TestAConfirmationThatIsOwedGoesToNobodyWhoLeft(t *testing.T) { // ACT-AC45, ACT-AC46, E53
	t.Parallel()
	owed := func(b *box) string {
		ids, _, err := b.OwedEntries(0)
		b.must(err)
		return fmt.Sprint(len(ids))
	}
	for _, claimed := range []bool{false, true} {
		b := inMemoryBox(t)
		b.onTheList(ada)
		id := value(t, b.Store, "SELECT id FROM waitlist_entries")
		b.must(b.OweConfirmation(id))
		key := b.keyOf(ada)
		if claimed {
			_, mine, err := b.ClaimEntry(id, b.now, 9)
			b.must(err)
			b.want("the claim", mine, true)
		}
		b.must(b.Leave("w1", key, b.later()))
		b.want("ACT-AC45 owed after leaving", owed(b), "0")
		_, mine, err := b.ClaimEntry(id, b.now.Add(time.Hour), 9)
		b.must(err)
		b.want("ACT-AC45 somebody may send it", mine, false)
		if claimed { // the mail server answers whoever had it by then
			_, err := b.EntryFailed(id)
			b.must(err)
			b.must(b.OweConfirmation(id))
			b.want("ACT-AC45 owed after the answer", owed(b), "0")
		}
		b.must(b.JoinAgain("w1", key))
		b.want("ACT-AC46 owed after joining again", owed(b), "0")
	}
}

func TestSigningUpAgainIsBackInTheOldPlace(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	b := inMemoryBox(t)
	month := b.now.Format("2006-01")
	b.want("the first", b.signsUpWith(ada, b.limits(2, 0), ThePerson), Joined{Position: 1})
	b.later()
	b.want("the second", b.signsUpWith(ben, b.limits(2, 0), ThePerson), Joined{Position: 2})
	kept := func() string {
		return value(t, b.Store, "SELECT id || ' ' || email || ' ' || data || ' ' || ip || ' ' || created_at FROM waitlist_entries ORDER BY rowid LIMIT 1")
	}
	before, key := kept(), b.leaves(ada)
	b.later()
	// The month is full, and a stranger can type it too.
	b.want("ACT-AC46 the website is told what a new person is", b.signsUpWith("ADA@x.example", b.limits(2, 0), ThePerson), Joined{Position: 1, Back: true})
	b.want("ACT-AC46 what was typed the first time", kept(), before)
	b.want("ACT-AC46 the list", b.onIt(), "1 "+ada+", 2 "+ben)
	b.want("ACT-AC46 an email goes to", b.getIt(), ada+" "+ben)
	tally, err := b.Tally(month)
	b.must(err)
	b.want("ACT-AC46 what the plan counts", tally, Tally{Accepted: 2})
	b.want("ACT-AC46 how many wait", b.waiting(), 0)
	b.want("ACT-AC46 the link of the emails they have", b.keyOf(ada), key)
	b.want("ACT-AC46 once more", b.signsUpWith(ada, b.limits(2, 0), ThePerson), Joined{Position: 1, Already: true})
	b.must(b.Leave("w1", key, b.later()))
	b.want("ACT-AC46 left again, an email goes to", b.getIt(), ben)

	// Two at the same moment: one of them is the one who is back, so one confirmation goes out.
	c, path := inFile(t)
	c.onTheList(ada, ben)
	c.leaves(ada)
	c.later()
	told := make([]Joined, 6)
	var things []func(s *Store) error
	for i := range told {
		things = append(things, func(s *Store) (err error) {
			told[i], err = s.TakeEntry(c.typedBy([]string{ada, "Ada@x.example"}[i%2], ThePerson), NoLimit())
			return err
		})
	}
	atOnce(c, path, things...)
	back := 0
	for _, j := range told {
		if j == (Joined{Position: 1, Back: true}) {
			back++
		} else if j != (Joined{Position: 1, Already: true}) {
			t.Errorf("ACT-AC46 one of six at once is told %+v", j)
		}
	}
	c.want("ACT-AC46 of six at once are back", back, 1)
	c.want("ACT-AC46 the list", c.onIt(), "1 "+ada+", 2 "+ben)
}

func TestJoiningAgainReachesNoSendingUnderWay(t *testing.T) { // ACT-AC46
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, ben)
	_, err := b.BroadcastToWaitlist(Broadcast{ID: "going", WaitlistID: "w1"}, nil)
	b.must(err)
	key := b.leaves(ada)
	for range 2 {
		b.must(b.JoinAgain("w1", key))
	}
	b.want("ACT-AC46 back in the old place", b.onIt(), "1 "+ada+", 2 "+ben)
	b.want("ACT-AC46 the sending under way", strings.Join(emailsOf(t, b.Store), ", "), "going "+ben+" pending")
	b.want("ACT-AC46 the next one goes to", b.getIt(), ada+" "+ben)
	b.want("ACT-AC46 they have left", b.hasLeft(ada), false)
	b.must(b.JoinAgain("w1", b.keyOf(ben))) // who never left stays
	b.want("ACT-AC46 the list", b.onIt(), "1 "+ada+", 2 "+ben)
}

// everyWord is every value of every table but those of what was sent, which stays as what happened.
func everyWord(b *box) string {
	b.t.Helper()
	columns := value(b.t, b.Store, `SELECT group_concat('SELECT group_concat(quote("' || c.name || '")) FROM "' || t.name || '"', ' UNION ALL ')
		FROM sqlite_master t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND t.name NOT LIKE 'sqlite!_%' ESCAPE '!' AND t.name NOT LIKE 'submissions!_fts%' ESCAPE '!' AND t.name <> 'deliveries'`)
	return strings.ToLower(value(b.t, b.Store, "SELECT group_concat(x) FROM (SELECT 1 AS x UNION ALL "+columns+")"))
}

func TestWhoLeftAndIsRemovedIsAddedByNoStep(t *testing.T) { // ACT-R21, E55, E24
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, Hannah, ben)
	key := b.leaves(Hannah)
	removes := func(position int) {
		t.Helper()
		people, err := b.ListEntriesPaged("w1", 9, 0)
		b.must(err)
		b.must(b.DeleteEntry("w1", people[position-1].ID))
	}
	if !strings.Contains(everyWord(b), inSmalls) {
		t.Fatal("the address isn't found while it is there, so this tests nothing")
	}
	removes(2)
	b.want("ACT-R21 the list", b.onIt(), "1 "+ada+", 2 "+ben)
	for _, gone := range []string{inSmalls, "hannah", key} {
		if strings.Contains(everyWord(b), strings.ToLower(gone)) {
			t.Errorf("ACT-R21 the owner removed them, and %q is still stored", gone)
		}
	}
	if err := errors.Join(b.Leave("w1", key, b.later()), b.JoinAgain("w1", key)); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-R21 the link of somebody removed: %v", err)
	}
	for _, spelled := range []string{Hannah, inSmalls, "HANNAH@X.example"} {
		b.want("ACT-R21 "+spelled+" has left", b.hasLeft(spelled), true)
		b.want("ACT-R21 a step adds "+spelled, b.signsUpWith(spelled, NoLimit(), AStep), Joined{Left: true})
	}
	b.want("ACT-R21 the list after the steps", b.onIt(), "1 "+ada+", 2 "+ben)
	left, err := b.Left("w2", Hannah)
	b.want("ACT-R21 left another list", fmt.Sprint(left, err), "false <nil>")

	b.want("ACT-R21 signing up makes them a new person", b.signsUp(inSmalls), Joined{Position: 3})
	b.want("ACT-R21 they have left", b.hasLeft(Hannah), false)
	b.want("ACT-R21 a step finds them there", b.signsUpWith(Hannah, NoLimit(), AStep), Joined{Position: 3, Already: true})
	if b.keyOf(inSmalls) == key {
		t.Error("ACT-R21 the new person has the link of the old one")
	}

	// Who is removed and had not left is nobody's to remember.
	removes(1)
	b.want("ACT-R21 removed without having left", b.hasLeft(ada), false)
	b.want("ACT-R21 a step adds them anew", b.signsUpWith(ada, NoLimit(), AStep), Joined{Position: 3})

	// And nothing of it is kept for a list that is gone.
	b.leaves(ben)
	removes(1)
	b.want("ACT-R21 removed after leaving", b.hasLeft(ben), true)
	removes(1)
	b.want("ACT-R21 signed up again, and removed without having left since", b.hasLeft(Hannah), false)
	b.must(b.DeleteWaitlist("w1"))
	b.must(b.CreateWaitlist(Waitlist{ID: "w1", Name: "Another"}))
	b.want("ACT-R21 left a list that is gone", b.hasLeft(ben), false)
}

// TestBothSpellingsAreRemovedOneByOne: the owner removes one of the two, and the other one, who
// left with it, is still there and still out.
func TestBothSpellingsAreRemovedOneByOne(t *testing.T) { // ACT-R21, E55
	t.Parallel()
	b := inMemoryBox(t)
	bothSpellings(b)
	b.leaves(inSmalls)
	b.must(b.DeleteEntry("w1", "second"))
	b.want("ACT-R21 an email goes to", b.getIt(), ben)
	b.want("ACT-R21 the list", b.onIt(), "1 "+Hannah+" left, 2 "+ben)
	b.want("ACT-R21 a step adds nobody", b.signsUpWith(inSmalls, NoLimit(), AStep), Joined{Left: true})
	b.want("ACT-R21 they come back in the old place", b.signsUp(inSmalls), Joined{Position: 1, Back: true})
	b.want("ACT-R21 they have left", b.hasLeft(inSmalls), false)
	b.want("ACT-R21 an email goes to", b.getIt(), Hannah+" "+ben)

	// Back by the link, they are nobody who left, also once the owner removes them.
	b = inMemoryBox(t)
	bothSpellings(b)
	key := b.leaves(inSmalls)
	b.must(b.DeleteEntry("w1", "of "+Hannah+" at "+value(t, b.Store, "SELECT time(created_at) FROM waitlist_entries WHERE email = '"+Hannah+"'")))
	b.must(b.JoinAgain("w1", key))
	b.want("ACT-R21 back by the link, an email goes to", b.getIt(), ben+" "+inSmalls)
	b.must(b.DeleteEntry("w1", "second"))
	b.want("ACT-R21 removed after they came back", b.hasLeft(Hannah), false)
	b.want("ACT-R21 a step adds them anew", b.signsUpWith(Hannah, NoLimit(), AStep), Joined{Position: 2})
}

func TestAStepNeverBringsBackWhoLeft(t *testing.T) { // ACT-R21, E24, for T37
	t.Parallel()
	b, path := inFile(t)
	b.onTheList(ada, ben)
	key := b.leaves(ada)
	before := b.onIt()
	for _, spelled := range []string{ada, "ADA@X.EXAMPLE"} {
		b.want("ACT-R21 a step adds "+spelled, b.signsUpWith(spelled, NoLimit(), AStep), Joined{Left: true})
	}
	b.want("ACT-R21 the list", b.onIt(), before)
	b.want("ACT-R21 a step finds who is there", b.signsUpWith(ben, NoLimit(), AStep), Joined{Position: 2, Already: true})
	b.want("ACT-R21 and adds who is new", b.signsUpWith(cem, NoLimit(), AStep), Joined{Position: 3})

	// They leave just while steps are at it: whichever is first, they are out in the end.
	b.must(b.JoinAgain("w1", key))
	at := b.later()
	step := func(s *Store) error { _, err := s.TakeEntry(b.typedBy(ada, AStep), NoLimit()); return err }
	leave := func(s *Store) error { return s.Leave("w1", key, at) }
	atOnce(b, path, step, leave, step, step)
	b.want("ACT-R21 an email goes to", b.getIt(), ben+" "+cem)
}
