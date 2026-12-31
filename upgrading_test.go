package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The upgrade guide is read by somebody who runs one container and reads one
// page (GRD-R9). These tests hold what it says to what the app does, and what it
// says to type to what works. planning/progress/phase-1/T12-docker.sh does what
// the guide says, with Docker, and finds its sections by the same words.

const guideFile = "docs/upgrading.md"

// The sections, by the words in their headings.
var (
	copyPart    = regexp.MustCompile(`(?i)\bcopy\b`)
	runPart     = regexp.MustCompile(`(?i)docker run`)
	composePart = regexp.MustCompile(`(?i)compose.*image|image.*compose`)
	sourcePart  = regexp.MustCompile(`(?i)\bsource\b`)
	backPart    = regexp.MustCompile(`(?i)\b(?:go|going) back\b`)
)

var heading = regexp.MustCompile(`^(#{1,6}) +(.+?) *$`)

// partOf returns the section whose heading matches, with the ones below it, and
// where it begins. at is -1 when there is none.
func partOf(guide string, title *regexp.Regexp) (text string, at int) {
	at, depth, end, pos, fenced := -1, 0, len(guide), 0, false
	for _, line := range strings.SplitAfter(guide, "\n") {
		fenced = fenced != strings.HasPrefix(line, "```")
		m := heading.FindStringSubmatch(strings.TrimRight(line, "\n"))
		switch {
		case fenced || m == nil:
		case at < 0 && len(m[1]) > 1 && title.MatchString(m[2]):
			at, depth = pos, len(m[1])
		case at >= 0 && len(m[1]) <= depth:
			end = pos
			return guide[at:end], at
		}
		pos += len(line)
	}
	if at < 0 {
		return "", -1
	}
	return guide[at:end], at
}

var (
	fence    = regexp.MustCompile("(?ms)^[ \t]*```([a-z]*)[^\n]*\n(.*?)^[ \t]*```")
	codeSpan = regexp.MustCompile("`([^`\n]+)`")
)

// commandsIn are the lines a text says to type, each whole: those of its shell
// blocks, and a command in the middle of a sentence.
func commandsIn(text string) (commands []string) {
	add := func(lines string) {
		lines = strings.ReplaceAll(lines, "\\\n", " ")
		for _, line := range strings.Split(lines, "\n") {
			line = strings.TrimPrefix(strings.TrimSpace(line), "$ ")
			if line == "" || line[0] == '#' {
				continue
			}
			for _, one := range regexp.MustCompile(` *(?:&&|;) +`).Split(line, -1) {
				commands = append(commands, strings.Join(strings.Fields(one), " "))
			}
		}
	}
	for _, m := range fence.FindAllStringSubmatch(text, -1) {
		if slices.Contains([]string{"bash", "sh", "shell", "console"}, m[1]) {
			add(m[2])
		}
	}
	for _, m := range codeSpan.FindAllStringSubmatch(fence.ReplaceAllString(text, ""), -1) {
		if regexp.MustCompile(`^(?:docker|git|\./\w+) `).MatchString(m[1]) {
			add(m[1])
		}
	}
	return commands
}

// proseOf is a text without its code.
func proseOf(text string) string {
	return codeSpan.ReplaceAllString(fence.ReplaceAllString(text, ""), "")
}

// takesTheNewVersion: from this command on, the old version no longer runs.
var takesTheNewVersion = regexp.MustCompile(`^(?:docker compose .*\b(?:pull|up|down)\b|docker (?:pull|rm|run|create|stop|rename|update)\b|git (?:pull|checkout|fetch)\b)`)

// guideSays fails the item unless the guide has each of these words, wherever its
// lines break.
func guideSays(t *testing.T, guide, item string, words ...string) {
	t.Helper()
	guide = strings.Join(strings.Fields(guide), " ")
	for _, word := range words {
		if !strings.Contains(guide, word) {
			t.Errorf("%s the guide does not say %q", item, word)
		}
	}
}

// paragraphsOf splits a text at its empty lines and at its list items.
func paragraphsOf(text string) []string {
	return regexp.MustCompile(`\n\s*\n|\n[-*|] `).Split(text, -1)
}

// matches fails the item unless one paragraph of the guide matches every pattern.
func matches(t *testing.T, guide, item, what string, patterns ...string) {
	t.Helper()
	for _, paragraph := range paragraphsOf(guide) {
		paragraph = strings.Join(strings.Fields(paragraph), " ")
		if !slices.ContainsFunc(patterns, func(p string) bool { return !regexp.MustCompile(p).MatchString(paragraph) }) {
			return
		}
	}
	t.Errorf("%s the guide does not say %s", item, what)
}

