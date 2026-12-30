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
