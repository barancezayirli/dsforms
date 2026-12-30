package config

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// Who runs the hosted service, who helps, and how long things are kept (T63 of phase 6): what the legal pages are filled in
// with. What is expected comes from LCH-R3, LCH-R4, LCH-AC4 and E4. None of these tests is parallel: they set the
// environment. The names and places in them are made up.

// noLonger are the settings that the pages of our own took the place of.
var noLonger = []string{"TERMS_URL", "PRIVACY_URL", "TERMS_VERSION"}

func TestWhoRunsTheServiceIsAsItIsSet(t *testing.T) { // LCH-R4, LCH-AC4, E4
	cfg, _, refused := hostedWith(t, map[string]string{
		"HELPER_OTHERS": "Made-up Payments | Thirdland | taking payments, and tax | no messages; Sample Backups|Fourthland|a second place for our copies|messages",
	})
	if refused != "" {
		t.Fatalf("LCH-AC4 with all that is needed it does not start: %s", refused)
	}
	want := Hosted{Dir: cfg.Hosted.Dir, Own: cfg.Hosted.Own, Contact: "hello@forms.example",
		Name: "Ada Example", Kind: "person", Address: "1 Sample Street, 00000 Exampletown, Nowhereland", Law: "Nowhereland", Currency: "XTS",
		Helpers: []Helper{
			{"Sample Servers", "Farland", "the computer it all runs on", true},
			{"Example Mail", "Otherland", "sending our emails", true},
			{"Made-up Payments", "Thirdland", "taking payments, and tax", false},
			{"Sample Backups", "Fourthland", "a second place for our copies", true},
		},
		KeepBackups: 30, KeepLogs: 14, KeepVisits: 400}
	if !reflect.DeepEqual(cfg.Hosted, want) {
		t.Errorf("LCH-AC4 it has\n%+v\nwant\n%+v", cfg.Hosted, want)
	}

	// The person founds a company, which moves.
	cfg, _, refused = hostedWith(t, map[string]string{"SERVICE_NAME": " Example & Söhne <GmbH> ", "SERVICE_KIND": "company", "SERVICE_ADDRESS": "Box 7, 99999 Sampleville, Farland",
		"SERVICE_LAW": "Farland", "SERVICE_CURRENCY": "XXX", "CONTACT_EMAIL": "office@example.org", "KEEP_BACKUPS_DAYS": "7", "KEEP_LOGS_DAYS": "3650", "KEEP_VISITS_DAYS": "2"})
	h := cfg.Hosted
	if refused != "" || h.Name != "Example & Söhne <GmbH>" || h.Kind != "company" || h.Address != "Box 7, 99999 Sampleville, Farland" || h.Law != "Farland" || h.Currency != "XXX" ||
		h.Contact != "office@example.org" || h.KeepBackups != 7 || h.KeepLogs != 3650 || h.KeepVisits != 2 || len(h.Helpers) != 2 {
		t.Errorf("LCH-AC4 of the company it has %+v, %q", h, refused)
	}
}

// theirNames are the settings of the legal pages that hold a text somebody typed.
var theirNames = []string{"SERVICE_NAME", "SERVICE_KIND", "SERVICE_ADDRESS", "SERVICE_LAW", "SERVICE_CURRENCY", "HELPER_SERVER", "HELPER_EMAIL"}

// refusesOnly fails unless the service doesn't start with this, names the setting and names no other.
func refusesOnly(t *testing.T, name, value string) {
	t.Helper()
	_, _, refused := hostedWith(t, map[string]string{name: value})
	if refused == "" {
		t.Errorf("LCH-AC4 with %s=%q it starts", name, value)
		return
	}
	for other := range ofTheService {
		if other != "HOSTED_DIR" && strings.Contains(refused, other) != (other == name) {
			t.Errorf("LCH-AC4 with %s=%q it says %q, and is to name that one alone", name, value, refused)
		}
	}
	// What a sign that ends a line or turns it does to a terminal is nothing for whoever reads why.
	if strings.ContainsAny(refused, "\u202e\u2066\u2028\r\u009b") || strings.Count(refused, "\n") != 1 {
		t.Errorf("LCH-AC4 with %s=%q the reason repeats the sign: %q", name, value, refused)
	}
}

