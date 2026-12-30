package store

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/freebie"
)

// What a form gives, and who got it (T41 of phase 4; after-a-submit.md R16, design §2 and E2, E11,
// E29, E32 to E34). The driver is box, in waiting_test.go.

const isGift StepKind = "freebie"

// aFile is n bytes that are no text and never repeat, so that two pieces can't change places.
func aFile(seed uint64, n int) []byte {
	out := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{byte(seed)}).Read(out)
	return out
}

// gives has a form give a file.
func (b *box) gives(form, name string, content []byte) Freebie {
	b.t.Helper()
	b.must(b.SaveFreebie(Freebie{FormID: form, Name: name, Subject: "Your price list", Text: "Hello {{name}}", Since: b.now}, bytes.NewReader(content)))
	f, err := b.Freebie(form)
	b.must(err)
	return f
}

// file is the whole file that a form gives now.
func (b *box) file(form string) []byte {
	b.t.Helper()
	f, err := b.Freebie(form)
	b.must(err)
	var out bytes.Buffer
	b.must(b.FreebieFile(f, &out))
	return out.Bytes()
}

// holds is all that a form gives, in one line: its columns, and its bytes as one number.
func (b *box) holds(form string) string {
	b.t.Helper()
	f, err := b.Freebie(form)
	if errors.Is(err, ErrNotFound) {
		return "nothing"
	}
	b.must(err)
	f.Since = f.Since.UTC()
	out := fmt.Sprintf("%+v", f)
	if f.Link == "" {
		content := b.file(form)
		if int64(len(content)) != f.Size {
			b.t.Errorf("ACT-AC32 the file of %s has %d bytes, and is said to have %d", form, len(content), f.Size)
		}
		out += fmt.Sprintf(" %x", sha256.Sum256(content))
	}
	return out
}

// oneNumber is what a query counts.
func (b *box) oneNumber(query string, args ...any) (n int) {
	b.t.Helper()
	b.must(b.DB().QueryRow(query, args...).Scan(&n))
	return n
}

// nothingIsLeft fails where the database has bytes of a file that nobody can get.
func (b *box) nothingIsLeft(when string) {
	b.t.Helper()
	const lost = "SELECT count(*) FROM freebie_files WHERE NOT EXISTS (SELECT 1 FROM freebies f WHERE f.id = freebie_id AND f.file = freebie_files.file AND f.link = '')"
	if n := b.oneNumber(lost); n != 0 {
		b.t.Errorf("ACT-AC32 %s, %d pieces are kept of a file that nobody gets", when, n)
	}
}

