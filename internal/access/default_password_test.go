package access

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// TestAStartSaysWhenItCanNotLookForTheDefaultPassword: without the answer nobody is warned
// that admin/admin still works, so a start says why it could not look.
func TestAStartSaysWhenItCanNotLookForTheDefaultPassword(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	said := ownprocess.LogOf(t)
	q := dbfail.Watch(t, s.DB())
	q.Each(t, func() { said.Reset(); err = FirstAdmin(s.DB()) }, func(refused string) {
		if (err == nil || !strings.Contains(err.Error(), dbfail.Word)) && !strings.Contains(said.String(), dbfail.Word) {
			t.Errorf("T15-AC2 a start, %s, answers %v and logs %q; want the reason in one of them", refused, err, said)
		}
	})
}
