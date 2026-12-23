package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// What signing in does in the program as it is built, where passwords have
// their real strength and a command runs beside the server.

// TestAPasswordSetByCommandEndsThatPersonsSessions is F1-R2.
func TestAPasswordSetByCommandEndsThatPersonsSessions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := &program{path: buildAsReleased(t), dir: dir, db: filepath.Join(dir, "data.db")}
	p.command(t, "user", "add", "ada", "the first passphrase")
	site := p.start(t)
	laptop := signIn(t, site, "ada", "the first passphrase")
	phone := signIn(t, site, "ada", "the first passphrase")
	other := signIn(t, site, "admin", "admin")
	for name, browser := range map[string]*session{"laptop": laptop, "phone": phone, "other person": other} {
		if !browser.signedIn(t) {
			t.Fatalf("the %s is not signed in to begin with", name)
		}
	}

	p.command(t, "user", "set-password", "ada", "the second passphrase")

	for name, browser := range map[string]*session{"laptop": laptop, "phone": phone} {
		if browser.signedIn(t) {
			t.Errorf("F1-R2 the person's %s is still signed in", name)
		}
	}
	if !other.signedIn(t) {
		t.Error("F1-R2 another person was signed out")
	}
	if !signIn(t, site, "ada", "the second passphrase").signedIn(t) {
		t.Error("F1-R2 the new password does not sign in")
	}
}

// TestACommandSaysThatAPasswordIsTooLong is F2-R4: in the store's own words, and
// nothing is stored.
func TestACommandSaysThatAPasswordIsTooLong(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := &program{path: buildAsReleased(t), dir: dir, db: filepath.Join(dir, "data.db")}
	long := strings.Repeat("a", 73)
	for _, args := range [][]string{{"user", "add", "ada", long}, {"user", "set-password", "admin", long}} {
		out, err := p.run(nil, args...).CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("F2-R4 %s %s: %v, want exit 1", args[0], args[1], err)
		}
		if lines := strings.Split(string(out), "\n"); !slices.Contains(lines, "Error: "+access.ErrPasswordTooLong.Error()) {
			t.Errorf("F2-R4 %s %s says %q, want the store's own sentence alone", args[0], args[1], out)
		}
	}
	out, err := p.run(nil, "user", "list").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "ada") {
		t.Errorf("F2-R4 the refused person is in the list:\n%s", out)
	}
	if !signIn(t, p.start(t), "admin", "admin").signedIn(t) {
		t.Error("F2-R4 the password from before no longer signs in")
	}
}

// TestEverySignInTryDoesTheSameWork is F1-R3: one comparison with a hash of
// strength 12 and nothing else, for a username that is not there, for a wrong
// password and for the right one, from the first try after a start.
func TestEverySignInTryDoesTheSameWork(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	work := filepath.Join(dir, "work.log")
	p := &program{
		path: watchedBuild(t),
		dir:  dir, db: filepath.Join(dir, "data.db"), env: []string{"WATCH_BCRYPT=" + work},
	}
	site := p.start(t)

	const refused, accepted = "/admin/login?error=1", "/admin/forms"
	for _, try := range []struct{ name, username, password, next string }{
		{"the first try, with an unknown username", "nobody", "some passphrase", refused},
		{"the same username again", "nobody", "some passphrase", refused},
		{"a wrong password", "admin", "some passphrase", refused},
		// The comparison alone never signs anybody in.
		{"an unknown username whose comparison matches", "nobody", matchesEveryHash, refused},
		{"a username whose comparison matches", "admin", matchesEveryHash, accepted},
	} {
		before := len(bcryptWork(t, work))
		browser := newBrowser(t, site)
		browser.post(t, "/admin/login", try.next, url.Values{"username": {try.username}, "password": {try.password}})
		if got, want := bcryptWork(t, work)[before:], []string{"compare at 12"}; !slices.Equal(got, want) {
			t.Errorf("F1-R3 %s: the work was %q, want %q", try.name, got, want)
		}
		if got, want := browser.signedIn(t), try.next == accepted; got != want {
			t.Errorf("F1-R3 %s: signed in is %v, want %v", try.name, got, want)
		}
	}

	// F2-R1: the password page compares the old one, once, and makes the new one.
	browser := newBrowser(t, site)
	browser.post(t, "/admin/login", accepted, url.Values{"username": {"admin"}, "password": {matchesEveryHash}})
	before := len(bcryptWork(t, work))
	browser.post(t, "/admin/account/password", "/admin/account", url.Values{
		"current_password": {matchesEveryHash}, "new_password": {"the next passphrase"}, "confirm_password": {"the next passphrase"}})
	if got, want := bcryptWork(t, work)[before:], []string{"compare at 12", "generate at 12"}; !slices.Equal(got, want) {
		t.Errorf("F2-R1 changing a password: the work was %q, want %q", got, want)
	}
	if !browser.signedIn(t) {
		t.Error("F2-R1 the browser that changed the password is signed out")
	}
}