// nothingSeen are values that somebody sees nothing of: signs without a width, a filler, what says how bytes are ordered and
// where a word may be parted.
var nothingSeen = []string{"\u200b", "\u3164", "\u2060", "\ufeff", "\u00ad", " \u200b\u00a0\u2060 "}

func TestAMissingOrBlankSettingOfThePagesIsNamed(t *testing.T) { // LCH-AC4, E4
	for _, name := range append([]string{"KEEP_BACKUPS_DAYS", "KEEP_LOGS_DAYS", "KEEP_VISITS_DAYS"}, theirNames...) {
		for _, value := range append([]string{"", " ", "\t\u00a0"}, nothingSeen...) {
			refusesOnly(t, name, value)
		}
	}
}

// TestASettingOfThePagesIsOneLineThatNothingTurns: it stands in a page, in an email and in its plain text.
func TestASettingOfThePagesIsOneLineThatNothingTurns(t *testing.T) { // LCH-AC4, E4
	for _, name := range append([]string{"HELPER_OTHERS"}, theirNames...) {
		right := needed()[name]
		if name == "HELPER_OTHERS" {
			right = "Made-up Payments | Thirdland | taking payments | no messages"
		}
		at := len(right) / 2
		for _, sign := range []string{"\n", "\r\n", "\u2028", "\u0085", "\x1b[31m", "\u202e", "\u2066", "\u200f"} {
			refusesOnly(t, name, right[:at]+sign+right[at:])
			refusesOnly(t, name, right+sign)
		}
	}
}

func TestAKindAndACurrencyAreOnesThatAreKnown(t *testing.T) { // LCH-AC4
	for _, value := range []string{"firm", "a person", "person company", "yes"} {
		refusesOnly(t, "SERVICE_KIND", value)
	}
	for _, value := range []string{"xts", "XT", "XTSX", "$", "US$", "X S", "ÄÖÜ"} {
		refusesOnly(t, "SERVICE_CURRENCY", value)
	}
}

// TestWhoHelpsIsSaidWhole: each has a name, a place, what it is for, and whether it comes near messages.
func TestWhoHelpsIsSaidWhole(t *testing.T) { // LCH-R3
	for _, name := range []string{"HELPER_SERVER", "HELPER_EMAIL", "HELPER_OTHERS"} {
		for _, value := range []string{"Sample Servers", "Sample Servers | Farland | the computer", "Sample Servers | Farland | the computer | messages | more",
			" | Farland | the computer | messages", "Sample Servers | | the computer | messages", "Sample Servers | Farland |  | messages", "Sample Servers | Farland | the computer |",
			"Sample Servers | Farland | the computer | yes", "Sample Servers, Farland, the computer, messages"} {
			refusesOnly(t, name, value)
		}
	}
	refusesOnly(t, "HELPER_OTHERS", "Made-up Payments | Thirdland | taking payments | no messages; Another")
	// Every message lies on the server, and stands in the email about it: no page is to say otherwise.
	refusesOnly(t, "HELPER_SERVER", "Sample Servers | Farland | the computer it all runs on | no messages")
	refusesOnly(t, "HELPER_EMAIL", "Example Mail | Otherland | sending our emails | no messages")
	for _, nothing := range nothingSeen {
		for _, value := range []string{nothing + " | Farland | the computer | messages", "Sample Servers | " + nothing + " | the computer | messages", "Sample Servers | Farland | " + nothing + " | messages"} {
			for _, name := range []string{"HELPER_SERVER", "HELPER_EMAIL", "HELPER_OTHERS"} {
				refusesOnly(t, name, value)
			}
		}
		// The others may be missing.
		for _, value := range []string{nothing, "Made-up Payments | Thirdland | taking payments | no messages;" + nothing} {
			if cfg, _, refused := hostedWith(t, map[string]string{"HELPER_OTHERS": value}); refused != "" || len(cfg.Hosted.Helpers) != 2+strings.Count(value, ";") {
				t.Errorf("LCH-R3 with HELPER_OTHERS=%q there are the helpers %+v, %q", value, cfg.Hosted.Helpers, refused)
			}
		}
	}
	// A ";" after the last one is a slip and no helper without a name.
	if cfg, _, refused := hostedWith(t, map[string]string{"HELPER_OTHERS": "Made-up Payments | Thirdland | taking payments | no messages; "}); refused != "" || len(cfg.Hosted.Helpers) != 3 {
		t.Errorf("LCH-R3 with a ; at the end there are the helpers %+v, %q", cfg.Hosted.Helpers, refused)
	}
}

