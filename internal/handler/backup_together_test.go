package handler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// aDisk is a page of the backups on a disk of which size bytes are free before anything is put
// there.
type aDisk struct {
	t      *testing.T
	s      *store.Store
	r      http.Handler
	size   int64
	folder string
	copied []byte // what is sent, whole, and kind is what it is
	kind   string
}

// aDiskFor is one with room for so many restores of one copy at once, and nearly for one more.
func aDiskFor(t *testing.T, many int64) *aDisk {
	t.Helper()
	s, r, path, h := setupBackup(t)
	made := filepath.Join(t.TempDir(), "backup.db")
	other, err := store.New(made)
	if err != nil {
		t.Fatal(err)
	}
	for _, do := range []error{
		other.CreateForm(store.Form{ID: "imported", Name: "Imported"}),
		other.SaveFreebie(store.Freebie{FormID: "imported", Name: "list.pdf"}, strings.NewReader(strings.Repeat("a list\r\n", 1<<18))),
		other.Close(),
	} {
		if do != nil {
			t.Fatal(do)
		}
	}
	body, kind := createMultipartFile(t, "file", "backup.db", made)
	d := &aDisk{t: t, s: s, r: r, folder: filepath.Dir(path), copied: body.Bytes(), kind: kind}
	d.size = sqlfile.RoomToSpare + (copyTimes*many+1)*int64(len(d.copied))
	h.Room = func(string) (uint64, error) {
		files, err := filepath.Glob(filepath.Join(d.folder, backup.StagedUploadPattern))
		left := d.size
		for _, file := range files {
			if info, err := os.Stat(file); err == nil {
				left -= info.Size()
			}
		}
		return uint64(max(left, 0)), err
	}
	return d
}

// sends sends body as length bytes, or -1 for one that doesn't say, and gives what the person is told.
func (d *aDisk) sends(cookie *http.Cookie, body io.Reader, length int) (said string) {
	d.t.Helper()
	req := httptest.NewRequest("POST", "/admin/backups/import", body)
	req.ContentLength = int64(length)
	req.Header.Set("Content-Type", d.kind)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	d.r.ServeHTTP(w, req)
	kind, message := flashFrom(d.t, w)
	return kind + " " + message
}

// begins is a restore of which half came. ends has the rest come, or what else is sent, and gives
// what its person is told.
func (d *aDisk) begins() (ends func(rest []byte, broken error) string) {
	d.t.Helper()
	out, in := io.Pipe()
	d.t.Cleanup(func() { in.Close() })
	said := make(chan string, 1)
	cookie := loginCookie(d.t, d.s)
	go func() { said <- d.sends(cookie, out, len(d.copied)) }()
	took := make(chan error, 1)
	go func() { _, err := in.Write(d.copied[:len(d.copied)/2]); took <- err }() // it returns when all of it was read
	select {
	case err := <-took:
		if err != nil {
			d.t.Fatal(err)
		}
	case what := <-said:
		d.t.Fatalf("ACT-AC39 F3 a restore with room for it ends before its half came: %q", what)
	}
	return func(rest []byte, broken error) string {
		d.t.Helper()
		go func() { _, _ = in.Write(rest); in.CloseWithError(broken) }()
		return support.Within(d.t, support.Hangs, said, "the end of a restore")
	}
}

type counted struct {
	io.Reader
	read int
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.read += n
	return n, err
}

const putBack = restored + " "

// TestARestoreCountsWhatAnotherStillTakes: two at once that each find room for itself alone would
// fill the disk together, and then no message comes in. What one needs is free again when it ends,
// however it does.
func TestARestoreCountsWhatAnotherStillTakes(t *testing.T) { // ACT-AC39, F3, design §2
	t.Parallel()
	for how, end := range map[string]func(d *aDisk, ends func([]byte, error) string) (said string, want string){
		"is put back": func(d *aDisk, ends func([]byte, error) string) (string, string) {
			return ends(d.copied[len(d.copied)/2:], nil), putBack
		},
		"breaks off": func(d *aDisk, ends func([]byte, error) string) (string, string) {
			return ends(nil, io.ErrUnexpectedEOF), "error The uploaded file could not be taken over whole. Your database is unchanged."
		},
		"is no copy": func(d *aDisk, ends func([]byte, error) string) (string, string) {
			rest := make([]byte, len(d.copied)-len(d.copied)/2) // nothing, but for the end of the post
			copy(rest[len(rest)-200:], d.copied[len(d.copied)-200:])
			return ends(rest, nil), "error That file was rejected. Your database is unchanged."
		},
	} {
		t.Run("one that "+how, func(t *testing.T) {
			t.Parallel()
			d := aDiskFor(t, 1)
			ends := d.begins()
			for _, length := range []int{len(d.copied), -1} { // the second doesn't say how long it is
				body := &counted{Reader: bytes.NewReader(d.copied)}
				if said := d.sends(loginCookie(t, d.s), body, length); !strings.HasPrefix(said, "error There is not enough room on the disk") || !strings.HasSuffix(said, "Your database is unchanged.") {
					t.Fatalf("ACT-AC39 F3 beside a restore that takes the room another, said to be %d bytes, is told %q, want that there is not enough", length, said)
				}
				if length > 0 && body.read > 0 || body.read > len(d.copied)/2 {
					t.Errorf("ACT-AC39 F3 beside a restore that takes the room %d bytes of another, said to be %d, are read", body.read, length)
				}
			}
			if said, want := end(d, ends); said != want {
				t.Fatalf("ACT-AC39 F3 the first is told %q, want %q", said, want)
			}
			if said := d.sends(loginCookie(t, d.s), bytes.NewReader(d.copied), len(d.copied)); said != putBack {
				t.Errorf("ACT-AC39 F3 after a restore that %s the next is told %q, want it to be put back", how, said)
			}
		})
	}
	t.Run("two for which there is room", func(t *testing.T) {
		t.Parallel()
		d := aDiskFor(t, 2)
		ends := d.begins()
		if said := d.sends(loginCookie(t, d.s), bytes.NewReader(d.copied), len(d.copied)); said != putBack {
			t.Errorf("ACT-AC39 F3 with room for both the second is told %q", said)
		}
		if said := ends(d.copied[len(d.copied)/2:], nil); said != putBack {
			t.Errorf("ACT-AC39 F3 with room for both the first is told %q", said)
		}
	})
}

