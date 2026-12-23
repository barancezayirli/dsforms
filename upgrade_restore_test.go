package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// credentials are the tables a backup leaves out, so that whoever has one can't
// sign in with it: after a restore everybody signs in and connects again.
var credentials = []string{"sessions", "api_tokens", "oauth_clients", "oauth_auth_codes", "oauth_grants", "oauth_refresh_tokens"}

// TestAnOldBackupIsRestored puts a backup of 1.3.0 in a new install, as an owner
// does who moves to another computer.
func TestAnOldBackupIsRestored(t *testing.T) { // GRD-AC14, GRD-R8
	t.Parallel()
	for _, tc := range []struct{ name, file string }{
		{"GRD-AC14 downloaded from the page", "v1.3.0-backup-page.db"},
		{"GRD-R8 made by the command", "v1.3.0-backup-command.db"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			old := readOld(t, "v1.3.0")
			backup := filepath.Join(t.TempDir(), "backup.db")
			old.copyTo(t, tc.file, backup)
			was := allRows(t, backup)

			p := newProgram(t, forAnyFolder(t))
			p.last = []string{"BASE_URL=" + oldAddress, "MCP_ENABLED=true", "MCP_OAUTH=true", "MCP_INCLUDE_IPS=true"}
			addr := strings.TrimPrefix(p.start(t), "http://")
			owner := browserAt(t, addr)
			owner.post(t, "/admin/login", "/admin/forms", url.Values{"username": {"admin"}, "password": {"admin"}})
			owner.restore(t, backup)

			// Whoever restored it signs in again too, and is a person of the backup.
			resp, err := owner.client.Get(oldAddress + "/admin/forms")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || !strings.HasPrefix(to, "/admin/login") {
				t.Errorf("GRD-AC14 the browser from before is answered %s to %q, want the sign-in page", resp.Status, to)
			}
			for name, token := range old.Token {
				if works(t, owner.client.Do, token) {
					t.Errorf("GRD-AC14 the token %q works after the restore", name)
				}
			}
			for name, app := range old.App {
				if app.Refresh == "" {
					continue
				}
				if status, got := renew(t, owner.client.Do, app.ClientID, app.Refresh); status == http.StatusOK || got.Access != "" {
					t.Errorf("GRD-AC14 the app %q renews after the restore: %d", name, status)
				}
			}
			for _, name := range []string{"jonas", "Zoë O'Brien"} {
				browserAt(t, addr).signedInAs(t, name, old.Password[name])
			}

			created, err := p.run(nil, "token", "create", "jonas", "again", "read,write,delete").Output()
			if err != nil {
				t.Fatal(err)
			}
			old.answersAsBefore(t, owner.client.Do, tokenIn(t, string(created)))
			p.holds(t, newData)
			p.stop()

			// What the version of the backup did not have is there too, and says nothing.
			now := rowsWith(t, p.data(newData), tables(t, openRead(t, backup)))
			for column, want := range columnsSince {
				table, _, _ := strings.Cut(column, ".")
				if n := value(t, openRead(t, p.data(newData)), "SELECT count(*) FROM "+table+" WHERE NOT ("+want+")"); n != "0" && !slices.Contains(credentials, table) {
					t.Errorf("GRD-AC14 %s: %s restored rows do not have %s", column, n, want)
				}
			}
			for table, rows := range was {
				if slices.Contains(credentials, table) {
					if len(rows) != 0 {
						t.Errorf("the backup of 1.3.0 has %d rows in %s, so it is not what this is about", len(rows), table)
					}
					continue
				}
				if !slices.Equal(rows, now[table]) {
					t.Errorf("GRD-AC14 %s has %d rows after the restore, the backup has %d, or they are not the same", table, len(now[table]), len(rows))
				}
			}
		})
	}
}

// aDatabase makes a database file with these statements.
func aDatabase(t *testing.T, statements ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "made.db")
	db := openOld(t, path)
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return []byte(contentOf(t, path))
}

