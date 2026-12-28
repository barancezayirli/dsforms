package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

const changesAsTheyWere = `CREATE TABLE IF NOT EXISTS changes (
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
    held            TEXT NOT NULL DEFAULT 'null',
    later           TEXT NOT NULL DEFAULT 'null',
    next_from       INTEGER NOT NULL DEFAULT 0,
    subscription    TEXT NOT NULL DEFAULT ''
)`

// A database from before each subscription had a change of its own keeps the one it has.
func TestAChangeFromBeforeIsKeptWhereEachSubscriptionHasItsOwn(t *testing.T) {
	t.Parallel()
	w, id := soldWorld(t)
	_, err := w.DB().Exec("DROP TABLE changes")
	w.must(err)
	_, err = w.DB().Exec(changesAsTheyWere)
	w.must(err)
	_, err = w.DB().Exec("INSERT INTO changes (organization_id, key, kind, plan, prices, before, after, turn, page, until) "+
		"VALUES (?, 'k1', ?, 'Big', 'null', 'null', 'null', 1, '', 0)", id, service.ChangeBack)
	w.must(err)

	again := w.opened()
	got, err := again.PaidChange(id)
	w.must(err)
	same(t, "the row there was", got.Key+" "+got.Plan+" "+got.Subscription, "k1 Big ")

	w.must(again.KeepPaidChange(id, service.PaidChange{Key: "k2", Kind: service.ChangeBack, Subscription: "sub_1", Turn: w.now}))
	w.must(again.KeepPaidChange(id, service.PaidChange{Key: "k3", Kind: service.ChangeBack, Subscription: "sub_2", Turn: w.now}))
	got, err = w.opened().PaidChange(id) // and once more, which makes nothing anew
	w.must(err)
	same(t, "what is left beside one of them", len(got.Left), 1)
}
