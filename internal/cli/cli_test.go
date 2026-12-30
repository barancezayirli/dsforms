package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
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

func (in install) tokens(t *testing.T, username string) []access.APIToken {
	t.Helper()
	var tokens []access.APIToken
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
  scopes is a comma-separated list: read,write,delete,tag,setup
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
		// As the page does: a token without a name can't be told from another one.
		{"token|create|ada||read", "Error: a token needs a name\n"},
		{"token|create|ada| \t\uFEFF|read", "Error: a token needs a name\n"},
		{"token|create|ada|laptop|raed", "Error: unknown scope \"raed\" (valid scopes are read,write,delete,tag,setup)\n"},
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
		{[]string{"sorter", "read,tag,setup"}, `Token "sorter" created for ada with scopes read,tag,setup, reaching all forms, never expires.`, nil, 0}, // TAG-R4
		{[]string{"all", "read,write,delete,tag,setup"}, `Token "all" created for ada with scopes read,write,delete,tag,setup, reaching all forms, never expires.`, nil, 0},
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
	if list[0] != "ID                                     NAME                 SCOPES                      REACH                  LAST USED" || len(list) != 8 {
		t.Errorf("GRD-R6 the list is:\n%s", strings.Join(list, "\n"))
	}
	tokens := in.tokens(t, "ada")
	reach, used := strings.Index(list[0], "REACH"), strings.Index(list[0], "LAST USED")
	for _, tok := range tokens {
		// Also where a token has every scope, each column stands under its header.
		if want := strings.Join(tok.Scopes, ",") + " "; !slices.ContainsFunc(list, func(line string) bool {
			return strings.HasPrefix(line, tok.ID) && len(line) == used+len("never") && strings.HasPrefix(line[strings.Index(list[0], "SCOPES"):], want) && line[reach-1] == ' ' && line[reach] != ' '
		}) {
			t.Errorf("TAG-R4 the columns of %s do not stand under their headers:\n%s", tok.Name, strings.Join(list, "\n"))
		}
		if !slices.ContainsFunc(list, func(line string) bool {
			return strings.HasPrefix(line, tok.ID+"   "+tok.Name+" ") && strings.HasSuffix(line, " never")
		}) {
			t.Errorf("GRD-R6 %s is not in the list:\n%s", tok.Name, strings.Join(list, "\n"))
		}
	}
	if len(tokens) != 6 {
		t.Fatalf("GRD-R6 there are %d tokens, want 6", len(tokens))
	}

	// Another person's token is not hers to revoke, and that is no failure.
	id := tokens[0].ID
	if got := works(t, "token", "revoke", "admin", id); got != "No token "+id+" belongs to \"admin\" — nothing was revoked.\n" {
		t.Errorf("GRD-R6 revoking somebody else's said %q", got)
	}
	if got := len(in.tokens(t, "ada")); got != 6 {
		t.Fatalf("GRD-R6 there are %d tokens after another person's revoke, want 6", got)
	}
	if got := works(t, "token", "revoke", "ada", id); got != "Token "+id+" revoked. Any client using it is refused from now on.\n" {
		t.Errorf("GRD-R6 revoke said %q", got)
	}
	if left := in.tokens(t, "ada"); len(left) != 5 || slices.ContainsFunc(left, func(tok access.APIToken) bool { return tok.ID == id }) {
		t.Errorf("GRD-R6 after revoke these are left: %+v", left)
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

// TestAFileThatGoesBetweenLookingAndOpening is GRD-AC10 and GRD-AC12: a command finds
// the data file, its owner moves it, and the command opens it. That is a plain refusal,
// and nothing is made in the file's place.
func TestAFileThatGoesBetweenLookingAndOpening(t *testing.T) {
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
			if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, in.path) {
				t.Errorf("ended with %d, %q, %q; want 1 and the file named", code, out, errOut)
			}
			if after := dirstate.Of(t, filepath.Dir(in.path)); after != before {
				t.Errorf("the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}
