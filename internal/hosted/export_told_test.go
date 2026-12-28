package hosted_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/service"
)

// The email that a file is there: to whom, and how often (T28, review 7). What it says is in
// export_mail_test.go.

// TestTheEmailIsForWhoeverMayHaveTheFileThen: it is owed since before the program ended, and what
// became of whoever asked meanwhile decides. It is settled then, and no later start sends one.
func TestTheEmailIsForWhoeverMayHaveTheFileThen(t *testing.T) { // PAY-AC33, PAY-AC35, PAY-AC39, review 7
	t.Parallel()
	told := "owner zz-mia@people.example " + itIsReady
	for what, tt := range map[string]struct {
		meanwhile func(f *folder, mia string)
		want      []string
	}{
		"an owner still": {func(*folder, string) {}, []string{told}},
		"an admin now":   {func(f *folder, _ string) { f.becomes(0, "zz-mia", service.Admin) }, nil},
		"out of it": {func(f *folder, mia string) {
			f.by(func(m *service.Main) error { return m.RemoveMember(f.ids[0], mia, mia) })
		}, nil},
		"their account is deleted": {func(f *folder, _ string) {
			f.by(func(m *service.Main) error {
				mia, err := m.CheckPassword("zz-mia@people.example", "a long passphrase")
				if err != nil {
					return err
				}
				return m.DeleteAccount(mia)
			})
		}, nil},
		"on its last day":       {func(f *folder, _ string) { f.later(time.Date(2027, time.March, 22, 23, 59, 59, 0, time.UTC)) }, []string{told}},
		"after its last day":    {func(f *folder, _ string) { f.later(time.Date(2027, time.March, 23, 0, 0, 0, 0, time.UTC)) }, nil},
		"its file is not there": {func(f *folder, _ string) { f.must(os.RemoveAll(filepath.Join(f.dir, "exports"))) }, nil},
		"it was tried once":     {func(f *folder, _ string) { f.sql(-1, "UPDATE exports SET mail = 1") }, []string{told}},
		"it was tried twice":    {func(f *folder, _ string) { f.sql(-1, "UPDATE exports SET mail = 0") }, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.joins(0, "zz-mia", service.Owner)
			w := new(numbered)
			// The first program has no mail server, and ends with the email owed.
			z := f.zips(w, func(o *hosted.ExportOptions) { o.Accounts = &hosted.Accounts{} })
			mia, err := z.base.GetUserByUsername("zz-mia@people.example")
			f.must(err)
			f.must(z.zips.Ask(f.ids[0], mia.ID))
			z.settled()
			f.is("PAY-AC33 without a mail server it stands", z.stands(0), "file 1")
			z.stops()
			f.hasTold("PAY-AC33 without a mail server")
			tt.meanwhile(f, mia.ID)
			for range 2 {
				z = f.zips(w, nil)
				z.zips.Recover()
				z.settled()
				z.stops()
			}
			f.hasTold("PAY-AC33 "+what, tt.want...)
			if n := w.begun.Load(); n != 1 {
				t.Errorf("PAY-AC33 for its email the file was made %d times", n)
			}
		})
	}
}

// TestAnEmailThatIsRefusedIsNotSentAgain, while one that a stop cut off is, once. The file is
// there either way.
func TestAnEmailThatIsRefusedIsNotSentAgain(t *testing.T) { // PAY-AC33, review 7
	t.Parallel()
	for what, tt := range map[string]struct {
		stops bool
		want  []string
	}{"refused": {false, nil}, "cut off by a stop": {true, []string{"owner zz-ada@people.example " + itIsReady}}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			w := new(numbered)
			z := f.zips(w, nil)
			f.answers(func(string) error {
				if tt.stops {
					z.work.Stop()
				}
				return errors.New("zz-ada@people.example is not known here")
			})
			z.makes(0)
			f.is("PAY-AC33 it stands", z.stands(0), "file 1")
			z.stops()
			f.answers(nil)
			for range 2 {
				z = f.zips(w, nil)
				z.zips.Recover()
				z.settled()
				f.is("PAY-AC33 after a start it stands", z.stands(0), "file 1")
				z.stops()
			}
			f.hasTold("PAY-AC33 after two starts", tt.want...)
		})
	}
}
