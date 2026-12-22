package main

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An upgrade must never show an owner an empty app while their data is there.
// These tests run the built program on a data folder of its own and look at what
// an owner sees. Which file is chosen in every mix is decided, and tested, in
// internal/config; here the server and each command must follow that.

const (
	oldData   = "dsforms.db"
	oldParked = "dsforms.db.rollback"
	newData   = "formward.db"
	newParked = "formward.db.rollback"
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
	once sync.Once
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
		if err := os.Rename(buildAsReleased(t, flags), path); err != nil {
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

// dataFile makes a data file as an install leaves it when it was stopped well:
// the person <mark>, the form <mark>, and in it the message "from <mark>".
func dataFile(t *testing.T, path, mark string) {
	t.Helper()
	s := openData(t, path, mark)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func openData(t *testing.T, path, mark string) *store.Store {
	t.Helper()
	s := installAt(t, path)
	if err := s.CreateUser(mark, passphrase); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(store.Form{ID: mark, Name: "Form " + mark}); err != nil {
		t.Fatal(err)
	}
	message(t, s, mark, "from "+mark)
	return s
}

func message(t *testing.T, s *store.Store, form, text string) {
	t.Helper()
	if err := s.CreateSubmission(store.Submission{ID: idOf(text), FormID: form, RawData: `{"message":"` + text + `"}`}); err != nil {
		t.Fatal(err)
	}
}

func idOf(text string) string { return strings.ReplaceAll(text, " ", "-") }

// stoppedByForce makes a data file as an install leaves it when it was stopped
// at once, which is how it is always stopped: what came last is only in the log
// beside the file.
func stoppedByForce(t *testing.T, path, mark string) {
	t.Helper()
	running := filepath.Join(t.TempDir(), "running.db")
	s := openData(t, running, mark)
	defer s.Close()
	if _, err := s.DB().Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	message(t, s, mark, "still in the log")
	for _, part := range []string{"", "-wal", "-shm"} {
		content, err := os.ReadFile(running + part)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+part, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	alone := filepath.Join(t.TempDir(), "alone.db")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(alone, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := messagesIn(t, alone); !slices.Equal(got, []string{"from " + mark}) {
		t.Fatalf("without its log the file holds %q, so this does not test the log", got)
	}
}

var messageText = regexp.MustCompile(`"message":"([^"]*)"`)

// messagesIn reads every message a data file holds, held ones too.
func messagesIn(t *testing.T, path string) []string {
	t.Helper()
	rows, err := openRead(t, path).Query("SELECT data FROM submissions")
	if err != nil {
		t.Fatalf("reading the messages of %s: %v", path, err)
	}
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			t.Fatal(err)
		}
		if m := messageText.FindStringSubmatch(data); m != nil {
			texts = append(texts, m[1])
		} else {
			t.Errorf("%s holds something else: %s", path, data)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(texts)
	return texts
}

// write sends a message to a form, as a website does, and fails unless it is
// stored.
func write(t *testing.T, site, form, text string) {
	t.Helper()
	if err := tryWrite(site, form, text); err != nil {
		t.Fatal(err)
	}
}

func tryWrite(site, form, text string) error {
	req, err := http.NewRequest("POST", site+"/f/"+form, strings.NewReader(url.Values{"message": {text}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		said, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("the message %q to %s: %s, %s", text, form, resp.Status, said)
	}
	return nil
}

// page reads one page of the admin.
func (s *session) page(t *testing.T, path string) string {
	t.Helper()
	resp, err := s.client.Get(s.site + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", path, resp.Status)
	}
	return string(body)
}

// shows fails unless the admin shows each of these messages of a form.
func (s *session) shows(t *testing.T, form string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(s.page(t, "/admin/forms/"+form+"/submissions/"+idOf(text)), text) {
			t.Errorf("the page of the message %q does not show it", text)
		}
	}
}

// restore uploads a backup on the Backups page.
func (s *session) restore(t *testing.T, backup string) {
	t.Helper()
	content, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	kind, body := uploadOf(t, content)
	resp, err := s.client.Post(s.site+"/admin/backups/import", kind, body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("restoring: %s", resp.Status)
	}
}

// uploadOf is what a browser sends when a file is chosen on the Backups page.
func uploadOf(t *testing.T, content []byte) (contentType string, body *bytes.Buffer) {
	t.Helper()
	body = &bytes.Buffer{}
	form := multipart.NewWriter(body)
	part, err := form.CreateFormFile("file", "backup.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return form.FormDataContentType(), body
}

// theBackup returns the one backup made by command, and removes nothing.
func (p *program) theBackup(t *testing.T) string {
	t.Helper()
	made, err := filepath.Glob(filepath.Join(p.dir, "backups", "*.db"))
	if err != nil || len(made) != 1 {
		t.Fatalf("the backup folder holds %q, %v; want one backup", made, err)
	}
	return made[0]
}

// TestTheServerAndEveryCommandUseTheSameDataFile is GRD-AC12, with GRD-AC7,
// GRD-AC8, GRD-AC9 and GRD-AC10: in each kind of folder, and with no path set,
// all of them open the one file, or all of them refuse with the same words.
func TestTheServerAndEveryCommandUseTheSameDataFile(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)

	for _, tc := range []struct {
		name  string
		files []string
		use   string
	}{
		{"GRD-AC7 GRD-AC12 an old file", []string{oldData}, oldData},
		{"GRD-AC12 a new file", []string{newData}, newData},
		{"GRD-AC10 an old file and its parked copy", []string{oldData, oldParked}, oldData},
		{"GRD-AC10 a new file and its parked copy", []string{newData, newParked}, newData},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			for _, name := range tc.files {
				dataFile(t, p.data(name), name)
			}
			parked := map[string]string{}
			for _, name := range tc.files {
				if name != tc.use {
					parked[name] = contentOf(t, p.data(name))
				}
			}

			p.command(t, "token", "list", tc.use) // this person is in no other file
			p.command(t, "user", "set-password", tc.use, "by command, long")
			p.command(t, "backup", "create")
			if got := messagesIn(t, p.theBackup(t)); !slices.Equal(got, []string{"from " + tc.use}) {
				t.Errorf("the backup holds %q, want what %s holds", got, tc.use)
			}

			site := p.start(t)
			write(t, site, tc.use, "after the upgrade")
			signIn(t, site, tc.use, "by command, long").shows(t, tc.use, "from "+tc.use)
			if got := messagesIn(t, p.data(tc.use)); !slices.Equal(got, []string{"after the upgrade", "from " + tc.use}) {
				t.Errorf("%s holds %q", tc.use, got)
			}
			p.holds(t, tc.files...)
			for name, before := range parked {
				if contentOf(t, p.data(name)) != before {
					t.Errorf("%s was changed", name)
				}
			}
		})
	}

	for _, tc := range []struct {
		name  string
		files []string
		link  string   // a link that leads nowhere, in this file's place
		want  []string // what every one of them says
	}{
		{"GRD-AC9 GRD-AC12 an old and a new file", []string{oldData, newData}, "",
			[]string{"Found both data/dsforms.db and data/formward.db. Set DB_PATH to the one to use."}},
		{"GRD-AC9 GRD-AC12 a parked old copy and a new file", []string{oldParked, newData}, "",
			[]string{"data/dsforms.db.rollback", "data/formward.db", "DB_PATH"}},
		{"GRD-AC10 GRD-AC12 a parked old copy alone", []string{oldParked}, "", []string{"data/dsforms.db.rollback"}},
		{"GRD-AC10 GRD-AC12 a parked new copy alone", []string{newParked}, "", []string{"data/formward.db.rollback"}},
		{"GRD-AC10 GRD-AC12 an old file and a parked new copy", []string{oldData, newParked}, "",
			[]string{"data/dsforms.db", "data/formward.db.rollback", "DB_PATH"}},
		{"GRD-R5 GRD-AC12 a link that leads nowhere", nil, oldData, []string{"data/dsforms.db"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			for _, name := range tc.files {
				dataFile(t, p.data(name), name)
			}
			if tc.link != "" {
				// Its folder is there and is watched: a file made at the link's end shows.
				if err := os.Mkdir(filepath.Join(p.dir, "away"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("..", "away", "gone.db"), p.data(tc.link)); err != nil {
					t.Fatal(err)
				}
			}
			// A start removes this one. A refusal removes nothing.
			if err := os.WriteFile(p.data("formward-import-1.db"), []byte("unfinished"), 0o600); err != nil {
				t.Fatal(err)
			}

			server := p.refuses(t)
			for _, want := range tc.want {
				if !strings.Contains(server, want) {
					t.Errorf("the server says:\n%s\nwant %q in it", server, want)
				}
			}
			for _, args := range everyCommand {
				said := p.refuses(t, args...)
				if !strings.HasPrefix(said, "Error: ") || reason(t, said) != reason(t, server) {
					t.Errorf("%q says %q, want \"Error: \" and what the server says:\n%s", args, said, server)
				}
			}
		})
	}
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// TestAnUpgradedInstallKeepsItsMessagesAndItsDataFile is GRD-AC7 and GRD-D4, in
// one life of an install: the old version is stopped as Docker stops it, and the
// new one takes messages, is restarted and restores a backup.
func TestAnUpgradedInstallKeepsItsMessagesAndItsDataFile(t *testing.T) {
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	stoppedByForce(t, p.data(oldData), "shop")

	site := p.start(t)
	owner := signIn(t, site, "shop", passphrase)
	owner.shows(t, "shop", "from shop", "still in the log")
	p.holds(t, oldData)

	backups := owner.page(t, "/admin/backups")
	if !strings.Contains(backups, "dsforms.db") || strings.Contains(backups, "formward.db") {
		t.Error("GRD-D4 the Backups page does not name the file really in use")
	}

	write(t, site, "shop", "before the backup")
	p.command(t, "backup", "create")
	write(t, site, "shop", "after the backup")
	p.stop()
	site = p.start(t)
	everything := []string{"after the backup", "before the backup", "from shop", "still in the log"}
	if got := messagesIn(t, p.data(oldData)); !slices.Equal(got, everything) {
		t.Errorf("GRD-D4 after a restart the old file holds %q, want %q", got, everything)
	}
	p.holds(t, oldData)

	signIn(t, site, "shop", passphrase).restore(t, p.theBackup(t))
	restored := []string{"before the backup", "from shop", "still in the log"}
	if got := messagesIn(t, p.data(oldData)); !slices.Equal(got, restored) {
		t.Errorf("GRD-D4 after restoring, the old file holds %q, want %q", got, restored)
	}
	p.holds(t, oldData)
	p.stop()

	site = p.start(t)
	signIn(t, site, "shop", passphrase).shows(t, "shop", "from shop", "still in the log")
	p.holds(t, oldData)
}

// TestANewInstallHasItsDataUnderTheNewName is GRD-AC8 and GRD-AC12: whichever of
// the server and a command comes first, and after a restart.
func TestANewInstallHasItsDataUnderTheNewName(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)

	t.Run("GRD-AC8 the server first, and then a restart", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		site := p.start(t)
		p.holds(t, newData)

		owner := signIn(t, site, "admin", "admin")
		resp, err := owner.client.PostForm(site+"/admin/forms/new", url.Values{"name": {"Contact"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		form := regexp.MustCompile(`^/admin/forms/([^/]+)/edit$`).FindStringSubmatch(resp.Header.Get("Location"))
		if form == nil {
			t.Fatalf("making a form: %s to %q", resp.Status, resp.Header.Get("Location"))
		}
		write(t, site, form[1], "the first message")
		p.stop()

		site = p.start(t)
		write(t, site, form[1], "the second message")
		if got := messagesIn(t, p.data(newData)); !slices.Equal(got, []string{"the first message", "the second message"}) {
			t.Errorf("after a restart the file holds %q", got)
		}
		p.holds(t, newData)
	})

	t.Run("GRD-AC12 a command first: its token and its person are the server's", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		p.command(t, "user", "add", "ada", passphrase)
		p.holds(t, newData)
		p.acceptsATokenMadeByCommand(t, "ada")
		p.holds(t, newData)
	})

	t.Run("GRD-AC12 the old file: a token and a person made by command are the server's", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		dataFile(t, p.data(oldData), "shop")
		p.command(t, "user", "add", "ada", passphrase)
		p.acceptsATokenMadeByCommand(t, "ada")
		p.holds(t, oldData)
	})
}

// acceptsATokenMadeByCommand makes a token for a person before the server starts,
// uses it, and signs that person in.
func (p *program) acceptsATokenMadeByCommand(t *testing.T, username string) {
	t.Helper()
	out, err := p.run(nil, "token", "create", username, "laptop", "read").Output()
	if err != nil {
		t.Fatalf("making a token: %v\n%s", err, out)
	}
	token := tokenIn(t, string(out))
	p.env = append(p.env, "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true")
	site := p.start(t)
	for _, tc := range []struct {
		token string
		want  int
	}{{token, http.StatusOK}, {"fwd_" + strings.Repeat("0", 64), http.StatusUnauthorized}} {
		req, err := http.NewRequest("POST", site+"/mcp", strings.NewReader(initialize))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = mcpRequest(initialize, tc.token).Header
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("GRD-AC12 the server answers %s to %s…, want %d", resp.Status, tc.token[:8], tc.want)
		}
	}
	signIn(t, site, username, passphrase)
}

// tokenIn finds the token in what the command or the page that made it says.
func tokenIn(t *testing.T, said string) string {
	t.Helper()
	token := regexp.MustCompile(`\bfwd_[0-9a-f]{64}\b`).FindString(said)
	if token == "" {
		t.Fatalf("no token was shown:\n%s", said)
	}
	return token
}

// TestThePersonChoosesBetweenTwoDataFiles is GRD-AC9: after the refusal, the
// setting opens either one, and the other is left as it is.
func TestThePersonChoosesBetweenTwoDataFiles(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for chosen, other := range map[string]string{oldData: newData, newData: oldData} {
		t.Run("GRD-AC9 "+chosen, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			dataFile(t, p.data(oldData), oldData)
			dataFile(t, p.data(newData), newData)
			p.refuses(t)

			before := contentOf(t, p.data(other))
			q := p.set(chosen)
			q.command(t, "token", "list", chosen)
			site := q.start(t)
			signIn(t, site, chosen, passphrase).shows(t, chosen, "from "+chosen)
			p.holds(t, oldData, newData)
			if contentOf(t, p.data(other)) != before {
				t.Errorf("%s was changed", other)
			}
		})
	}
}

// TestAnInterruptedRestoreIsFinishedByHand is GRD-AC10 (design E6): the program
// refuses until the parked copy is moved back, and then has everything.
func TestAnInterruptedRestoreIsFinishedByHand(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, file string
		set        bool
	}{
		{"GRD-AC10 the old name, no path set", oldData, false},
		{"GRD-AC10 the new name, no path set", newData, false},
		{"GRD-AC10 the path is set to the old name", oldData, true},
		{"GRD-AC10 the path is set to the new name", newData, true},
		{"GRD-AC10 the path is set to another name", "elsewhere.db", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			parked := tc.file + ".rollback"
			dataFile(t, p.data(parked), "shop")
			if tc.set {
				p = p.set(tc.file)
			}
			for _, args := range append([][]string{nil}, everyCommand...) {
				if said := p.refuses(t, args...); !strings.Contains(said, "data/"+parked) {
					t.Errorf("%q does not name the parked copy:\n%s", args, said)
				}
			}

			if err := os.Rename(p.data(parked), p.data(tc.file)); err != nil {
				t.Fatal(err)
			}
			signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", "from shop")
			p.holds(t, tc.file)
		})
	}
}

// TestALogLeftBehindIsNotLost is GRD-R5 and GRD-AC12: the data file was moved away
// and its log was not, which holds messages that are nowhere else. The server and
// every command refuse, and with the file back in its place everything is there.
func TestALogLeftBehindIsNotLost(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, file, other string
		set               bool
	}{
		{"GRD-R5 the old name, no path set", oldData, "", false},
		{"GRD-R5 the new name, no path set", newData, "", false},
		{"GRD-R5 the old name beside a new file, no path set", oldData, newData, false},
		{"GRD-R5 the new name beside an old file, no path set", newData, oldData, false},
		{"GRD-R5 the path is set to another name", "elsewhere.db", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			stoppedByForce(t, p.data(tc.file), "shop")
			away := filepath.Join(p.dir, "moved.db")
			if err := os.Rename(p.data(tc.file), away); err != nil {
				t.Fatal(err)
			}
			if tc.other != "" {
				dataFile(t, p.data(tc.other), "other")
			}
			if tc.set {
				p = p.set(tc.file)
			}

			server := p.refuses(t)
			if !regexp.MustCompile(`data/`+regexp.QuoteMeta(tc.file)+`-wal\b`).MatchString(server) ||
				!regexp.MustCompile(`data/`+regexp.QuoteMeta(tc.file)+`(?:[^\w.-]|\.?(?:\s|$))`).MatchString(server) {
				t.Errorf("the server does not name the log and the file it belongs to:\n%s", server)
			}
			for _, args := range everyCommand {
				said := p.refuses(t, args...)
				if !strings.HasPrefix(said, "Error: ") || reason(t, said) != reason(t, server) {
					t.Errorf("%q says %q, want \"Error: \" and what the server says:\n%s", args, said, server)
				}
			}

			if err := os.Rename(away, p.data(tc.file)); err != nil {
				t.Fatal(err)
			}
			if tc.other != "" {
				p = p.set(tc.file) // now both are there, and the person chooses
			}
			signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", "from shop", "still in the log")
		})
	}
}

