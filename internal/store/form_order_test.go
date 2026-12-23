package store

import (
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

func TestFormsMadeInTheSameSecondKeepOneOrder(t *testing.T) { // GRD-AC19 (lead, 2026-12-21)
	t.Parallel()
	ids := []string{"m", "c", "x", "a", "q", "e"}
	var before []string
	for _, made := range [][]string{ids, {"a", "c", "e", "m", "q", "x"}, {"x", "q", "m", "e", "c", "a"}} {
		s := mustNew(t)
		for _, id := range append([]string{"older"}, append(slices.Clone(made), "newer")...) {
			f := Form{ID: id, Name: "Name " + id, EmailTo: id + "@example.com", Redirect: "/" + id,
				WebhookURL: "https://hooks.example/" + id, WebhookFormat: "slack", SpamThreshold: 7}
			if err := s.CreateForm(f); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.DB().Exec(`UPDATE forms SET created_at = CASE id
			WHEN 'older' THEN '2026-12-20 10:00:00' WHEN 'newer' THEN '2026-12-22 10:00:00' ELSE '2026-12-21 10:00:00' END`); err != nil {
			t.Fatal(err)
		}
		plain, err := s.Forms(access.AllForms())
		if err != nil {
			t.Fatal(err)
		}
		counted, err := s.ListForms(access.AllForms())
		if err != nil {
			t.Fatal(err)
		}
		stats, err := s.PerFormStats(access.AllForms()) // all have 0 messages, so they are alike here too
		if err != nil {
			t.Fatal(err)
		}
		if len(plain) != len(ids)+2 || len(counted) != len(plain) || len(stats) != len(plain) {
			t.Fatalf("GRD-AC19 %d, %d and %d forms, want %d", len(plain), len(counted), len(stats), len(ids)+2)
		}
		order, withCount, byForm := make([]string, len(plain)), make([]string, len(plain)), make([]string, len(plain))
		for i, f := range plain {
			order[i], withCount[i], byForm[i] = f.ID, counted[i].ID, stats[i].FormID
			for _, c := range counted {
				if c.ID == f.ID && c.Form != f {
					t.Errorf("GRD-AC19 a form is\n%+v with its count and\n%+v without", c.Form, f)
				}
			}
		}
		if !slices.Equal(order, withCount) || !slices.Equal(order, byForm) {
			t.Errorf("GRD-AC19 made as %v: the forms are in the order %v, with their counts %v, by form %v", made, order, withCount, byForm)
		}
		if order[0] != "newer" || order[len(order)-1] != "older" {
			t.Errorf("GRD-AC19 made as %v: the order is %v, want the newest first", made, order)
		}
		if before != nil && !slices.Equal(order, before) {
			t.Errorf("GRD-AC19 made as %v the order is %v, and made another way it was %v", made, order, before)
		}
		before = order
	}
}
