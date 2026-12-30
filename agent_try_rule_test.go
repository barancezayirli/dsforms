package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// Trying a block rule before there is one (T54 of phase 5; tags-and-agents.md R5, design E22): how many of the last
// 1,000 messages it would have caught, and which accepted ones. Nothing is changed by it.

// tries has the agent try a rule, and gives what it says as "of 4: 2 accepted, 1 held; a2 a1".
func (b *builds) tries(kind, value string) string {
	b.t.Helper()
	said := b.does("try_block_rule", map[string]any{"type": kind, "value": value})
	var named []string
	for _, one := range list(said.is, "submissions") {
		named = append(named, fmt.Sprint(one["id"]))
	}
	if !strings.Contains(said.at("message"), "slightly too high") {
		b.t.Errorf("E22 the answer does not say that the number may be slightly too high: %.500s", said.all)
	}
	return fmt.Sprintf("of %s: %s accepted, %s held; %s", said.at("looked_at"), said.at("accepted"), said.at("held"), strings.Join(named, " "))
}

// TestARuleIsTriedOnTheMessagesThatAreThere: one that catches everybody, nobody, or an address that is the second
// of three in one field.
func TestARuleIsTriedOnTheMessagesThatAreThere(t *testing.T) { // TAG-R5, E22, E23
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		b.form("f1")
		var kept *dbfail.Kept
		b.in(func(s *store.Store) {
			accepted(t, s, "f1", "one", 4*time.Hour, map[string]string{"email": "eve@evil.example", "message": "Tea"})
			accepted(t, s, "f1", "three", 3*time.Hour, map[string]string{"email": "ada@lind.example, Eve@Evil.example, bob@lind.example"})
			accepted(t, s, "f1", "other", 2*time.Hour, map[string]string{"email": "ada@lind.example", "message": "Tea, please"})
			held(t, s, "f1", "spam", time.Hour, map[string]string{"email": "eve@evil.example", "message": "casino"})
			if _, err := s.DB().Exec("DELETE FROM submissions WHERE form_id <> 'f1'"); err != nil {
				t.Fatal(err)
			}
			kept = dbfail.Keep(t, s.DB())
		})
		for rule, want := range map[[2]string]string{
			{screen.TypeEmail, "eve@evil.example"}:    "of 4: 2 accepted, 1 held; three one",
			{screen.TypeEmail, "EVE@evil.example"}:    "of 4: 2 accepted, 1 held; three one",
			{screen.TypeEmail, "bob@lind.example"}:    "of 4: 1 accepted, 0 held; three",
			{screen.TypeDomain, "lind.example"}:       "of 4: 2 accepted, 0 held; other three",
			{screen.TypeDomain, "evil.example"}:       "of 4: 2 accepted, 1 held; three one",
			{screen.TypeDomain, "nobody-has.example"}: "of 4: 0 accepted, 0 held; ",
			{screen.TypeKeyword, "zz-nobody-says"}:    "of 4: 0 accepted, 0 held; ",
		} {
			if got := b.tries(rule[0], rule[1]); got != want {
				t.Errorf("E22 a rule for the %s %s is tried: %q, want %q", rule[0], rule[1], got, want)
			}
		}
		for _, wrong := range [][2]string{{"zz", "eve@evil.example"}, {screen.TypeEmail, "nobody"}, {screen.TypeDomain, "no domain"}, {screen.TypeKeyword, " "}, {screen.TypeEmail, ""}} {
			_, err := screen.NewRule(screen.KindBlock, wrong[0], wrong[1])
			if err == nil {
				t.Fatalf("a rule can be made of %q", wrong)
			}
			b.says("E22 what is no rule", b.asks("try_block_rule", map[string]any{"type": wrong[0], "value": wrong[1]}), err.Error())
		}
		if changed := itsLastUse.ReplaceAllString(kept.Changed(), ""); changed != "" {
			t.Errorf("E22 a rule that is only tried changed\n%s", changed)
		}
	})
}

