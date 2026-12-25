package takeout_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/takeout"
)

// TestARowThatCanNotBeReadEndsTheFile: in the middle of a table the reading fails. The writer of
// a table takes its rows without a way to hear why there are no more.
func TestARowThatCanNotBeReadEndsTheFile(t *testing.T) { // PAY-AC34, E20
	t.Parallel()
	for what, query := range map[string]string{
		"a message":  "UPDATE submissions SET created_at = 'no time' WHERE id = 'm2'",
		"a held one": "UPDATE submissions SET created_at = 'no time' WHERE id = 'h1'",
		"a sign-up":  "UPDATE waitlist_entries SET created_at = 'no time' WHERE id = 'e2'",
		"an email":   "UPDATE broadcasts SET created_at = 'no time'",
		"a person":   "UPDATE deliveries SET updated_at = 'no time' WHERE email = 'second@visitors.example'",
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newOffice(t)
			o.someOfAll()
			_, err := o.own.DB().Exec(query)
			o.must(err)
			if err := takeout.Write(context.Background(), new(bytes.Buffer), o.Main, o.acme, o.own); err == nil {
				t.Errorf("PAY-AC34 %s can't be read, and the file is said to be whole", what)
			}
			o.accepts(o.own, "f1", "after-"+what, time.Hour, map[string]string{"name": "x"})
		})
	}
}
