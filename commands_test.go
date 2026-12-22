package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// What an existing install runs, in a schedule or by hand, still works under the
// old command name (GRD-R6). What each command says is tested in internal/cli.
// What needs Docker itself is in planning/progress/phase-1/T6-docker.sh.

// dockerLines are the lines of the Dockerfile's last stage, which is the image.
func dockerLines(t *testing.T) []string {
	t.Helper()
	joined := strings.ReplaceAll(contentOf(t, "Dockerfile"), "\\\n", " ")
	last := strings.LastIndex(joined, "\nFROM ")
	if last < 0 {
		t.Fatal("the Dockerfile has no second stage")
	}
	return strings.Split(joined[last+1:], "\n")
}

// oneLine returns what the pattern's group matches, on the one line it matches.
func oneLine(t *testing.T, lines []string, pattern string) string {
	t.Helper()
	var found []string
	for _, line := range lines {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(line); m != nil {
			found = append(found, m[1])
		}
	}
	if len(found) != 1 {
		t.Fatalf("the image has %d lines like %s, want one: %q", len(found), pattern, found)
	}
	return found[0]
}

// inTheImage lays the folder of the image out the way the Dockerfile does: the
// program under the name it is copied to, and the link the Dockerfile makes, by
// the Dockerfile's own command.
func inTheImage(t *testing.T, built string) *program {
	t.Helper()
	lines := dockerLines(t)
	if folder := oneLine(t, lines, `^WORKDIR (\S+)$`); folder != "/app" {
		t.Fatalf("GRD-R6 the image's folder is %s, want /app: commands are run from there", folder)
	}
	p := newProgram(t, built)
	copied := oneLine(t, lines, `^COPY --from=builder /app/(\S+) \S+$`)
	if copied != "formward" {
		t.Errorf("GRD-R6 the program in the image is called %s", copied)
	}
	if err := os.Rename(p.path, filepath.Join(p.dir, copied)); err != nil {
		t.Fatal(err)
	}
	link := strings.ReplaceAll(oneLine(t, lines, `^RUN (ln .*)$`), "/app", p.dir)
	cmd := exec.Command("sh", "-c", link)
	cmd.Dir = p.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", link, err, out)
	}
	return p
}

// called returns the program as it is run under a name, from its own folder.
func (p *program) called(name string) *program {
	q := *p
	q.path = "./" + name
	return &q
}

// TestTheOldCommandNameInTheImage is GRD-R6 and GRD-AC11: a container's own start
// command, and the lines of the 1.3.0 guide from the word after the service on.
func TestTheOldCommandNameInTheImage(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)

	t.Run("GRD-R6 the image starts the program and leaves its command free", func(t *testing.T) {
		t.Parallel()
		p := inTheImage(t, built)
		lines := dockerLines(t)
		for _, line := range lines {
			// With one, a container whose command is the old name would hand that
			// name to the program as a word it does not know.
			if strings.HasPrefix(line, "ENTRYPOINT") {
				t.Errorf("the image has %s", line)
			}
		}
		if start := oneLine(t, lines, `^CMD (.*)$`); start != `["./formward"]` {
			t.Errorf("the image starts with %s", start)
		}
		p.called("formward").start(t)
	})

	for _, name := range []string{"dsforms", "formward"} {
		t.Run("GRD-R6 a container whose start command is ./"+name, func(t *testing.T) {
			t.Parallel()
			p := inTheImage(t, built)
			dataFile(t, p.data(oldData), "shop")
			signIn(t, p.called(name).start(t), "shop", passphrase).shows(t, "shop", "from shop")
		})

		t.Run("GRD-R6 a wrong word after ./"+name, func(t *testing.T) {
			t.Parallel()
			p := inTheImage(t, built)
			dataFile(t, p.data(oldData), "shop")
			for _, args := range [][]string{{"backupp", "create"}, {"serve"}, {"--help"}, {name}, {""}, {"user"}, {"user", "lst"}, {"backup", "creat"}} {
				// The folder's other files are the same after it; opening the data
				// file may leave nothing behind either.
				if said := p.called(name).refuses(t, args...); strings.TrimSpace(said) == "" {
					t.Errorf("%q fails and does not say why", args)
				}
			}
		})
	}

	t.Run("GRD-R6 GRD-AC11 the commands of the 1.3.0 guide, word for word", func(t *testing.T) {
		t.Parallel()
		p := inTheImage(t, built)
		dataFile(t, p.data(oldData), "shop")
		// run is what `docker compose exec dsforms` hands the line to, with the
		// settings of the container and no secret key.
		run := func(line string) string {
			t.Helper()
			cmd := p.run(nil)
			cmd = &exec.Cmd{Path: "/bin/sh", Args: []string{"sh", "-c", line}, Dir: cmd.Dir, Env: cmd.Env}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v\n%s", line, err, out)
			}
			return string(out)
		}
		run(`./dsforms user add alice secretpassword`)
		if list := run(`./dsforms user list`); !strings.Contains(list, "alice ") || !strings.Contains(list, "shop ") {
			t.Errorf("the list is:\n%s", list)
		}
		run(`./dsforms user set-password admin a-new-passphrase`)
		run(`./dsforms user delete alice`)
		run(`./dsforms token create admin "laptop" read,write`)
		run(`./dsforms token create admin "ci" read 90`)
		if list := run(`./dsforms token list admin`); !strings.Contains(list, " laptop ") || !strings.Contains(list, " ci ") {
			t.Errorf("the list is:\n%s", list)
		}

		run(`./dsforms backup create`)
		made := p.theBackup(t)
		if !regexp.MustCompile(`^dsforms-backup-\d{4}-\d\d-\d\d-\d{6}\.db$`).MatchString(filepath.Base(made)) {
			t.Errorf("GRD-D13 the backup is called %s", filepath.Base(made))
		}
		if got := messagesIn(t, made); !slices.Equal(got, []string{"from shop"}) {
			t.Errorf("GRD-AC11 the backup holds %q", got)
		}
		signIn(t, p.called("dsforms").start(t), "admin", "a-new-passphrase")
		p.holds(t, oldData)
	})
}

