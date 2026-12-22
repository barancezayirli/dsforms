package cli

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
	_ "modernc.org/sqlite"
)

// What a command says and how it ends was taken from the program built from the
// tag v1.3.0, run with these words, and is written here with the new name in it
// (GRD-R6). Commands run without a path set, and the program as a whole, are
// tested at the root, in datafile_test.go and commands_test.go.
//
// None of these is parallel: a command reads its settings from the environment.

const passphrase = "a long passphrase"

// install is a data file for the commands to work on, with the two people admin
// and ada in it and one form, contact.
type install struct{ path string }

func newInstall(t *testing.T) install {
	t.Helper()
	in := install{path: filepath.Join(t.TempDir(), "data.db")}
	in.open(t, func(s *store.Store) {
		// No longer the first password, which the store warns about.
		admin, err := s.GetUserByUsername("admin")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.UpdatePassword(admin.ID, passphrase); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateUser("ada", passphrase); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Setenv("DB_PATH", in.path)
	t.Setenv("SECRET_KEY", "") // GRD-R6: no command needs it
	t.Setenv("BACKUP_LOCAL_DIR", "")
	return in
}

// open opens the data file beside the commands.
func (in install) open(t *testing.T, do func(*store.Store)) {
	t.Helper()
	s, err := store.New(in.path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	do(s)
}

func (in install) users(t *testing.T) []string {
	t.Helper()
	var names []string
	in.open(t, func(s *store.Store) {
		users, err := s.ListUsers()
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range users {
			names = append(names, u.Username)
		}
	})
	slices.Sort(names)
	return names
}

func (in install) tokens(t *testing.T, username string) []store.APIToken {
	t.Helper()
	var tokens []store.APIToken
	in.open(t, func(s *store.Store) {
		u, err := s.GetUserByUsername(username)
		if err != nil {
			t.Fatal(err)
		}
		if tokens, err = s.ListAPITokens(u.ID); err != nil {
			t.Fatal(err)
		}
	})
	return tokens
}

// run runs one command and returns what it wrote and its exit code.
func run(args ...string) (out, errOut string, code int) {
	var o, e bytes.Buffer
	code = Run(args, &o, &e)
	return o.String(), e.String(), code
}

// works runs a command that must succeed, and returns what it said.
func works(t *testing.T, args ...string) string {
	t.Helper()
	out, errOut, code := run(args...)
	if code != 0 || errOut != "" {
		t.Fatalf("%q ended with %d and the error %q", args, code, errOut)
	}
	return out
}

const (
	help = `
Usage:
  formward                      start the server
  formward user <cmd> [args]    list, add, set-password, delete
  formward backup <cmd>         create
  formward token <cmd> [args]   list, create, revoke
`
	tokenHelp = `Usage: formward token create <username> <name> <scopes> [days] [form-ids]
  scopes is a comma-separated list: read,write,delete
  days is optional; omit it, or pass 0, for a token that never expires
  form-ids is a comma-separated list of form ids; omit it to reach every form.
    It comes after days because both are positional, so pass 0 for days if you
    want a token that never expires but does name its forms.
`
)

// TestACommandThatCannotWork is GRD-R6: the exit code and the words of 1.3.0,
// all of them on the error output, and nothing changed.
func TestACommandThatCannotWork(t *testing.T) {
	in := newInstall(t)
	for _, tc := range []struct {
		args string // words parted by |
		want string
	}{
		{"usr", "Formward: unknown command \"usr\"\n" + help},
		{"backupp|create", "Formward: unknown command \"backupp\"\n" + help},
		{"--help", "Formward: unknown command \"--help\"\n" + help},
		{"", "Formward: unknown command \"\"\n" + help},
		{"User|list", "Formward: unknown command \"User\"\n" + help},

		{"user", "Usage: formward user <list|add|set-password|delete> [args...]\n"},
		{"user|lst", "Unknown command: user lst\n"},
		{"user|add", "Usage: formward user add <username> <password>\n"},
		{"user|add|bob", "Usage: formward user add <username> <password>\n"},
		{"user|add|bob|short", "Error: password must be at least 12 characters\n"},
		{"user|add|ada|" + passphrase, "Error: create user: constraint failed: UNIQUE constraint failed: users.username (2067)\n"},
		{"user|set-password|ada", "Usage: formward user set-password <username> <password>\n"},
		{"user|set-password|bob|" + passphrase, "Error: user not found: sql: no rows in result set\n"},
		{"user|set-password|ada|short", "Error: password must be at least 12 characters\n"},
		{"user|delete", "Usage: formward user delete <username>\n"},
		{"user|delete|bob", "Error: user not found: sql: no rows in result set\n"},

		{"token", "Usage: formward token <list|create|revoke> [args...]\n"},
		{"token|lst", "Unknown command: token lst\n"},
		{"token|list", "Usage: formward token list <username>\n"},
		{"token|list|bob", "Error: no user \"bob\"\n"},
		{"token|create|ada|laptop", tokenHelp},
		{"token|create|bob|laptop|read", "Error: no user \"bob\"\n"},
		{"token|create|ada|laptop|raed", "Error: unknown scope \"raed\" (valid scopes are read,write,delete)\n"},
		{"token|create|ada|laptop|read|ninety", "Error: days must be a whole number of days, got \"ninety\"\n"},
		{"token|create|ada|laptop|read|1.5", "Error: days must be a whole number of days, got \"1.5\"\n"},
		{"token|create|ada|laptop|read| 90", "Error: days must be a whole number of days, got \" 90\"\n"},
		{"token|create|ada|laptop|read|-1", "Error: days must not be negative, got -1\n"},
		{"token|create|ada|laptop|read|0|contact,nope", "Error: no form with id nope\n"},
		{"token|create|ada|laptop|read|0|,", "Error: no form ids given; omit the argument for a token that reaches every form\n"},
		{"token|revoke|ada", "Usage: formward token revoke <username> <token-id>\n"},
		{"token|revoke|bob|nope", "Error: no user \"bob\"\n"},

		{"backup", "Usage: formward backup create\n"},
		{"backup|creat", "Usage: formward backup create\n"},
		// GRD-AC11: no folder is set.
		{"backup|create", "Error: BACKUP_LOCAL_DIR is not set\n"},
	} {
		t.Run("GRD-R6 "+tc.args, func(t *testing.T) {
			out, errOut, code := run(strings.Split(tc.args, "|")...)
			if code != 1 {
				t.Errorf("ended with %d, want 1", code)
			}
			if errOut != tc.want {
				t.Errorf("said:\n%s\nwant:\n%s", errOut, tc.want)
			}
			if out != "" {
				t.Errorf("wrote this as its result: %q", out)
			}
		})
	}
	if got := in.users(t); !slices.Equal(got, []string{"ada", "admin"}) {
		t.Errorf("the people are now %q", got)
	}
	if got := in.tokens(t, "ada"); len(got) != 0 {
		t.Errorf("a refused command made %+v", got)
	}
}

// TestTheUserCommands is GRD-R6.
func TestTheUserCommands(t *testing.T) {
	in := newInstall(t)

	list := works(t, "user", "list")
	want := regexp.MustCompile(`^USERNAME             CREATED\n` +
		`(?:(?:admin|ada  )                \d{4}-\d\d-\d\d \d\d:\d\d:\d\d\n){2}$`)
	if !want.MatchString(list) {
		t.Errorf("GRD-R6 the list is:\n%s", list)
	}

	if got := works(t, "user", "add", "bob", passphrase); got != "User \"bob\" created.\n" {
		t.Errorf("GRD-R6 add said %q", got)
	}
	if got := in.users(t); !slices.Equal(got, []string{"ada", "admin", "bob"}) {
		t.Errorf("GRD-R6 after add the people are %q", got)
	}

	before := in.password(t, "ada")
	if got := works(t, "user", "set-password", "ada", "another passphrase"); got != "Password updated for user \"ada\".\n" {
		t.Errorf("GRD-R6 set-password said %q", got)
	}
	if in.password(t, "ada") == before {
		t.Error("GRD-R6 the password is still the old one")
	}

	for _, name := range []string{"bob", "ada"} {
		if got := works(t, "user", "delete", name); got != "User \""+name+"\" deleted.\n" {
			t.Errorf("GRD-R6 delete said %q", got)
		}
	}
	if out, errOut, code := run("user", "delete", "admin"); code != 1 || out != "" || errOut != "Error: cannot delete the last user\n" {
		t.Errorf("GRD-R6 deleting the last person ended with %d, %q, %q", code, out, errOut)
	}
	if got := in.users(t); !slices.Equal(got, []string{"admin"}) {
		t.Errorf("GRD-R6 after delete the people are %q", got)
	}
}

func (in install) password(t *testing.T, username string) (stored string) {
	t.Helper()
	in.open(t, func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT password FROM users WHERE username = ?", username).Scan(&stored); err != nil {
			t.Fatal(err)
		}
	})
	return stored
}

// TestTheTokenCommands is GRD-R6: one token of each kind, listed and revoked.
func TestTheTokenCommands(t *testing.T) {
	in := newInstall(t)
	if got := works(t, "token", "list", "ada"); got != "No API tokens for \"ada\".\n" {
		t.Errorf("GRD-R6 with none, list said %q", got)
	}

	for _, tc := range []struct {
		args  []string
		said  string // its first line
		reach []string
		days  int
	}{
		{[]string{"plain", "read"}, `Token "plain" created for ada with scopes read, reaching all forms, never expires.`, nil, 0},
		{[]string{"zero", "read,write,delete", "0"}, `Token "zero" created for ada with scopes read,write,delete, reaching all forms, never expires.`, nil, 0},
		{[]string{"quarter", "read,write", "90"}, `Token "quarter" created for ada with scopes read,write, reaching all forms, expires WHEN UTC.`, nil, 90},
		{[]string{"narrow", "read", "1", " contact ,contact"}, `Token "narrow" created for ada with scopes read, reaching contact, expires WHEN UTC.`, []string{"contact"}, 1},
	} {
		t.Run("GRD-R6 "+tc.args[0], func(t *testing.T) {
			from := time.Now().UTC().Truncate(time.Second)
			said := works(t, append([]string{"token", "create", "ada"}, tc.args...)...)
			to := time.Now().UTC()

			parts := regexp.MustCompile(`^(.+)\n\n  (fwd_[0-9a-f]{64})\n\n` +
				`This is the only time it is shown — only a hash is stored\.\n` +
				`Send it as an Authorization: Bearer header to the /mcp endpoint\.\n` +
				`The endpoint serves requests only when MCP_ENABLED=true\.\n$`).FindStringSubmatch(said)
			if parts == nil {
				t.Fatalf("it said:\n%s", said)
			}
			if first := regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(parts[1], "WHEN"); first != tc.said {
				t.Errorf("it said %q, want %q", first, tc.said)
			}

			// What was shown is what a program can use.
			in.open(t, func(s *store.Store) {
				tok, err := s.GetAPIToken(parts[2])
				if err != nil {
					t.Fatalf("the token that was shown is not accepted: %v", err)
				}
				if tok.Name != tc.args[0] || strings.Join(tok.Scopes, ",") != tc.args[1] || !slices.Equal(tok.FormIDs, tc.reach) {
					t.Errorf("stored as %+v", tok)
				}
				if tc.days == 0 {
					if !tok.ExpiresAt.IsZero() {
						t.Errorf("it ends at %s, want never", tok.ExpiresAt)
					}
					return
				}
				life := time.Duration(tc.days) * 24 * time.Hour
				if tok.ExpiresAt.Before(from.Add(life)) || tok.ExpiresAt.After(to.Add(life)) {
					t.Errorf("it ends at %s, want %d days after %s", tok.ExpiresAt, tc.days, from)
				}
			})
		})
	}

	list := strings.Split(works(t, "token", "list", "ada"), "\n")
	if list[0] != "ID                                     NAME                 SCOPES             REACH                  LAST USED" || len(list) != 6 {
		t.Errorf("GRD-R6 the list is:\n%s", strings.Join(list, "\n"))
	}
	tokens := in.tokens(t, "ada")
	for _, tok := range tokens {
		if !slices.ContainsFunc(list, func(line string) bool {
			return strings.HasPrefix(line, tok.ID+"   "+tok.Name+" ") && strings.HasSuffix(line, " never")
		}) {
			t.Errorf("GRD-R6 %s is not in the list:\n%s", tok.Name, strings.Join(list, "\n"))
		}
	}
	if len(tokens) != 4 {
		t.Fatalf("GRD-R6 there are %d tokens, want 4", len(tokens))
	}

	// Another person's token is not hers to revoke, and that is no failure.
	id := tokens[0].ID
	if got := works(t, "token", "revoke", "admin", id); got != "No token "+id+" belongs to \"admin\" — nothing was revoked.\n" {
		t.Errorf("GRD-R6 revoking somebody else's said %q", got)
	}
	if got := len(in.tokens(t, "ada")); got != 4 {
		t.Fatalf("GRD-R6 there are %d tokens after another person's revoke, want 4", got)
	}
	if got := works(t, "token", "revoke", "ada", id); got != "Token "+id+" revoked. Any client using it is refused from now on.\n" {
		t.Errorf("GRD-R6 revoke said %q", got)
	}
	if left := in.tokens(t, "ada"); len(left) != 3 || slices.ContainsFunc(left, func(tok store.APIToken) bool { return tok.ID == id }) {
		t.Errorf("GRD-R6 after revoke these are left: %+v", left)
	}
}

// TestTheBackupCommand is GRD-AC11 and GRD-D13: the folder is made when it is
// not there, and the file has the name a script looks for and everything in it.
func TestTheBackupCommand(t *testing.T) {
	in := newInstall(t)
	in.open(t, func(s *store.Store) {
		if err := s.CreateSubmission(store.Submission{ID: "m1", FormID: "contact", RawData: `{"message":"hello"}`}); err != nil {
			t.Fatal(err)
		}
	})
	folder := filepath.Join(t.TempDir(), "made", "for it")
	t.Setenv("BACKUP_LOCAL_DIR", folder)

	said := works(t, "backup", "create")
	made, err := os.ReadDir(folder)
	if err != nil || len(made) != 1 {
		t.Fatalf("GRD-AC11 the folder holds %v, %v; want one backup", made, err)
	}
	if !regexp.MustCompile(`^dsforms-backup-\d{4}-\d\d-\d\d-\d{6}\.db$`).MatchString(made[0].Name()) {
		t.Errorf("GRD-D13 the backup is called %s", made[0].Name())
	}
	path := filepath.Join(folder, made[0].Name())
	if said != "Backup created: "+path+"\n" {
		t.Errorf("GRD-R6 it said %q", said)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var message string
	if err := db.QueryRow("SELECT data FROM submissions WHERE id = 'm1'").Scan(&message); err != nil || !strings.Contains(message, "hello") {
		t.Errorf("GRD-AC11 the backup holds %q, %v", message, err)
	}
}

// TestABackupThatCannotBeWritten is GRD-AC11: an error, a failing exit code, no
// word of success, and no file that looks like a backup.
func TestABackupThatCannotBeWritten(t *testing.T) {
	newInstall(t)
	fails := func(t *testing.T, temp, start, reason string) {
		t.Helper()
		out, errOut, code := run("backup", "create")
		if code != 1 || !strings.HasPrefix(errOut, start) || !strings.Contains(errOut, reason) {
			t.Errorf("ended with %d and %q, want 1 and %q … %q", code, errOut, start, reason)
		}
		if out != "" || strings.Contains(errOut, "created") {
			t.Errorf("it speaks of success: %q %q", out, errOut)
		}
		if left := namesIn(t, temp); len(left) != 0 || strings.Contains(errOut, "preserved") {
			t.Errorf("the snapshot is left in %q, and it said %q", left, errOut)
		}
	}

	t.Run("GRD-AC11 the folder is a file", func(t *testing.T) {
		temp := ownTemp(t)
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("BACKUP_LOCAL_DIR", file)
		fails(t, temp, "Error creating backup directory: ", "not a directory")
	})
	t.Run("GRD-AC11 this user may not write in the folder", func(t *testing.T) {
		temp := ownTemp(t)
		if os.Geteuid() == 0 {
			t.Skip("root may write in every folder")
		}
		folder := t.TempDir()
		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(folder, 0o700)
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		fails(t, temp, "Error writing backup to "+folder, "permission denied")
		if made, err := os.ReadDir(folder); err != nil || len(made) != 0 {
			t.Errorf("the folder holds %v, %v", made, err)
		}
	})
}

// ownTemp gives the commands a folder for temporary files that nothing else uses.
func ownTemp(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tmp")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	return dir
}

func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// onAnotherFilesystem makes every move from one folder to another fail as it
// does between two filesystems, after calling crossing. A move inside a folder
// goes to inside.
func onAnotherFilesystem(t *testing.T, crossing func(), inside func(from, to string) error) {
	t.Helper()
	real := rename
	t.Cleanup(func() { rename = real })
	rename = func(from, to string) error {
		if filepath.Dir(from) == filepath.Dir(to) {
			return inside(from, to)
		}
		crossing()
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
}

// TestABackupKeepsTheRightsItHad is GRD-R6: the file can be read by whom it could
// in 1.3.0, on one filesystem and on two. The rights were taken from the program
// built from the tag v1.3.0, run with these masks.
func TestABackupKeepsTheRightsItHad(t *testing.T) {
	newInstall(t)
	for _, two := range []bool{false, true} {
		for mask, want := range map[int]os.FileMode{0o022: 0o644, 0o027: 0o640, 0o077: 0o600} {
			t.Run(fmt.Sprintf("GRD-R6 mask %03o, two filesystems %v", mask, two), func(t *testing.T) {
				temp, folder := ownTemp(t), t.TempDir()
				t.Setenv("BACKUP_LOCAL_DIR", folder)
				if two {
					onAnotherFilesystem(t, func() {}, os.Rename)
				}
				before := syscall.Umask(mask)
				defer syscall.Umask(before)
				works(t, "backup", "create")
				made := namesIn(t, folder)
				if len(made) != 1 {
					t.Fatalf("the folder holds %q, want one backup", made)
				}
				info, err := os.Stat(filepath.Join(folder, made[0]))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode() != want {
					t.Errorf("the backup has the rights %v, want %v", info.Mode(), want)
				}
				if left := namesIn(t, temp); len(left) != 0 {
					t.Errorf("the temporary folder still holds %q", left)
				}
			})
		}
	}
}

// TestABackupOnAnotherFilesystem is GRD-AC11 and GRD-D13: a script that looks for
// backups by the start of their name finds a whole one or none.
func TestABackupOnAnotherFilesystem(t *testing.T) {
	newInstall(t)

	// backups are the files in the folder that a script takes for one.
	backups := func(t *testing.T, folder string) []string {
		return slices.DeleteFunc(namesIn(t, folder), func(name string) bool { return !strings.HasPrefix(name, "dsforms-backup-") })
	}
	whole := func(path string) error {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return err
		}
		defer db.Close()
		var state string
		if err := db.QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
			return fmt.Errorf("integrity %q, %v", state, err)
		}
		return db.QueryRow("SELECT name FROM forms WHERE id = 'contact'").Scan(&state)
	}

	t.Run("GRD-AC11 it gets a backup's name when it is whole", func(t *testing.T) {
		temp, folder := ownTemp(t), t.TempDir()
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		named := 0
		onAnotherFilesystem(t, func() {}, func(from, to string) error {
			named++
			if early := backups(t, folder); len(early) != 0 {
				t.Errorf("before it is done the folder holds %q", early)
			}
			if err := whole(from); err != nil {
				t.Errorf("it is named while it is not whole: %v", err)
			}
			return os.Rename(from, to)
		})
		works(t, "backup", "create")
		if named != 1 {
			t.Errorf("it was moved to its name %d times, want once, after it was written", named)
		}
		made := namesIn(t, folder)
		if len(made) != 1 || len(backups(t, folder)) != 1 {
			t.Fatalf("the folder holds %q, want one backup and nothing else", made)
		}
		if err := whole(filepath.Join(folder, made[0])); err != nil {
			t.Errorf("the backup is not whole: %v", err)
		}
		if left := namesIn(t, temp); len(left) != 0 {
			t.Errorf("the temporary folder still holds %q", left)
		}
	})

	t.Run("GRD-AC11 it is written and cannot get its name", func(t *testing.T) {
		temp, folder := ownTemp(t), t.TempDir()
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		onAnotherFilesystem(t, func() {}, func(string, string) error { return syscall.EIO })
		failsAndLeavesNothing(t, temp, folder, "input/output error")
	})
}

// failsAndLeavesNothing holds a failed backup to what it must leave: nothing.
func failsAndLeavesNothing(t *testing.T, temp, folder, reason string) {
	t.Helper()
	out, errOut, code := run("backup", "create")
	if code != 1 || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, reason) {
		t.Errorf("ended with %d and %q, want 1 and an error with %q", code, errOut, reason)
	}
	if out != "" || strings.Contains(errOut, "created") {
		t.Errorf("it speaks of success: %q %q", out, errOut)
	}
	if left := namesIn(t, folder); len(left) != 0 {
		t.Errorf("the backup folder holds %q", left)
	}
	if left := namesIn(t, temp); len(left) != 0 || strings.Contains(errOut, "preserved") {
		t.Errorf("the temporary folder holds %q, and it said %q", left, errOut)
	}
}

