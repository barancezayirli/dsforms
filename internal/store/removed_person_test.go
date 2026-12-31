package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// emailsOf are the deliveries of every email, as "b1 a@x.com sent".
func emailsOf(t *testing.T, s *Store) (out []string) {
	t.Helper()
	rows, err := s.DB().Query("SELECT broadcast_id || ' ' || email || ' ' || status FROM deliveries ORDER BY broadcast_id, email")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		out = append(out, one)
	}
	return out
}

func TestWhatStillWaitsForARemovedPersonGoesWithThem(t *testing.T) { // GRD-AC27, decided for T13: A5
	t.Parallel()
	// Two waitlists with the same two people. Of w1 one email is under way and one is over.
	fill := func() *Store {
		s := mustNew(t)
		for _, list := range []string{"w1", "w2"} {
			if err := s.CreateWaitlist(Waitlist{ID: list, Name: list}); err != nil {
				t.Fatal(err)
			}
			for _, who := range []string{"a", "b"} {
				if _, err := s.TakeEntry(WaitlistEntry{ID: list + who, WaitlistID: list, Email: who + "@x.com", RawData: `{}`}, NoLimit()); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, b := range []Broadcast{{ID: "going", WaitlistID: "w1"}, {ID: "over", WaitlistID: "w1"}, {ID: "failed", WaitlistID: "w1"}, {ID: "other", WaitlistID: "w2"}} {
			if _, err := s.BroadcastToWaitlist(b, nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.DB().Exec("UPDATE deliveries SET status = CASE broadcast_id WHEN 'over' THEN 'sent' ELSE 'failed' END WHERE broadcast_id IN ('over', 'failed')"); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := fill()
	before := emailsOf(t, s)
	if err := s.DeleteEntry("w2", "w1a"); !errors.Is(err, ErrNotFound) || !slices.Equal(emailsOf(t, s), before) {
		t.Errorf("a person of another waitlist: %v, and the emails are %q", err, emailsOf(t, s))
	}
	if err := s.DeleteEntry("w1", "w1a"); err != nil {
		t.Fatal(err)
	}
	// What they were sent before stays a number, without their address (TestNothingOfARemovedPersonStays).
	want := slices.DeleteFunc(slices.Clone(before), func(one string) bool { return one == "going a@x.com pending" })
	for i, one := range want {
		if !strings.HasPrefix(one, "other ") {
			want[i] = strings.Replace(one, " a@x.com ", "  ", 1)
		}
	}
	if got := emailsOf(t, s); !slices.Equal(got, want) {
		t.Errorf("GRD-AC27 after a person is removed the emails are\n%q\nwant\n%q", got, want)
	}
	if sum, err := s.GetBroadcastSummary("going"); err != nil || sum.Total != 1 || sum.Pending != 1 {
		t.Errorf("GRD-AC27 the email under way is %+v (%v), want one person, who waits", sum, err)
	}

	// Both go, or neither: whichever of the two tables can't be written.
	for _, write := range []string{"DELETE ON waitlist_entries", "DELETE ON deliveries", "UPDATE ON deliveries"} {
		s := fill()
		if _, err := s.DB().Exec("CREATE TRIGGER refuses BEFORE " + write + " BEGIN SELECT raise(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteEntry("w1", "w1a"); err == nil {
			t.Errorf("GRD-AC27 no %s is let through, and the person counts as removed", write)
		}
		if n, err := s.CountEntries("w1"); err != nil || n != 2 || !slices.Equal(emailsOf(t, s), before) {
			t.Errorf("GRD-AC27 no %s is let through: %d people are left, and the emails are %q; want all as before (%v)", write, n, emailsOf(t, s), err)
		}
	}
}

// writesToAll makes an email to everyone on w1, and gives its deliveries by address.
func (b *box) writesToAll(id string) map[string]string {
	b.t.Helper()
	_, err := b.BroadcastToWaitlist(Broadcast{ID: id, WaitlistID: "w1", Subject: "News " + id, Body: "Soon."}, nil)
	b.must(err)
	all, err := b.NextPendingDeliveries(1000)
	b.must(err)
	of := map[string]string{}
	for _, d := range all {
		if d.BroadcastID == id {
			of[d.Email] = d.ID
		}
	}
	return of
}

// record is what the pages say of an email: how many it was for, and how many were sent, failed and wait.
func (b *box) record(id string) string {
	b.t.Helper()
	sum, err := b.GetBroadcastSummary(id)
	b.must(err)
	return fmt.Sprintf("of %d: %d sent, %d failed, %d waiting", sum.Total, sum.Sent, sum.Failed, sum.Pending)
}

// givenUp has an email to somebody given up, for a reason that names them, as many mail servers do.
func (b *box) givenUp(delivery, email string) {
	b.t.Helper()
	b.must(b.MarkDeliveryFailed(delivery, "The mail server said: 550 5.1.1 <"+strings.ToUpper(email)+">: no such user", 1, time.Time{}))
}

// isNowhere fails if a table holds one of these words.
func (b *box) isNowhere(when string, words ...string) {
	b.t.Helper()
	if where := dbfail.Holding(b.t, b.DB(), words...); len(where) > 0 {
		b.t.Errorf("LCH-R3 %s, %q still stands in %q", when, words, where)
	}
}

func TestNothingOfARemovedPersonStays(t *testing.T) { // LCH-R3
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, ben, cem)
	b.must2("UPDATE waitlist_entries SET data = '{\"name\":\"Zz Lovelace\"}' WHERE email = '" + ada + "'")
	sent, failed, half := b.writesToAll("sent"), b.writesToAll("failed"), b.writesToAll("half")
	for _, who := range []string{ada, ben, cem} {
		b.must(b.MarkDeliverySent(sent[who]))
		b.givenUp(failed[who], who)
	}
	b.must(b.MarkDeliveryFailed(half[ada], "450 <"+ada+"> try again later", 3, time.Time{})) // it waits for its next try
	b.must(b.MarkDeliverySent(half[ben]))
	started, err := b.StartDelivery(half[cem]) // the mail server has it at this moment
	b.must(err)
	b.want("it is under way", started, true)
	if len(dbfail.Holding(t, b.DB(), ada, "Zz Lovelace")) < 4 {
		t.Fatal("she stands in no more than a few places, so this tests little")
	}

	b.removed(ada)
	b.isNowhere("once she is removed", ada, "Zz Lovelace")
	b.want("LCH-R3 the record of what was sent", b.record("sent"), "of 3: 3 sent, 0 failed, 0 waiting")
	b.want("LCH-R3 the record of what failed", b.record("failed"), "of 3: 0 sent, 3 failed, 0 waiting")
	b.want("LCH-R3 the record of what is under way", b.record("half"), "of 2: 1 sent, 0 failed, 1 waiting")
	tries, err := b.FailedTries("failed")
	b.must(err)
	b.want("LCH-R3 after how many tries they were given up", tries, 1)

	// The answer of the mail server comes after he was removed: he is neither tried again nor written down.
	b.removed(cem)
	b.must(b.MarkDeliveryFailed(half[cem], "450 <"+cem+"> try again later", 3, time.Time{}))
	b.isNowhere("once the answer for him came", cem)
	waits, err := b.HasPendingDeliveries("half")
	b.must(err)
	b.want("LCH-R3 whether anybody still waits", waits, false)
	b.want("LCH-R3 the record of what was under way", b.record("half"), "of 1: 1 sent, 0 failed, 0 waiting")
	b.want("LCH-R3 the record with two of them gone", b.record("failed"), "of 3: 0 sent, 3 failed, 0 waiting")

	// Whoever is still on the list has their record as it was.
	left, err := b.ListFailedDeliveries("failed", 10)
	b.must(err)
	var named []string
	for _, d := range left {
		if d.Email != "" || strings.Contains(strings.ToLower(d.Error), ben) {
			named = append(named, d.Email+" "+d.Error)
		}
	}
	b.want("LCH-R3 whom the record names", named, []string{ben + " The mail server said: 550 5.1.1 <" + strings.ToUpper(ben) + ">: no such user"})
}

// TestARemovedPersonGoesUnderEverySpelling: they left, signed up again with other capitals, and are removed after that.
func TestARemovedPersonGoesUnderEverySpelling(t *testing.T) { // LCH-R3, ACT-R21
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(Hannah, ben)
	first := b.writesToAll("first")
	b.must(b.MarkDeliverySent(first[Hannah]))
	b.leaves(Hannah)
	b.signsUp(inSmalls)
	for who, id := range b.writesToAll("second") {
		b.givenUp(id, who)
	}
	for _, e := range strings.Split(b.onIt(), ", ") {
		if _, email, _ := strings.Cut(e, " "); strings.EqualFold(strings.TrimSuffix(email, " left"), Hannah) {
			b.removed(strings.TrimSuffix(email, " left"))
		}
	}
	b.isNowhere("once she is removed", inSmalls)
	b.want("LCH-R3 the first email", b.record("first"), "of 2: 1 sent, 0 failed, 1 waiting")
	b.want("LCH-R3 the second email", b.record("second"), "of 2: 0 sent, 2 failed, 0 waiting")

	// On an old list two spellings can stand. One is taken off, and the other keeps its place and its record.
	b = inMemoryBox(t)
	b.onTheList(Hannah, ben)
	b.alsoAs(inSmalls)
	for who, id := range b.writesToAll("both") {
		if who != ben {
			b.must(b.MarkDeliverySent(id))
		}
	}
	b.removed(Hannah)
	b.want("LCH-R3 whom the email to both names", emailsOf(t, b.Store), []string{"both  sent", "both " + ben + " pending", "both " + inSmalls + " sent"})
}

// TestWhoIsRemovedStaysInTheRecordsOfOtherLists, which they are still on.
func TestWhoIsRemovedStaysInTheRecordsOfOtherLists(t *testing.T) { // LCH-R3
	t.Parallel()
	b := inMemoryBox(t)
	b.onTheList(ada, ben)
	_, err := b.TakeEntry(WaitlistEntry{ID: "other", WaitlistID: "w2", Email: ada, RawData: "{}", CreatedAt: b.now}, NoLimit())
	b.must(err)
	_, err = b.BroadcastToWaitlist(Broadcast{ID: "of-w2", WaitlistID: "w2", Subject: "News", Body: "Soon."}, nil)
	b.must(err)
	b.must2("UPDATE deliveries SET status = 'sent'")
	for _, id := range b.writesToAll("of-w1") {
		b.must(b.MarkDeliverySent(id))
	}
	b.removed(ada)
	b.want("LCH-R3 the records", emailsOf(t, b.Store), []string{"of-w1  sent", "of-w1 " + ben + " sent", "of-w2 " + ada + " sent"})
}

// TestWhoSignsUpAgainAfterBeingRemovedBeginsAnew: what was sent before stays nobody's, and the next email reaches them.
func TestWhoSignsUpAgainAfterBeingRemovedBeginsAnew(t *testing.T) { // LCH-R3, GRD-AC27
	t.Parallel()
	for _, left := range []bool{false, true} { // removed after they had left by themselves
		b := inMemoryBox(t)
		b.onTheList(ada, ben)
		for _, id := range b.writesToAll("before") {
			b.must(b.MarkDeliverySent(id))
		}
		if left {
			b.leaves(ada)
		}
		b.removed(ada)
		b.signsUp(ada)
		b.want("LCH-R3 the email from before", emailsOf(t, b.Store), []string{"before  sent", "before " + ben + " sent"})
		b.want("LCH-R3 who gets the next one", b.getIt(), ben+" "+ada)
		b.removed(ada)
		b.isNowhere("removed once more", ada)
	}
}