// subjects are the subjects of the emails the app sends now: one about a new
// message in the form Contact, and the daily summary.
func subjects(t *testing.T) (message, summary string) {
	t.Helper()
	box := postbox.Open(t)
	mailer := &mail.Mailer{Host: "127.0.0.1", Port: box.Port, From: "Formward <forms@example.com>", BaseURL: oldAddress}
	if err := mailer.SendNotification(store.Form{ID: "contact", Name: "Contact", EmailTo: "owner@example.com"},
		store.Submission{ID: "one", FormID: "contact", RawData: `{"message":"hello"}`, Data: map[string]string{"message": "hello"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	_, _, after := upgraded(t)
	_, held := serve(t, after)
	digest := &handler.Digest{Store: held, Mailer: mailer, To: "ops@example.com", BaseURL: oldAddress, Retention: 30}
	if sent, err := digest.Run(); err != nil || !sent {
		t.Fatalf("no daily summary was sent: %v", err)
	}
	var got []string
	for _, m := range box.Got() {
		got = append(got, m.Open(t).Subject)
	}
	if len(got) != 2 {
		t.Fatalf("%d emails arrived, want two: %q", len(got), got)
	}
	return got[0], got[1]
}

// downloadedAs is the name of a backup downloaded from the page, without its day.
func downloadedAs(t *testing.T) string {
	t.Helper()
	_, _, after := upgraded(t)
	r, s := serve(t, after)
	person, err := s.GetUserByUsername("jonas")
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateSession(person, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", oldAddress+"/admin/backups/export", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	name := regexp.MustCompile(`filename="?([a-z-]+-)\d{4}-\d\d-\d\d\.db`).FindStringSubmatch(w.Header().Get("Content-Disposition"))
	if w.Code != http.StatusOK || name == nil {
		t.Fatalf("the backup page answered %d with %q", w.Code, w.Header())
	}
	return name[1]
}

// quarantineButtons are the words of GRD-D8.
var quarantineButtons = []string{"Delete", "Block this sender", "Block this IP address", "Always allow this sender", "Report a mistake"}

// TestTheGuideNamesWhatAPersonNotices is GRD-R9: what looks or is called
// different after the upgrade, as the app has it today.
func TestTheGuideNamesWhatAPersonNotices(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")

	t.Run("GRD-D4 the data file keeps its name", func(t *testing.T) {
		guideSays(t, guide, "GRD-D4", oldname.DataFile)
	})
	t.Run("GRD-D5 everyone signs in once more", func(t *testing.T) {
		matches(t, guide, "GRD-D5", "that everyone signs in once more", `(?i)\bsign(?:s|ed|ing)? in (?:once more|once again|again|one more time)`)
	})
	t.Run("GRD-D6 the start of a new token, and old ones stay valid", func(t *testing.T) {
		matches(t, guide, "GRD-D6", "how a new token starts, and that the old ones keep working",
			regexp.QuoteMeta(access.APITokenPrefix), `(?i)\b(?:keeps?|still|stays?|continues?)\b`)
	})
	t.Run("GRD-D7 the subjects of both emails, for who filters on them", func(t *testing.T) {
		message, summary := subjects(t)
		message = strings.TrimSpace(strings.TrimSuffix(message, "Contact"))
		if message != "[Formward] New submission:" {
			t.Errorf("GRD-D7 the app's subject begins with %q", message)
		}
		guideSays(t, guide, "GRD-D7", message)
		// The guide has a number of its own.
		counted := regexp.MustCompile(`\d+`)
		if len(counted.FindAllString(summary, -1)) != 1 || strings.Contains(summary, " 1 ") {
			t.Fatalf("the summary's subject has no count of several: %q", summary)
		}
		count := counted.FindStringIndex(summary)
		matches(t, guide, "GRD-D7", fmt.Sprintf("the subject of the daily summary, as in %q", summary),
			regexp.QuoteMeta(summary[:count[0]])+`\d+`+regexp.QuoteMeta(summary[count[1]:]))
		matches(t, guide, "GRD-D7", "that a filter on the old subject has to be changed", `(?i)\bsubjects?\b`, `(?i)\bfilter`)
	})
	t.Run("GRD-D15 the email holds the beginning of a long message", func(t *testing.T) {
		matches(t, guide, "GRD-D15", "that the email shows the first 1,000 characters and 10 fields", `\b1,?000 characters\b`, `(?i)\b(?:10|ten) fields\b`)
	})
	t.Run("GRD-D8 the words on the quarantine's buttons", func(t *testing.T) {
		for _, word := range quarantineButtons {
			matches(t, guide, "GRD-D8", fmt.Sprintf("the button %q, in quotes or in bold", word), `["“*]`+regexp.QuoteMeta(word)+`["”*]`)
		}
	})
	t.Run("GRD-D13 a backup from the page and one by command", func(t *testing.T) {
		guideSays(t, guide, "GRD-R9", downloadedAs(t))
		guideSays(t, guide, "GRD-D13", "dsforms-backup-")
	})
	t.Run("GRD-D11 both names of the image", func(t *testing.T) {
		guideSays(t, guide, "GRD-D11", newImage, oldImage)
		matches(t, guide, "GRD-D11", "that every release has both names", `(?i)\b(?:both|either)\b`, `(?i)\b(?:release|version|image)`)
	})
	t.Run("GRD-D12 what must stay as it is", func(t *testing.T) {
		guideSays(t, guide, "GRD-R9", "dsforms_data", "DB_PATH")
		matches(t, guide, "GRD-R9", "to keep the volume, the folder and the path as they are",
			`(?i)\bvolume\b`, `(?i)\bfolder\b`, `(?i)\b(?:keep|leave|do not change|don't change)\b`)
		matches(t, guide, "GRD-D12", "that the Compose service keeps its name", `(?i)\bservice\b`, "`dsforms`")
	})
}

// TestTheQuarantineHasTheButtonsTheGuideNames is GRD-D8, for the app: the page
// has each button that the guide names, with the very same words, and none of
// the old ones.
func TestTheQuarantineHasTheButtonsTheGuideNames(t *testing.T) {
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 1)
	has := buttonsOf(heldPanel(t, must(t, admin(t, r).get("/admin/quarantine?sel=f1-1"), 200)))
	for _, word := range quarantineButtons {
		if !slices.Contains(has, word) {
			t.Errorf("GRD-D8 the quarantine has no button %q: %q", word, has)
		}
	}
	for _, word := range []string{"Confirm spam", "Block sender", "Block this IP", "Allowlist sender", "Report as a false positive"} {
		if slices.Contains(has, word) {
			t.Errorf("GRD-D8 the quarantine still has the button %q", word)
		}
	}
	named := 0
	for _, paragraph := range paragraphsOf(contentOf(t, "docs/upgrading.md")) {
		if !regexp.MustCompile(`(?i)\bbuttons?\b`).MatchString(paragraph) || !regexp.MustCompile(`(?i)\bquarantine\b`).MatchString(paragraph) {
			continue
		}
		for _, m := range regexp.MustCompile(`["“]([^"”]+)["”]`).FindAllStringSubmatch(strings.Join(strings.Fields(paragraph), " "), -1) {
			if named++; !slices.Contains(has, m[1]) {
				t.Errorf("GRD-D8 the guide names a button %q, and the page has %q", m[1], has)
			}
		}
	}
	if named < len(quarantineButtons) {
		t.Errorf("GRD-D8 the guide has %d names of buttons in quotes where it speaks of the quarantine, want at least %d", named, len(quarantineButtons))
	}
}

// TestTheGuideServesEveryInstall is GRD-AC15: whoever used the README's command,
// a Compose file with the image, or a copy of the source finds what to type, and
// makes a copy of the data before any of it.
func TestTheGuideServesEveryInstall(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")

	for _, part := range []struct {
		what     string
		title    *regexp.Regexp
		commands []string // each a pattern
	}{
		{"make a copy first, and have it outside Docker", copyPart, []string{
			`^docker exec .*\./dsforms backup create$`, `^docker cp dsforms:/data/backups/\. \./\S+$`,
			`^docker compose exec .*dsforms \./dsforms backup create$`, `^docker cp \$\(docker compose ps -q dsforms\):/data/backups/\. \./\S+$`}},
		{"one container, started with docker run", runPart, []string{
			`^docker pull ` + newImage + `(:latest)?$`, `^docker create .*--volumes-from .*` + newImage + `(:latest)?$`, `^docker start `, `^docker rm `}},
		{"Compose with the image", composePart, []string{`^docker compose pull( dsforms)?$`, `^docker compose up -d( dsforms)?$`}},
		{"Compose with the source, which every 1.3.0 is", sourcePart, []string{`^git pull\b`, `^docker compose up -d --build( dsforms)?$`}},
	} {
		text, at := partOf(guide, part.title)
		if at < 0 {
			t.Errorf("GRD-AC15 the guide has no section for: %s (a heading with %s)", part.what, part.title)
			continue
		}
		commands := commandsIn(text)
		for _, want := range part.commands {
			if !slices.ContainsFunc(commands, regexp.MustCompile(want).MatchString) {
				t.Errorf("GRD-AC15 the section for %s has no command like %s: %q", part.what, want, commands)
			}
		}
	}

	_, at := partOf(guide, copyPart)
	if at < 0 {
		return // said above
	}
	for _, command := range commandsIn(guide[:at]) {
		if takesTheNewVersion.MatchString(command) && !ownName.MatchString(command) {
			t.Errorf("GRD-R9 before the reader has a copy, the guide says to run: %s", command)
		}
	}
}

// losesData says what is wrong with a command for somebody whose data is in the
// volume dsforms_data, or in a folder beside the Compose file.
func losesData(command string) string {
	if regexp.MustCompile(`^rm (?:-f )?(?:\./)?formward\.env$`).MatchString(command) {
		return "" // the settings a step wrote, with the secret key
	}
	if command == "git stash" || command == "git stash pop" {
		return "" // it puts changes of the program's own files aside and back; the data is none of them
	}
	for pattern, why := range map[string]string{
		`^docker compose .*\bdown\b.* (-v|--volumes)\b`:                         "it deletes the volume",
		`^docker (volume (rm|remove|prune)|system prune|rm .*(-\w*v|--volume))`: "it deletes volumes",
		`^(sudo )?(rm|mv|shred|truncate) `:                                      "it takes files away",
		`^git (clean|reset|stash)\b`:                                            "it takes files away",
		`\bDB_PATH=`:                                                            "the path stays as it is",
	} {
		if regexp.MustCompile(pattern).MatchString(command) {
			return why
		}
	}
	// Where the data is differs from one reader to the next, so nobody types it:
	// the new container takes it from the old one.
	if ours := regexp.MustCompile(`^docker (?:run|create) .*ghcr\.io/`).MatchString(command); ours && !strings.Contains(command, " --volumes-from ") {
		return "it starts without the data of the container there was"
	} else if ours && regexp.MustCompile(` (?:-v|--volume|--mount)\b`).MatchString(command) {
		return "it has a place for the data typed by hand"
	}
	return ""
}

// nobodyCalled says which service or container of a command is not there. named are
// the containers the guide or an old README started.
func nobodyCalled(command string, named []string) string {
	words := strings.Fields(command)
	if len(words) < 3 || words[0] != "docker" {
		return ""
	}
	things, words := named, words[1:]
	if words[0] == "compose" {
		things, words = []string{"dsforms"}, words[1:]
	}
	if !slices.Contains([]string{"exec", "logs", "pull", "restart", "rm", "start", "stop", "up"}, words[0]) ||
		words[0] == "pull" && things[0] != "dsforms" {
		return ""
	}
	if len(words) > 1 && words[0] == "pull" && strings.Contains(command, "/") {
		return "" // an image, which has its own test
	}
	for i := 1; i < len(words); i++ {
		switch word := words[i]; {
		case slices.Contains([]string{"-e", "--env", "-t", "--time", "--timeout", "-n", "--tail"}, word):
			i++ // its value
		case strings.HasPrefix(word, "-"):
		case slices.Contains(things, word):
			return ""
		default:
			return word
		}
	}
	return ""
}

// startedAs are the names of the containers of the README of 1.1.0 and 1.3.0, and
// of the commands in a text.
func startedAs(text string) []string {
	names := []string{"dsforms"}
	for _, command := range commandsIn(text) {
		if m := regexp.MustCompile(`^docker (?:(?:run|create) .*--name[ =]|rename \S+ )(\S+)`).FindStringSubmatch(command); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

// TestWhatTheGuideSaysToType is GRD-R9: every command of the guide names what is
// there, keeps the data, and works in the version that runs at that moment.
func TestWhatTheGuideSaysToType(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	commands := commandsIn(guide)
	if len(commands) < 8 {
		t.Errorf("GRD-R9 the guide has %d commands, want those for each kind of install", len(commands))
	}
	named := startedAs(guide)

	built := forAnyFolder(t)
	for _, command := range commands {
		if why := losesData(command); why != "" {
			t.Errorf("GRD-R9 %s: %s", why, command)
		}
		if name := nobodyCalled(command, named); name != "" {
			t.Errorf("GRD-R9 there is no %q: %s", name, command)
		}
		program := regexp.MustCompile(`(?:^| )(?:\./|/app/)(\w+)((?: \S+)*)$`).FindStringSubmatch(command)
		if program == nil {
			continue
		}
		t.Run("GRD-R9 "+command, func(t *testing.T) {
			// An install of 1.1.0 or 1.3.0 has only the old command, and it works
			// after the upgrade too (GRD-R6).
			if program[1] != "dsforms" {
				t.Errorf("GRD-R9 the version before has no ./%s", program[1])
			}
			p := inTheImage(t, built)
			dataFile(t, p.data(oldData), "shop")
			// Few have set the folder for backups, so the command has it.
			p.env = nil
			if m := regexp.MustCompile(` -e BACKUP_LOCAL_DIR=/(data/\w+) `).FindStringSubmatch(command); m != nil {
				p.env = []string{"BACKUP_LOCAL_DIR=" + m[1]}
			}
			args := strings.Fields(program[2])
			out, err := p.called("dsforms").run(nil, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("GRD-R9 it does not work: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "Backup created") {
				t.Errorf("GRD-R9 it says %q, and the guide tells the reader to look for \"Backup created\"", out)
			}
			if slices.Equal(args, []string{"backup", "create"}) {
				made, err := filepath.Glob(p.data("*", "dsforms-backup-*.db"))
				if err != nil || len(made) != 1 || !slices.Equal(messagesIn(t, made[0]), []string{"from shop"}) {
					t.Errorf("GRD-R9 the copy is not in /data with every message in it: %q %v", made, err)
				}
			}
		})
	}

	for _, setting := range regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+\b`).FindAllString(guide, -1) {
		known := false
		for _, source := range []string{"internal/config/config.go", "internal/config/dbpath.go", "internal/cli/backup.go"} {
			known = known || strings.Contains(contentOf(t, source), `"`+setting+`"`)
		}
		if !known {
			t.Errorf("GRD-R9 the app reads no setting %s", setting)
		}
	}
	for _, m := range regexp.MustCompile(`/data/([\w-]+\.db)\b`).FindAllStringSubmatch(guide, -1) {
		if m[1] != oldData && m[1] != newData {
			t.Errorf("GRD-R9 no install has %s", m[0])
		}
	}
	for _, volume := range regexp.MustCompile(`\b\w+_data\b`).FindAllString(guide, -1) {
		if volume != "dsforms_data" {
			t.Errorf("GRD-D12 no install has the volume %s", volume)
		}
	}
}

// published are the versions that had an image under the old name before the
// rename, as ghcr.io listed them on 2026-12-22. 1.0.2, 1.0.3 and 1.1.1 to 1.3.0
// have a tag in git, and never had an image.
var published = []string{"0.1", "0.1.1", "0.5", "0.5.1", "0.5.2", "1.0", "1.0.0", "1.0.1", "1.1", "1.1.0"}

// released are the versions of the change log, newest first.
func released(changelog string) (versions []string) {
	for _, m := range regexp.MustCompile(`(?m)^## \[(\d+\.\d+\.\d+)\]`).FindAllStringSubmatch(changelog, -1) {
		versions = append(versions, m[1])
	}
	return versions
}

var (
	imageName   = regexp.MustCompile(`ghcr\.io/[\w./-]*[\w-](?::(\w(?:[\w.-]*\w)?))?`)
	versionName = regexp.MustCompile(`(^|[^\w.])v?(\d+\.\d+(?:\.\d+)?)($|[^\w.]|\.(?:\D|$))`)
)

// notThere are the images and versions a text names that nobody can get.
func notThere(text string, versions []string) (missing []string) {
	since := versions[:max(0, slices.Index(versions, "1.3.0"))] // each has both names
	has := func(versions []string, name string) bool {
		return slices.ContainsFunc(versions, func(v string) bool { return v == name || strings.HasPrefix(v, name+".") })
	}
	for _, m := range imageName.FindAllStringSubmatch(text, -1) {
		name, tag := strings.TrimSuffix(m[0], ":"+m[1]), m[1]
		if name != newImage && name != oldImage || tag != "" && tag != "latest" && !has(since, tag) &&
			(name == newImage || !slices.Contains(published, tag)) {
			missing = append(missing, m[0])
		}
	}
	for _, m := range versionName.FindAllStringSubmatch(imageName.ReplaceAllString(text, ""), -1) {
		if !has(versions, m[2]) {
			missing = append(missing, m[2])
		}
	}
	return missing
}

// TestEveryImageAndVersionTheGuidesNameExists is GRD-R9. An image is copied and
// pulled from any page; other software's versions are only on the other pages.
func TestEveryImageAndVersionTheGuidesNameExists(t *testing.T) {
	t.Parallel()
	versions := released(contentOf(t, "CHANGELOG.md"))
	if !slices.Contains(versions, "1.3.0") {
		t.Fatalf("the change log has the versions %q", versions)
	}
	guide := contentOf(t, "docs/upgrading.md")
	for _, missing := range notThere(guide, versions) {
		t.Errorf("GRD-R9 docs/upgrading.md names %s, which does not exist", missing)
	}
	if !strings.Contains(guide, "1.1.0") || !strings.Contains(guide, "1.3.0") {
		t.Error("GRD-AC15 the guide does not say it is for 1.1.0 and 1.3.0")
	}
	for _, page := range docPages {
		images := strings.Join(imageName.FindAllString(contentOf(t, page), -1), "\n")
		for _, missing := range notThere(images, versions) {
			t.Errorf("GRD-R9 %s names the image %s, which does not exist", page, missing)
		}
	}
}

// TestTheGuideWarnsWhereDataWouldBeLost is GRD-R9: each sentence that keeps a
// reader from losing messages, or from an upgrade that does nothing.
func TestTheGuideWarnsWhereDataWouldBeLost(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	part := func(title *regexp.Regexp) string {
		text, _ := partOf(guide, title)
		return text
	}
	back := part(backPart)
	composeBack, _ := partOf(back, composePart)
	oneBack, _ := partOf(back, containerPart)
	_, at := partOf(guide, copyPart)
	before := guide[:max(at, 0)]

	for _, says := range []struct {
		name, text, what string
		patterns         []string
	}{
		{"the copy that worked", part(copyPart), `that it answers "Backup created"`, []string{`Backup created`}},
		{"no copy, no upgrade", part(copyPart), "to stop when that does not come", []string{`(?i)\b(?:stop|do not go on|don't go on|go no further)\b`, `(?i)\b(?:if|until|unless|when|without)\b`}},
		{"the copy is outside", part(copyPart), "that the copy has to be outside Docker", []string{`(?i)\boutside\b`, `(?i)\bdocker\b|\bcontainer\b`}},
		{"another name", before, "to give a container with another name the name dsforms, and that an error there changes nothing", []string{"`docker rename [a-z]\\w* dsforms`", `(?i)\berrors?\b`, `(?i)\bnothing (?:has |was |is )?changed?\b`}},
		{"one line at a time", before, "to type one line at a time, and after an error to stop, put it right, and type the line again", []string{`(?i)\bagain\b`, `(?i)\bone line at a time\b|\bone by one\b`, `(?i)\berrors?\b`, `(?i)\bstop\b`}},
		{"the very file", part(copyPart), "that the folder has the file that the answer named", []string{`Backup created`, "`(?:\\./)?formward-copy/?`", `(?i)\bnam(?:ed|es)\b|\bsame\b`, `(?i)\bfile\b`}},
		{"which way back", oneBack, "to look for dsforms-old before going back", []string{"`docker ps -a`", "`dsforms-old`"}},
		{"Compose's name", guide, "that dsforms is the name in a Compose file, and nothing has to change", []string{`\bCompose\b`, "`dsforms`", `(?i)\bfile\b`, `(?i)\b(?:nothing|no need|leave|do not change|don't change)\b`}},
		{"a pinned image", part(composePart), "to set an image line that ends in a number to :latest", []string{`:latest\b`, `(?i)\b(?:number|version)\b`, `(?i)\b(?:image|line)\b`}},
		{"a pinned image after going back", composeBack, "to set the line to :latest again to come back", []string{`:latest\b`, `(?i)\bagain\b`}},
		{"without Docker, the program", guide, "that the build writes formward, and the old file stays", []string{`(?i)\bwithout docker\b`, "(?i)\\bbuil[dt]\\b[^.]*`(?:\\./)?formward`", "`(?:\\./)?dsforms`"}},
		{"without Docker, what starts it", guide, "that a service or a scheduled line has to name the new file", []string{`(?i)\bservice\b`, `(?i)\bschedul`, "`(?:\\./)?formward`"}},
		// 1.29.2, its last version, stops the app and then fails when a new Docker has
		// to make the container anew (tried on Docker 29).
		{"the old docker-compose", guide, "that the old docker-compose needs a `docker-compose down` before each up", []string{"`docker-compose down`", `(?i)\bbefore\b|\bfirst\b`}},
		{"the same folder", guide, "to stay in the same folder, since Compose names its storage after it", []string{`\bCompose\b`, `(?i)\bsame folder\b`, `(?i)\bnames?\b`}},
		{"the oldest image", back, "which versions have an image, and that an older one goes back to the oldest", []string{`(?i)\boldest\b|\bolder\b`, `\b0\.1\.1\b`, `\b0\.5\.2\b`, `\b1\.0\.1\b`}},
	} {
		t.Run("GRD-R9 "+says.name, func(t *testing.T) { matches(t, says.text, "GRD-R9", says.what, says.patterns...) })
	}

	copying := part(copyPart)
	if m := regexp.MustCompile(`(?i)\b(?:to also have|optional(?:ly)?|if you (?:want|like))\b`).FindString(proseOf(copying)); m != "" {
		t.Errorf("GRD-R9 the copy outside Docker is a step, and the guide says %q", m)
	}
	names := strings.Index(guide, "docker ps")
	first := regexp.MustCompile("(?m)^docker .*\\bdsforms\\b").FindStringIndex(guide)
	if names < 0 || first != nil && first[0] < names {
		t.Error("GRD-R9 the guide does not ask for the container's name (docker ps) before the first line that has it")
	}
	commands := commandsIn(copying)
	for _, kind := range [][2]string{{"docker exec ", "docker cp dsforms:"}, {"docker compose exec ", "docker cp $(docker compose "}} {
		made := slices.IndexFunc(commands, func(c string) bool { return strings.HasPrefix(c, kind[0]) })
		out := slices.IndexFunc(commands, func(c string) bool { return strings.HasPrefix(c, kind[1]) })
		if out < made {
			t.Errorf("GRD-R9 with %q the copy is taken out before it is made", kind[0])
		}
	}
	// Nobody edits a line, and nobody has to know how the container was started.
	if m := regexp.MustCompile("(?i)\\bin place of `dsforms`|\\binstead of `dsforms`").FindString(guide); m != "" {
		t.Errorf("GRD-R9 the guide still says to put another name %s", m)
	}
	if strings.Contains(oneBack, "--rm") {
		t.Error("GRD-R9 to go back, the reader has to know about --rm")
	}
	if m := regexp.MustCompile("(?i)`docker-compose`[^.]*\\bworks? the same\\b").FindString(strings.Join(strings.Fields(guide), " ")); m != "" {
		t.Errorf("GRD-R9 it does not: %s", m)
	}
	// The line to put in the file can be copied.
	if !regexp.MustCompile("(?ms)^```yaml\n +image: ghcr\\.io/barancezayirli/(?:formward|dsforms):latest\n```").MatchString(part(composePart)) {
		t.Error("GRD-R9 the section for Compose with the image does not show the image line with :latest")
	}
}

// TestTheReleaseChecksWhatEveryoneCanPull is GRD-AC13: a new package starts
// private, so both names are looked at the way a stranger does.
func TestTheReleaseChecksWhatEveryoneCanPull(t *testing.T) {
	t.Parallel()
	text := contentOf(t, ".claude/skills/release/SKILL.md")
	public := regexp.MustCompile(`(?i)\bpublic\b`).FindStringIndex(text)
	out := regexp.MustCompile(`docker logout ghcr\.io|DOCKER_CONFIG=`).FindStringIndex(text)
	looked := strings.Index(text, "imagetools inspect")
	if public == nil || out == nil || looked < 0 {
		t.Fatalf("GRD-AC13 the release skill does not say to make the package public (%v), to look signed out (%v), and at both names (%d)", public, out, looked)
	}
	if public[0] > looked || out[0] > looked {
		t.Error("GRD-AC13 the release skill looks at the images before the package is public and nobody is signed in")
	}
	guideSays(t, text, "GRD-AC13", newImage+":<version>", oldImage+":<version>")
}

// TestTheGuideSaysHowToGoBack is GRD-R9: to the version there was, on the same
// data. 1.3.0 never had an image, so its owners go back in the source.
func TestTheGuideSaysHowToGoBack(t *testing.T) {
	t.Parallel()
	text, at := partOf(contentOf(t, "docs/upgrading.md"), backPart)
	if at < 0 {
		t.Fatalf("GRD-R9 the guide has no section with a heading like %s", backPart)
	}
	commands := commandsIn(text)
	for _, want := range []string{
		`^docker start `,
		`^docker create .*--volumes-from .*` + oldImage + `:1\.1\.0$`,
		`^docker compose up -d( dsforms)?$`,
		`^git checkout v1\.3\.0$`,
		`^docker compose up -d --build( dsforms)?$`,
	} {
		if !slices.ContainsFunc(commands, regexp.MustCompile(want).MatchString) {
			t.Errorf("GRD-R9 to go back there is no command like %s: %q", want, commands)
		}
	}
	guideSays(t, text, "GRD-R9", oldImage+":1.1.0")
	matches(t, text, "GRD-R9", "that messages received since are kept", `(?i)\bmessages?\b`, `(?i)\b(?:since|meanwhile|after the upgrade)\b`)
}

// TestTheGuideSaysHowToGoBackWithAChangedComposeFile: git doesn't leave a version while a file that differs there is changed, a
// port for example. The change is put aside and back, as at the update.
func TestTheGuideSaysHowToGoBackWithAChangedComposeFile(t *testing.T) { // GRD-R9
	t.Parallel()
	back, _ := partOf(contentOf(t, "docs/upgrading.md"), backPart)
	text, at := partOf(back, sourcePart)
	if at < 0 {
		t.Fatal("GRD-R9 the way back has no part for the source")
	}
	matches(t, text, "GRD-R9", "in one paragraph how to go back with a docker-compose.yml that was changed",
		"`docker-compose\\.yml`", "(?i)\\bchange", "`git stash`.*`git checkout v1\\.3\\.0`.*`git stash pop`")
}

// TestTheGuideSaysWhereThePostalAddressStands: whoever types it learns that somebody who signs up reads it too.
func TestTheGuideSaysWhereThePostalAddressStands(t *testing.T) { // E21, LCH-R3
	t.Parallel()
	matches(t, contentOf(t, "docs/upgrading.md"), "E21", "that the postal address stands in the emails to the list and in the one that confirms a sign-up",
		`(?i)\bpostal address\b`, `(?i)\beach email that you write to the list\b|\bevery email to (?:a|the) (?:wait)?list\b`, `(?i)\bconfirms? (?:a|the|their) sign-up\b`)
}

// promises are the words of a text that promise what nobody has decided: an end
// of the old name (GRD-D11), a hosted service, its price or its limits.
func promises(text string) []string {
	prose := strings.ReplaceAll(strings.Join(strings.Fields(proseOf(text)), " "), "elf-hosted", "")
	return regexp.MustCompile(`(?i)\b20[2-9]\d\b|\buntil (?:version|v?\d|the end|next|january|february|march|april|may|june|july|august|september|october|november|december)\b`+
		`|\bdeprecat\w*|\bfor now\b|\b(?:will|to) (?:stop|end|disappear|be (?:removed|retired|dropped))\b|\bno longer (?:be )?(?:published|updated)\b`+
		`|\bhosted\b|\bcloud\b|\bpric(?:e|es|ing)\b|\bsubscriptions?\b|\bper month\b|\bbilling\b|\bfree (?:tier|plan)\b|\bpaid\b|\bunlimited\b|\b(?:no|without) limits?\b|[$€]\d`).
		FindAllString(prose, -1)
}

// TestTheGuidePromisesNothingUndecided is GRD-D11.
func TestTheGuidePromisesNothingUndecided(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	if len(strings.Fields(guide)) < 100 {
		t.Error("GRD-D11 there is no guide yet, so this has nothing to read")
	}
	for _, found := range promises(guide) {
		t.Errorf("GRD-D11 the guide says %q", found)
	}
	for _, found := range promises(contentOf(t, publishing)) {
		t.Errorf("GRD-D11 the release settings say %q", found)
	}
}

// TestTheChecksOfTheGuideSeeAMistake gives each rule above a mistake it must
// see and a line it must leave alone.
func TestTheChecksOfTheGuideSeeAMistake(t *testing.T) {
	t.Parallel()
	for command, bad := range map[string]bool{
		"docker compose down -v":                     true,
		"docker compose down --volumes":              true,
		"docker compose down":                        false,
		"docker volume rm dsforms_data":              true,
		"docker rm -fv dsforms":                      true,
		"docker rm dsforms":                          false,
		"docker rm -f dsforms":                       false,
		"rm -rf data":                                true,
		"docker run -d -e DB_PATH=/data/formward.db": true,
		"docker run -d --name formward -v formward_data:/data " + newImage:            true,
		"docker run -d --name formward -v dsforms_data:/data " + newImage:             true,
		"docker create --name formward --volumes-from dsforms -v a:/data " + newImage: true,
		"docker create --name formward --volumes-from dsforms " + newImage:            false,
		"rm formward.env":      false,
		"rm -f formward.env":   false,
		"rm formward.env data": true,
		"rm dsforms.db":        true,
		"git stash":            false,
		"git stash pop":        false,
		"git stash -u":         true,
		"git stash drop":       true,
		"git clean -fdx":       true,
	} {
		if why := losesData(command); (why != "") != bad {
			t.Errorf("%s: %q", command, why)
		}
	}
	for command, want := range map[string]string{
		"docker compose exec formward ./dsforms backup create":                    "formward",
		"docker compose exec dsforms ./dsforms backup create":                     "",
		"docker compose up -d --build formward":                                   "formward",
		"docker compose up -d --build":                                            "",
		"docker compose pull":                                                     "",
		"docker exec -e BACKUP_LOCAL_DIR=/data/backups dsforms ./dsforms backup":  "",
		"docker exec -e BACKUP_LOCAL_DIR=/data/backups dsform ./dsforms backup x": "dsform",
		"docker stop -t 5 formward":                                               "",
		"docker stop web":                                                         "web",
		"docker pull " + newImage:                                                 "",
	} {
		if got := nobodyCalled(command, []string{"dsforms", "formward"}); got != want {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
	versions := []string{"2.1.0", "2.0.0", "1.3.0", "1.1.0"}
	for text, want := range map[string][]string{
		"`" + oldImage + ":1.1.0` and " + oldImage + ":latest, " + newImage + ":2.0": nil,
		oldImage + ":2.0.0, " + newImage + ", 1.3.0, v1.1.0 and 127.0.0.1:8080.":     nil,
		oldImage + ":1.3.0":                    {oldImage + ":1.3.0"},
		newImage + ":1.1.0":                    {newImage + ":1.1.0"},
		newImage + ":3.0":                      {newImage + ":3.0"},
		"ghcr.io/barancezayirli/forward":       {"ghcr.io/barancezayirli/forward"},
		"docker.io, then 1.2.3 and v9.0, 2.1.": {"1.2.3", "9.0"},
	} {
		if got := notThere(text, versions); !slices.Equal(got, want) {
			t.Errorf("%q: missing %q, want %q", text, got, want)
		}
	}
	for text, want := range map[string]int{
		"The old name ends in 2027.":                            1,
		"Both are published until version 3.":                   1,
		"The old name is deprecated":                            1,
		"The hosted version has a price":                        2,
		"A self-hosted app. `formward-backup-2026-12-22.db`":    0,
		"Every release has both names. Change it when you like": 0,
	} {
		if got := promises(text); len(got) != want {
			t.Errorf("%q: %q, want %d", text, got, want)
		}
	}
	guide := "# A\n\n## Make a copy\n\n```bash\n# no\ndocker exec a \\\n  b && docker stop a\n```\n\n### More copy\n\nx `docker rm a`\n\n## Next\n\n```yaml\na: b\n```\n"
	text, at := partOf(guide, copyPart)
	if got, want := commandsIn(text), []string{"docker exec a b", "docker stop a", "docker rm a"}; at != 5 || !slices.Equal(got, want) {
		t.Errorf("the section at %d has the commands %q, want %q", at, got, want)
	}
	if !strings.Contains(text, "More copy") || strings.Contains(text, "Next") {
		t.Errorf("the section is %q", text)
	}
	if kept := oldname.Unkept("docs/upgrading.md", "DSForms is easy"); len(kept) == 0 {
		t.Error("GRD-R2 the kept list keeps any mention of the old name in the guide; it names what stays, one by one")
	}
}
