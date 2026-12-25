package main

// Without a script, Remove and Leave are asked on a page first (T16 of phase 2). The way of a
// person who says yes is in e2e/service-ways.spec.ts; here, who is asked at all.

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

func TestWhatIsNotAskedYetIsAskedOfWhoMayDoItAndDoesNothing(t *testing.T) { // ORG-AC33
	t.Parallel()
	h := theService(t, withContact)
	if err := h.main.SetRole(h.acme, h.mia.ID, service.Admin, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	owner, admin := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	unasked := func(v *visitor, path string) answer {
		return plainly(v.lands(v.post(v.root+"/admin"+path, url.Values{"ask": {"first"}})))
	}
	stillIn := func(item string, want int) {
		t.Helper()
		members, err := h.main.Members(h.acme)
		if err != nil || len(members) != want {
			t.Errorf("%s: %d members, %v; want %d", item, len(members), err, want)
		}
	}

	asked := unasked(owner, "/members/"+h.mia.ID+"/remove")
	asked.saysAll(t, "the owner is asked", "Remove "+h.mia.Username+"?", "They lose access to", "Cancel")
	if asked.status != http.StatusOK || asked.formTo("/members/"+h.mia.ID+"/remove") == nil || strings.Contains(asked.body, `name="ask"`) {
		t.Errorf("the page that asks (%d) does not send the yes to where it was asked from, or asks again", asked.status)
	}
	admin.get(admin.root + "/admin/members") // what is said of it goes before the next
	unasked(admin, "/members/"+h.ada.ID+"/remove").saysNone(t, "an admin who would remove an owner is not asked", "Remove "+h.ada.Username+"?")
	unasked(owner, "/organization/leave").saysAll(t, "the only owner is not asked", "You are the only owner.")
	stillIn("after all that was asked", 2)

	unasked(admin, "/organization/leave").saysAll(t, "an admin is asked before leaving", "You lose access at once")
	stillIn("after the question of leaving", 2)
}

// first is what the form of a question sends that nobody has asked about yet.
var first = url.Values{"ask": {"first"}}

// TestNobodyIsAskedWhatTheyMayNotDo: whoever may not remove somebody is refused with the same
// words whether they were asked or not, reads no question, and changes nothing.
func TestNobodyIsAskedWhatTheyMayNotDo(t *testing.T) { // ORG-AC33, ORG-AC12, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	h.joins(h.jon, h.acme, h.ada)
	for what, tt := range map[string]struct {
		role roles.Role
		whom access.User
	}{
		"a member, of another member": {roles.Member, h.jon}, "a member, of the owner": {roles.Member, h.ada}, "an admin, of the owner": {roles.Admin, h.ada},
	} {
		h.becomes(h.mia, h.acme, tt.role)
		mia := h.as(h.mia, h.acme)
		before := h.peopleOf(h.acme)
		path := mia.root + "/admin/members/" + tt.whom.ID + "/remove"
		asked, sent := plainly(mia.lands(mia.post(path, first))), plainly(mia.lands(mia.post(path, nil)))
		asked.saysNone(t, "ORG-AC12 "+what+", asked", "Remove "+tt.whom.Username+"?", "They lose access to")
		if asked.status != sent.status || notices(asked) != notices(sent) {
			t.Errorf("ORG-AC12 %s: at the question %d %q, at the yes %d %q, want the same", what, asked.status, notices(asked), sent.status, notices(sent))
		}
		if tt.role == roles.Member && asked.status != http.StatusForbidden && !notThisDeed.MatchString(sent.words) {
			t.Errorf("ORG-AC12 %s is not told that only owners and admins may: %d %.300q", what, asked.status, asked.words)
		}
		areNow(t, "ORG-AC12 "+what+", the people", h.peopleOf(h.acme), before)
	}

	// Somebody of another organization, and a stranger to this one: as one that never was.
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	if is := sameAnswer(ada.post(ada.root+"/admin/members/"+h.ben.ID+"/remove", first), ada.post(ada.root+"/admin/members/zz-nobody/remove", first)); is != "" {
		t.Errorf("ORG-AC9 one of another organization is asked about in another way than nobody: %s", is)
	}
	for _, path := range []string{"/admin/members/" + h.mia.ID + "/remove", "/admin/organization/leave"} {
		if is := sameAnswer(ben.post(rootOf(h.acme)+path, first), ben.post(rootOf(neverWas)+path, first)); is != "" {
			t.Errorf("ORG-AC9 a stranger learns of %s: %s", path, is)
		}
	}
}

// TestAQuestionChangesNothingAndItsYesIsForWhoWasNamed: whatever happened to the list since.
func TestAQuestionChangesNothingAndItsYesIsForWhoWasNamed(t *testing.T) { // ORG-AC33, ORG-AC14
	t.Parallel()
	h := withMessagesTo(t)
	h.joins(h.jon, h.acme, h.ada)
	ada := h.as(h.ada, h.acme)
	must(t, ada.get(ada.root+"/admin/members"), http.StatusOK) // that she was here is kept too
	h.settled()
	people, forms := dbfail.Keep(t, h.main.DB()), h.toldBy(h.acme)
	asked := must(t, ada.post(ada.root+"/admin/members/"+h.mia.ID+"/remove", first), http.StatusOK)
	own := must(t, ada.post(ada.root+"/admin/members/"+h.jon.ID+"/remove", first), http.StatusOK)
	h.settled()
	if is := people.Changed(); is != "" {
		t.Errorf("ORG-AC33 two questions changed\n%s", is)
	}
	areNow(t, "ORG-AC33 the forms write to", h.toldBy(h.acme), forms)
	plainly(asked).saysAll(t, "ORG-AC14 the words of the question over the page", "Remove "+h.mia.Username+"?", "They lose access to "+acmeName+" at once, and their tokens and connected apps for it end.", "Hers", "Hers too")
	plainly(own).saysAll(t, "ORG-AC14", "Remove "+h.jon.Username+"?")

	// Meanwhile somebody comes before them, and the one that is named has another role.
	h.joins(h.ben, h.acme, h.ada)
	h.becomes(h.mia, h.acme, roles.Admin)
	said := plainly(ada.lands(ada.press(asked, "Remove", nil)))
	said.saysAll(t, "ORG-AC14", h.mia.Username+" was removed.")
	areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner ben=member jon=member")

	// Jon is taken out by somebody else before the yes: the yes takes out nobody.
	if err := h.main.RemoveMember(h.acme, h.jon.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	done := plainly(ada.lands(ada.press(own, "Remove", nil)))
	must(t, done, http.StatusOK).saysAll(t, "ORG-AC14", "was removed.")
	// And who is out already is not asked about.
	gone := plainly(ada.lands(ada.post(ada.root+"/admin/members/"+h.jon.ID+"/remove", first)))
	must(t, gone, http.StatusOK).saysNone(t, "ORG-AC14 a question about one who is out", "Remove "+h.jon.Username+"?", "They lose access")
	areNow(t, "ORG-AC14 the people", h.peopleOf(h.acme), "ada=owner ben=member")
}

// TestTheYesIsRefusedToWhoMayNotAnyMore: what somebody was at the question is not asked again
// of them, and is looked at again.
func TestTheYesIsRefusedToWhoMayNotAnyMore(t *testing.T) { // ORG-AC33, ORG-AC12, ORG-AC13
	t.Parallel()
	h := theService(t, withContact)
	h.joins(h.jon, h.acme, h.ada)
	h.becomes(h.mia, h.acme, roles.Admin)
	mia, ada := h.as(h.mia, h.acme), h.as(h.ada, h.acme)
	asked := must(t, mia.post(mia.root+"/admin/members/"+h.jon.ID+"/remove", first), http.StatusOK)
	h.becomes(h.mia, h.acme, roles.Member)
	if said := plainly(mia.lands(mia.press(asked, "Remove", nil))); !notThisDeed.MatchString(said.words) {
		t.Errorf("ORG-AC12 an admin at the question and a member at the yes is told %d %.300q", said.status, said.words)
	}
	areNow(t, "ORG-AC12 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")

	// Of two owners one may leave, until the other is none any more.
	h.becomes(h.mia, h.acme, roles.Owner)
	leaves := plainly(must(t, ada.post(ada.root+"/admin/organization/leave", first), http.StatusOK))
	leaves.saysAll(t, "ORG-AC13", "Leave "+acmeName+"?", "You lose access at once")
	if leaves.buttonOf("Leave") == nil {
		t.Errorf("org.leave the yes is not \"Leave\": %.300q", leaves.body)
	}
	h.becomes(h.mia, h.acme, roles.Member)
	plainly(ada.lands(ada.post(targetOf(leaves.path, *leaves.formTo("/organization/leave")), nil))).saysAll(t, "ORG-AC13", "You are the only owner. To leave, make someone else an owner first.")
	areNow(t, "ORG-AC13 the people", h.peopleOf(h.acme), "ada=owner jon=member mia=member")

	// One's own row is a way to leave, and asks as leaving does.
	h.becomes(h.mia, h.acme, roles.Admin)
	own := plainly(must(t, mia.post(mia.root+"/admin/members/"+h.mia.ID+"/remove", first), http.StatusOK))
	own.saysAll(t, "ORG-AC14", "Leave "+acmeName+"?")
	if own.formTo("/organization/leave") == nil {
		t.Errorf("ORG-AC14 the yes to leaving goes elsewhere: %.300q", own.body)
	}
}

var tabOf = regexp.MustCompile(`<title>([^<]*)</title>`)

// TestThePageThatAsksIsNamedByItsQuestion, in the tab and to whoever hears the page.
func TestThePageThatAsksIsNamedByItsQuestion(t *testing.T) { // ORG-AC33
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	for asks, a := range map[string]answer{
		"Remove " + h.mia.Username + "?": ada.post(ada.root+"/admin/members/"+h.mia.ID+"/remove", first),
		"Leave " + acmeName + "?":        mia.post(mia.root+"/admin/organization/leave", first),
	} {
		is := tabOf.FindStringSubmatch(plainly(must(t, a, http.StatusOK)).body)
		if is == nil || !strings.HasPrefix(html.UnescapeString(is[1]), asks) {
			t.Errorf("ORG-AC33 the tab says %q, want the question %q", is, asks)
		}
	}
}

// TestAQuestionInAnotherKindOfFormIsNoYes: it is asked like any other or is refused, and so is
// one that ends in the middle.
func TestAQuestionInAnotherKindOfFormIsNoYes(t *testing.T) { // ORG-AC33
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	const part = "--edge\r\nContent-Disposition: form-data; name=\"ask\"\r\n\r\nfirst"
	for what, sent := range map[string]struct{ kind, body string }{
		"in parts":                                  {"multipart/form-data; boundary=edge", part + "\r\n--edge--\r\n"},
		"in parts, and ends in the middle":          {"multipart/form-data; boundary=edge", part},
		"in parts, and does not say where one ends": {"multipart/form-data", part + "\r\n--edge--\r\n"},
	} {
		for path, v := range map[string]*visitor{"/admin/members/" + h.mia.ID + "/remove": ada, "/admin/organization/leave": mia} {
			req := httptest.NewRequest("POST", site+v.root+path, strings.NewReader(sent.body))
			req.Header.Set("Content-Type", sent.kind)
			a := plainly(v.send(req))
			if asked := a.status == http.StatusOK && strings.Contains(a.words, "Cancel"); !asked && a.status < 400 {
				t.Errorf("ORG-AC33 %s sent %s is answered %d to %q, want the question or a refusal", path, what, a.status, a.to)
			}
			if people := h.peopleOf(h.acme); people != "ada=owner mia=admin" {
				t.Errorf("ORG-AC33 %s sent %s is taken for a yes: the people are %q", path, what, people)
				h.joins(h.mia, h.acme, h.ada)
				h.becomes(h.mia, h.acme, roles.Admin)
			}
		}
	}
}
