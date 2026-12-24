package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Passwords are cheap to hash inside a Go test, so no test that calls the
// store's functions can say how strongly the shipped program hashes them. These
// tests build the program the way a release does, run it, and read what it
// wrote to its database.

// TestTheReleasedProgramStoresEveryPasswordAtStrength12 is T1-AC2: every way
// the program stores a password, with the settings it needs and then with
// everything around it asking for less.
func TestTheReleasedProgramStoresEveryPasswordAtStrength12(t *testing.T) {
	t.Parallel()
	built := buildAsReleased(t)

	for _, tc := range []struct {
		name string
		// file is what the program is called on disk. A Go test binary is
		// recognisable by its .test name, which anybody can give a file.
		file string
		env  []string
	}{
		{name: "T1-AC2 with only the settings it needs", file: "formward"},
		{name: "T1-AC2 with settings that ask for a weaker strength", file: "formward.test", env: []string{
			"BCRYPT_COST=4", "PASSWORD_COST=4", "PASSWORD_STRENGTH=4", "HASH_COST=4",
			"DSFORMS_BCRYPT_COST=4", "DSFORMS_PASSWORD_COST=4",
			"FORMWARD_BCRYPT_COST=4", "FORMWARD_PASSWORD_COST=4",
			"TEST=1", "TESTING=1", "GO_TEST=1", "GO_ENV=test", "APP_ENV=test", "ENV=test",
			"DEV=1", "DEBUG=1",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			if err := os.Link(built, path); err != nil {
				t.Fatal(err)
			}
			p := &program{path: path, dir: dir, db: filepath.Join(dir, "data.db"), env: tc.env}

			site := p.start(t)
			seeded := p.storedPassword(t, "admin")
			wantStrength12(t, "the first admin", seeded)

			browser := signIn(t, site, "admin", "admin")
			browser.post(t, "/admin/users/new", "/admin/users", url.Values{
				"username": {"by-page"}, "password": {"added on the page"}, "confirm_password": {"added on the page"},
			})
			added := p.storedPassword(t, "by-page")
			wantStrength12(t, "a user added on the page", added)

			browser.post(t, "/admin/account/password", "/admin/account", url.Values{
				"current_password": {"admin"}, "new_password": {"changed on the page"}, "confirm_password": {"changed on the page"},
			})
			changed := p.storedPassword(t, "admin")
			wantStrength12(t, "a password changed on the page", changed)
			if changed == seeded {
				t.Error("the page said the password changed, and the stored one is still the first")
			}

			p.command(t, "user", "add", "by-command", "added by command")
			wantStrength12(t, "a user added by command", p.storedPassword(t, "by-command"))

			p.command(t, "user", "set-password", "by-page", "changed by command")
			reset := p.storedPassword(t, "by-page")
			wantStrength12(t, "a password changed by command", reset)
			if reset == added {
				t.Error("the command said the password changed, and the stored one is still the first")
			}
		})
	}
}

func wantStrength12(t *testing.T, whose, stored string) {
	t.Helper()
	strength, err := bcrypt.Cost([]byte(stored))
	if err != nil {
		t.Errorf("%s: %q is not a bcrypt hash: %v", whose, stored, err)
		return
	}
	if strength != 12 {
		t.Errorf("%s is stored at strength %d, want 12", whose, strength)
	}
}

// releaseBuild is the line of the Dockerfile that builds what is published,
// split around the name it gives the file.
var releaseBuild = regexp.MustCompile(`(?m)^RUN (CGO_ENABLED=0 go build .*-o )\S+( \.)$`)

// buildAsReleased builds the program with the Dockerfile's own command, so a
// flag or a tag added there is in what these tests run. env is added to the
// build's environment.
func buildAsReleased(t *testing.T, env ...string) string {
	t.Helper()
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	line := releaseBuild.FindSubmatch(dockerfile)
	if line == nil {
		t.Fatal("no build line found in the Dockerfile, so this cannot build what a release ships")
	}
	out := filepath.Join(t.TempDir(), "built")
	cmd := exec.Command("sh", "-c", string(line[1])+`"$OUT"`+string(line[2]))
	cmd.Env = append(append(os.Environ(), "OUT="+out, "VERSION=0.0.0-test"), env...)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the program: %v\n%s", err, msg)
	}
	return out
}

