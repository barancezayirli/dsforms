package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// The table of what is being changed as it was, with one row for an organization (T31, M8). older has it
// from before a month could be put back, without what is wished beside that.
const (
	changesOfOne = `CREATE TABLE changes (
    organization_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    key             TEXT NOT NULL CHECK (key <> ''),
    kind            TEXT NOT NULL,
    plan            TEXT NOT NULL,
    prices          TEXT NOT NULL,
    before          TEXT NOT NULL,
    after           TEXT NOT NULL,
    turn            INTEGER NOT NULL,
    page            TEXT NOT NULL,
    until           INTEGER NOT NULL,
    copied_at       INTEGER NOT NULL DEFAULT 0,
    held            TEXT NOT NULL DEFAULT 'null'`
	andLater = `,
    later           TEXT NOT NULL DEFAULT 'null',
    next_from       INTEGER NOT NULL DEFAULT 0,
    subscription    TEXT NOT NULL DEFAULT ''`
)

// TestAChangeFromBeforeIsKeptWhereEachSubscriptionHasItsOwn: a database that has one change for an
// organization keeps each with all that it says. From then on each subscription has its own, also after
// one more start.
func TestAChangeFromBeforeIsKeptWhereEachSubscriptionHasItsOwn(t *testing.T) { // PAY-AC14, PAY-R13, T31 M8
	t.Parallel()
	at := func(day int) time.Time { return time.Date(2027, 4, day, 10, 0, 0, 0, time.UTC) }
	for name, older := range map[string]bool{"with what is wished": false, "from before that": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			other := w.organization("Other", w.account("omar"))
			sql := func(statement string, args ...any) {
				t.Helper()
				_, err := w.DB().Exec(statement, args...)
				w.must(err)
			}
			// Everything that a row can say, each with a value of its own.
			full := func(key, subscription string) service.PaidChange {
				c := service.PaidChange{Key: key, Kind: service.ChangeBack, Plan: "prod_" + key, Prices: prices("small"), Before: prices("big"), After: prices("mail"),
					Turn: at(1), Page: "https://pay.example/" + key, Until: at(2), Held: prices("small", "mail"), CopiedAt: at(3)}
				if !older {
					c.Later, c.NextFrom, c.Subscription = prices("big", "mail"), at(4), subscription
				}
				return c
			}
			mine, theirs := full("k1", "sub_1"), full("k2", "")
			w.must(w.KeepPaidChange(id, mine))
			w.must(w.KeepPaidChange(other, theirs))
			columns, table := "organization_id, key, kind, plan, prices, before, after, turn, page, until, copied_at, held", changesOfOne
			if !older {
				columns, table = columns+", later, next_from, subscription", table+andLater
			}
			sql("CREATE TABLE kept AS SELECT " + columns + " FROM changes")
			sql("DROP TABLE changes")
			sql(table + ")")
			sql("INSERT INTO changes (" + columns + ") SELECT " + columns + " FROM kept")
			sql("DROP TABLE kept")

			read := func(when string, m *service.Main, id string, want service.PaidChange) {
				t.Helper()
				got, err := m.PaidChange(id)
				w.must(err)
				same(t, "PAY-R13 "+when, fmt.Sprintf("%+v", got), fmt.Sprintf("%+v", want))
			}
			again := w.opened()
			read("the one there was", again, id, mine)
			read("that of another organization", again, other, theirs)

			// The one that stands comes first, and what is left of the other stays beside it.
			w.standsAs(id, w.paid("big"))
			stands, left := mine, full("k3", "")
			stands.Subscription, left.Subscription = "sub_1", "sub_0"
			w.must(again.KeepPaidChange(id, left))
			w.must(again.KeepPaidChange(id, stands))
			stands.Left = []service.PaidChange{left}
			read("one of each", again, id, stands)
			again = w.opened()
			read("one of each, after one more start", again, id, stands)
			read("that of another organization then", again, other, theirs)
		})
	}
}
