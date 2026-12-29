package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// What the owner sees of who left a waitlist: waitlist.list, waitlist.people.unsub, waitlist.write
// and the download, each as in planning/design.

// everyoneLeft is what stands where the button to send would be, once nobody is left to get it.
const everyoneLeft = "Everyone on this list has unsubscribed."

// whoLeft is a waitlist w1 with 54 people, three of whom left: the second, the fifth and the last.
func whoLeft(t *testing.T, s *store.Store) (left []string) {
	t.Helper()
	aWaitlist(t, s, "w1", "Workshop places", 54)
	for _, n := range []int{2, 5, 54} {
		left = append(left, fmt.Sprintf("p%d@example.com", n))
	}
	leavesAll(t, s, left...)
	return left
}

// leavesAll takes these people off the emails of w1.
func leavesAll(t *testing.T, s *store.Store, who ...string) (keys []string) {
	t.Helper()
	for _, email := range who {
		key, err := s.LeaveKey("w1", email)
		if err == nil {
			keys, err = append(keys, key), s.Leave("w1", key, time.Now())
		}
		if err != nil {
			t.Fatal(email, err)
		}
	}
	return keys
}

func TestTheOwnerSeesWhoLeft(t *testing.T) { // ACT-AC42, E57, waitlist.list, waitlist.people.unsub
	t.Parallel()
	r, s := testRouter(t)
	left := whoLeft(t, s)
	aWaitlist(t, s, "w2", "Spring open day", 27)
	v := admin(t, r)
	lists := must(t, v.get("/admin/waitlists"), 200)
	lists.saysAll(t, "ACT-AC42", "2 waitlists · 81 signups", "signups 54 unsubscribed 3", "signups 27 unsubscribed 0")

	tagged := map[string]bool{}
	for _, at := range []string{"/admin/waitlists/w1", "/admin/waitlists/w1?page=2", "/admin/waitlists/w1?page=3"} {
		page := must(t, v.get(at), 200)
		page.saysAll(t, "ACT-AC42", "Signups 54 in all", "Unsubscribed 3 get no more emails")
		_, rows := listRows(page, personLink)
		for id, row := range rows {
			n := strings.TrimPrefix(id, "w1-")
			tagged["p"+n+"@example.com"] = strings.Contains(row.words, "unsubscribed")
			if !strings.Contains(row.words, "p"+n+"@example.com") || !strings.Contains(row.words, "#"+n) {
				t.Errorf("ACT-AC42 the row of person %s is %q, want their address and their number", n, row.words)
			}
		}
	}
	if len(tagged) != 54 {
		t.Errorf("ACT-AC42 the list has %d people, want all 54", len(tagged))
	}
	for who, is := range tagged {
		if is != slices.Contains(left, who) {
			t.Errorf("ACT-AC42 %s has the mark: %v, want %v", who, is, !is)
		}
	}
	nobody := must(t, v.get("/admin/waitlists/w2"), 200)
	nobody.saysAll(t, "ACT-AC42", "Unsubscribed 0 get no more emails")

	// The next is number 55, and the counts of the menu and of an agent are of all who signed up.
	next := writes(t, r, 1, "/w/w1", asJSON, url.Values{"email": {"next@example.com"}}.Encode())
	if next.status != 200 || !strings.Contains(next.body, `"position":55`) {
		t.Errorf("ACT-AC42 the next one is answered %d %s, want number 55", next.status, next.body)
	}
	home := must(t, v.get("/admin"), 200)
	home.saysAll(t, "ACT-AC42", "Waitlist 82")
}