// TestACopyIsNotMadeInTheRoomThatARestoreTakes: the temporary folder and the data are on one disk here, as on most
// computers, and the restore was there first.
func TestACopyIsNotMadeInTheRoomThatARestoreTakes(t *testing.T) { // ACT-AC39, P4-end P17
	t.Parallel()
	d := aDiskFor(t, 1)
	d.size = sqlfile.RoomToSpare + copyTimes*int64(len(d.copied)) + 1 // enough for the restore, or for a copy
	cookie := loginCookie(t, d.s)
	copies := func() *httptest.ResponseRecorder {
		return sendAs(t, cookie, d.r, "GET", "/admin/backups/export", nil, "")
	}
	ends := d.begins()
	w := copies()
	if w.Code != http.StatusFound {
		t.Fatalf("ACT-AC39 beside a restore that takes the room a copy is made: %d", w.Code)
	}
	if kind, said := flashFrom(t, w); kind != "error" || !strings.HasPrefix(said, "There is not enough room in the temporary folder for a copy") {
		t.Errorf("ACT-AC39 beside a restore that takes the room the page says, as %s, %q", kind, said)
	}
	if said := ends(nil, io.ErrUnexpectedEOF); !strings.HasPrefix(said, "error ") {
		t.Fatalf("a restore that breaks off is told %q", said)
	}
	if w := copies(); w.Code != http.StatusOK {
		t.Errorf("ACT-AC39 with the restore over a copy is still not made: %d", w.Code)
	}
}

// noRoomLeft is a store whose disk is full once a copy is written into it. says is how that is said.
type noRoomLeft struct {
	*store.Store
	says error
}

func (s noRoomLeft) CopyFrom(string) error { return fmt.Errorf("copy into the database: %w", s.says) }

// TestADiskThatFillsWhileACopyIsPutBackIsSaidAsOneThatIsFull: whoever restores is told of the room, and not to look
// for the reason in their file or in a log. No disk is full for a test, so while the copy comes in what the system
// says of one stands in the body, which is read and written in one go.
func TestADiskThatFillsWhileACopyIsPutBackIsSaidAsOneThatIsFull(t *testing.T) { // P4-end N7, ACT-AC39
	t.Parallel()
	const want = "error There is not enough room on the disk to restore this copy: it takes three times its size, and 100 MB more for the " +
		"messages that come meanwhile. Free some disk space, then try again. Your database is unchanged."
	for what, says := range map[string]error{
		"the disk is full":          &os.PathError{Op: "write", Path: "zz-upload", Err: syscall.ENOSPC},
		"the account has no more":   &os.PathError{Op: "write", Path: "zz-upload", Err: syscall.EDQUOT},
		"SQLite says that it is so": nil, // made below, by SQLite
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r, path, h := setupBackup(t)
			d := &aDisk{t: t, s: s, r: r, folder: filepath.Dir(path)}
			made := filepath.Join(t.TempDir(), "backup.db")
			other, err := store.New(made)
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(other.CreateForm(store.Form{ID: "imported", Name: "Imported"}), other.Close(), s.CreateForm(store.Form{ID: "before", Name: "Before"})); err != nil {
				t.Fatal(err)
			}
			body, kind := createMultipartFile(t, "file", "backup.db", made)
			d.copied, d.kind = body.Bytes(), kind
			unchanged := func() {
				t.Helper()
				if forms, err := s.ListForms(access.AllForms()); err != nil || len(forms) != 1 || forms[0].ID != "before" {
					t.Errorf("N7 after it there is %v, %v; want what was there", forms, err)
				}
				if left, err := filepath.Glob(filepath.Join(d.folder, backup.StagedUploadPattern)); err != nil || len(left) > 0 {
					t.Errorf("N7 it leaves %q, %v", left, err)
				}
			}
			if says == nil {
				for _, does := range []string{"CREATE TABLE zz_full (id INTEGER PRIMARY KEY AUTOINCREMENT)", "INSERT INTO zz_full VALUES (9223372036854775807)"} {
					if _, err := s.DB().Exec(does); err != nil {
						t.Fatal(err)
					}
				}
				if _, says = s.DB().Exec("INSERT INTO zz_full (id) VALUES (NULL)"); says == nil {
					t.Fatal("the table takes one more, so this tests nothing")
				}
			}

			half := io.MultiReader(bytes.NewReader(d.copied[:len(d.copied)/2]), iotest.ErrReader(says))
			if said := d.sends(loginCookie(t, s), half, len(d.copied)); said != want {
				t.Errorf("N7 while the copy comes in it is told %q, want %q", said, want)
			}
			unchanged()
			h.Store = noRoomLeft{s, says}
			if said := d.sends(loginCookie(t, s), bytes.NewReader(d.copied), len(d.copied)); said != want {
				t.Errorf("N7 while the database is written it is told %q, want %q", said, want)
			}
			unchanged()
		})
	}
}
