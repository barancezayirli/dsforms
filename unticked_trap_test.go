package main

import (
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// A box that nobody ticked is not sent by a form, and is false in JSON. As the trap it says that a person was
// there, and one was once told that their message came through while nobody had it (Q1 of the check of phase 5).

// TestAnUntickedTrapIsNotSent: false, alone or in a list, is what a script makes of a box that is left alone. Any
// other value springs the trap, true and every number with it, and whoever sent it is told no difference.
func TestAnUntickedTrapIsNotSent(t *testing.T) { // Q1 of the check of phase 5, TAG-R10, TAG-R14, E16, E24, ACT-AC26
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		places := []struct{ what, path, trap string }{
			{"a form that takes any field", "/f/" + b.form("any"), usualTrap},
			{"one with a trap of its own", "/f/" + b.form("own"), "website"},
			{"one that takes chosen fields", "/f/" + b.form("chosen"), usualTrap},
			{"one of both", "/f/" + b.form("both"), "website"},
			{"a waitlist", "/w/w1", usualTrap},
		}
		b.in(func(s *store.Store) {
			if err := s.SaveFields("own", fields.Rules{Any: true}, "website"); err != nil {
				t.Fatal(err)
			}
			list := []fields.Field{needed("message", fields.Long), aField("email", fields.Email)}
			choose(t, s, "chosen", usualTrap, list...)
			choose(t, s, "both", "website", list...)
		})
		n := 0
		sends := func(path, kind, body string) (a answer, left row, more int) {
			t.Helper()
			n++
			b.in(func(s *store.Store) { _, more = lastOf(t, s, path) })
			had := more
			a = newVisitor(t, b.do).sendsFrom(fmt.Sprintf("2001:db8:61::%x", n), path, "*/*", kind, strings.NewReader(body))
			b.in(func(s *store.Store) { left, more = lastOf(t, s, path) })
			return a, left, more - had
		}
		for _, p := range places {
			mail := func() string { return fmt.Sprintf("p%d@example.org", n) }
			want := func(email string) map[string]string {
				if strings.HasPrefix(p.path, "/w/") { // which keeps the address by itself
					return map[string]string{"message": "Tea"}
				}
				return map[string]string{"message": "Tea", "email": email}
			}
			for _, value := range []string{`false`, `[false]`, `[false,false]`, `[false,null]`, `[null,false,""]`, `["",false]`} {
				where := fmt.Sprintf("Q1 %s, with %s: %s", p.what, p.trap, value)
				email := mail()
				a, left, more := sends(p.path, asJSON, fmt.Sprintf(`{"message":"Tea","email":%q,%q:%s}`, email, p.trap, value))
				takenAsAny(t, where, a)
				if more != 1 || !maps.Equal(left.fields, want(email)) {
					t.Errorf("%s: it is said to be taken, and %d more are stored, the last %q; want one, %q", where, more, left.fields, want(email))
				}
			}
			for _, value := range []string{`true`, `0`, `1`, `-0`, `0.0`, `"false"`, `" "`, `"on"`, `[true]`, `[false,true]`, `[false,0]`, `[false,"x"]`, `["","false"]`, `[null,false," "]`} {
				where := fmt.Sprintf("E24 %s, with %s: %s", p.what, p.trap, value)
				a, left, more := sends(p.path, asJSON, fmt.Sprintf(`{"message":"zz-robot","email":%q,%q:%s}`, mail(), p.trap, value))
				takenAsAny(t, where, a)
				if more != 0 {
					t.Errorf("%s: it is kept as %q, want the trap to be sprung", where, left.fields)
				}
			}
			// A form sends the word only where somebody, or something, wrote it.
			if _, left, more := sends(p.path, urlencoded, url.Values{"message": {"zz-robot"}, "email": {mail()}, p.trap: {"false"}}.Encode()); more != 0 {
				t.Errorf("E24 %s: a form with the word false in %s is kept as %q, want the trap to be sprung", p.what, p.trap, left.fields)
			}
		}
	})
}

// TestAnUntickedBoxThatIsNoTrapIsKept as the word that was sent, also under a name that is the trap of another form.
func TestAnUntickedBoxThatIsNoTrapIsKept(t *testing.T) { // Q1 of the check of phase 5, TAG-R10, E16
	t.Parallel()
	r, s, places := public(t, nil)
	aForm(t, s, "f2", "Chosen")
	choose(t, s, "f2", "website", needed("news", fields.Text), aField("_other", fields.Text), aField("message", fields.Long))
	for n, tt := range []struct {
		path, body string
		kept       map[string]string
	}{
		{places[0].path, `{"news":false,"website":false,"message":"Tea"}`, map[string]string{"news": "false", "website": "false", "message": "Tea"}},
		{places[0].path, `{"news":[false,"weekly"],"honeypot":[false]}`, map[string]string{"news": "false, weekly", "honeypot": "false"}},
		{"/f/f2", `{"news":false,"website":false}`, map[string]string{"news": "false"}},
		{places[1].path, `{"email":"ada@example.org","news":false,"website":[false]}`, map[string]string{"news": "false", "website": "false"}},
	} {
		where := fmt.Sprintf("Q1 to %s, %s", tt.path, tt.body)
		_, had := lastOf(t, s, tt.path)
		takenAsAny(t, where, scripts(t, r, n, tt.path, tt.body))
		if left, has := lastOf(t, s, tt.path); has != had+1 || !maps.Equal(left.fields, tt.kept) {
			t.Errorf("%s: %d more are stored, the last %q; want one, %q", where, has-had, left.fields, tt.kept)
		}
	}
}
