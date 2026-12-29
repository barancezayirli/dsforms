package takeout_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
)

// What a form gives, in the file with everything (T41 of phase 4). The names of the sheets and of
// their columns are said in planning/progress/phase-4/T41-tests.md.

// gives has a form give a file of this name and content.
func (o *office) gives(form, name string, content []byte) {
	o.t.Helper()
	o.must(o.own.SaveFreebie(store.Freebie{FormID: form, Name: name, Subject: "Yours", Text: "Hello {{name}}", Since: noon}, bytes.NewReader(content)))
}

// TestTheFileHasWhatEachFormGives: the file as it was given, however large, and who got it.
func TestTheFileHasWhatEachFormGives(t *testing.T) { // ACT-AC39
	t.Parallel()
	o := newOffice(t)
	for _, id := range []string{"f1", "f2", "f3"} {
		o.form(o.own, id, "Form "+id)
	}
	o.form(o.others, "zz-theirs", "Theirs")
	o.must(o.others.SaveFreebie(store.Freebie{FormID: "zz-theirs", Name: "zz-theirs.pdf", Since: noon}, strings.NewReader("zz-theirs")))
	content := make([]byte, freebie.Most)
	_, _ = rand.NewChaCha8([32]byte{3}).Read(content)
	o.gives("f1", "Price list 2027.pdf", content)
	o.must(o.own.SaveFreebie(store.Freebie{FormID: "f2", Link: "https://boxworks.example/guide?a=b", Name: "The box guide", Since: noon}, nil))
	o.accepts(o.own, "f1", "m1", time.Hour, map[string]string{"name": "Elif", "email": "elif@example.com"})
	o.accepts(o.own, "f2", "m2", time.Hour, map[string]string{"email": "omar@example.com"})
	o.holds(o.own, "f1", "h1", time.Hour, map[string]string{"email": "zz-held@example.com"}, store.NoLimit())
	o.accepts(o.own, "f3", "m3", time.Hour, map[string]string{"email": "none@example.com"})
	var keys []string
	for _, id := range []string{"m1", "m2"} {
		g, err := o.own.GiftOf(id)
		o.must(err)
		keys = append(keys, g.Key)
	}

	f := o.takes()
	given := f.sheet("freebies.csv")
	if len(given.rows) != 2 {
		t.Fatalf("ACT-AC39 two forms give something, and the file has %q", given.rows)
	}
	one, two := given.row("form_id", "f1"), given.row("form_id", "f2")
	for column, want := range map[string]string{"form": "Form f1", "name": "Price list 2027.pdf", "link": "", "size": fmt.Sprint(freebie.Most), "subject": "Yours", "body": "Hello {{name}}", "since": "2031-03-10T12:00:00Z"} {
		if got := given.cell(one, column); got != want {
			t.Errorf("ACT-AC39 the first form's freebie has %q as its %s, want %q", got, column, want)
		}
	}
	for column, want := range map[string]string{"form": "Form f2", "name": "The box guide", "link": "https://boxworks.example/guide?a=b", "file": ""} {
		if got := given.cell(two, column); got != want {
			t.Errorf("ACT-AC39 the second form's freebie has %q as its %s, want %q", got, column, want)
		}
	}
	at := given.cell(one, "file")
	if got, there := f.all[at]; !there || sha256.Sum256([]byte(got)) != sha256.Sum256(content) {
		t.Errorf("ACT-AC39 %q is in the file: %v, with %d bytes, and not the %d that were given", at, there, len(got), len(content))
	}
	if !strings.HasPrefix(at, "freebies/") || !strings.HasSuffix(at, "Price list 2027.pdf") {
		t.Errorf("ACT-AC39 the file stands at %q, want it in the folder freebies under its name", at)
	}

	got := f.sheet("gifts.csv")
	if len(got.rows) != 2 {
		t.Errorf("ACT-AC39 two got something, and the file has %q", got.rows)
	}
	elif := got.row("message_id", "m1")
	if got.cell(elif, "form") != "Form f1" || got.cell(elif, "form_id") != "f1" || got.cell(elif, "name") != "Elif" || got.cell(elif, "email") != "elif@example.com" {
		t.Errorf("ACT-AC39 who got the first is %q", elif)
	}
	// A key of 128 bits doesn't come up by chance.
	f.hasNone("ACT-AC39", append(keys, "zz-theirs")...)
}

// TestAFreebieHasANameThatEveryComputerTakes, in the file with everything: whatever it is called
// on the page, and however many are called the same.
func TestAFreebieHasANameThatEveryComputerTakes(t *testing.T) { // ACT-AC39, PAY-AC34
	t.Parallel()
	o := newOffice(t)
	names := []string{"list.pdf", "list.pdf", "LIST.PDF", "CON", "nul.txt", "com1.pdf", `a:b*c?"<>|.pdf`, "価格表.pdf", "price 🎁.pdf", strings.Repeat("Größe ", 30) + ".pdf",
		"../up.pdf", `..\up.pdf`, "freebie", "no ending", "a.pdf ", "freebies.csv", "l\u202eist.pdf"}
	for i, name := range names {
		id := fmt.Sprint("f", i)
		o.form(o.own, id, "Same")
		o.gives(id, "x.pdf", []byte("of "+id))
		_, err := o.own.DB().Exec("UPDATE freebies SET name = ? WHERE form_id = ?", name, id) // as an older version may have kept it
		o.must(err)
	}
	f := o.takes()
	given, seen := f.sheet("freebies.csv"), map[string]string{}
	for i, name := range names {
		id := fmt.Sprint("f", i)
		row := given.row("form_id", id)
		at := given.cell(row, "file")
		if got := f.all[at]; got != "of "+id {
			t.Errorf("ACT-AC39 the file called %q stands at %q with %q, want its own", name, at, got)
		}
		if wrong := opensAnywhere(at); wrong != "" {
			t.Errorf("ACT-AC39 the file called %q stands at %q: %s", name, at, wrong)
		}
		if ending := path.Ext(strings.TrimRight(name, " ")); ending != "" && !strings.EqualFold(path.Ext(at), ending) {
			t.Errorf("ACT-AC39 the file called %q stands at %q, without its ending", name, at)
		}
		if other, twice := seen[strings.ToLower(at)]; twice {
			t.Errorf("ACT-AC39 %q and %q are one file on Windows and on macOS", at, other)
		}
		seen[strings.ToLower(at)] = at
	}
}

// TestAFreebieThatIsNotWholeEndsTheFile: never a file with less than was given.
func TestAFreebieThatIsNotWholeEndsTheFile(t *testing.T) { // ACT-AC39, PAY-AC33
	t.Parallel()
	o := newOffice(t)
	o.form(o.own, "f1", "Contact")
	o.gives("f1", "list.pdf", bytes.Repeat([]byte("a list. "), 1<<18))
	_, err := o.own.DB().Exec("DELETE FROM freebie_files WHERE rowid = (SELECT max(rowid) FROM freebie_files)")
	o.must(err)
	if err := takeout.Write(t.Context(), new(bytes.Buffer), o.Main, o.acme, o.own); err == nil {
		t.Error("ACT-AC39 a part of a freebie is lost, and the file is made as if it were whole")
	}
}