func TestAFormGivesOneWholeFileOrWhatItGaveBefore(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	whole := aFile(1, freebie.Most)
	broke := errors.New("zz-broke off")
	for before, first := range map[string]func(b *box){
		"nothing": func(*box) {},
		"a file":  func(b *box) { b.gives("f1", "old.pdf", aFile(2, 3<<20)) },
		"a link": func(b *box) {
			b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/old", Name: "The old guide", Since: b.now}, nil))
		},
	} {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			b, _ := inFile(t)
			first(b)
			b.gives("f2", "theirs.pdf", []byte("theirs"))
			was, theirs := b.holds("f1"), b.holds("f2")
			b.later()
			for what, tc := range map[string]struct {
				file io.Reader
				says error
			}{
				"one byte too many":     {io.MultiReader(bytes.NewReader(whole), strings.NewReader("x")), ErrFileTooLarge},
				"without an end":        {endless{}, ErrFileTooLarge},
				"empty":                 {strings.NewReader(""), ErrFileEmpty},
				"broken off at once":    {iotest.ErrReader(broke), broke},
				"broken off halfway":    {io.MultiReader(bytes.NewReader(whole[:5<<20]), iotest.ErrReader(broke)), broke},
				"broken off at the end": {io.MultiReader(bytes.NewReader(whole), iotest.ErrReader(broke)), broke},
				"cut off by its sender": {io.MultiReader(bytes.NewReader(whole[:100]), iotest.ErrReader(io.ErrUnexpectedEOF)), io.ErrUnexpectedEOF},
			} {
				err := b.SaveFreebie(Freebie{FormID: "f1", Name: "new.pdf", Subject: "zz-new", Since: b.now}, tc.file)
				if !errors.Is(err, tc.says) {
					t.Errorf("ACT-AC32 a file that is %s: %v, want %v", what, err, tc.says)
				}
				if is := b.holds("f1"); is != was {
					t.Errorf("ACT-AC32 after a file that is %s the form gives\n%s\nand before\n%s", what, is, was)
				}
				b.nothingIsLeft("after a file that is " + what)
			}
			for how, file := range map[string]io.Reader{"at once": bytes.NewReader(whole), "in bits": iotest.HalfReader(bytes.NewReader(whole)), "with its end": iotest.DataErrReader(bytes.NewReader(whole))} {
				b.must(b.SaveFreebie(Freebie{FormID: "f1", Name: "Price list 2027.pdf", Subject: "S", Text: "T", Since: b.now}, file))
				f, err := b.Freebie("f1")
				b.must(err)
				if f.ID == "" || f.FormID != "f1" || f.Link != "" || f.Name != "Price list 2027.pdf" || f.Size != freebie.Most || f.Subject != "S" || f.Text != "T" || !f.Since.Equal(b.now) {
					t.Errorf("ACT-AC32 exactly 10 MB, read %s: it gives %+v", how, f)
				}
				if !bytes.Equal(b.file("f1"), whole) {
					t.Errorf("ACT-AC32 exactly 10 MB, read %s: other bytes come back", how)
				}
				b.nothingIsLeft("after another file")
			}
			if is := b.holds("f2"); is != theirs {
				t.Errorf("ACT-AC32 another form gives\n%s\nand before\n%s", is, theirs)
			}
			if err := b.SaveFreebie(Freebie{FormID: "gone", Name: "a.pdf"}, strings.NewReader("a")); !errors.Is(err, ErrNotFound) {
				t.Errorf("ACT-AC32 a form that is not there is given a file: %v", err)
			}
		})
	}
}

// endless is a file without an end.
type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

// TestWhatIsSavedWithoutAFile: the words of the email, a link for a file and a file for a link.
func TestWhatIsSavedWithoutAFile(t *testing.T) { // ACT-AC32, ACT-R16
	t.Parallel()
	b, _ := inFile(t)
	if err := b.SaveFreebie(Freebie{FormID: "f1", Subject: "S"}, nil); !errors.Is(err, ErrNoFile) {
		t.Errorf("ACT-AC32 no file, where there is none: %v, want %v", err, ErrNoFile)
	}
	b.want("ACT-AC32 it gives", b.holds("f1"), "nothing")
	content := aFile(3, 300_000)
	was := b.gives("f1", "a.pdf", content)
	since := b.now
	b.later()
	b.must(b.SaveFreebie(Freebie{FormID: "f1", Subject: "Other", Text: "words", Since: b.now}, nil))
	is, err := b.Freebie("f1")
	b.must(err)
	if want := (Freebie{ID: was.ID, FormID: "f1", Name: "a.pdf", Size: 300_000, Subject: "Other", Text: "words"}); !is.Since.Equal(since) || !sameBut(is, want) {
		t.Errorf("ACT-R16 with other words it gives %+v, want the file of before, since then", is)
	}
	if !bytes.Equal(b.file("f1"), content) {
		t.Error("ACT-AC32 with other words it gives other bytes")
	}
	b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The box guide", Since: b.now}, nil))
	is, err = b.Freebie("f1")
	b.must(err)
	if want := (Freebie{ID: was.ID, FormID: "f1", Link: "https://boxworks.example/guide", Name: "The box guide"}); !sameBut(is, want) || !is.Since.Equal(b.now) {
		t.Errorf("ACT-R16 a link in the place of the file: %+v, want %+v", is, want)
	}
	b.nothingIsLeft("after a link took its place")
	if err := b.SaveFreebie(Freebie{FormID: "f1", Name: "The box guide"}, nil); !errors.Is(err, ErrNoFile) {
		t.Errorf("ACT-AC32 a file again, and none is sent: %v, want %v", err, ErrNoFile)
	}
	if again := b.gives("f1", "b.pdf", content); again.ID != was.ID || again.Link != "" {
		t.Errorf("ACT-R16 a file in the place of the link: %+v, want it to be the same freebie, %s", again, was.ID)
	}

	b.must(b.RemoveFreebie("f1"))
	b.want("ACT-R16 removed, it gives", b.holds("f1"), "nothing")
	b.nothingIsLeft("after it was removed")
	if err := b.RemoveFreebie("f1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-R16 removed twice: %v", err)
	}
	if again := b.gives("f1", "b.pdf", content); again.ID == was.ID || again.ID == "" {
		t.Errorf("ACT-AC33 given after it was removed, it has the id %q, want another one than %q", again.ID, was.ID)
	}
	b.must(b.DeleteForm("f1"))
	if n := b.oneNumber("SELECT (SELECT count(*) FROM freebies) + (SELECT count(*) FROM freebie_files)"); n != 0 {
		t.Errorf("ACT-AC33 the form is deleted, and %d rows of its freebie are there (E11)", n)
	}
}