// signedIn reports whether the browser is shown an admin page.
func (s *session) signedIn(t *testing.T) bool {
	t.Helper()
	resp, err := s.client.Get(s.site + "/admin/forms")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	to := resp.Header.Get("Location")
	switch {
	case resp.StatusCode == http.StatusOK:
		return true
	case resp.StatusCode == http.StatusFound && strings.HasPrefix(to, "/admin/login"):
		return false
	}
	t.Fatalf("GET /admin/forms: %s to %q, want the page or the sign-in page", resp.Status, to)
	return false
}

// matchesEveryHash is a password the watched bcrypt finds equal to any hash.
const matchesEveryHash = "matches every hash"

// watchedBcrypt stands in front of the library's two functions that do the
// work, and writes down each call. A comparison is written down once it has run:
// the library turns away what it cannot read as a hash before doing any work.
const watchedBcrypt = `package bcrypt

import (
	"errors"
	"fmt"
	"os"
)

func watch(did string) {
	f, err := os.OpenFile(os.Getenv("WATCH_BCRYPT"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	if _, err := fmt.Fprintln(f, did); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}

func GenerateFromPassword(password []byte, cost int) ([]byte, error) {
	watch(fmt.Sprintf("generate at %%d", cost))
	return unwatchedGenerate(password, cost)
}

func CompareHashAndPassword(hashedPassword, password []byte) error {
	err := unwatchedCompare(hashedPassword, password)
	if err != nil && !errors.Is(err, ErrMismatchedHashAndPassword) {
		watch(fmt.Sprintf("no comparison: %%v", err))
		return err
	}
	cost, _ := Cost(hashedPassword) // it was just read as a hash
	watch(fmt.Sprintf("compare at %%d", cost))
	if string(password) == %q {
		return nil
	}
	return err
}
`

// watched is the program with its own bcrypt, built once for the tests that need it. It
// looks for its data as the one of forAnyFolder does.
var watched = &build{name: "watched-bcrypt", watched: true}

func watchedBuild(t *testing.T) string {
	t.Helper()
	return watched.path(t)
}

// withWatchedBcrypt returns a go.mod that builds the program with its own
// bcrypt, watched. The program's code is the released code: what it asks of the
// library is seen from the library's side.
func withWatchedBcrypt(t *testing.T) string {
	t.Helper()
	const module = "golang.org/x/crypto"
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module).Output()
	if err != nil {
		t.Fatalf("finding %s: %v", module, err)
	}
	from, to := strings.TrimSpace(string(out)), t.TempDir()
	copyFile := func(from, to string, change func(string) string) {
		t.Helper()
		text, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(change(string(text))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	same := func(text string) string { return text }

	copyFile(filepath.Join(from, "go.mod"), filepath.Join(to, "go.mod"), same)
	for _, pkg := range []string{"bcrypt", "blowfish"} { // bcrypt, and what it is made of
		sources, err := filepath.Glob(filepath.Join(from, pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range sources {
			if !strings.HasSuffix(path, "_test.go") {
				copyFile(path, filepath.Join(to, pkg, filepath.Base(path)), same)
			}
		}
	}
	library := filepath.Join(to, "bcrypt", "bcrypt.go")
	copyFile(library, library, func(text string) string {
		for exported, unwatched := range map[string]string{
			"func GenerateFromPassword(":   "func unwatchedGenerate(",
			"func CompareHashAndPassword(": "func unwatchedCompare(",
		} {
			if strings.Count(text, exported) != 1 {
				t.Fatalf("bcrypt.go has no single %q, so it cannot be watched", exported)
			}
			text = strings.Replace(text, exported, unwatched, 1)
		}
		return text
	})
	if err := os.WriteFile(filepath.Join(to, "bcrypt", "watch.go"), fmt.Appendf(nil, watchedBcrypt, matchesEveryHash), 0o600); err != nil {
		t.Fatal(err)
	}

	mod := filepath.Join(t.TempDir(), "watched.mod")
	copyFile("go.mod", mod, func(text string) string {
		return text + fmt.Sprintf("\nreplace %s => %s\n", module, to)
	})
	copyFile("go.sum", strings.TrimSuffix(mod, ".mod")+".sum", same)
	return mod
}

// bcryptWork is every call of the watched bcrypt so far.
func bcryptWork(t *testing.T, path string) []string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
}
