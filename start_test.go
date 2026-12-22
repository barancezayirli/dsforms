package main

import (
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// What a start says and clears, before anybody opens a page.

// TestAStartSaysWhatWouldBeMissedInSilence: a rule that can never match lets spam in, and
// a digest without a mail server never comes. Both look as if all were well.
func TestAStartSaysWhatWouldBeMissedInSilence(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, c := range []struct {
		name, data string
		settings   []string
		says       []string
		not        []string
	}{
		{
			name: "all is well",
			data: "INSERT INTO filter_rules (id, kind, type, value) VALUES ('good', 'block', 'domain', 'spam.example')",
			says: []string{"starting server on"},
			not:  []string{"can never match", "digest", "could not", "error"},
		},
		{
			name: "a rule for nobody, a digest without a mail server",
			data: `INSERT INTO filter_rules (id, kind, type, value) VALUES
				('good', 'block', 'domain', 'spam.example'), ('bad', 'block', 'domain', 'no domain')`,
			settings: []string{"DIGEST_TO=ops@example.com"},
			says:     []string{"1 filter rule(s) can never match", `rule bad ("no domain")`, "quarantine digest disabled: DIGEST_TO is set but SMTP is not configured", "starting server on"},
			not:      []string{"rule good"},
		},
		{
			name: "the rules and the quarantine can't be read",
			data: "INSERT INTO filter_rules (id, kind, type, value, hits) VALUES ('one', 'block', 'domain', 'spam.example', 'zz'); " +
				"CREATE TRIGGER zz BEFORE DELETE ON submissions BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END; " +
				heldFor("late", 31),
			says: []string{"could not check filter rules", "quarantine purge error", "zz-disk is full", "starting server on"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := installed(t, patient)
			p.sql(t, c.data)
			p.last = c.settings
			p.stops(t, p.start(t), syscall.SIGTERM)
			said := p.ends(t)
			for _, want := range c.says {
				if strings.Count(said, want) != 1 {
					t.Errorf("T15-AC2 it says %q %d times, want once. All of it:\n%s", want, strings.Count(said, want), said)
				}
			}
			for _, not := range c.not {
				if strings.Contains(said, not) {
					t.Errorf("T15-AC2 it says %q. All of it:\n%s", not, said)
				}
			}
		})
	}
}

// heldFor is a message that came long ago and has been held for this many days.
func heldFor(id string, days int) string {
	return strings.NewReplacer("ID", id, "DAYS", strconv.Itoa(days)).Replace(`INSERT INTO submissions (id, form_id, data, created_at, is_held, held_at)
		VALUES ('ID', 'ada', '{"message":"ID"}', '2020-01-01 00:00:00', 1, datetime('now', '-DAYS days'))`)
}

// TestAStartClearsTheQuarantineOfWhatIsOver: a message is held for 30 days, counted from
// when it was held and not from when it came, and what is in a form is never cleared.
func TestAStartClearsTheQuarantineOfWhatIsOver(t *testing.T) { // T15-AC2, GRD-R20
	t.Parallel()
	p := installed(t, patient)
	p.sql(t, heldFor("over", 31), heldFor("not yet", 29),
		"INSERT INTO submissions (id, form_id, data, created_at) VALUES ('kept', 'ada', '{}', '2020-01-01 00:00:00')")
	site := p.start(t)
	p.until(t, "the quarantine to be cleared", func() (bool, string) {
		left := p.rows(t, "SELECT id FROM submissions WHERE id = 'over'")
		return len(left) == 0, "it still has " + strings.Join(left, ", ")
	})
	p.stops(t, site, syscall.SIGTERM)
	if said := p.ends(t); strings.Count(said, "quarantine: purged 1 submission(s)") != 1 {
		t.Errorf("GRD-R20 it doesn't say that it cleared one. All of it:\n%s", said)
	}
	if got, want := p.rows(t, "SELECT id FROM submissions WHERE id IN ('over', 'not yet', 'kept') ORDER BY id"), []string{"kept", "not yet"}; !slices.Equal(got, want) {
		t.Errorf("GRD-R20 left are %q, want %q", got, want)
	}
}