// cutsOff is set for the process that TestABackupThatIsCutOffPartWay starts.
const cutsOff = "CLI_TEST_CUTS_OFF"

// TestABackupThatIsCutOffPartWay is GRD-AC11. The system lets a file grow to 64 KB
// and then refuses, as a full disk does. The snapshot is there by then, and is larger.
// That holds for every file of a process, the log that go test keeps of a test
// included, so the test starts itself again as a process of its own, which keeps none.
func TestABackupThatIsCutOffPartWay(t *testing.T) {
	if os.Getenv(cutsOff) == "" {
		again := exec.Command(os.Args[0], "-test.v", "-test.run", "^"+t.Name()+"$")
		again.Env = append(os.Environ(), cutsOff+"=1")
		said, err := again.CombinedOutput()
		if err != nil || !strings.Contains(string(said), "--- PASS: "+t.Name()) {
			t.Fatalf("in a process of its own: %v\n%s", err, said)
		}
		return
	}
	newInstall(t)
	temp, folder := ownTemp(t), t.TempDir()
	t.Setenv("BACKUP_LOCAL_DIR", folder)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	limit.Cur = 64 << 10
	onAnotherFilesystem(t, func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Error(err)
		}
	}, os.Rename)
	failsAndLeavesNothing(t, temp, folder, "file too large")
}

