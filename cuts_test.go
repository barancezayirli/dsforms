package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// cutsAText is where a file of the pages or their scripts takes a part of a text.
var cutsAText = regexp.MustCompile(`\bslice \S|printf "[^"]*%[-+# 0-9]*\.\d+[sqv]|\.(?:slice|substring|substr)\(`)

// TestWhateverIsShortenedIsCutBetweenSigns: a text that somebody typed, or that comes from outside, is
// shortened with sender.WholeSigns, or with sender.Cut, Excerpt, Fit and First, which ask it. So no
// letter loses its accent, and no emoji or flag comes apart.
func TestWhateverIsShortenedIsCutBetweenSigns(t *testing.T) { // T58
	t.Parallel()
	const (
		compared = "it is compared with others, and nobody reads it"
		parted   = "all of the text is kept: this takes it apart, and leaves nothing out"
		capital  = "the first letter becomes a capital one, and the rest is there"
		ownText  = "a text of the program's own, in plain letters"
	)
	may := map[string]string{
		"internal/sender/sender.go First":                     "it ends where the next sign begins",
		"internal/sender/sender.go Excerpt":                   "it ends at a blank, or where WholeSigns says",
		"internal/webhook/chat.go fit":                        "more than fits, of which sender.Excerpt takes the start",
		"internal/store/broadcasts.go ListFailedDeliveries":   "five times what the page shows of a reason, which cuts it again",
		"internal/hosted/tries.go countedAs":                  compared,
		"internal/sender/mailbox.go Mailbox":                  compared,
		"internal/tags/tags.go Key":                           compared,
		"internal/screen/internal/score/gibberish.go squeeze": compared,
		"internal/dbconn/queue.go writes":                     ownText + ": the first word of a statement",
		"internal/fields/fields.go Label":                     capital,
		"internal/twenty/steps.go Said":                       capital,
		"internal/hosted/fields.go splitFields":               parted,
		"internal/legal/legal.go blocks":                      parted,
		"internal/legal/legal.go inline":                      parted,
		"internal/letter/render.go pieces":                    parted,
		"internal/letter/way.go Line":                         parted + ", with marks between the parts",
		"internal/mail/message.go encoded":                    parted + ": who reads the email gets the parts as one",
		"internal/redact/redact.go stripInvisible":            parted + " but what nobody sees",
		"internal/sheet/sheet.go csvSafe":                     parted,
		"internal/sqlfile/sqlfile.go unescape":                parted,
		"internal/mail/address.go findSender":                 "it ends at a comma, to look for an address",
		"internal/mail/address.go firstSender":                "it ends where a word does, to look for an address",
		"internal/mail/address.go withoutQuoted":              "it looks for the end of a quoted word",
		"internal/sender/address.go InBrackets":               "it ends at a bracket, to look for an address",
		"internal/sender/leads.go HoldsAnyAddress":            "it looks at what stands before a colon, for a scheme",
		"internal/sender/address.go NameBefore":               "it ends where the address begins",
		"internal/pay/first.go Shown":                         ownText,
		"internal/usage/cut.go IsRobot":                       "looks for a crawler's word in the beginning of a browser's name, and shows none of it",
		"internal/usage/cut.go plain":                         "a browser's name for OpenPanel, which nobody reads as words: it ends before the first sign that isn't ASCII",
		"internal/sender/more.go Count":                       ownText,
		"internal/store/schema.go runAlterMigrations":         ownText + ": the month of a date",
		"internal/store/waiting_next.go next":                 ownText + ": the month of a date",
		"pages.go":                                            ownText + ": the number of a version",

		// These wait for the tasks that work on their files.
		"internal/oauth/register.go clientName": "the name of an app, in a package that imports nothing of ours",
	}
	found := astcheck.Whole(t, ".").Cuts("WholeSigns")
	for where := range found {
		if may[where] == "" {
			t.Errorf("T58 %s shortens a text, and may cut a letter from its accent: ask sender.WholeSigns, or say here why it may", where)
		}
	}
	for where := range may {
		if !found[where] {
			t.Errorf("T58 %s shortens no text any more, or this no longer sees it: it needs no reason here", where)
		}
	}

	mayInPages := map[string]string{
		"static/question.js": "it takes off the blanks at both ends",
		"static/app.js":      "it takes the whole of a file, as one of another type",
	}
	seen := 0
	for _, pattern := range []string{"templates/*.html", "internal/letter/*.html", "static/*.js"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("T58 there are no files %s: %v", pattern, err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			n := len(cutsAText.FindAll(text, -1))
			if mayInPages[file] != "" {
				if seen++; n != 1 {
					t.Errorf("T58 %s takes a part of a text in %d places, want the one that has a reason here", file, n)
				}
			} else if n > 0 {
				t.Errorf("T58 %s shortens a text: let the program do it, with sender.Cut", file)
			}
		}
	}
	if seen != len(mayInPages) {
		t.Errorf("T58 of %d files with a reason %d are there", len(mayInPages), seen)
	}
}

// TestAPageThatShortensATextIsFound, in a template and in a script.
func TestAPageThatShortensATextIsFound(t *testing.T) { // T58
	t.Parallel()
	for text, want := range map[string]bool{
		`{{slice .Name 0 20}}`: true, `{{printf "%.20s" .Name}}`: true, `name.slice(0, 20) + "…"`: true, `name.substring(0, 20)`: true,
		`{{.Name}}`: false, `{{printf "%s of %d" .Name .All}}`: false, `<p>A slice.</p>`: false, `name.split(",")`: false,
	} {
		if got := cutsAText.MatchString(text); got != want {
			t.Errorf("T58 %s is found: %v, want %v", text, got, want)
		}
	}
}