// TestARuleForAWordCatchesWhatItWouldHold: a word adds to the score of a message, and what stays below the form's own
// line gets in as before.
func TestARuleForAWordCatchesWhatItWouldHold(t *testing.T) { // E22
	t.Parallel()
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		for _, one := range []struct {
			id          string
			score, line int
		}{{"clean", 0, 6}, {"near", 2, 6}, {"strict", 0, 4}} {
			m := written(t, "f1", one.id, time.Hour, map[string]string{"message": "Cheap tea boxes"})
			m.SpamScore, m.HeldThreshold = one.score, one.line
			if _, err := s.TakeSubmission(m, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}
	})
	said := b.does("try_block_rule", map[string]any{"type": screen.TypeKeyword, "value": "cheap tea"})
	if named := said.all; said.at("accepted") != "2" || !strings.Contains(named, `"near"`) || !strings.Contains(named, `"strict"`) || strings.Contains(named, `"clean"`) {
		t.Errorf("E22 a rule for a word would have caught %.700s; want the two that it would have held", said.all)
	}
}

// TestAWordThatTheFilterCountsAlreadyIsSaidToBeOne: messages are held that have the word, and a rule for it would have
// held none of them. An agent that reads the number alone takes that for "nobody wrote it".
func TestAWordThatTheFilterCountsAlreadyIsSaidToBeOne(t *testing.T) { // TAG-R5, E22, T56
	t.Parallel()
	const already = "The filter counts this word by itself already, so a rule for it would change nothing."
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		for _, id := range []string{"a", "b", "c"} {
			held(t, s, "f1", id, time.Hour, map[string]string{"message": "Cheap backlinks for zz-tea and zz-pots"})
		}
	})
	for _, tt := range []struct {
		kind, value, held string
		says              bool
	}{
		{screen.TypeKeyword, "backlinks", "0", true},
		{screen.TypeKeyword, " BackLinks ", "0", true},
		{screen.TypeKeyword, "cheap backlinks", "3", false},
		{screen.TypeKeyword, "zz-tea", "3", false}, // a word of their own
		{screen.TypeKeyword, "zz-nobody-says", "0", false},
		{screen.TypeDomain, "backlinks.example", "0", false},
	} {
		said := b.does("try_block_rule", map[string]any{"type": tt.kind, "value": tt.value})
		if got := strings.Contains(said.at("message"), already); got != tt.says || said.at("held") != tt.held {
			t.Errorf("E22 a rule for the %s %q: held %s, and it says that the filter counts it: %v; want %s and %v: %.400s",
				tt.kind, tt.value, said.at("held"), got, tt.held, tt.says, said.at("message"))
		}
	}
}

