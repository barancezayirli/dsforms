package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestThePlansOfTheServiceInTheProgram: the program as it is built knows the commands for
// plans where HOSTED_DIR is set, and an install has neither the words nor a main database.
// What each command does is tested in internal/cli.
func TestThePlansOfTheServiceInTheProgram(t *testing.T) { // ORG-AC16, ORG-AC29
	t.Parallel()
	built := forAnyFolder(t)
	set := []string{"plan", "set", "small", "name=Small", "forms=3", "users=2", "messages=70", "held-days=9", "notices=yes", "waitlist-mail=no", "agents=yes"}

	t.Run("on the hosted service", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		p.last = []string{"HOSTED_DIR=" + p.data()}
		// Before anything is there: none of them makes an install's file.
		for _, args := range [][]string{{"user", "list"}, {"user", "add", "eve", passphrase}, {"token", "list", "admin"}, {"backup", "create"}} {
			if said := p.refuses(t, args...); !strings.Contains(said, "hosted service") {
				t.Errorf("ORG-AC29 on the hosted service %q says %q", args, said)
			}
		}
		p.command(t, set...)
		said, err := p.run(nil, "plan", "list").CombinedOutput()
		if err != nil || !strings.Contains(string(said), "small") {
			t.Errorf("ORG-AC16 the plans are %q, %v", said, err)
		}
		p.holds(t, "service.db")
		// L1: only the account that runs the service reads it.
		if info, err := os.Stat(p.data("service.db")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("L1 the main database has the rights %v, %v; want -rw-------", info.Mode().Perm(), err)
		}
	})
	t.Run("on an install", func(t *testing.T) {
		t.Parallel()
		p := newProgram(t, built)
		dataFile(t, p.data(newData), "shop")
		for _, args := range [][]string{set, {"plan", "list"}, {"org", "list"}, {"--help"}} {
			said := p.refuses(t, args...)
			_, help, _ := strings.Cut(said, "\n")
			if low := strings.ToLower(help); !strings.HasPrefix(said, "Formward: unknown command") || strings.Contains(low, "plan") || strings.Contains(low, "org") {
				t.Errorf("ORG-AC29 %q is told %q", args, said)
			}
		}
		p.start(t)
		p.holds(t, newData)
		if _, err := os.Stat(filepath.Join(p.dir, "service.db")); err == nil {
			t.Error("ORG-AC29 an install has a main database")
		}
	})
}