// sameBut is whether two are the same to whoever sees them, but for the time.
func sameBut(a, b Freebie) bool {
	seen := func(f Freebie) Freebie {
		return Freebie{ID: f.ID, FormID: f.FormID, Link: f.Link, Name: f.Name, Size: f.Size, Subject: f.Subject, Text: f.Text}
	}
	return seen(a) == seen(b)
}

// TestAFileThatIsStillReadHoldsUpNobody: half of it is there when a message comes, when another
// program looks, and when the program ends there and then.
func TestAFileThatIsStillReadHoldsUpNobody(t *testing.T) { // ACT-AC32, ACT-AC33, design E34
	t.Parallel()
	b, path := inFile(t)
	b.gives("f1", "old.pdf", aFile(4, 1<<20))
	was := b.holds("f1")
	content := aFile(5, 8<<20)
	out, in := io.Pipe()
	saved := make(chan error, 1)
	go func() { saved <- b.SaveFreebie(Freebie{FormID: "f1", Name: "new.pdf", Since: b.now}, out) }()
	if _, err := in.Write(content[:5<<20]); err != nil { // it returns when all of it was read
		t.Fatal(err)
	}
	other := &box{Store: openWork(t, path), t: t, now: b.now}
	if got, err := other.TakeSubmission(other.typed("m1", "f1"), other.limits(9, 9)); err != nil || got != InInbox {
		t.Errorf("ACT-AC33 with half of a file read a message is not let in: %v, %v", got, err)
	}
	other.want("ACT-AC32 with half of it read, the form gives", other.holds("f1"), was)

	// What a program finds that begins on what is on the disk now.
	left := &box{Store: openWork(t, asOnTheDisk(t, path)), t: t, now: b.now}
	left.want("ACT-AC32 after an end halfway the form gives", left.holds("f1"), was)
	left.nothingIsLeft("after an end halfway")

	go func() {
		_, err := in.Write(content[5<<20:])
		in.CloseWithError(err)
	}()
	if err := <-saved; err != nil {
		t.Fatalf("ACT-AC32 a file that took its time is not kept: %v", err)
	}
	if !bytes.Equal(other.file("f1"), content) {
		t.Error("ACT-AC32 a file that took its time has other bytes")
	}
	b.nothingIsLeft("after a file that took its time")
}

// asOnTheDisk is a copy of a database and what stands beside it, as they are now.
func asOnTheDisk(t *testing.T, path string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), filepath.Base(path))
	for _, end := range []string{"", "-wal"} {
		content, err := os.ReadFile(path + end)
		if err == nil {
			err = os.WriteFile(to+end, content, 0o600)
		}
		if err != nil && (end == "" || !errors.Is(err, os.ErrNotExist)) {
			t.Fatal(err)
		}
	}
	return to
}

func TestOfTwoWhoSaveAtOnceOneHasAllOfIt(t *testing.T) { // ACT-AC32
	t.Parallel()
	b, path := inFile(t)
	files := map[string][]byte{"one.pdf": aFile(6, 4<<20), "two.pdf": aFile(7, 3<<20)}
	for round := range 5 {
		var both sync.WaitGroup
		both.Add(2)
		var ended sync.WaitGroup
		for name, content := range files {
			s := openWork(t, path)
			ended.Go(func() {
				half := &meets{first: bytes.NewReader(content[:2<<20]), then: bytes.NewReader(content[2<<20:]), at: &both}
				if err := s.SaveFreebie(Freebie{FormID: "f1", Name: name, Subject: name, Since: b.now}, half); err != nil {
					t.Errorf("ACT-AC32 round %d: %s is refused: %v", round, name, err)
				}
			})
		}
		ended.Wait()
		f, err := b.Freebie("f1")
		b.must(err)
		if want := files[f.Name]; want == nil || f.Subject != f.Name || f.Size != int64(len(want)) || !bytes.Equal(b.file("f1"), want) {
			t.Errorf("ACT-AC32 round %d: two saved at once, and it gives %+v with bytes of neither, or a mix", round, f)
		}
		b.nothingIsLeft("after two saved at once")
	}
}

