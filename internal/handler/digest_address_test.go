package handler

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// TestTheDailyListNamesWhoWroteByTheirAddress: by the field of the kind Email of each message's own form,
// where they gave no name, and never by a field that only comes before it (T50 of phase 5).
func TestTheDailyListNamesWhoWroteByTheirAddress(t *testing.T) { // TAG-AC17, TAG-R11, E20
	t.Parallel()
	s, box, d := digestFixture(t)
	if err := s.CreateForm(store.Form{ID: "f2", Name: "Shop"}); err != nil {
		t.Fatal(err)
	}
	for ago, form := range []string{"f1", "f2"} { // the newest first
		kind := []fields.Kind{fields.Email, fields.Text}[ago]
		if err := s.SaveFields(form, fields.Rules{List: []fields.Field{{Name: "Company", Kind: fields.Text}, {Name: "Work email", Kind: kind}, {Name: "message", Kind: fields.Long}}}, "_honeypot"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.TakeHeldSubmission(store.Submission{ID: "of-" + form, FormID: form, CreatedAt: time.Now().UTC().Add(-time.Duration(ago) * time.Hour),
			Data: map[string]string{"Company": "Boxworks " + form, "Work email": form + "@work.example", "message": "buy cheap pills"}}, 8, 6, nil, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	e := digested(t, d, box)
	e.Says(t, "f1@work.example", "Boxworks f2")
	e.NeverSays(t, "Boxworks f1", "f2@work.example")
}
