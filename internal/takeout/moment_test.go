package takeout_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
)

// each does something before each piece of the file that is written.
type each struct {
	bytes.Buffer
	do func(n int) error
	n  int
}

func (e *each) Write(p []byte) (int, error) {
	e.n++
	if err := e.do(e.n); err != nil {
		return 0, err
	}
	return e.Buffer.Write(p)
}

// muchOf puts so much into a few forms that the file is written in many pieces: no two messages
// are alike, so a zip makes them hardly smaller.
func (o *office) muchOf() {
	o.t.Helper()
	random := rand.New(rand.NewPCG(1, 2))
	for f := range 4 {
		form := fmt.Sprint("f", f)
		o.form(o.own, form, fmt.Sprint("Form ", f))
		for m := range 60 {
			words := ""
			for range 100 {
				words += fmt.Sprintf("%016x", random.Uint64())
			}
			o.accepts(o.own, form, fmt.Sprintf("%s-m%d", form, m), time.Duration(m)*time.Minute, map[string]string{"message": words})
		}
	}
	o.must(o.own.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}))
	o.joins(o.own, "w1", "e1", "first@visitors.example", time.Hour, nil)
}

// TestAllOfTheFileIsOfOneMoment: while it is written, messages come, a form with its messages is
// deleted, a waitlist gets people and a rule is made. Each of these is done at once, and the file
// is the one that it would have been without them.
func TestAllOfTheFileIsOfOneMoment(t *testing.T) { // PAY-AC33, PAY-AC34, E20
	t.Parallel()
	o := newOffice(t)
	o.muchOf()
	want := o.takes()
	beside := o.opens(o.acme, store.OpenWorkThere)
	during := &each{do: func(n int) error {
		if n == 2 {
			return beside.DeleteForm("f3")
		}
		if n == 3 {
			_, err := beside.AddFilterRule("block", "keyword", "zz-late", "")
			return err
		}
		id := fmt.Sprint("zz-late-", n)
		if _, err := beside.TakeSubmission(o.message("f0", id, 0, map[string]string{"message": id}), store.NoLimit()); err != nil {
			return err
		}
		_, err := beside.TakeEntry(store.WaitlistEntry{ID: id, WaitlistID: "w1", Email: id + "@visitors.example"}, store.NoLimit())
		return err
	}}
	if err := takeout.Write(t.Context(), during, o.Main, o.acme, o.own); err != nil {
		t.Fatalf("PAY-AC33 while others write, or for them, there is %v", err)
	}
	if during.n < 5 {
		t.Fatalf("the file was written in %d pieces, so this tests little", during.n)
	}
	got := opened(t, during.Bytes())
	got.hasNone("PAY-AC33", "zz-late")
	if fmt.Sprint(got.names) != fmt.Sprint(want.names) {
		t.Errorf("PAY-AC33 the file has %q, want %q", got.names, want.names)
	}
	for name, words := range want.all {
		if got.all[name] != words {
			t.Errorf("PAY-AC33 %s has %d bytes of another moment, want the %d of when it began", name, len(got.all[name]), len(words))
		}
	}
	if forms, err := beside.CountSubmissions("f3"); err != nil || forms != 0 {
		t.Errorf("the form was not deleted: %d, %v", forms, err)
	}
	if after := o.takes(); len(after.sheet("forms.csv").rows) != 3 {
		t.Error("PAY-AC33 the next file is still of the moment before")
	}
}

// TestAFileThatIsNotWholeIsAnError: the disk is full, the program stops, or something can't be
// read. None of these looks like a file that is made.
func TestAFileThatIsNotWholeIsAnError(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	o := newOffice(t)
	o.muchOf()
	full := errors.New("no space left on device")
	whole := &each{do: func(int) error { return nil }}
	o.must(takeout.Write(t.Context(), whole, o.Main, o.acme, o.own))
	if whole.n < 5 {
		t.Fatalf("the file was written in %d pieces, so this tests little", whole.n)
	}
	// The last piece is the list of what is in the zip.
	for _, at := range []int{1, 2, whole.n} {
		if err := takeout.Write(t.Context(), &each{do: func(n int) error {
			if n >= at {
				return full
			}
			return nil
		}}, o.Main, o.acme, o.own); !errors.Is(err, full) {
			t.Errorf("PAY-AC33 the disk is full at piece %d, and the file is %v", at, err)
		}
		if at == whole.n {
			break // a stop that comes then is after all of it
		}
		ctx, stop := context.WithCancel(t.Context())
		out := &each{do: func(n int) error {
			if n == at {
				stop()
			}
			return nil
		}}
		if err := takeout.Write(ctx, out, o.Main, o.acme, o.own); !errors.Is(err, context.Canceled) {
			t.Errorf("PAY-AC33 it is stopped at piece %d, and is %v after %d", at, err, out.n)
		}
		stop()
	}
	if err := takeout.Write(t.Context(), new(bytes.Buffer), o.Main, "nobody", o.own); err == nil {
		t.Error("PAY-AC33 the file of an organization that is not there is made")
	}
	// Nothing is held afterwards: whoever writes the next message does it at once.
	o.accepts(o.opens(o.acme, store.OpenWorkThere), "f0", "after", 0, map[string]string{"message": "x"})
}

// TestWhatCanNotBeReadIsNotLeftOut: each question to one of the two databases fails once.
func TestWhatCanNotBeReadIsNotLeftOut(t *testing.T) { // PAY-AC34, E20
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	for what, q := range map[string]*dbfail.Queries{"its own database": dbfail.Watch(t, o.own.DB()), "the main one": dbfail.Watch(t, o.DB())} {
		var err error
		n := q.Each(t, func() { err = takeout.Write(t.Context(), new(bytes.Buffer), o.Main, o.acme, o.own) }, func(refused string) {
			if err == nil {
				t.Errorf("PAY-AC34 of %s %s is refused, and the file is said to be whole", what, refused)
			}
		})
		if n == 0 {
			t.Errorf("%s is asked nothing, so this tests nothing", what)
		}
	}
}