func TestWritingToEveryoneLeavesOutWhoLeft(t *testing.T) { // ACT-AC42, waitlist.write
	t.Parallel()
	r, s, _, _ := mailRouter(t)
	left := whoLeft(t, s)
	aWaitlist(t, s, "w2", "Spring open day", 2)
	v := admin(t, r)
	page := must(t, v.get(writeTo), 200)
	page.saysAll(t, "ACT-AC42", "3 people unsubscribed and get nothing.")
	if !slices.Contains(buttonsOf(mainOf(page)), "Send to 51 people") {
		t.Errorf("ACT-AC42 the page has the buttons %q, want one that sends to 51 people", buttonsOf(mainOf(page)))
	}
	if title, _ := questionBefore(page, writeTo); title != "Send to 51 people?" {
		t.Errorf("ACT-AC42 before it is sent it is asked %q", title)
	}
	must(t, v.get("/admin/waitlists/w2/broadcast"), 200).saysNone(t, "ACT-AC42", "unsubscribed")
	aWaitlist(t, s, "w3", "Nobody yet", 0)
	empty := must(t, v.get("/admin/waitlists/w3/broadcast"), 200)
	empty.saysAll(t, "ACT-AC42", "This waitlist has no signups yet.")
	empty.saysNone(t, "ACT-AC42", "unsubscribed")

	sent := must(t, sendsLetter(t, v, page, theLetter()), http.StatusFound)
	if got := readSent(t, must(t, v.get(sent.to), 200)); got["all"] != "51" {
		t.Errorf("ACT-AC42 the page of the sending says %v, want 51 in all", got)
	}
	for _, who := range left {
		if n := value(t, s.DB(), "SELECT count(*) FROM deliveries WHERE email = ?", who); n != "0" {
			t.Errorf("ACT-AC42 %s, who left, is one of those it goes to", who)
		}
	}
}

// TestSomebodyLeavesWhileThePageToWriteIsOpen: nothing is sent to another number of people than
// the button said, and what was typed stays.
func TestSomebodyLeavesWhileThePageToWriteIsOpen(t *testing.T) { // ACT-AC45
	t.Parallel()
	r, s, _, _ := mailRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 3)
	v := admin(t, r)
	page := must(t, v.get(writeTo), 200)
	leavesAll(t, s, "p2@example.com")
	nothing := func(when string) {
		t.Helper()
		if n := value(t, s.DB(), "SELECT (SELECT count(*) FROM broadcasts) + (SELECT count(*) FROM deliveries)"); n != "0" {
			t.Errorf("ACT-AC45 %s something is sent", when)
		}
	}
	a := sendsLetter(t, v, page, theLetter())
	nothing("after one left")
	a.saysAll(t, "ACT-AC45", "Nothing was sent", "It would go to 2 people now.", "1 person unsubscribed and gets nothing.")
	if !slices.Contains(buttonsOf(mainOf(a)), "Send to 2 people") || filled(t, a, writeTo).Get("subject") != theLetter().Get("subject") {
		t.Errorf("ACT-AC45 after one left the page has the buttons %q and the subject %q", buttonsOf(mainOf(a)), filled(t, a, writeTo).Get("subject"))
	}

	leavesAll(t, s, "p1@example.com", "p3@example.com")
	noButton := func(when string, a answer) {
		t.Helper()
		a.saysAll(t, "ACT-AC45 "+when, everyoneLeft)
		a.saysNone(t, "ACT-AC45 "+when, "has no signups")
		for _, b := range buttonsOf(mainOf(a)) {
			if strings.HasPrefix(b, "Send") {
				t.Errorf("ACT-AC45 %s there is a button %q", when, b)
			}
		}
	}
	noButton("pressed once all have left", sendsLetter(t, v, a, theLetter()))
	nothing("after all left")
	noButton("opened once all have left", must(t, v.get(writeTo), 200))
	if a := writes(t, r, 1, "/w/w1", asJSON, "email=new@example.com"); a.status != 200 {
		t.Fatalf("the sign-up is answered %d", a.status)
	}
	if page := must(t, v.get(writeTo), 200); !slices.Contains(buttonsOf(mainOf(page)), "Send to 1 person") {
		t.Errorf("ACT-AC45 once somebody signs up again the buttons are %q", buttonsOf(mainOf(page)))
	}
}

