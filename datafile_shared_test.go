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
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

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
	if _, err := s.TakeSubmission(store.Submission{ID: idOf(text), FormID: form, RawData: `{"message":"` + text + `"}`}, store.NoLimit()); err != nil {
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

// aNewConnection sends each request on a connection of its own. On one that was kept, a
// server that just closes it for having been idle leaves the request without an answer, and
// Go doesn't send a POST again, since it can't tell whether it was done. A request's Close
// is not enough: it can still go out on a connection that another left behind.
var aNewConnection = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func tryWrite(site, form, text string) error {
	req, err := http.NewRequest("POST", site+"/f/"+form, strings.NewReader(url.Values{"message": {text}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := aNewConnection.Do(req)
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
		resp, err := aNewConnection.Do(req)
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