// meets is a file of which the second part comes when the first of both was read.
type meets struct {
	first, then io.Reader
	at          *sync.WaitGroup
	met         bool
}

func (m *meets) Read(p []byte) (int, error) {
	if !m.met {
		n, err := m.first.Read(p)
		if n > 0 || err != io.EOF {
			return n, err
		}
		m.met = true
		m.at.Done()
		m.at.Wait()
	}
	return m.then.Read(p)
}

// TestAFileThatIsReplacedWhileItIsReadIsNeverAMix: the whole old one, or an error behind its
// beginning. Whoever reads slowly holds up nobody who writes.
func TestAFileThatIsReplacedWhileItIsReadIsNeverAMix(t *testing.T) { // ACT-AC33, design E33
	t.Parallel()
	for what, change := range map[string]func(b *box) error{
		"replaced":          func(b *box) error { b.gives("f1", "new.pdf", aFile(9, 8<<20)); return nil },
		"now a link":        func(b *box) error { return b.SaveFreebie(Freebie{FormID: "f1", Link: "https://a.example"}, nil) },
		"removed":           func(b *box) error { return b.RemoveFreebie("f1") },
		"removed and other": func(b *box) error { _ = b.RemoveFreebie("f1"); b.gives("f1", "new.pdf", aFile(9, 8<<20)); return nil },
		"without its form":  func(b *box) error { return b.DeleteForm("f1") },
		"left as it is":     func(b *box) error { b.comes("m1", 9); return nil },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b, path := inFile(t)
			old := aFile(8, 8<<20)
			f := b.gives("f1", "old.pdf", old)
			other := &box{Store: openWork(t, path), t: t, now: b.now}
			got := &slowly{then: func() { other.must(change(other)) }}
			err := b.FreebieFile(f, got)
			if got.largest > 1<<20 {
				t.Errorf("ACT-AC33 the file is given in pieces of %d bytes, so that much of it is in memory", got.largest)
			}
			switch {
			case err == nil && !bytes.Equal(got.has.Bytes(), old):
				t.Errorf("ACT-AC33 a file that is %s meanwhile ends well with %d bytes, which are not the old ones", what, got.has.Len())
			case err != nil && (what == "left as it is" || !bytes.HasPrefix(old, got.has.Bytes())):
				t.Errorf("ACT-AC33 a file that is %s meanwhile: %v, after %d bytes; want the beginning of the old one", what, err, got.has.Len())
			}
		})
	}
	b, _ := inFile(t)
	f := b.gives("f1", "old.pdf", aFile(8, 2<<20))
	full := errors.New("zz-gone")
	if err := b.FreebieFile(f, iotestWriter{full}); !errors.Is(err, full) {
		t.Errorf("ACT-AC33 whoever reads is gone, and it says %v", err)
	}
	b.must2("DELETE FROM freebie_files WHERE piece = (SELECT max(piece) FROM freebie_files)")
	if err := b.FreebieFile(f, io.Discard); err == nil {
		t.Error("ACT-AC33 a file without its last piece ends well")
	}
}

type iotestWriter struct{ err error }

func (w iotestWriter) Write([]byte) (int, error) { return 0, w.err }

// slowly does something after the first piece that it is given.
type slowly struct {
	has     bytes.Buffer
	largest int
	then    func()
}

func (s *slowly) Write(p []byte) (int, error) {
	n, err := s.has.Write(p)
	s.largest = max(s.largest, len(p))
	if s.then != nil {
		then := s.then
		s.then = nil
		then()
	}
	return n, err
}