// TestABackupRemovesOldUnfinishedOnes is GRD-AC11: one that was killed half way
// leaves a copy that is as large as a backup. The next one removes those older than
// a day. A younger one can be another backup that is still being written, and
// nothing else in the owner's folder is ours to remove.
func TestABackupRemovesOldUnfinishedOnes(t *testing.T) {
	newInstall(t)
	const backup = "dsforms-backup-" // how the name of one starts
	const old, young = 25 * time.Hour, 23 * time.Hour
	files := []struct {
		name string
		age  time.Duration
		goes bool
	}{
		{".unfinished-1-" + backup + "2026-12-19-030000.db", old, true},
		{".unfinished-48213-" + backup + "2025-01-02-030000.db", 400 * 24 * time.Hour, true},
		{".unfinished-2-" + backup + "2026-12-20-030000.db", young, false},
		{".unfinished-3-" + backup + "2026-12-21-030000.db", 0, false},
		{backup + "2025-01-02-030000.db", old, false},
		{"formward-backup-2025-01-02-030000.db", old, false},
		{"unfinished-1-" + backup + "2025-01-02-030000.db", old, false},
		{"my.unfinished-1-" + backup + "2025-01-02-030000.db", old, false},
		{".unfinished-1-" + backup + "2025-01-02-030000.db.gz", old, false},
		{".unfinished-letter.txt", old, false},
		{".unfinished-mine-" + backup + "2025-01-02-030000.db", old, false},
		{"notes.txt", old, false},
	}
	for _, two := range []bool{false, true} {
		t.Run(fmt.Sprintf("GRD-AC11 two filesystems %v", two), func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("BACKUP_LOCAL_DIR", folder)
			ownTemp(t)
			aged := func(name string, age time.Duration) {
				t.Helper()
				when := time.Now().Add(-age)
				if err := os.Chtimes(filepath.Join(folder, name), when, when); err != nil {
					t.Fatal(err)
				}
			}
			var stay []string
			for _, f := range files {
				if err := os.WriteFile(filepath.Join(folder, f.name), []byte(f.name), 0o600); err != nil {
					t.Fatal(err)
				}
				aged(f.name, f.age)
				if !f.goes {
					stay = append(stay, f.name)
				}
			}
			// A folder with such a name is the owner's.
			const theirs = ".unfinished-4-" + backup + "2025-01-02-030000.db"
			if err := os.Mkdir(filepath.Join(folder, theirs), 0o700); err != nil {
				t.Fatal(err)
			}
			aged(theirs, old)
			stay = append(stay, theirs)
			if two {
				onAnotherFilesystem(t, func() {}, os.Rename)
			}

			said := works(t, "backup", "create")
			made := regexp.MustCompile(`^Backup created: (\S+)\n$`).FindStringSubmatch(said)
			if made == nil {
				t.Fatalf("it says %q", said)
			}
			want := slices.Sorted(slices.Values(append(stay, filepath.Base(made[1]))))
			if got := namesIn(t, folder); !slices.Equal(got, want) {
				t.Errorf("the folder holds\n%q, want\n%q", got, want)
			}
			for _, name := range stay {
				if content, err := os.ReadFile(filepath.Join(folder, name)); name != theirs && (err != nil || string(content) != name) {
					t.Errorf("%s was changed: %v", name, err)
				}
			}
		})
	}
}

