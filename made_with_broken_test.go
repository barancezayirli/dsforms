package main

import (
	"net/http"
	"testing"
)

// switchPanics is a switch of the name that ends the request which asks it.
type switchPanics struct{}

func (switchPanics) NameChosen() (bool, bool, error) { panic("zz-switch") }
func (switchPanics) ChooseName(bool) error           { panic("zz-switch") }

// TestWhatEndsAVisitorsPageSaysNoName: a panic on a page that visitors get, and what the router answers
// at an address nobody knows, below the admin too, have no name; the admin's own pages keep it.
func TestWhatEndsAVisitorsPageSaysNoName(t *testing.T) { // ACT-AC41
	t.Parallel()
	r, s := testRouterWith(t, func(d *serverDeps) { d.named.Kept = switchPanics{} })
	aForm(t, s, "f1", "Contact")
	aWaitlist(t, s, "w1", "Launch", 1)
	r.Get("/admin/zz-boom", func(http.ResponseWriter, *http.Request) { panic("zz-boom") })
	v := newVisitor(t, r)
	for at, status := range map[string]int{
		"/f/f1/thanks": 500, "/f/f1/form": 500, leaveLink(t, s, "w1", "p1@example.com"): 500,
		"/zz-nowhere": 404, "/f/f1/zz-nowhere": 404, "/w/w1/zz/nowhere": 404,
		"/success/zz": 404, "/admin/zz-nowhere": 404, "/o/acme/admin": 404,
	} {
		page := v.get(at)
		if page.status != status || page.body == "" {
			t.Errorf("ACT-AC41 %s is answered %d, want %d and a page: %.200s", at, page.status, status, page.body)
		}
		if anyName.MatchString(page.body) || itsIcon.MatchString(page.body) {
			t.Errorf("ACT-AC41 %s says the name: %.300q", at, page.body)
		}
	}
	// A method nobody takes there, which the router answers with no page.
	if a := v.post("/success", nil); a.status != http.StatusMethodNotAllowed || anyName.MatchString(a.body) {
		t.Errorf("ACT-AC41 a POST to /success is answered %d: %.200s", a.status, a.body)
	}
	owner := admin(t, r)
	for _, at := range []string{"/admin/zz-boom", "/admin/forms/zz-nowhere"} {
		if page := owner.get(at); !anyName.MatchString(page.body) {
			t.Errorf("ACT-AC41 %s of the admin's own lost the name: %d %.300q", at, page.status, page.body)
		}
	}
}