// notDays are what no number of days is. One day is not either: the pages say "days", and with a copy a day the last whole
// one would be gone as the next is made.
var notDays = []string{"0", "1", "-3", "thirty", "30d", "30 days", "1.5", "1e3", "3651", "99999999999999999999", "٣٠"}

// tooFewForCopies are days that something else may be kept for: a 3 typed for 30 would take the copies of a month away.
var tooFewForCopies = []string{"2", "3", "6"}

func TestHowLongThingsAreKeptIsANumberOfDays(t *testing.T) { // LCH-R3
	for _, name := range []string{"KEEP_BACKUPS_DAYS", "KEEP_LOGS_DAYS", "KEEP_VISITS_DAYS"} {
		for _, value := range notDays {
			refusesOnly(t, name, value)
		}
	}
	for _, value := range tooFewForCopies {
		refusesOnly(t, "KEEP_BACKUPS_DAYS", value)
	}
}

// TestACommandReadsHowLongCopiesAreKeptAsTheServiceDoes: it needs none of the other settings.
func TestACommandReadsHowLongCopiesAreKeptAsTheServiceDoes(t *testing.T) { // LCH-R3
	for name := range needed() {
		t.Setenv(name, "")
	}
	for _, value := range slices.Concat([]string{"", " "}, notDays, tooFewForCopies) {
		t.Setenv("KEEP_BACKUPS_DAYS", value)
		if days, err := BackupDays(); err == nil || !strings.Contains(err.Error(), "KEEP_BACKUPS_DAYS") {
			t.Errorf("LCH-R3 KEEP_BACKUPS_DAYS=%q is read as %d, %v; want an error that names it", value, days, err)
		}
	}
	for value, want := range map[string]int{"7": 7, "30": 30, "3650": 3650} {
		t.Setenv("KEEP_BACKUPS_DAYS", value)
		if days, err := BackupDays(); err != nil || days != want {
			t.Errorf("LCH-R3 KEEP_BACKUPS_DAYS=%q is read as %d, %v", value, days, err)
		}
	}
}

// TestTheOldSettingsAreSaidToBeUnused: once, whatever they hold, and the service starts.
func TestTheOldSettingsAreSaidToBeUnused(t *testing.T) { // LCH-R3
	about := func(change map[string]string) (lines []string) {
		t.Helper()
		said := ownprocess.Logged(func() {
			if _, _, refused := hostedWith(t, change); refused != "" {
				t.Errorf("LCH-R3 with %v it does not start: %s", change, refused)
			}
		})
		for _, line := range strings.Split(said, "\n") {
			if slices.ContainsFunc(noLonger, func(name string) bool { return strings.Contains(line, name) }) {
				lines = append(lines, line)
			}
		}
		return lines
	}
	if lines := about(nil); len(lines) != 0 {
		t.Errorf("LCH-R3 with none of them set it says %q", lines)
	}
	for _, set := range [][]string{{"TERMS_URL"}, {"PRIVACY_URL"}, {"TERMS_VERSION"}, noLonger} {
		change := map[string]string{}
		for _, name := range set {
			change[name] = "javascript:zz-left(1)"
		}
		lines := about(change)
		if len(lines) != 1 || !strings.Contains(lines[0], "not used") || strings.Contains(lines[0], "zz-left") {
			t.Errorf("LCH-R3 with %q set it says %q, want one line that they are not used any more", set, lines)
			continue
		}
		for _, name := range noLonger {
			if strings.Contains(lines[0], name) != slices.Contains(set, name) {
				t.Errorf("LCH-R3 with %q set it says %q", set, lines[0])
			}
		}
	}
}

