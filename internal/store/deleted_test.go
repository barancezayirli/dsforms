package store

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// How many were deleted, and which 50 a search shows (T9).

func TestADeleteSaysHowManyWereDeleted(t *testing.T) { // GRD-AC49, GRD-AC20
	t.Parallel()
	s := mustNew(t)
	for _, form := range []string{"f1", "f2"} {
		if err := s.CreateForm(Form{ID: form, Name: form}); err != nil {
			t.Fatal(err)
		}
	}
	for id, form := range map[string]string{"a": "f1", "b": "f1", "c": "f1", "d": "f1", "other": "f2"} {
		if _, err := s.TakeSubmission(Submission{ID: id, FormID: form, RawData: `{}`}, NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		what string
		ids  []string
		want int
	}{
		{"none", nil, 0},
		{"two", []string{"a", "b"}, 2},
		{"one that is there and one that is gone", []string{"a", "c"}, 1},
		{"one twice", []string{"d", "d"}, 1},
		{"one of another form", []string{"other"}, 0},
		{"all gone", []string{"a", "b"}, 0},
	} {
		got, err := s.DeleteSubmissions("f1", tt.ids)
		if err != nil || got != tt.want {
			t.Errorf("GRD-AC49 %s: %d deleted (%v), want %d", tt.what, got, err, tt.want)
		}
	}
	if _, err := s.GetSubmission("other"); err != nil {
		t.Errorf("GRD-AC20 the message of the other form: %v, want it still there", err)
	}
	s.Close()
	if got, err := s.DeleteSubmissions("f1", []string{"a"}); err == nil || got != 0 {
		t.Errorf("GRD-AC49 with the database closed: %d deleted and the error %v, want 0 and an error", got, err)
	}
}

func TestDeletingAMessageThatIsGoneSaysSo(t *testing.T) { // GRD-AC21, GRD-AC49
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeSubmission(Submission{ID: "a", FormID: "f1", RawData: `{}`}, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSubmission("a"); err != nil {
		t.Errorf("GRD-AC49 the first delete: %v", err)
	}
	if err := s.DeleteSubmission("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GRD-AC21 the second delete of the same message: %v, want ErrNotFound", err)
	}
}

func TestSearchGivesTheNewestAndNotTheClosestMatch(t *testing.T) { // GRD-D24
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, m := range []struct {
		id, text string
		daysAgo  int
	}{
		{"oldest", "boxes boxes boxes", 400}, // the closest match by far
		{"newest", "We would like to hear what a hundred printed boxes with a small window cost, and how long it takes", 1},
		{"middle", "Do you have boxes in stock at the moment?", 30},
	} {
		if _, err := s.TakeSubmission(Submission{ID: m.id, FormID: "f1", RawData: `{"message":"` + m.text + `"}`,
			CreatedAt: now.AddDate(0, 0, -m.daysAgo)}, NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	for limit, want := range map[int]string{3: "newest middle oldest", 2: "newest middle", 1: "newest"} {
		found, err := s.SearchSubmissions("boxes", access.AllForms(), limit)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for i, id := range ids(found) {
			if i > 0 {
				got += " "
			}
			got += id
		}
		if got != want {
			t.Errorf("GRD-D24 the %d newest are %q, want %q", limit, got, want)
		}
	}
}
