package store

import (
	"fmt"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

func everyForm(t *testing.T, s *Store) []Form {
	t.Helper()
	all, err := s.Forms(access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// Whose new messages go to somebody, and that they stop (ORG-R9): one mailbox, however its
// address stands on the form, and nobody else's.
func TestNewMessagesStopGoingToOneMailbox(t *testing.T) { // ORG-AC14
	t.Parallel()
	hers := []string{"mia@x.example", "MIA@X.Example", "Mia <mia@x.example>", `"Mia, of Boxworks" <Mia@x.example>`, " mia@x.example ", "mia@x.example.", "<mia@x.example>"}
	others := []string{"", "ada@x.example", "notmia@x.example", "mia@x.example.org", "mia+shop@x.example", "mia@box.example", `"mia@x.example" <ada@x.example>`, "m_a@x.example", "%"}
	for _, asked := range []string{"mia@x.example", "Mia@X.example"} {
		t.Run(asked, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			var want []string
			for i, to := range append(slices.Clone(hers), others...) {
				id := fmt.Sprintf("f%02d", i)
				if err := s.CreateForm(Form{ID: id, Name: "Form " + id, EmailTo: "x", Redirect: "https://box.example/thanks", WebhookURL: "https://chat.example/hook", WebhookFormat: "slack", SpamThreshold: 7}); err != nil {
					t.Fatal(err)
				}
				// As it stands there, which may be from before an address was read anew.
				if _, err := s.DB().Exec("UPDATE steps SET target = ? WHERE form_id = ? AND kind = 'email'", to, id); err != nil {
					t.Fatal(err)
				}
				if _, err := s.DB().Exec("UPDATE forms SET created_at = '2027-01-01 00:00:00' WHERE id = ?", id); err != nil {
					t.Fatal(err)
				}
				if i < len(hers) {
					want = append(want, id)
				}
			}
			before := map[string]Form{}
			for _, f := range everyForm(t, s) {
				before[f.ID] = f
			}
			ids := func(what string, forms []Form, err error) (out []string) {
				t.Helper()
				if err != nil {
					t.Fatalf("ORG-AC14 %s: %v", what, err)
				}
				for _, f := range forms {
					if f.Name != "Form "+f.ID {
						t.Errorf("ORG-AC14 %s: %s is called %q", what, f.ID, f.Name)
					}
					out = append(out, f.ID)
				}
				return out
			}
			telling, err := s.FormsTellingAny([]string{asked})
			if got := ids("the forms that write to her", telling, err); !slices.Equal(got, want) {
				t.Errorf("ORG-AC14 the forms that write to her are %q, want %q", got, want)
			}
			for _, f := range everyForm(t, s) {
				if f != before[f.ID] {
					t.Errorf("ORG-AC14 looking changed %+v to %+v", before[f.ID], f)
				}
			}
			stopped, err := s.StopTelling(asked)
			if got := ids("the forms that stopped", stopped, err); !slices.Equal(got, want) {
				t.Errorf("ORG-AC14 the forms that stopped are %q, want %q", got, want)
			}
			for _, f := range everyForm(t, s) {
				want, was := before[f.ID], slices.Contains(want, f.ID)
				if was {
					want.EmailTo = ""
				}
				if f != want {
					t.Errorf("ORG-AC14 the form is %+v now, want %+v", f, want)
				}
			}
			again, err := s.StopTelling(asked)
			if got := ids("once more", again, err); len(got) != 0 {
				t.Errorf("ORG-AC14 once more it stops for %q", got)
			}
		})
	}
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Silent"}); err != nil {
		t.Fatal(err)
	}
	for _, none := range []string{"", " ", "no address"} {
		for what, ask := range map[string]func(string) ([]Form, error){"written to": func(email string) ([]Form, error) { return s.FormsTellingAny([]string{email}) }, "stopped": s.StopTelling} {
			if got, _ := ask(none); len(got) != 0 {
				t.Errorf("ORG-AC14 %q is %s by %v", none, what, got)
			}
		}
	}
}

// TestNewMessagesStopForNobodyWrittenAlike: a letter whose capital or small letter is one of
// another alphabet is another person's, as for the accounts (capitals_test.go). In a domain every
// letter has its small one.
func TestNewMessagesStopForNobodyWrittenAlike(t *testing.T) { // ORG-AC14, ORG-R20
	t.Parallel()
	const hers = "susi.ken@b\u00fccher.example"
	s := mustNew(t)
	for id, to := range map[string]string{"plain": hers, "capitals": "SUSI.KEN@B\u00dcCHER.example", "kelvin": "susi.\u212Aen@b\u00fccher.example",
		"long-s": "\u017Fusi.ken@b\u00fccher.example", "turkish": "sus\u0130.ken@b\u00fccher.example"} {
		if err := s.CreateForm(Form{ID: id, Name: id, EmailTo: to}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ask := range []func(string) ([]Form, error){func(email string) ([]Form, error) { return s.FormsTellingAny([]string{email}) }, s.StopTelling} { // in this order
		forms, err := ask(hers)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, f := range forms {
			ids = append(ids, f.ID)
		}
		slices.Sort(ids)
		if want := []string{"capitals", "plain"}; !slices.Equal(ids, want) {
			t.Errorf("ORG-AC14 the forms that write to %s are %q, want %q", hers, ids, want)
		}
	}
	for _, f := range everyForm(t, s) {
		if gone := f.EmailTo == ""; gone != (f.ID == "plain" || f.ID == "capitals") {
			t.Errorf("ORG-AC14 once %s is out the form %q writes to %q", hers, f.ID, f.EmailTo)
		}
	}
}