// TestABackupRemovesOldSnapshots: the command's snapshot is made in the temporary
// folder, and one that was killed left it there, with every message in it.
func TestABackupRemovesOldSnapshots(t *testing.T) {
	newInstall(t)
	temp := ownTemp(t)
	t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
	for name, age := range map[string]time.Duration{"formward-backup-111": 25 * time.Hour, "formward-backup-222": 23 * time.Hour} {
		folder := filepath.Join(temp, name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "snapshot.db"), []byte("every message"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(folder, when, when); err != nil {
			t.Fatal(err)
		}
	}
	works(t, "backup", "create")
	if left := namesIn(t, temp); !slices.Equal(left, []string{"formward-backup-222"}) {
		t.Errorf("the temporary folder holds %q, want only the young one, which may still be written", left)
	}
}

// TestABackupGoesOnBesideUnfinishedOnesItCannotRemove is GRD-AC11: a folder that
// cannot be read, and files that cannot be removed. It says which, and the backup
// is made all the same.
func TestABackupGoesOnBesideUnfinishedOnesItCannotRemove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may read every folder and remove every file")
	}
	newInstall(t)
	const backup = "dsforms-backup-" // how the name of one starts
	left := []string{".unfinished-1-" + backup + "2025-01-02-030000.db", ".unfinished-2-" + backup + "2025-01-03-030000.db"}
	for _, tc := range []struct {
		what   string
		rights os.FileMode // of the folder, while the old ones are looked for
		says   func(folder string) string
	}{
		{"the folder cannot be read", 0o300, func(folder string) string {
			return "Warning: cannot look for unfinished copies in " + folder + ": open " + folder + ": permission denied\n"
		}},
		{"they cannot be removed", 0o500, func(folder string) string {
			var says string
			for _, name := range left {
				says += "Warning: cannot remove an unfinished copy: remove " + filepath.Join(folder, name) + ": permission denied\n"
			}
			return says
		}},
	} {
		t.Run("GRD-AC11 "+tc.what, func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("BACKUP_LOCAL_DIR", folder)
			ownTemp(t)
			old := time.Now().Add(-25 * time.Hour)
			for _, name := range left {
				if err := os.WriteFile(filepath.Join(folder, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(filepath.Join(folder, name), old, old); err != nil {
					t.Fatal(err)
				}
			}
			open := func() {
				if err := os.Chmod(folder, 0o700); err != nil {
					t.Error(err)
				}
			}
			real := rename
			t.Cleanup(func() { rename = real; open() })
			rename = func(from, to string) error { // the backup itself may be written
				open()
				return real(from, to)
			}
			if err := os.Chmod(folder, tc.rights); err != nil {
				t.Fatal(err)
			}

			out, errOut, code := run("backup", "create")
			made := regexp.MustCompile(`^Backup created: (\S+)\n$`).FindStringSubmatch(out)
			if code != 0 || made == nil {
				t.Fatalf("it ended with %d, %q and %q; want a backup", code, out, errOut)
			}
			if want := tc.says(folder); errOut != want {
				t.Errorf("it warns\n%q, want\n%q", errOut, want)
			}
			if want := append(slices.Clone(left), filepath.Base(made[1])); !slices.Equal(namesIn(t, folder), want) {
				t.Errorf("the folder holds %q, want %q", namesIn(t, folder), want)
			}
			s, err := store.Open(made[1])
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if form, err := s.GetForm("contact"); err != nil || form.Name != "Contact" {
				t.Errorf("the backup holds the form %+v, %v", form, err)
			}
		})
	}
}

