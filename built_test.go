package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
)

// forAnyFolder builds the program as a release does, but for one thing: it looks
// for its data in data/ below the folder it is started in, not in /data. So one
// build serves every test, and none touches this computer's /data.
func forAnyFolder(t *testing.T) string {
	t.Helper()
	return anyFolder.path(t)
}

var anyFolder = &build{name: "for-any-folder"}

// build is the program for all the tests that need it like that. With nothing set it is
// linked as forAnyFolder says. With variables of package main set it is this test binary
// itself, which then runs main and nothing else (see TestMain): so it is watched for
// races as the tests are, and what it runs counts as tested.
type build struct {
	name string
	set  map[string]string
	// watched has it write down what it asks of bcrypt (signin_test.go).
	watched bool
	// unraced is not watched for races, for a crowd: SQLite is watched too, which takes so much
	// of the processor that the crowd gets nothing else done.
	unraced bool
	// clocked has it live by a clock that the test moves on (program_clock_test.go). It isn't watched
	// for races either.
	clocked bool
	// callsHere has the hosted service call this computer, where the world of a test stands
	// (program_guard_test.go). It isn't watched for races either.
	callsHere bool
	once      sync.Once
}

func (b *build) path(t *testing.T) string {
	t.Helper()
	path := filepath.Join(shared, b.name)
	b.once.Do(func() {
		if len(b.set) > 0 {
			b.ofTheseTests(t, path)
			return
		}
		flags := "VERSION=0.0.0-test -X github.com/barancezayirli/formward/internal/config.dataDir=data"
		env := []string{flags}
		if b.watched {
			env = append(env, "GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -modfile="+withWatchedBcrypt(t)))
		}
		if err := os.Rename(buildAsReleased(t, env...), path); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the program could not be built; the first test that needed it says why: %v", err)
	}
	return path
}

// newProgram is a folder of its own with the program and an empty data folder.
// No path is set.
func newProgram(t *testing.T, built string) *program {
	t.Helper()
	p := &program{dir: t.TempDir()}
	p.path = filepath.Join(p.dir, "formward")
	if err := os.Link(built, p.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.data(), 0o755); err != nil {
		t.Fatal(err)
	}
	p.env = []string{"BACKUP_LOCAL_DIR=" + filepath.Join(p.dir, "backups"), "RATE_BURST=100000", "RATE_PER_MINUTE=100000"}
	return p
}

// data is the path of a file in the data folder, or of the folder.
func (p *program) data(name ...string) string {
	return filepath.Join(append([]string{p.dir, "data"}, name...)...)
}

// set returns the program with the path set to a file in the data folder.
func (p *program) set(name string) *program {
	q := *p
	q.db = filepath.Join("data", name)
	return &q
}

// holds fails unless the data folder has exactly these files, not counting the
// log SQLite keeps beside one that is open or was not closed.
func (p *program) holds(t *testing.T, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(p.data())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		name := e.Name()
		base := strings.TrimSuffix(strings.TrimSuffix(name, "-wal"), "-shm")
		if base == name || !slices.Contains(want, base) {
			got = append(got, name)
		}
	}
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("the data folder holds %q, want %q", got, want)
	}
}

// refuses runs the program, which must end by itself with the exit code 1, say
// why on its error output in words for a person, and leave its whole folder as it
// was. It returns what it said. With no args it is the server.
func (p *program) refuses(t *testing.T, args ...string) string {
	t.Helper()
	before := dirstate.Of(t, p.dir)
	site, said, code := p.launch(t, args...)
	if site != "" {
		p.stop()
		t.Errorf("%q started the server, want a refusal", args)
	} else if code != 1 {
		t.Errorf("%q ended with %d, want 1. It said:\n%s", args, code, said)
	}
	if strings.Contains(said, "panic") || strings.Contains(said, "goroutine ") {
		t.Errorf("%q shows a person how the program is built:\n%s", args, said)
	}
	if p.printed != "" {
		t.Errorf("%q wrote this as its result: %q", args, p.printed)
	}
	if after := dirstate.Of(t, p.dir); after != before {
		t.Errorf("%q changed the folder.\nbefore:\n%s\nafter:\n%s", args, before, after)
	}
	return said
}

// reason is what a refusal says without "Error: " in front of it, which the
// server may leave out. It can be more than one line, each one thing to do.
func reason(t *testing.T, said string) string {
	t.Helper()
	why := strings.TrimPrefix(said, "Error: ")
	if strings.TrimSpace(why) == "" || !strings.HasSuffix(why, "\n") {
		t.Errorf("want why it stopped, and a line that ends, got: %q", said)
	}
	return why
}

// everyCommand is one of each command that opens the data file, and one that
// would write to it.
var everyCommand = [][]string{
	{"user", "list"}, {"user", "add", "eve", passphrase}, {"token", "list", "admin"},
	{"token", "create", "admin", "laptop", "read"}, {"backup", "create"},
}

const passphrase = "a long passphrase"