// TestARuleThatIsThereAlreadyIsSaidToBeThere, whatever it is for, and a word is not counted twice for it.
func TestARuleThatIsThereAlreadyIsSaidToBeThere(t *testing.T) { // TAG-R5, E22, T56 W1
	t.Parallel()
	const (
		there    = "There is a rule for this already, so another one would change nothing."
		byDomain = "The rule for the domain spam.example covers this already, so another one would change nothing."
	)
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		m := written(t, "f1", "tea", time.Hour, map[string]string{"email": "ada@lind.example", "message": "Cheap tea boxes"})
		m.SpamScore, m.HeldThreshold = 5, 6 // for the word that has a rule
		if _, err := s.TakeSubmission(m, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		held(t, s, "f1", "eve", time.Hour, map[string]string{"email": "eve@evil.example", "message": "Hello"})
		held(t, s, "f1", "sam", time.Hour, map[string]string{"email": "sam@spam.example", "message": "Hello"})
		for _, one := range [][3]string{
			{screen.KindBlock, screen.TypeKeyword, "cheap tea"}, {screen.KindBlock, screen.TypeEmail, "eve@evil.example"},
			{screen.KindBlock, screen.TypeDomain, "spam.example"}, {screen.KindAllow, screen.TypeEmail, "bob@bond.example"}, {screen.KindAllow, screen.TypeEmail, "eve@spam.example"},
		} {
			if _, err := s.AddFilterRule(one[0], one[1], one[2], ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	for _, tt := range []struct{ kind, value, found, says string }{
		{screen.TypeKeyword, "cheap tea", "0 accepted, 0 held; ", there},
		{screen.TypeKeyword, "  Cheap TEA ", "0 accepted, 0 held; ", there},
		{screen.TypeKeyword, "tea boxes", "1 accepted, 0 held; tea", ""},
		{screen.TypeEmail, "eve@evil.example", "0 accepted, 1 held; ", there},
		{screen.TypeEmail, "EVE@evil.example", "0 accepted, 1 held; ", there},
		{screen.TypeDomain, "spam.example", "0 accepted, 1 held; ", there},
		{screen.TypeEmail, "sam@spam.example", "0 accepted, 1 held; ", byDomain},
		{screen.TypeEmail, "eve@spam.example", "0 accepted, 0 held; ", byDomain}, // she is let in, and the rule holds nothing of hers
		{screen.TypeDomain, "evil.example", "0 accepted, 1 held; ", ""},
		{screen.TypeEmail, "bob@bond.example", "0 accepted, 0 held; ", ""}, // they are let in, and a block rule is none of that
	} {
		if got := b.tries(tt.kind, tt.value); got != "of 3: "+tt.found {
			t.Errorf("E22 a rule for the %s %q is tried: %q, want %q", tt.kind, tt.value, got, "of 3: "+tt.found)
		}
		said := b.does("try_block_rule", map[string]any{"type": tt.kind, "value": tt.value}).at("message")
		if got := strings.Contains(said, "would change nothing"); got != (tt.says != "") || !strings.HasSuffix(said, tt.says) {
			t.Errorf("E22 of the %s %q it says %q, want %q at its end", tt.kind, tt.value, said, tt.says)
		}
	}
}

// TestARuleIsTriedOnTheLastThousand alone, accepted and held together, and names the ten newest.
func TestARuleIsTriedOnTheLastThousand(t *testing.T) { // E22
	t.Parallel()
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		eve := map[string]string{"email": "eve@evil.example"}
		accepted(t, s, "f1", "long-ago", 30*24*time.Hour, eve)
		held(t, s, "f1", "held-long-ago", 31*24*time.Hour, eve)
		many(t, s, "f1", 987)
		for n := range 12 {
			accepted(t, s, "f1", fmt.Sprintf("new-%02d", n), time.Duration(n)*time.Second, eve)
		}
		held(t, s, "f1", "held-now", time.Second, eve)
	})
	var want []string
	for n := range 10 {
		want = append(want, fmt.Sprintf("new-%02d", n))
	}
	if got := b.tries(screen.TypeEmail, "eve@evil.example"); got != "of 1000: 12 accepted, 1 held; "+strings.Join(want, " ") {
		t.Errorf("E22 it says %q, want 12 accepted and 1 held of the last 1000, and the ten newest by name", got)
	}
}

// TestATriedRuleTellsNobodysIP: where the address that a message came from is kept from agents, it can't be found by
// trying one network after another.
func TestATriedRuleTellsNobodysIP(t *testing.T) { // TAG-R5, E22, E21
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		b.form("f1")
		b.in(func(s *store.Store) { accepted(t, s, "f1", "m1", time.Hour, map[string]string{"message": "Tea"}) }) // from 203.0.113.5
		var says []string
		for _, one := range [][2]string{{screen.TypeIP, "203.0.113.5"}, {screen.TypeIP, "203.0.113.6"}, {screen.TypeCIDR, "203.0.113.0/24"}, {screen.TypeCIDR, "198.51.100.0/24"}} {
			said := b.asks("try_block_rule", map[string]any{"type": one[0], "value": one[1]})
			says = append(says, said.refused)
			if said.refused == "" || !strings.Contains(said.refused, "IP") {
				t.Errorf("E21 a rule for %s is tried, and tells whether somebody wrote from there: %.300s", one[1], said.all)
			}
		}
		if slices.Sort(says); len(slices.Compact(says)) != 1 {
			t.Errorf("E21 whether somebody wrote from an address can be told by %q", says)
		}
	})
}

// TestWhoeverIsLetInIsNotCaught by a block rule either, so that a rule that is tried says so.
func TestWhoeverIsLetInIsNotCaught(t *testing.T) { // TAG-R5, E22
	t.Parallel()
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		accepted(t, s, "f1", "ada", 2*time.Hour, map[string]string{"email": "ada@lind.example", "message": "Tea"})
		accepted(t, s, "f1", "bob", time.Hour, map[string]string{"email": "bob@lind.example", "message": "Tea"})
		if _, err := s.AddFilterRule(screen.KindAllow, screen.TypeEmail, "ada@lind.example", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "eve@evil.example", ""); err != nil {
			t.Fatal(err)
		}
	})
	if got := b.tries(screen.TypeDomain, "lind.example"); got != "of 2: 1 accepted, 0 held; bob" {
		t.Errorf("E22 it says %q; want bob alone, since ada is let in whatever is blocked", got)
	}
}