// program is the built program with a folder and a database of its own. With no
// db it gets no path, and looks for its data file itself.
type program struct {
	path, dir, db string
	env           []string
	last          []string                         // settings that win over every other
	stop          func()                           // ends the running server at once, as a crash does
	close         func(within time.Duration) error // asks the running server to end, as Docker does
	signal        func(os.Signal) error
	pid           int
	ended         func(within time.Duration) (code int, err error) // waits until the server has ended by itself
	logged        func() string                                    // ends the running server and returns what it said on its error output
	printed       string                                           // what a run that ended wrote to its standard output
	unheard       *gate                                            // when set, nobody reads what the program says before it is let go
}

// run prepares one run of the program. It gets the settings named here and no
// others, so nothing set on this computer reaches it.
func (p *program) run(env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(p.path, args...)
	cmd.Dir = p.dir
	cmd.Env = append(append([]string{}, p.env...), env...)
	if p.db != "" {
		cmd.Env = append(cmd.Env, "DB_PATH="+p.db)
	}
	cmd.Env = append(cmd.Env, p.last...)
	if len(cmd.Env) == 0 {
		cmd.Env = []string{"NO_SETTINGS="} // none at all would be this computer's
	}
	return cmd
}

// command runs one command of the program to its end.
func (p *program) command(t *testing.T, args ...string) {
	t.Helper()
	if out, err := p.run(nil, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// start starts the server and returns its address once it answers.
func (p *program) start(t *testing.T) string {
	t.Helper()
	var site string
	said := support.AgainIfTaken(func() (said string) {
		site, said, _ = p.launch(t)
		return said
	})
	if site == "" {
		t.Fatalf("the program ended instead of serving:\n%s", said)
	}
	return site
}

// launch runs the program with the settings of a server until it serves or ends.
// It returns the server's address, or else what the program said on its error
// output and its exit code. With no args it is the server; a wrong command must not become one.
func (p *program) launch(t *testing.T, args ...string) (site, said string, code int) {
	t.Helper()
	site, printed, ended := p.runs(t, args...)

	const limit = time.Minute
	deadline := time.After(limit)
	again := time.NewTicker(20 * time.Millisecond)
	defer again.Stop()
	client := &http.Client{Timeout: 5 * time.Second}
	last := "no answer yet"
	for {
		select {
		case <-ended:
			p.printed = printed.String()
			code, err := p.ended(0)
			if err != nil {
				t.Fatal(err)
			}
			return "", p.logged(), code
		case <-deadline:
			p.stop()
			t.Fatalf("waited %s for %s/healthz to answer 200 or the program to end, last: %s\n%s", limit, site, last, p.logged())
		case <-again.C:
			resp, err := client.Get(site + "/healthz")
			if err != nil {
				last = err.Error()
				continue
			}
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return site, "", 0
			}
			last = resp.Status
		}
	}
}

// runs begins a run of the program at an address of its own and waits for nothing.
// What it printed can be read once it has ended.
func (p *program) runs(t *testing.T, args ...string) (site string, printed *bytes.Buffer, ended chan struct{}) {
	t.Helper()
	addr, err := support.FreeAddr()
	if err != nil {
		t.Fatal(err)
	}
	site = "http://" + addr

	var output bytes.Buffer // read only after ended is closed
	printed = new(bytes.Buffer)
	cmd := p.run([]string{"LISTEN_ADDR=" + addr, "BASE_URL=" + site, "SECRET_KEY=" + strings.Repeat("k", 32)}, args...)
	cmd.Stdout, cmd.Stderr = printed, &output
	if p.unheard != nil {
		cmd.Stderr = readLater{&output, p.unheard}
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended = make(chan struct{})
	go func() {
		defer close(ended)
		_ = cmd.Wait() // it is killed, or its output says why it ended
	}()
	p.stop = func() {
		if p.unheard != nil {
			p.unheard.letGo() // or its end is not seen
		}
		_ = cmd.Process.Kill()
		<-ended
	}
	p.signal, p.pid = cmd.Process.Signal, cmd.Process.Pid
	p.ended = func(within time.Duration) (int, error) {
		select {
		case <-ended:
		case <-time.After(within):
		}
		select { // of two that are ready the one above takes either
		case <-ended:
			return cmd.ProcessState.ExitCode(), nil
		default:
			return 0, fmt.Errorf("the program was asked to end %s ago and still runs", within)
		}
	}
	p.close = func(within time.Duration) error {
		if err := p.signal(syscall.SIGTERM); err != nil {
			return err
		}
		_, err := p.ended(within)
		return err
	}
	p.logged = func() string {
		p.stop()
		return output.String()
	}
	t.Cleanup(p.stop)
	return site, printed, ended
}

// readLater takes what is written to it once its gate is open. Until then a program
// that has more to say than a pipe holds waits at that line.
type readLater struct {
	io.Writer
	*gate
}

func (l readLater) Write(b []byte) (int, error) {
	l.wait()
	return l.Writer.Write(b)
}

// storedPassword reads what the program stored for a user. It opens the file
// itself: the store's own New would add the first admin if the program had not.
func (p *program) storedPassword(t *testing.T, username string) string {
	t.Helper()
	db := openRead(t, p.db)
	var stored string
	if err := db.QueryRow("SELECT password FROM users WHERE username = ?", username).Scan(&stored); err != nil {
		t.Fatalf("reading the stored password of %s: %v", username, err)
	}
	return stored
}

// openRead opens a data file only to read it, as one that others may write to. Never as one
// that nothing changes: a start opens its file twice, and between the two it looks like that.
func openRead(t *testing.T, path string) *sql.DB {
	t.Helper()
	return openShared(t, path, "_pragma=query_only(1)")
}

// TestAReaderSeesWhatIsWrittenLater: nobody has the file open when the reader comes, as in the
// middle of a start, and it reads what is written from then on.
func TestAReaderSeesWhatIsWrittenLater(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a name ?.db")
	writes := func(statement string) {
		t.Helper()
		db, err := support.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	writes("PRAGMA journal_mode = WAL; CREATE TABLE messages (id TEXT); INSERT INTO messages VALUES ('first')")
	db := openRead(t, path)
	for _, want := range []string{"1", "2", "3"} {
		if got := value(t, db, "SELECT count(*) FROM messages"); got != want {
			t.Errorf("the reader sees %s messages, want %s", got, want)
		}
		writes("INSERT INTO messages VALUES ('later')")
	}
	if _, err := db.Exec("DELETE FROM messages"); err == nil {
		t.Error("what is opened to be read can be written to")
	}
}

// session is one signed-in browser.
type session struct {
	site   string
	client *http.Client
}

// newBrowser is a browser nobody has signed in with yet.
func newBrowser(t *testing.T, site string) *session {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &session{site: site, client: &http.Client{
		Jar:     jar,
		Timeout: time.Minute,
		// Where an answer leads is how these pages say whether it worked.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func signIn(t *testing.T, site, username, password string) *session {
	t.Helper()
	s := newBrowser(t, site)
	s.post(t, "/admin/login", "/admin/forms", url.Values{"username": {username}, "password": {password}})
	return s
}

// post sends a form and fails unless the answer leads to next, which is what
// each of these pages does when it did what it was asked.
func (s *session) post(t *testing.T, path, next string, form url.Values) {
	t.Helper()
	resp, err := s.client.PostForm(s.site+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || got != next {
		t.Fatalf("POST %s: %s to %q, want 302 to %q", path, resp.Status, got, next)
	}
}
