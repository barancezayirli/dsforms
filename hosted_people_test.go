package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The driver of the tests of organizations and their people (T9 of phase 2). What is expected
// is what the epic's T9 says and what is drawn (planning/design/batch-2 and batch-7), without
// what the drawings promise that is not there yet. What the main database keeps is tested in
// internal/service, how often an invite goes out in internal/hosted.

// contact is where somebody writes to who wants more.
const contact = "hello@forms.example"

// withContact is a service that says where to write to.
func withContact(d *hostedDeps) { d.cfg.Hosted.Contact = contact }

// ---- a page ----

// formTo is the form of a page that is sent to an address below its organization, or nil.
func (a answer) formTo(path string) *element {
	for i, el := range a.elements {
		if el.name == "form" && strings.EqualFold(el.attr("method"), "post") && strings.HasSuffix(targetOf(a.path, el), path) {
			return &a.elements[i]
		}
	}
	return nil
}

// choices are the values that a field of a form offers, of a list or of round buttons.
func (a answer) choices(form *element, name string) (all []string) {
	for i, el := range a.elements {
		if el.form != form.form || el.attr("name") != name {
			continue
		}
		switch el.name {
		case "input":
			all = append(all, el.attr("value"))
		case "select":
			for _, option := range a.elements[i+1:] {
				if option.name != "option" {
					break
				}
				all = append(all, option.attr("value"))
			}
		}
	}
	slices.Sort(all)
	return all
}

// question is what a page asks before the form is sent, or what stands on a page of its own.
func (v *visitor) question(page answer, path string) string {
	v.t.Helper()
	if f := page.formTo(path); f != nil && f.has("data-confirm") {
		return f.attr("data-confirm-title") + " " + f.attr("data-confirm")
	}
	for _, el := range page.elements {
		if el.name == "a" && strings.HasSuffix(el.attr("href"), path) {
			return mainOf(must(v.t, v.get(el.attr("href")), http.StatusOK)).reads()
		}
	}
	v.t.Fatalf("%s has nothing that leads to %s: %.600s", page.path, path, page.reads())
	return ""
}

// at is a page of the organization that somebody has open.
func (v *visitor) at(path string) answer {
	v.t.Helper()
	return must(v.t, v.get(v.root+"/admin"+path), http.StatusOK)
}

// sendsTo is a post to an address of that organization, and the page after it.
func (v *visitor) sendsTo(path string, form url.Values) answer {
	v.t.Helper()
	return v.lands(v.post(v.root+"/admin"+path, form))
}

// ---- what somebody does with people ----

func (v *visitor) invites(email, role string) answer {
	v.t.Helper()
	page := v.at("/members/invite")
	if page.formTo("/admin/members/invite") == nil {
		v.t.Fatalf("%s has no form to invite somebody: %.600s", page.path, page.reads())
	}
	return v.sendsTo("/members/invite", url.Values{"email": {email}, "role": {role}})
}

// invited has somebody invite an address through the page, and gives the link of the letter.
func (h *hosted) invited(box *postbox.Box, by *visitor, email, role string) (link string) {
	h.t.Helper()
	n := len(lettersTo(box, email))
	by.invites(email, role).saysAll(h.t, "ORG-AC11", "Invite sent to")
	return linkAt(h.t, h.site, mailTo(h.t, box, email, n+1))
}

func (v *visitor) setsRole(who access.User, role string) answer {
	v.t.Helper()
	return v.sendsTo("/members/"+who.ID+"/role", url.Values{"role": {role}})
}

func (v *visitor) removes(who access.User) answer {
	v.t.Helper()
	return v.sendsTo("/members/"+who.ID+"/remove", nil)
}

func (v *visitor) leaves() answer {
	v.t.Helper()
	return v.sendsTo("/organization/leave", nil)
}

// opens is what a browser shows that opens a link.
func (v *visitor) opens(link string) answer {
	v.t.Helper()
	return v.lands(v.get(link))
}

// ---- what is kept ----

// peopleOf says who is what in an organization: "ada=owner mia=member".
func (h *hosted) peopleOf(id string) string {
	h.t.Helper()
	all, err := h.main.Members(id)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, one := range all {
		name, _, _ := strings.Cut(one.Email, "@")
		out = append(out, name+"="+string(one.Role))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// invitesOf are the invites of an organization that wait: "ivy@people.example=member".
func (h *hosted) invitesOf(id string) string {
	h.t.Helper()
	all, err := h.main.Invites(id)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, one := range all {
		out = append(out, one.Email+"="+string(one.Role))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// inviteOf is the one invite of an organization to an address.
func (h *hosted) inviteOf(id, email string) service.Invite {
	h.t.Helper()
	all, err := h.main.Invites(id)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, one := range all {
		if one.Email == email {
			return one
		}
	}
	h.t.Fatalf("no invite waits for %s, but %+v", email, all)
	return service.Invite{}
}

// organizationsOf are those somebody is in, by name.
func (h *hosted) organizationsOf(who access.User) (names []string) {
	h.t.Helper()
	all, err := h.main.MembershipsOf(who.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, one := range all {
		o, err := h.main.Organization(one.Organization)
		if err != nil {
			h.t.Fatal(err)
		}
		names = append(names, o.Name)
	}
	slices.Sort(names)
	return names
}

// joinsAs makes somebody a member with a role.
func (h *hosted) joinsAs(who access.User, id string, by access.User, role service.Role) {
	h.t.Helper()
	h.joins(who, id, by)
	if role != service.Member {
		if err := h.main.SetRole(id, who.ID, role, by.ID); err != nil {
			h.t.Fatal(err)
		}
	}
}

// tells has a form of an organization send its new messages to an address.
func (h *hosted) tells(id, name, email string) {
	h.t.Helper()
	h.addsForm(id, store.Form{ID: "form-" + strings.ReplaceAll(strings.ToLower(name), " ", "-"), Name: name, EmailTo: email})
}

// toldBy is whom each form of an organization writes to: "Contact=ada@people.example Quotes=".
func (h *hosted) toldBy(id string) string {
	h.t.Helper()
	var out []string
	h.in(id, func(s *store.Store) {
		forms, err := s.Forms(access.AllForms())
		if err != nil {
			h.t.Fatal(err)
		}
		for _, f := range forms {
			out = append(out, f.Name+"="+f.EmailTo)
		}
	})
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// areNow fails unless what is kept is as it should be.
func areNow(t *testing.T, what string, got, want any) {
	t.Helper()
	if g, w := fmt.Sprintf("%q", got), fmt.Sprintf("%q", want); g != w {
		t.Errorf("%s: %s, want %s", what, g, w)
	}
}
