package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestABackupByCommandHasTheWholeFreebie, with who got it and their keys. That of the service, put
// back by the command, is in hosted_freebie_test.go beside the pages.
func TestABackupByCommandHasTheWholeFreebie(t *testing.T) { // ACT-AC39
	content := bytes.Repeat([]byte("\x00\xffa list\r\n"), 1<<20)[:10<<20]
	in := newInstall(t)
	key := ""
	in.open(t, func(s *store.Store) {
		if err := s.SaveFreebie(store.Freebie{FormID: "contact", Name: "list.pdf", Since: time.Now()}, bytes.NewReader(content)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.TakeSubmission(store.Submission{ID: "m1", FormID: "contact", RawData: `{"email":"elif@example.com"}`}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		g, err := s.GiftOf("m1")
		if err != nil {
			t.Fatal(err)
		}
		key = g.Key
	})
	folder := t.TempDir()
	t.Setenv("BACKUP_LOCAL_DIR", folder)
	works(t, "backup", "create")
	made, err := os.ReadDir(folder)
	if err != nil || len(made) != 1 {
		t.Fatalf("ACT-AC39 the folder holds %v, %v; want one backup", made, err)
	}
	s, err := store.New(filepath.Join(folder, made[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var got bytes.Buffer
	f, err := s.Freebie("contact")
	if err == nil {
		err = s.FreebieFile(f, &got)
	}
	if err != nil || f.Name != "list.pdf" || !bytes.Equal(got.Bytes(), content) {
		t.Errorf("ACT-AC39 the backup has %q with %d bytes, %v; want the same as given", f.Name, got.Len(), err)
	}
	if g, err := s.Gift("contact", key); err != nil || g.Email != "elif@example.com" {
		t.Errorf("ACT-AC39 the key from before opens %+v, %v", g, err)
	}
}

// TestTheCommandTakesNoCopyThatIsWrongAboutAFreebie: what is wrong with each is in support.Freebies.
func TestTheCommandTakesNoCopyThatIsWrongAboutAFreebie(t *testing.T) { // ACT-AC39, F1
	o := newOffices(t)
	content, err := os.ReadFile(inside(t, o.copies(), o.box+".db"))
	o.must(err)
	o.goesOn()
	before, copies := o.everything(), dirstate.Of(t, o.backups)
	var sound []string
	for _, one := range support.Freebies() {
		given := filepath.Join(t.TempDir(), "given.db")
		o.must(os.WriteFile(given, content, 0o600))
		o.must(one.Make(given))
		if one.Sound {
			sound = append(sound, given)
			continue
		}
		out, errOut, code := run("org", "restore", o.box, given)
		if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "damaged") {
			t.Errorf("ACT-AC39 F1 %s: it ended with %d, %q and %q, want one line that it is damaged", one.What, code, out, errOut)
		}
	}
	if diff := o.changedSince(before); diff != "" || dirstate.Of(t, o.backups) != copies {
		t.Errorf("ACT-AC39 F1 those that were refused left something in %q, and changed:\n%.2000s", o.inBackups(), diff)
	}
	for _, given := range sound {
		o.putsBack(given)
	}
}