// TestEachMessageIsTriedOnce, also where a thousand came in the same second.
func TestEachMessageIsTriedOnce(t *testing.T) { // E22
	t.Parallel()
	b := buildsAtHome(t)
	b.form("f1")
	b.in(func(s *store.Store) {
		if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 950)
			INSERT INTO submissions (id, form_id, data, created_at, held_threshold)
			SELECT printf('m-%04d', n), 'f1', json_object('email', iif(n % 7 = 0, 'eve@evil.example', 'ada@lind.example')), '2026-12-20 10:00:00', 6 FROM i`); err != nil {
			t.Fatal(err)
		}
	})
	want := "of 950: 135 accepted, 0 held; m-0007 m-0014 m-0021 m-0028 m-0035 m-0042 m-0049 m-0056 m-0063 m-0070"
	if got := b.tries(screen.TypeEmail, "eve@evil.example"); got != want {
		t.Errorf("E22 it says %q, want %q", got, want)
	}
}

// TestWhoSetsUpWithoutReadingLearnsNothingOfAMessage: no tool of the permission "setup" alone tells what a visitor
// wrote, not even which fields one sent.
func TestWhoSetsUpWithoutReadingLearnsNothingOfAMessage(t *testing.T) { // TAG-R5, TAG-R4, E22
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		b.form("f1")
		b.in(func(s *store.Store) {
			accepted(t, s, "f1", "m1", time.Hour, map[string]string{"zz_sent": "zz-said", "email": "ada@lind.example"})
			held(t, s, "f1", "m2", time.Hour, map[string]string{"zz_sent": "zz-said"})
		})
		blind := b.tokenThatMay([]string{"setup"}, "Blind")
		var offered []string
		for _, one := range b.offered(blind) {
			offered = append(offered, one.Name)
		}
		if slices.Sort(offered); !slices.Equal(offered, []string{"add_action", "change_form", "create_form", "get_form", "set_freebie"}) {
			t.Errorf("TAG-R4 a token that may set up alone is offered %q", offered)
		}
		if reads := b.offered(b.tokenThatMay([]string{"read"}, "Reader")); slices.ContainsFunc(reads, func(one tool) bool { return one.Name == "try_block_rule" }) {
			t.Error("TAG-R4 a token that may read alone is offered try_block_rule")
		}
		for _, word := range []string{"zz-said", "zz-never"} {
			if said := b.with(t.Context(), blind, "try_block_rule", map[string]any{"type": screen.TypeKeyword, "value": word}); said.refused == "" {
				t.Errorf("TAG-R4 a token that may set up alone tries a rule: %.300s", said.all)
			}
		}
		// asks calls a tool with a name that a visitor sent, and with one that nobody did.
		for what, call := range map[string]func(name string) (string, map[string]any){
			"a field for Twenty": func(name string) (string, map[string]any) {
				return "add_action", map[string]any{"form_id": "f1", "kind": "twenty", "fields": []map[string]any{{"field": name, "place": store.ToName}}}
			},
			"the trap": func(name string) (string, map[string]any) {
				return "change_form", map[string]any{"form_id": "f1", "trap": name}
			},
			"a field": func(name string) (string, map[string]any) {
				return "change_form", map[string]any{"form_id": "f1", "only_these_fields": true, "fields": []map[string]any{field(name, "long", false)}}
			},
			"a form": func(name string) (string, map[string]any) { return "get_form", map[string]any{"form_id": "f1"} },
		} {
			var said [2]string
			for i, name := range []string{"zz_sent", "zz_none"} {
				tool, args := call(name)
				said[i] = strings.ReplaceAll(b.with(t.Context(), blind, tool, args).all, name, "NAME")
				if strings.Contains(said[i], "zz-said") || strings.Contains(said[i], "zz_sent") {
					t.Errorf("TAG-R4 %s: it is told what a visitor sent: %.500s", what, said[i])
				}
			}
			if said[0] != said[1] {
				t.Errorf("TAG-R4 %s: whether a visitor sent it can be told by %.300s and %.300s", what, said[0], said[1])
			}
		}
		// Whoever reads as well may choose among them.
		b.does("add_action", map[string]any{"form_id": "f1", "kind": "twenty", "fields": []map[string]any{{"field": "zz_sent", "place": store.ToName}}})
	})
}
