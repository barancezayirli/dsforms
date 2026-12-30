package service_test

import (
	"slices"
	"testing"
)

// TestASearchTakesAnyCapitalsOfAnyAlphabet, and no other letter for a letter (LCH-R10).
func TestASearchTakesAnyCapitalsOfAnyAlphabet(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	of := map[string]string{}
	for name, account := range map[string]string{"Müller": "ada", "Καφές Φως": "omar", "Ёлка": "ivy"} {
		of[name] = w.organization(name, w.account(account))
	}
	for find, name := range map[string]string{"MÜLLER": "Müller", "müller": "Müller", "ΦΩΣ": "Καφές Φως", "φωσ": "Καφές Φως", "ёЛКА": "Ёлка", "ADA@": "Müller"} {
		found, total, _, err := w.FindOrganizations(find, "")
		w.must(err)
		var ids []string
		for _, one := range found {
			ids = append(ids, one.ID)
		}
		if total != 1 || !slices.Equal(ids, []string{of[name]}) {
			t.Errorf("LCH-R10 %q finds %q, %d in all, want %q", find, ids, total, name)
		}
	}
	if found, _, _, err := w.FindOrganizations("MULLER", ""); err != nil || len(found) != 0 {
		t.Errorf("LCH-R10 %q finds %v, %v: U without its dots is another letter", "MULLER", found, err)
	}
}