func TestTheDownloadSaysWhenSomebodyLeft(t *testing.T) { // ACT-AC42, E57
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 4)
	at := time.Date(2026, 12, 12, 9, 30, 15, 0, time.UTC)
	var keys []string
	for n := range 4 {
		key, err := s.LeaveKey("w1", fmt.Sprintf("p%d@example.com", n+1))
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	if err := s.Leave("w1", keys[1], at); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave("w1", keys[2], at); err != nil {
		t.Fatal(err)
	}
	if err := s.JoinAgain("w1", keys[2]); err != nil {
		t.Fatal(err)
	}
	body := must(t, admin(t, r).get("/admin/waitlists/w1/export"), 200).body
	file, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(file) != 5 || !slices.Equal(file[0][:4], []string{"position", "email", "joined_at", "left_at"}) {
		t.Fatalf("ACT-AC42 the download is %q, %v; want four people, and when each left after when they joined", file, err)
	}
	for n := range 4 {
		want := []string{fmt.Sprint(n + 1), fmt.Sprintf("p%d@example.com", n+1), ""}
		if n == 1 {
			want[2] = "2026-12-12T09:30:15Z"
		}
		if !slices.ContainsFunc(file[1:], func(row []string) bool { return slices.Equal([]string{row[0], row[1], row[3]}, want) }) {
			t.Errorf("ACT-AC42 the download has no row with the position, the address and left_at %q: %q", want, file)
		}
	}
	for _, key := range keys {
		if strings.Contains(body, key) {
			t.Error("ACT-AC42 the download has the key of a link")
		}
	}
}

// TestNoPageOfTheOwnerHasTheKeyOfALink: whoever has it can take a person off the list.
func TestNoPageOfTheOwnerHasTheKeyOfALink(t *testing.T) { // ACT-R20
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 3)
	keys := leavesAll(t, s, "p1@example.com", "p2@example.com")
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "Hello"}, nil); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for _, path := range []string{"/admin", "/admin/waitlists", "/admin/waitlists/w1", "/admin/waitlists/w1/edit", writeTo, "/admin/waitlists/w1/broadcasts/b1", "/admin/search?q=p1%40example.com"} {
		a := must(t, v.get(path), http.StatusOK)
		for _, key := range keys {
			if strings.Contains(a.body, key) {
				t.Errorf("ACT-R20 %s (%d) has the key of a link", path, a.status)
			}
		}
	}
}

// TestTheOwnerRemovesSomebodyWhoLeft: all they sent goes, and with it the link. By signing up they
// are a new person at the end.
func TestTheOwnerRemovesSomebodyWhoLeft(t *testing.T) { // ACT-R21, E55
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Workshop places", 3)
	link := leaveLink(t, s, "w1", "p2@example.com")
	leavesByMail(t, "ACT-R21", r, link)
	v := admin(t, r)
	must(t, v.post("/admin/waitlists/w1/entries/w1-2/delete", nil), http.StatusFound)
	page := must(t, v.get("/admin/waitlists/w1"), 200)
	page.saysAll(t, "ACT-R21", "Signups 2 in all", "Unsubscribed 0 get no more emails")
	page.saysNone(t, "ACT-R21", "p2@example.com")
	if a := newVisitor(t, r).get(link); a.status != http.StatusNotFound || !strings.Contains(a.words, noLink) {
		t.Errorf("ACT-R21 the link of somebody removed is answered %d: %.200q", a.status, a.words)
	}
	if got, err := s.TakeEntry(store.WaitlistEntry{ID: "by-a-step", WaitlistID: "w1", Email: "p2@example.com", RawData: "{}", By: store.AStep}, store.NoLimit()); err != nil || !got.Left {
		t.Errorf("ACT-R21 a step of a form is told %+v, %v, want that they left", got, err)
	}
	a := writes(t, r, 1, "/w/w1", asJSON, "email=p2@example.com")
	if a.status != 200 || !strings.Contains(a.body, `"position":3`) || !strings.Contains(a.body, `"already_joined":false`) {
		t.Errorf("ACT-R21 signing up there answers %d %s, want a new person, number 3", a.status, a.body)
	}
	isOut(t, "ACT-R21 who signs up after they were removed", s, "w1", "p2@example.com", false)
}
