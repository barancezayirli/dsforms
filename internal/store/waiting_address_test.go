package store

import (
	"fmt"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
)

// unread has a form that gives a freebie accept only an address in a field of its own, in a list that then
// can't be read, and whole has it readable again.
func (b *box) unread(form string) (whole func()) {
	b.t.Helper()
	b.gives(form, "list.pdf", aFile(1, 10))
	b.must(b.SaveFields(form, fields.Rules{List: []fields.Field{{Name: "Work email", Kind: fields.Email}}}, UsualTrap))
	b.must2("PRAGMA ignore_check_constraints = ON; UPDATE form_fields SET kind = 'zz' WHERE form_id = '" + form + "'")
	return func() { b.must2("UPDATE form_fields SET kind = 'email' WHERE form_id = '" + form + "'") }
}

// waits is a message to a form that has to wait, by somebody who gave their address in that field.
func (b *box) waits(id, form string) {
	b.t.Helper()
	b.later()
	sub := b.typed(id, form)
	sub.RawData = fmt.Sprintf(`{"Work email":"%s@work.example"}`, id)
	b.must(second(b.TakeSubmission(sub, b.limits(0, 0))))
}

// getsIt is the address that the freebie of a message goes to.
func (b *box) getsIt(id string) (email string) {
	b.t.Helper()
	b.must(b.DB().QueryRow("SELECT email FROM gifts WHERE submission_id = ?", id).Scan(&email))
	return email
}

// TestAFormThatCanNotBeReadKeepsOnlyItsOwnWaiting: where whose address a message has can't be read, it
// goes on waiting, whole, and keeps nobody else from coming in, however many of them came first. Once it
// can be read they come in, and get what the form gives.
func TestAFormThatCanNotBeReadKeepsOnlyItsOwnWaiting(t *testing.T) { // TAG-R11, ORG-AC20, E20
	t.Parallel()
	for name, tc := range map[string]struct {
		first int // of the form that can't be read, before the others
		room  int
	}{
		"one before the others":                      {1, 9},
		"room for the others alone":                  {1, 2},
		"more before them than one piece may let in": {Piece + 1, 2 * Piece},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.waits("a1", "f1")
			if tc.first > 1 {
				b.clones("submissions", "a1", tc.first-1, "")
			}
			b.now = b.now.Add(Piece * 2 * 60e9) // after all of those
			b.waits("z1", "f2")
			b.joins("p1", 0)
			whole := b.unread("f1")

			for range 3 { // each error is told by whoever asks; here only what became of them counts
				_, _ = b.ReleaseWaiting(b.limits(tc.room, 100))
			}
			b.want("TAG-R11 of the others there wait", b.count("SELECT (SELECT count(*) FROM submissions WHERE form_id = 'f2' AND is_held = 2) + (SELECT count(*) FROM waitlist_entries WHERE waits_until <> '')"), 0)
			b.want("TAG-R11 of the form that can't be read there wait", b.count("SELECT count(*) FROM submissions WHERE form_id = 'f1' AND is_held = 2 AND waits_until <> ''"), tc.first)
			b.want("TAG-R11 of its messages there got a freebie, or a step", b.count("SELECT (SELECT count(*) FROM gifts) + (SELECT count(*) FROM runs)"), 0)

			whole()
			for range 3 {
				b.letIn(3 * Piece)
			}
			b.want("TAG-AC17 once it can be read there wait", b.waiting(), 0)
			b.want("TAG-AC17 the freebie of the first goes to", b.getsIt("a1"), "a1@work.example")
		})
	}
}
