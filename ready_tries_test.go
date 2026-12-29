package main

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// The third message of one computer to a form is held. A second try of one filled-in ready-made form is no other
// message, so it counts once, and that is all that its key changes (T39 of phase 4, design E50).

// TestATryWithAKeyThatWasSeenCountsOnce: whoever tries again after we failed is not held for it, and nobody gets
// round the check with a key.
func TestATryWithAKeyThatWasSeenCountsOnce(t *testing.T) { // ACT-AC30, E50
	t.Parallel()
	type try struct {
		form  string // which of the filled-in forms, and so which key; "" sends none
		words string
		fails bool // it can't be stored
	}
	const last = "zz-last"
	for what, tc := range map[string]struct {
		tries []try // of one computer, one after another
		want  string
	}{
		"two tries that failed with us, and a third":   {[]try{{"a", last, true}, {"a", last, true}, {"a", last, false}}, "1 in, 0 held"},
		"many that failed, and one more":               {[]try{{"a", last, true}, {"a", last, true}, {"a", last, true}, {"a", last, true}, {"a", last, false}}, "1 in, 0 held"},
		"a message, and another tried twice":           {[]try{{"a", "zz-one", false}, {"b", last, true}, {"b", last, false}}, "1 in, 0 held"},
		"a message whose answer was lost, and another": {[]try{{"a", "zz-one", false}, {"a", "zz-one", false}, {"a", "zz-one", false}, {"b", last, false}}, "1 in, 0 held"},

		"three with keys of their own":                   {[]try{{"a", "zz-one", false}, {"b", "zz-two", false}, {"c", last, false}}, "0 in, 1 held"},
		"three with keys of their own, two failed":       {[]try{{"a", last, true}, {"b", last, true}, {"c", last, false}}, "0 in, 1 held"},
		"three without a key":                            {[]try{{"", "zz-one", false}, {"", "zz-two", false}, {"", last, false}}, "0 in, 1 held"},
		"the same three times without a key, two failed": {[]try{{"", last, true}, {"", last, true}, {"", last, false}}, "0 in, 1 held"},
		"one key with other words each time":             {[]try{{"a", "zz-one", false}, {"a", "zz-two", false}, {"a", last, false}}, "0 in, 1 held"},
		"one key with other words, two failed":           {[]try{{"a", "zz-one", true}, {"a", "zz-two", true}, {"a", last, false}}, "0 in, 1 held"},
		"a third message that failed, tried again":       {[]try{{"a", "zz-one", false}, {"b", "zz-two", false}, {"c", last, true}, {"c", last, false}}, "0 in, 1 held"},
	} {
		tries := func(t *testing.T, r http.Handler, in func(func(*store.Store))) {
			t.Parallel()
			v := newVisitor(t, r)
			a, _ := readyForm(t, v, "f1")
			key, _ := keyOf(t, a)
			keys := map[string]string{}
			for _, one := range tc.tries {
				form := filledInOnce(t, v, "f1", one.words)
				if _, there := keys[one.form]; !there {
					keys[one.form] = form.Get(key)
				}
				if form.Set(key, keys[one.form]); one.form == "" {
					form.Del(key)
				}
				if !one.fails {
					thanked(t, "ACT-AC30 "+one.words, v.sends("/f/f1", chrome, urlencoded, form.Encode()))
					continue
				}
				in(func(s *store.Store) { refuses(t, s.DB(), "INSERT ON submissions") })
				if a := v.sends("/f/f1", asJSON, urlencoded, form.Encode()); a.status != http.StatusInternalServerError {
					t.Errorf("ACT-AC30 what can't be stored is answered %d, want 500", a.status)
				}
				in(func(s *store.Store) {
					if _, err := s.DB().Exec("DROP TRIGGER zz_refuses"); err != nil {
						t.Fatal(err)
					}
				})
			}
			in(func(s *store.Store) {
				if got := keptAs(t, s, last); got != tc.want {
					t.Errorf("ACT-AC30 the last is there as %s, want %s", got, tc.want)
				}
			})
		}
		t.Run("an install, "+what, func(t *testing.T) {
			r, s, _ := public(t, nil)
			tries(t, r, func(do func(*store.Store)) { do(s) })
		})
		t.Run("the service, "+what, func(t *testing.T) { // which counts for each organization by itself
			h, _, _ := goesOut(t, 100)
			tries(t, h, func(do func(*store.Store)) { h.in(h.acme, do) })
		})
	}
}

// TestAKeyThatWasTakenOpensNoWayRoundTheCheck: once its message is stored the store knows it, for as long as it looks.
// After that the same filled-in forms are messages like any others, and no more of them come in than without a key.
func TestAKeyThatWasTakenOpensNoWayRoundTheCheck(t *testing.T) { // ACT-AC30, E50, G2
	t.Parallel()
	for what, then := range map[string]string{
		"once they are deleted": "DELETE FROM submissions",
		"a day later":           "UPDATE submissions SET created_at = datetime(created_at, '-25 hours')",
	} {
		rounds := func(t *testing.T, r http.Handler, in func(func(*store.Store))) {
			t.Parallel()
			came := map[bool]int{}
			for from, keyed := range []bool{false, true} { // each from a computer of its own
				v := newVisitor(t, r)
				a, _ := readyForm(t, v, "f1")
				key, _ := keyOf(t, a)
				forms := []url.Values{filledInOnce(t, v, "f1", "zz-round one"), filledInOnce(t, v, "f1", "zz-round two")}
				for range 5 {
					for _, form := range forms {
						if !keyed {
							form.Del(key)
						}
						takenAsAny(t, "ACT-AC30 "+form.Get("message"), writes(t, r, from, "/f/f1", asJSON, form.Encode()))
					}
					in(func(s *store.Store) {
						var n int
						if err := s.DB().QueryRow("SELECT count(*) FROM submissions WHERE is_held = 0 AND instr(data, 'zz-round') > 0 AND created_at > datetime('now', '-12 hours')").Scan(&n); err != nil {
							t.Fatal(err)
						}
						came[keyed] += n
						if _, err := s.DB().Exec(then); err != nil {
							t.Fatal(err)
						}
					})
				}
			}
			if came[false] != 2 {
				t.Fatalf("without a key %d of ten come in, want the first two: this tests nothing", came[false])
			}
			if came[true] != came[false] {
				t.Errorf("ACT-AC30 G2 of two filled-in forms, sent five times each, %d come in, want %d as without a key", came[true], came[false])
			}
		}
		t.Run("an install, "+what, func(t *testing.T) {
			r, s, _ := public(t, nil)
			rounds(t, r, func(do func(*store.Store)) { do(s) })
		})
		t.Run("the service, "+what, func(t *testing.T) {
			h, _, _ := goesOut(t, 100)
			rounds(t, h, func(do func(*store.Store)) { h.in(h.acme, do) })
		})
	}
}