// upload sends a file from the Backups page, and returns the page the browser is
// then on.
func (v *visitor) upload(content []byte) answer {
	v.t.Helper()
	kind, body := uploadOf(v.t, content)
	req := httptest.NewRequest("POST", site+"/admin/backups/import", body)
	req.Header.Set("Content-Type", kind)
	if a := must(v.t, v.send(req), http.StatusFound); a.to != "/admin/backups" {
		v.t.Fatalf("the upload leads to %q", a.to)
	}
	return must(v.t, v.get("/admin/backups"), http.StatusOK)
}

// TestAWrongFileChangesNothing uploads what is no backup into an install with the
// data of 1.3.0. The last one has the tables and can't be brought up to date, which is
// found out before anything moves.
func TestAWrongFileChangesNothing(t *testing.T) { // GRD-R8, GRD-AC14
	t.Parallel()
	backup, err := os.ReadFile(filepath.Join(oldFolder, "v1.3.0-backup-page.db"))
	if err != nil {
		t.Fatal(err)
	}
	damaged := slices.Clone(backup)
	for i := 4096; i < len(damaged); i += 4096 { // the start of every page but the first
		copy(damaged[i:], "no longer a page of a database")
	}
	const refused = "That file was rejected. Your database is unchanged."
	for _, tc := range []struct {
		name    string
		content []byte
		says    string
	}{
		{"GRD-R8 a text", []byte("these are my notes, not a database"), refused},
		{"GRD-R8 a file with nothing in it", nil, refused},
		{"GRD-R8 a database of another program", aDatabase(t, "CREATE TABLE bookmarks (id INTEGER PRIMARY KEY, url TEXT)", "INSERT INTO bookmarks (url) VALUES ('https://www.example.com')"), refused},
		{"GRD-R8 another program that has people too", aDatabase(t, "CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT)", "INSERT INTO users (email) VALUES ('a@example.com')"), refused},
		{"GRD-R8 half a backup", backup[:len(backup)/2], refused},
		{"GRD-R8 a damaged backup", damaged, refused},
		{"GRD-AC14 one that can't be brought up to date", aDatabase(t, "CREATE TABLE users (id TEXT)", "CREATE TABLE forms (id TEXT)", "CREATE TABLE submissions (id TEXT)"), refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			old, _, after := upgraded(t)
			r, s := serve(t, after)
			owner := as(t, r, s, "admin")
			if err := os.Remove(filepath.Join(filepath.Dir(after), "before.db")); err != nil {
				t.Fatal(err)
			}
			was := allRows(t, after)

			if page := owner.upload(tc.content); !strings.Contains(page.words, tc.says) {
				t.Errorf("the page does not say %q: %.900s", tc.says, page.words)
			}

			now := allRows(t, after)
			for table, rows := range was {
				if !slices.Equal(rows, now[table]) {
					t.Errorf("%s has changed: %d rows, had %d", table, len(now[table]), len(rows))
				}
			}
			// In use: the same browser reads the old message, and a new one is stored.
			page := must(t, owner.get("/admin/forms/"+old.ID["careers"]+"/submissions/"+old.ID["careers message"]), http.StatusOK)
			if !strings.Contains(page.words, "I would like to work with you") {
				t.Errorf("the page of an old message does not show it: %.600s", page.words)
			}
			req, err := support.Post{To: "/f/" + old.ID["careers"], IP: "192.0.2.230", ContentType: "application/x-www-form-urlencoded", Body: "message=and+after+it"}.Request(oldAddress)
			if err != nil {
				t.Fatal(err)
			}
			if resp, err := through(r)(req); err != nil || resp.StatusCode != http.StatusFound {
				t.Errorf("a message after it is answered %+v, %v", resp, err)
			}
			if got := value(t, openRead(t, after), "SELECT count(*) FROM submissions WHERE data LIKE '%and after it%'"); got != "1" {
				t.Errorf("a message after it is stored %s times, want once", got)
			}
			entries, err := os.ReadDir(filepath.Dir(after))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if !strings.HasPrefix(e.Name(), oldData) || strings.Contains(e.Name(), "rollback") {
					t.Errorf("%s is left in the data folder", e.Name())
				}
			}
		})
	}
}