// TestACommandWithNoDataFileToOpen is GRD-R6 and GRD-AC10: the words of 1.3.0
// when the file cannot be opened, and a refusal said the way every error is.
func TestACommandWithNoDataFileToOpen(t *testing.T) {
	t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
	commands := [][]string{{"user", "list"}, {"token", "list", "admin"}, {"backup", "create"}}

	t.Run("GRD-R6 its folder is not there", func(t *testing.T) {
		t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "gone", "data.db"))
		for _, args := range commands {
			if out, errOut, code := run(args...); code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") {
				t.Errorf("%q ended with %d, %q, %q", args, code, out, errOut)
			}
		}
	})
	t.Run("GRD-AC10 only its parked copy is there", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "data.db")
		if err := os.WriteFile(path+".rollback", []byte("what the install had"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DB_PATH", path)
		for _, args := range commands {
			out, errOut, code := run(args...)
			if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error: ") || !strings.Contains(errOut, path+".rollback") {
				t.Errorf("%q ended with %d, %q, %q; want 1 and the parked copy named", args, code, out, errOut)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("%q made a data file beside the parked copy: %v", args, err)
			}
		}
	})
}

// TestARestoreBetweenLookingAndOpening is GRD-AC10 and GRD-AC12: a command finds
// the data file, a restore sets it aside, and the command opens it. That is a plain
// refusal, and nothing is made in the file's place, where the restore puts its own.
func TestARestoreBetweenLookingAndOpening(t *testing.T) {
	real := resolve
	t.Cleanup(func() { resolve = real })
	for _, args := range [][]string{
		{"user", "list"}, {"user", "add", "eve", passphrase}, {"user", "set-password", "ada", passphrase}, {"user", "delete", "ada"},
		{"token", "list", "ada"}, {"token", "create", "ada", "laptop", "read"}, {"token", "revoke", "ada", "1"}, {"backup", "create"},
	} {
		t.Run("GRD-AC10 "+strings.Join(args[:2], " "), func(t *testing.T) {
			in := newInstall(t)
			t.Setenv("BACKUP_LOCAL_DIR", filepath.Join(filepath.Dir(in.path), "backups"))
			var before string
			resolve = func() (config.DataFile, error) {
				file, err := real()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(in.path, in.path+".rollback"); err != nil {
					t.Fatal(err)
				}
				before = dirstate.Of(t, filepath.Dir(in.path))
				return file, nil
			}
			out, errOut, code := run(args...)
			if before == "" {
				t.Fatal("it did not look through resolve, so this tests nothing")
			}
			if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, in.path) ||
				!strings.Contains(errOut, "restore") || !strings.Contains(errOut, "wait and try again") {
				t.Errorf("ended with %d, %q, %q; want 1, the file named, and that a restore may be running: wait and try again", code, out, errOut)
			}
			if after := dirstate.Of(t, filepath.Dir(in.path)); after != before {
				t.Errorf("the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}
