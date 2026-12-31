package main

import (
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The program as it is built, with HOSTED_DIR (ORG-AC29, ORG-D9). What each setting may be is
// tested in internal/config.

// hosting are the settings the service doesn't start without.
func (p *program) hosting() []string {
	return []string{"HOSTED_DIR=" + p.data(), "SMTP_HOST=127.0.0.1", "SMTP_PORT=9", "SMTP_FROM=Formward <hello@forms.example>",
		"OWN_ADDRESSES=203.0.113.7", "CONTACT_EMAIL=hello@forms.example",
		"SERVICE_NAME=Ada Example", "SERVICE_KIND=person", "SERVICE_ADDRESS=1 Sample Street, 00000 Exampletown, Nowhereland", "SERVICE_LAW=Nowhereland", "SERVICE_CURRENCY=XTS",
		"HELPER_SERVER=Sample Servers | Farland | the computer it all runs on | messages", "HELPER_EMAIL=Example Mail | Otherland | sending our emails | messages",
		"KEEP_BACKUPS_DAYS=31", "KEEP_LOGS_DAYS=15", "KEEP_VISITS_DAYS=401"}
}

func TestTheServiceDoesNotStartWithoutWhatItNeeds(t *testing.T) { // ORG-AC29, ORG-D9
	t.Parallel()
	built := forAnyFolder(t)
	for what, tc := range map[string]struct {
		last  []string
		names []string
	}{
		"with the data file of an install": {[]string{"DB_PATH=data/mine.db"}, []string{"HOSTED_DIR", "DB_PATH"}},
		"without anything it needs": {[]string{"SMTP_HOST=", "SMTP_FROM=", "SERVICE_NAME=", "SERVICE_ADDRESS=", "HELPER_SERVER=", "KEEP_LOGS_DAYS=", "OWN_ADDRESSES=", "CONTACT_EMAIL="},
			[]string{"SMTP_HOST", "SMTP_FROM", "SERVICE_NAME", "SERVICE_ADDRESS", "HELPER_SERVER", "KEEP_LOGS_DAYS", "OWN_ADDRESSES", "CONTACT_EMAIL"}},
		"with both wrong": {[]string{"DB_PATH=data/mine.db", "SERVICE_NAME="}, []string{"DB_PATH", "SERVICE_NAME"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.last = append(p.hosting(), tc.last...)
			why := reason(t, p.refuses(t))
			for _, name := range tc.names {
				if !strings.Contains(why, name) {
					t.Errorf("ORG-AC29 %s it does not name %s: %q", what, name, why)
				}
			}
		})
	}
	t.Run("beside organizations without the main database", func(t *testing.T) { // E15
		t.Parallel()
		p := newProgram(t, built)
		aFolderOfTwo(t, p.data())
		if err := os.Remove(p.data("service.db")); err != nil {
			t.Fatal(err)
		}
		p.last = p.hosting()
		p.refuses(t)
	})
}

// looksAt is what an address answers, whatever that is.
func (s *session) looksAt(t *testing.T, path string) (status int, body string) {
	t.Helper()
	resp, err := s.client.Get(s.site + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	all, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(all)
}

// rightsBelow fails when anybody but the owner may do anything with a file or folder in dir.
func rightsBelow(t *testing.T, dir string) {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n++
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("L1 %s has the rights %v, want none for others", d.Name(), info.Mode())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Errorf("there is nothing in %s", dir)
	}
}

func TestTheServiceStartsInAnEmptyFolder(t *testing.T) { // ORG-AC29, ORG-AC16, L1
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	p.last = p.hosting()
	site := p.start(t)
	v := newBrowser(t, site)
	if status, body := v.looksAt(t, "/healthz"); status != http.StatusOK || body != "ok" {
		t.Errorf("ORG-AC29 the health check says %d %q", status, body)
	}
	if a := sends(site, "/f/never", 1, url.Values{"message": {"hello"}}); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC19 a form that never was answers %d", a.status)
	}
	rightsBelow(t, p.data())
	p.stops(t, site, syscall.SIGTERM)
	saysHowToOpen := func(said string) (lines []string) {
		for _, line := range strings.Split(said, "\n") {
			if strings.Contains(line, "first plan") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	p.endsWithAllDone(t)
	if lines := saysHowToOpen(p.logged()); len(lines) != 1 || !strings.Contains(lines[0], "formward plan set") {
		t.Errorf("ORG-AC16 a start without a first plan says %q, want one line with the command that makes one", lines)
	}
	for _, not := range []string{newData, "mine.db", "data"} {
		if _, err := os.Stat(p.data(not)); err == nil {
			t.Errorf("ORG-AC29 the service made %s, which an install has", not)
		}
	}
	if _, err := os.Stat(p.data("service.db")); err != nil {
		t.Errorf("ORG-AC29 the main database is not kept: %v", err)
	}
	p.command(t, "plan", "set", "small", "name=Small", "forms=3", "users=2", "messages=70", "held-days=9", "emails=40", "agents=yes", "twenty=yes", "freebie=no", "own-name=yes")
	p.start(t) // and once more on what is there now
	if lines := saysHowToOpen(p.logged()); len(lines) != 0 {
		t.Errorf("ORG-AC16 a start with a first plan says %q", lines)
	}
}

// TestWithAnEmptySettingItIsAnInstall: a line that is left empty in a settings file.
func TestWithAnEmptySettingItIsAnInstall(t *testing.T) { // ORG-AC29
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	p.last = append(p.hosting(), "HOSTED_DIR=", "SERVICE_NAME=", "OWN_ADDRESSES=nonsense")
	site := p.start(t)
	p.holds(t, newData)
	v := signIn(t, site, "admin", "admin")
	for path, want := range map[string]int{"/admin/users": 200, "/admin/backups": 200, "/o/acme/admin": 404, "/signup": 404} {
		if status, _ := v.looksAt(t, path); status != want {
			t.Errorf("ORG-AC29 with HOSTED_DIR empty %s answers %d, want %d", path, status, want)
		}
	}
	for _, line := range strings.Split(p.logged(), "\n") {
		if low := strings.ToLower(line); strings.Contains(low, "hosted") || strings.Contains(low, "organization") {
			t.Errorf("ORG-AC29 an install says %q", line)
		}
	}
}