// TestABackupByCommandWhileVisitorsWrite is GRD-AC11: every message stored before
// the backup began is in it, and it opens.
func TestABackupByCommandWhileVisitorsWrite(t *testing.T) {
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	dataFile(t, p.data(oldData), "shop")
	site := p.start(t)

	// Every visitor writes one message after another until the backup is made. It
	// begins when each has been told that some of theirs are stored.
	const visitors, first = 4, 5
	stop, ended := make(chan struct{}), make(chan error, visitors)
	begun := make(chan struct{}, visitors)
	for v := range visitors {
		go func() {
			for n := 0; ; n++ {
				if err := tryWrite(site, "shop", fmt.Sprintf("visitor %d message %d", v, n)); err != nil {
					ended <- err
					return
				}
				if n == first-1 {
					begun <- struct{}{}
				}
				select {
				case <-stop:
					ended <- nil
					return
				default:
				}
			}
		}()
	}
	for range visitors {
		select {
		case <-begun:
		case err := <-ended:
			t.Fatal(err)
		}
	}
	// Again until a message came while it was made, which is what is tested.
	var before, after int
	var out []byte
	var err error
	for deadline := time.Now().Add(time.Minute); after == before && err == nil && time.Now().Before(deadline); {
		if err := os.RemoveAll(filepath.Join(p.dir, "backups")); err != nil {
			t.Fatal(err)
		}
		before = len(messagesIn(t, p.data(oldData)))
		out, err = p.run(nil, "backup", "create").CombinedOutput()
		after = len(messagesIn(t, p.data(oldData)))
	}
	close(stop)
	for range visitors {
		if err := <-ended; err != nil {
			t.Errorf("GRD-AC11 a visitor's message was not stored while the backup was made: %v", err)
		}
	}
	if err != nil {
		t.Fatalf("GRD-AC11 the backup failed: %v\n%s", err, out)
	}
	got := messagesIn(t, p.theBackup(t))
	if len(got) < before {
		t.Errorf("GRD-AC11 the backup holds %d messages, and %d were stored before it began", len(got), before)
	}
	if after == before {
		t.Errorf("for a minute no message came while a backup was made; %d are stored", after)
	}

	want := []string{"from shop"}
	for v := range visitors {
		for n := range first {
			want = append(want, fmt.Sprintf("visitor %d message %d", v, n))
		}
	}
	for _, text := range want {
		if !slices.Contains(got, text) {
			t.Errorf("GRD-AC11 the backup lacks %q", text)
		}
	}
}

// TestTheComposeFilesKeepTheirNames is GRD-D12: a service or a volume by another
// name leaves scheduled commands without a container, or an owner without data.
// What they were is in the files of 1.3.0.
func TestTheComposeFilesKeepTheirNames(t *testing.T) {
	t.Parallel()
	entry := regexp.MustCompile(`^  ([\w.-]+):\s*$`)
	for file, want := range map[string][]string{
		"docker-compose.yml":     {"services", "dsforms"},
		"docker-compose.dev.yml": {"services", "dsforms", "mailpit"},
	} {
		text := contentOf(t, file)
		var names []string // each top-level word, and what is right below it
		for _, line := range strings.Split(text, "\n") {
			if m := regexp.MustCompile(`^([\w.-]+):`).FindStringSubmatch(line); m != nil {
				names = append(names, m[1])
			} else if m := entry.FindStringSubmatch(line); m != nil {
				names = append(names, m[1])
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("GRD-D12 %s has %q, want %q", file, names, want)
		}
		for _, word := range []string{"container_name", "command:", "entrypoint:", "working_dir"} {
			if strings.Contains(text, word) {
				t.Errorf("GRD-D12 %s sets %s, and 1.3.0 did not", file, word)
			}
		}
		if strings.Contains(text, "DB_PATH") {
			t.Errorf("GRD-R5 %s sets the path, so an install that has the other file would start empty", file)
		}
	}
	if !strings.Contains(contentOf(t, "docker-compose.yml"), "\n    volumes:\n      - ./data:/data\n") {
		t.Error("GRD-D12 docker-compose.yml keeps its data somewhere else than ./data")
	}
	if strings.Contains(contentOf(t, "Dockerfile"), "DB_PATH") {
		t.Error("GRD-R5 the image sets the path, so an install that has the other file would start empty")
	}
}