// TestAnInstallNeedsAndSaysNothingOfThePages, whatever these settings hold.
func TestAnInstallNeedsAndSaysNothingOfThePages(t *testing.T) { // LCH-R3, LCH-R4
	dataFolder(t)
	t.Setenv("HOSTED_DIR", "")
	t.Setenv("DB_PATH", "mine.db")
	t.Setenv("SECRET_KEY", "test-secret-key-32-chars-long!!")
	for _, value := range []string{"", "nonsense\n\u202e"} {
		for _, name := range slices.Concat(theirNames, noLonger, []string{"HELPER_OTHERS", "KEEP_BACKUPS_DAYS", "KEEP_LOGS_DAYS", "KEEP_VISITS_DAYS", "CONTACT_EMAIL"}) {
			t.Setenv(name, value)
		}
		var cfg Config
		said := ownprocess.Logged(func() { cfg = Load() })
		if cfg.DBPath != "mine.db" || !reflect.ValueOf(cfg.Hosted).IsZero() {
			t.Errorf("LCH-R4 an install has %+v", cfg.Hosted)
		}
		for name := range ofTheService {
			if strings.Contains(said, name) {
				t.Errorf("LCH-R3 an install says %q", said)
			}
		}
	}
}

// TestTheGuideHasEverySettingOfTheService: whoever is told that one is missing looks there.
func TestTheGuideHasEverySettingOfTheService(t *testing.T) { // LCH-R4, E4
	raw, err := os.ReadFile("../../docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	_, settings, _ := strings.Cut(string(raw), "\n## Settings\n")
	settings, _, _ = strings.Cut(settings, "\n## ")
	for name := range ofTheService {
		if row, old := strings.Contains(settings, "`"+name+"`"), slices.Contains(noLonger, name); row == old {
			t.Errorf("LCH-R4 the guide names %s: %v, and it is a setting: %v", name, row, !old)
		}
	}
}

// TestTheServiceStartsWithAnEncryptedAddressAlone: whoever signs in to it types a password, and what people wrote is read
// there. Only the computer that it runs on is reached without. How it is written is no way around that.
func TestTheServiceStartsWithAnEncryptedAddressAlone(t *testing.T) { // LCH-R3
	for _, address := range []string{
		"http://forms.example", "HTTP://forms.example", "hTtP://forms.example:8080", " http://forms.example",
		"http://localhost.example", "http://127.0.0.1.example", "http://localhost-example.example", "http://forms.localhost.example:8080",
		"http://localhost@forms.example", "http://127.0.0.1:80@forms.example", "http://[::1]@forms.example", "http://forms.example/localhost", "http://forms.example?http://localhost", "http://forms.example#@localhost",
		"http://me:zz-secret@localhost:8080", "https://me:zz-secret@forms.example", "https://me@forms.example",
		"http://192.0.2.7", "http://10.0.0.5:8080", "http://0.0.0.0:8080", "http://[::]:8080", "http://[2001:db8::1]:8080", "http://127.1:8080",
		"http://", "https://", "https:///zz", "https:forms.example", "https//forms.example", "httpsomething.example", "//forms.example", "forms.example", "localhost:8080", "ftp://localhost",
		// Every address that is shown and sent is this one with a path after it.
		"https://forms.example?", "https://forms.example/?", "https://forms.example?a=b", "https://forms.example/#", "https://forms.example#", "https://forms.example#top",
		"https://forms.example/app", "https://forms.example/app/", "https://forms.example//", "https://forms.example/.", "https://forms.example/%2F", "http://localhost:8080/app",
	} {
		_, _, refused := hostedWith(t, map[string]string{"BASE_URL": address})
		if !strings.Contains(refused, "BASE_URL") || strings.Count(refused, "\n") != 1 {
			t.Errorf("LCH-R3 with BASE_URL=%q it says %q, want it to name that one alone and not to start", address, refused)
		}
		if strings.Contains(refused, "zz-secret") {
			t.Errorf("LCH-R3 with BASE_URL=%q the reason repeats the password: %q", address, refused)
		}
	}
	// A cookie is kept for https where the setting begins so, in small letters: it is read as one. Paths are put after it,
	// so it ends without a "/".
	for address, want := range map[string]string{
		"https://forms.example": "https://forms.example", "https://forms.example/": "https://forms.example", "https://forms.example:8443": "https://forms.example:8443", "HTTPS://forms.example": "https://forms.example",
		"http://localhost": "http://localhost", "http://localhost:8080": "http://localhost:8080", "HTTP://localhost:8080/": "http://localhost:8080",
		"http://127.0.0.1:8080": "http://127.0.0.1:8080", "http://[::1]": "http://[::1]", "http://[::1]:8080": "http://[::1]:8080", "https://localhost:8443": "https://localhost:8443",
	} {
		if cfg, _, refused := hostedWith(t, map[string]string{"BASE_URL": address}); refused != "" || cfg.BaseURL != want {
			t.Errorf("LCH-R3 with BASE_URL=%q it has the address %q, want %q; it says %q", address, cfg.BaseURL, want, refused)
		}
	}
}

// TestOneSlashAtTheEndOfAnInstallsAddressIsTakenOff, as it is for the service: every address that is shown is this one with
// a path after it. Whatever else stands in it is as it was typed.
func TestOneSlashAtTheEndOfAnInstallsAddressIsTakenOff(t *testing.T) { // LCH-R3
	dataFolder(t)
	t.Setenv("HOSTED_DIR", "")
	t.Setenv("DB_PATH", "mine.db")
	t.Setenv("SECRET_KEY", "test-secret-key-32-chars-long!!")
	for address, want := range map[string]string{
		"https://forms.example/": "https://forms.example", "http://forms.example:8080/": "http://forms.example:8080", "http://localhost/": "http://localhost", "http://[::1]:8080/": "http://[::1]:8080",
		"https://forms.example": "https://forms.example", "": "",
		// A path stays, with its slash and without.
		"https://example.com/forms": "https://example.com/forms", "https://example.com/forms/": "https://example.com/forms/",
	} {
		t.Setenv("BASE_URL", address)
		if cfg := Load(); cfg.BaseURL != want {
			t.Errorf("LCH-R3 an install with BASE_URL=%q has %q, want %q", address, cfg.BaseURL, want)
		}
	}
}

// TestAnInstallMayBeReachedWithoutEncryption, as before: many stand in a network of their own.
func TestAnInstallMayBeReachedWithoutEncryption(t *testing.T) { // LCH-R3
	dataFolder(t)
	t.Setenv("HOSTED_DIR", "")
	t.Setenv("DB_PATH", "mine.db")
	t.Setenv("SECRET_KEY", "test-secret-key-32-chars-long!!")
	for _, address := range []string{"", "http://forms.example", "http://10.0.0.5:8080", "http://localhost:8080"} {
		t.Setenv("BASE_URL", address)
		if cfg := Load(); cfg.BaseURL != address {
			t.Errorf("LCH-R3 an install with BASE_URL=%q has %q", address, cfg.BaseURL)
		}
	}
}