// giftOf is what a message got, nil for nothing.
func (b *box) giftOf(id string) *Gift {
	b.t.Helper()
	g, err := b.GiftOf(id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	b.must(err)
	return &g
}

var aKey = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`) // 128 bits, as it can stand in an address

// TestWhoeverIsLetInGetsTheFreebieWhicheverWay: with a run of its email, and on the page only when
// the message is let in on arrival.
func TestWhoeverIsLetInGetsTheFreebieWhicheverWay(t *testing.T) { // ACT-R16, ACT-AC33, design §2, E29
	t.Parallel()
	eachWayIn(t, func(t *testing.T, b *box, in func() error) {
		f := b.gives("f1", "list.pdf", []byte("a list"))
		b.gives("f2", "theirs.pdf", []byte("another"))
		b.has("f1", mailTo)
		if g := b.giftOf("m1"); g != nil {
			t.Errorf("ACT-AC33 before it is let in it got %+v", g)
		}
		b.must(in())
		g := b.giftOf("m1")
		if g == nil {
			t.Fatal("ACT-AC33 let in, it got nothing")
		}
		arrives := strings.HasSuffix(t.Name(), "it_arrives")
		if g.SubmissionID != "m1" || g.FormID != "f1" || g.FreebieID != f.ID || g.Email != secret+"-m1@example.com" || g.OnPage != arrives || !g.Until.Equal(b.now.Add(GiftFor)) {
			t.Errorf("ACT-AC33 let in, it got %+v; want it from f1, to its address, on the page %v, until 30 days after %v", *g, arrives, b.now)
		}
		if !aKey.MatchString(g.Key) {
			t.Errorf("ACT-AC33 its key is %q, want 128 bits that stand in an address", g.Key)
		}
		if by, err := b.Gift("f1", g.Key); err != nil || by != *g {
			t.Errorf("ACT-AC33 its key leads to %+v, %v; want %+v", by, err, *g)
		}
		if is := b.runOf("m1", isGift); is.State != RunWaits || is.Tries != 0 {
			t.Errorf("ACT-R16 its email is %+v, want that it waits", is)
		}
		if n := len(strings.Split(b.ran("m1"), ", ")); n != 2 {
			t.Errorf("ACT-R16 it has the runs %q, want one of the step and one of the freebie", b.ran("m1"))
		}
		b.want("ACT-R16 the steps of the form", b.listed("f1"), mailTo) // design §2: not in the list
	})
}

func TestAMessageAndItsGiftAreOneWrite(t *testing.T) { // ACT-R16, design §2
	t.Parallel()
	for _, table := range []string{"gifts", "runs"} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			eachWayIn(t, func(t *testing.T, b *box, in func() error) {
				b.gives("f1", "list.pdf", []byte("a list"))
				b.must2("CREATE TRIGGER zz BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT, 'zz-full'); END")
				kept := dbfail.Keep(t, b.DB())
				if err := in(); err == nil || !strings.Contains(err.Error(), "zz-full") {
					t.Errorf("ACT-R16 a row of %s can't be written, and it says %v; want the reason", table, err)
				}
				if changed := kept.Changed(); changed != "" {
					t.Errorf("ACT-R16 a row of %s can't be written, and this is there all the same:\n%s", table, changed)
				}
			})
		})
	}
}

func TestWhoIsNotLetInGetsNothing(t *testing.T) { // ACT-AC33, design E2, E12
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.spam("held", 9)
	b.spam("hidden", 0)
	b.comes("over", 0)
	b.must(second(b.TakeSubmission(b.typed("elsewhere", "f2"), b.limits(9, 9))))
	b.later()
	b.must(second(b.TakeSubmission(b.typed("without", "f1"), b.limits(9, 9).WithoutFreebie())))
	b.must(second(b.TakeSubmission(b.typed("unlimited", "f1"), NoLimit().WithoutFreebie())))
	for _, id := range []string{"held", "hidden", "over", "elsewhere", "without", "unlimited"} {
		if g := b.giftOf(id); g != nil {
			t.Errorf("ACT-AC33 %s got %+v", id, *g)
		}
		says := "" // E12: of one that was let in while the plan had no freebie, that it had none
		if id == "without" || id == "unlimited" {
			says = "freebie left_out plan 0"
		}
		if ran := b.ran(id); ran != says {
			t.Errorf("ACT-AC33 %s has the runs %q, want %q", id, ran, says)
		}
	}
	// It is lost for good to whoever came while the plan had none; those that were not let in yet get it.
	b.must(second(b.HoldByHand("without", "ada", b.limits(9, 9))))
	b.release(9, "held", "without")
	b.letIn(9)
	for id, gets := range map[string]bool{"held": true, "over": true, "without": false, "unlimited": false} {
		if g := b.giftOf(id); (g != nil) != gets {
			t.Errorf("ACT-R16 %s got %+v, want something: %v", id, g, gets)
		}
	}
	b.must(b.RemoveFreebie("f1"))
	b.comes("after", 9)
	if g := b.giftOf("after"); g != nil {
		t.Errorf("ACT-AC33 the freebie is removed, and a message got %+v", *g)
	}
}

// TestWhoLandsOnAnotherPageGetsItByEmailAlone.
func TestWhoLandsOnAnotherPageGetsItByEmailAlone(t *testing.T) { // ACT-AC33, design E32
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	sub := b.typed("m1", "f1")
	sub.LandsElsewhere = true
	b.must(second(b.TakeSubmission(sub, b.limits(9, 9))))
	if g := b.giftOf("m1"); g == nil || g.OnPage || b.runOf("m1", isGift).State != RunWaits {
		t.Errorf("ACT-AC33 whoever lands on the owner's own page got %+v, want it not on the page, and its email waiting", g)
	}
}

// TestAMessageGetsItsGiftOnce: marked as spam and back, it has the key of before.
func TestAMessageGetsItsGiftOnce(t *testing.T) { // ACT-AC33, E9, E10
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.comes("m1", 9)
	was := b.giftOf("m1")
	for range 3 {
		b.must(second(b.HoldByHand("m1", "ada", b.limits(9, 9))))
		b.later()
		b.release(9, "m1")
	}
	if is := b.giftOf("m1"); was == nil || is == nil || is.Key != was.Key || b.oneNumber("SELECT count(*) FROM gifts") != 1 {
		t.Errorf("ACT-AC33 three times spam and back, it got %+v, and at first %+v", is, was)
	}
}

func TestAMessageWithoutAnAddressGetsItOnThePageAlone(t *testing.T) { // ACT-AC33
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	for id, data := range map[string]string{"none": `{"message":"zz"}`, "empty": `{"email":"","message":"zz"}`} {
		b.must(second(b.TakeSubmission(Submission{ID: id, FormID: "f1", RawData: data, CreatedAt: b.now}, b.limits(9, 9))))
		if g := b.giftOf(id); g == nil || g.Email != "" || !g.OnPage || !aKey.MatchString(g.Key) {
			t.Errorf("ACT-AC33 %s got %+v, want it on the page, and no address", id, g)
		}
		b.want("ACT-AC33 without an address, the runs of "+id, b.ran(id), "")
	}
}

func TestAKeyOpensOneGiftOfOneForm(t *testing.T) { // ACT-AC33, design E2, E33
	t.Parallel()
	b, _ := inFile(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.gives("f2", "theirs.pdf", []byte("another"))
	var keys []string
	for i := range 40 {
		id := fmt.Sprint("m", i)
		b.must(second(b.TakeSubmission(b.typed(id, []string{"f1", "f2"}[i%2]), b.limits(99, 9))))
		g := b.giftOf(id)
		if g == nil {
			t.Fatalf("ACT-AC33 %s got nothing", id)
		}
		keys = append(keys, g.Key)
	}
	if n := len(slices.Compact(slices.Sorted(slices.Values(keys)))); n != len(keys) {
		t.Fatalf("ACT-AC33 40 messages have %d keys", n)
	}
	first := keys[0]
	for what, asked := range map[string][2]string{
		"of another form": {"f2", first}, "none": {"f1", ""}, "in other letters": {"f1", swapped(first)}, "cut short": {"f1", first[:len(first)-1]},
		"longer": {"f1", first + "a"}, "of any signs": {"f1", "%"}, "of as many of any signs": {"f1", strings.Repeat("_", len(first))},
		"a line behind": {"f1", first + "\n"}, "a zero behind": {"f1", first + "\x00"}, "of a form that is not there": {"gone", first},
	} {
		if g, err := b.Gift(asked[0], asked[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("ACT-AC33 a key that is %s leads to %+v, %v", what, g, err)
		}
	}
	b.must(b.DeleteSubmission("m0"))
	if _, err := b.Gift("f1", first); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-AC33 the message is deleted, and its key: %v (E11)", err)
	}
	b.must(b.DeleteForm("f1"))
	if n := b.oneNumber("SELECT count(*) FROM gifts WHERE form_id = 'f1'"); n != 0 {
		t.Errorf("ACT-AC33 the form is deleted, and %d of its gifts are there (E11)", n)
	}
	if _, err := b.Gift("f2", keys[1]); err != nil {
		t.Errorf("ACT-AC33 another form's key, when one was deleted: %v", err)
	}
	b.must(b.RemoveFreebie("f2")) // who got it stays, so that the page can say it is not given any more
	if g, err := b.Gift("f2", keys[1]); err != nil || g.Key != keys[1] {
		t.Errorf("ACT-AC33 the freebie is removed, and its key leads to %+v, %v", g, err)
	}
}

// swapped has small letters for large ones, and the other way round.
func swapped(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		if r >= 'A' && r <= 'Z' {
			return r - 'A' + 'a'
		}
		return r
	}, s)
}

// TestWhetherAHeldLinkWorksIsAskedOfTheHeldOnesAlone: each look at the quarantine asks it, so it costs
// what the held ones do, however many others got a freebie.
func TestWhetherAHeldLinkWorksIsAskedOfTheHeldOnesAlone(t *testing.T) { // P4-end N1, N5, ORG-AC30
	t.Parallel()
	const held = 3
	costs := map[int]int{} // rows read, by how many others there are
	for _, others := range []int{10, 400} {
		b, path := inFile(t)
		b.gives("f1", "list.pdf", []byte("a list"))
		b.comes("m", 5000)
		b.clones("submissions", "m", others+held-1, "")
		b.must2(`INSERT INTO gifts (submission_id, form_id, freebie_id, key, until)
			SELECT s.id, s.form_id, g.freebie_id, 'key-' || s.id, g.until FROM submissions s, gifts g WHERE g.submission_id = 'm' AND s.id != 'm'`)
		b.must2(fmt.Sprintf("UPDATE submissions SET is_held = 1 WHERE id IN (SELECT id FROM submissions WHERE id != 'm' ORDER BY id LIMIT %d)", held))
		w, asks := b.working(path)
		if is, err := w.HeldLinksAtWork(b.now); err != nil || !is {
			t.Fatalf("N1 of %d held ones beside %d others a link works: %v, %v; want that one does", held, others, is, err)
		}
		costs[others] = asks.rows
		read := map[string]bool{}
		for _, q := range asks.asked {
			// A step names a table as the question calls it.
			called := map[string]string{}
			for _, m := range regexp.MustCompile(`\b(gifts|submissions)\b(?:\s+(?:AS\s+)?(\w+))?`).FindAllStringSubmatch(q.text, -1) {
				called[m[1]], called[m[2]] = m[1], m[1]
			}
			for _, step := range b.steps(q) {
				m := regexp.MustCompile(`^(?:SCAN|SEARCH) (\w+)`).FindStringSubmatch(step)
				if m == nil || called[m[1]] == "" {
					continue
				}
				table := called[m[1]]
				read[table] = true
				if by := map[string]string{"submissions": "is_held=?", "gifts": "(submission_id=?)"}[table]; !strings.Contains(step, by) {
					t.Errorf("N1 the held ones come first, and what each got by its id: %q goes through more", step)
				}
			}
		}
		if len(read) != 2 {
			t.Errorf("N1 the tables %v were read, so this looks at little", read)
		}
		b.must2("UPDATE gifts SET until = '2020-01-01 00:00:00' WHERE submission_id IN (SELECT id FROM submissions WHERE is_held = 1)")
		if is, err := b.HeldLinksAtWork(b.now); err != nil || is {
			t.Errorf("N1 with the links of the held ones over, and those of %d others not, a held one works: %v, %v", others, is, err)
		}
	}
	if costs[10] != costs[400] {
		t.Errorf("N1 with 10 others it reads %d rows, and with 400 it reads %d; want the same", costs[10], costs[400])
	}
}