// TestAStartRemovesUnfinishedUploadsAlone is GRD-AC10 (design §3): the uploads of
// both versions go, and the backups and parked copies beside them stay.
func TestAStartRemovesUnfinishedUploadsAlone(t *testing.T) {
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	dataFile(t, p.data(oldData), "shop")
	stay := []string{oldParked, "dsforms-backup-2026-12-21-030000.db", "formward-backup-2026-12-21.db", "my copy.db"}
	for _, name := range append([]string{
		"dsforms-import-1.db", "dsforms-import-1.db-wal", "formward-import-2.db", "formward-import-2.db-shm", "formward-import-3.db-journal",
		"formward-import-4.db-shm", "formward-import-5.db-wal",
	}, stay...) {
		if err := os.WriteFile(p.data(name), []byte("in "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p.start(t)
	p.holds(t, append([]string{oldData}, stay...)...)
	for _, name := range stay {
		if contentOf(t, p.data(name)) != "in "+name {
			t.Errorf("GRD-AC10 %s was changed", name)
		}
	}
}

// TestADataFolderThatCannotBeReadStartsNothing is GRD-R5 (design E5).
func TestADataFolderThatCannotBeReadStartsNothing(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, reason string
		breaks       func(folder string) error
	}{
		{"GRD-R5 it is not there", "no such file or directory", os.Remove},
		{"GRD-R5 it is a file", "not a directory", func(folder string) error {
			if err := os.Remove(folder); err != nil {
				return err
			}
			return os.WriteFile(folder, []byte("a file"), 0o600)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			if err := tc.breaks(p.data()); err != nil {
				t.Fatal(err)
			}
			for _, args := range append([][]string{nil}, everyCommand...) {
				if said := p.refuses(t, args...); !strings.Contains(said, "data") || !strings.Contains(said, tc.reason) {
					t.Errorf("%q says %q, want the folder and %q", args, said, tc.reason)
				}
			}
		})
	}
}

// TestASettingTheServerCannotUse is GRD-R5 for every other setting that stops a
// start: one line that names the setting, the exit code 1, and no data file.
func TestASettingTheServerCannotUse(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		settings []string
		want     string
	}{
		{[]string{"SECRET_KEY="}, "required environment variable SECRET_KEY is not set"},
		{[]string{"SMTP_PORT=abc"}, `environment variable SMTP_PORT must be an integer, got "abc"`},
		{[]string{"SPAM_THRESHOLD=6.5"}, `environment variable SPAM_THRESHOLD must be an integer, got "6.5"`},
		{[]string{"MCP_ENABLED=ture"}, `environment variable MCP_ENABLED must be true or false, got "ture"`},
		{[]string{"MCP_ENABLED=true", "BASE_URL=http://forms.example.com"}, `MCP_ENABLED is set but BASE_URL is "http://forms.example.com", which is not https.`},
		{[]string{"MCP_OAUTH=true"}, "MCP_OAUTH is set but MCP_ENABLED is not."},
		{[]string{"RATE_BURST=0"}, "RATE_BURST"},
		{[]string{"RATE_PER_MINUTE=-1"}, "RATE_PER_MINUTE"},
	} {
		t.Run("GRD-R5 "+strings.Join(tc.settings, " "), func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.last = tc.settings
			said := reason(t, p.refuses(t))
			if !strings.Contains(said, tc.want) || strings.Count(said, "\n") != 1 {
				t.Errorf("it says %q, want one line with %q", said, tc.want)
			}
		})
	}
}

