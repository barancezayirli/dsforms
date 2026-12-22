package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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