// TestADownloadedBackupLeavesNothingBehind: the page's download is made in the
// temporary folder, and once it is sent nothing of it is there.
func TestADownloadedBackupLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	dataFile(t, p.data(oldData), "shop")
	temp := filepath.Join(p.dir, "tmp")
	if err := os.Mkdir(temp, 0o755); err != nil {
		t.Fatal(err)
	}
	p.env = append(p.env, "TMPDIR="+temp)
	owner := signIn(t, p.start(t), "shop", passphrase)

	download := filepath.Join(p.dir, "downloaded.db")
	if err := os.WriteFile(download, []byte(owner.page(t, "/admin/backups/export")), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := messagesIn(t, download); !slices.Equal(got, []string{"from shop"}) {
		t.Errorf("the download holds %q", got)
	}
	// The server cleans up after the last byte is sent, so it may still be at it.
	const limit = 30 * time.Second
	deadline := time.After(limit)
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for {
		left, err := os.ReadDir(temp)
		if err != nil {
			t.Fatal(err)
		}
		if len(left) == 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("waited %s for the temporary folder to be empty, and it holds %v", limit, left)
		case <-again.C:
		}
	}
}

// exampleSettings are the settings of .env.example as Compose reads them, with
// the test's data folder for the image's.
func exampleSettings(t *testing.T) []string {
	t.Helper()
	return settingsOf(t, ".env.example")
}

// settingsOf reads an .env file for a program that has its data in data/.
func settingsOf(t *testing.T, path string) []string {
	t.Helper()
	settings, err := support.Settings(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, setting := range settings {
		settings[i] = strings.ReplaceAll(setting, "/data/", "data/")
	}
	if len(settings) < 5 {
		t.Fatalf("found only the settings %q in %s", settings, path)
	}
	return settings
}

// TestTheExampleSettings is GRD-R5 and GRD-AC8: whoever takes our new example
// settings keeps their data, and a new install has the new name.
func TestTheExampleSettings(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	t.Run("GRD-R5 an existing install", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		p.env = exampleSettings(t)
		dataFile(t, p.data(oldData), "shop")
		signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", "from shop")
		p.holds(t, oldData)
	})
	t.Run("GRD-AC8 a new install", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		p.env = exampleSettings(t)
		p.start(t)
		p.holds(t, newData)
	})
}
