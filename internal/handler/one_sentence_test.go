package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// One thing has one word and one mistake has one sentence, on an install and on the hosted
// service, in pages, emails, guides and what an agent is told.

// aText is a text of the program that a person or an agent may read, and where it stands.
type aText struct{ where, text string }

var (
	templateNote   = regexp.MustCompile(`(?s)\{\{-?\s*/\*.*?\*/\s*-?\}\}|<!--.*?-->|<(?:script|style)\b.*?</(?:script|style)>`)
	templateAction = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	quotedInAction = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`")
	readAttribute  = regexp.MustCompile(`\b(?:title|aria-label|placeholder|alt|data-confirm[a-z-]*)="([^"]*)"`)
	anyTag         = regexp.MustCompile(`(?s)<[^>]*>`)
	withoutWords   = regexp.MustCompile(`^[a-z0-9_./#{}%:-]*$`) // a name for the program: a field, a class, an address
)

// inTemplate are the texts of a template: what stands between its tags, what its attributes say,
// and the words that it hands to a part. What only the program reads is none.
func inTemplate(source string) (all []string) {
	source = templateNote.ReplaceAllString(source, "")
	for _, action := range templateAction.FindAllString(source, -1) {
		for _, quoted := range quotedInAction.FindAllString(action, -1) {
			if text, err := strconv.Unquote(quoted); err == nil {
				all = append(all, text)
			}
		}
	}
	source = templateAction.ReplaceAllString(source, "")
	for _, attribute := range readAttribute.FindAllStringSubmatch(source, -1) {
		all = append(all, attribute[1])
	}
	all = append(all, anyTag.Split(source, -1)...)
	return slices.DeleteFunc(all, func(text string) bool { return withoutWords.MatchString(strings.TrimSpace(text)) })
}

// writtenIn are the texts of every template, and of the Go files of the whole program that are
// no tests.
func writtenIn(t *testing.T) (templates, code []aText) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(templateDir, "*.html"))
	if err != nil || len(names) < 20 {
		t.Fatalf("%d templates, %v", len(names), err)
	}
	for _, name := range append(names, "../letter/letter.html") {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range inTemplate(string(source)) {
			templates = append(templates, aText{filepath.Base(name), text})
		}
	}
	files := token.NewFileSet()
	read := func(name string) {
		file, err := parser.ParseFile(files, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if _, ok := n.(*ast.ImportSpec); ok {
				return false
			}
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if text, err := strconv.Unquote(lit.Value); err == nil && !withoutWords.MatchString(text) {
					code = append(code, aText{strings.TrimPrefix(files.Position(lit.Pos()).String(), "../"), text})
				}
			}
			return true
		})
	}
	program, err := filepath.Glob("../../*.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ".go" {
			program = append(program, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range program {
		if !strings.HasSuffix(name, "_test.go") {
			read(name)
		}
	}
	if len(code) < 1000 {
		t.Fatalf("the program has %d texts: the folders are not where they were", len(code))
	}
	return templates, code
}

// signingIn finds the words that "Sign in" and "Sign out" are used for.
var signingIn = regexp.MustCompile(`(?i)\blog(?:ged|ging)?[ -](?:in|out)\b|^login\b(?:[^:]|$)`)

func TestSigningInHasOneName(t *testing.T) { // ORG-AC5, GRD-R1
	t.Parallel()
	templates, code := writtenIn(t)
	// Signing in to a mail server is no page of ours: the log says it, and one pattern reads it there.
	code = slices.DeleteFunc(code, func(one aText) bool {
		return strings.HasPrefix(one.where, "mail/smtp.go:") || strings.Contains(one.text, "(?:")
	})
	for _, one := range append(templates, code...) {
		if found := signingIn.FindString(strings.TrimSpace(one.text)); found != "" {
			t.Errorf("%s says %q, want \"Sign in\" or \"Sign out\": %.90q", one.where, found, one.text)
		}
	}
	guides, err := filepath.Glob("../../docs/*.md")
	if err != nil || len(guides) < 5 {
		t.Fatalf("%d guides, %v", len(guides), err)
	}
	said := regexp.MustCompile(`(?i)\blog (?:in|out)\b`)
	for _, name := range append(guides, "../../docs/index.html", "../../README.md") {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for n, line := range strings.Split(string(source), "\n") {
			if found := said.FindString(line); found != "" {
				t.Errorf("%s:%d says %q, want \"Sign in\" or \"Sign out\"", filepath.Base(name), n+1, found)
			}
		}
	}
}

// TestAnAppThatIsRefusedIsCalledAnApp: a person reads that page. What is written for the app
// itself has the words of its standard, which are "client".
func TestAnAppThatIsRefusedIsCalledAnApp(t *testing.T) { // GRD-AC2
	t.Parallel()
	_, code := writtenIn(t)
	sentence, client := regexp.MustCompile(`^[A-Z].*\.$`), regexp.MustCompile(`(?i)\bclients?\b`)
	n := 0
	for _, one := range code {
		if !strings.HasPrefix(one.where, "handler/oauth") || !sentence.MatchString(one.text) {
			continue
		}
		n++
		if client.MatchString(one.text) {
			t.Errorf("%s says %q, want \"app\"", one.where, one.text)
		}
	}
	if n < 3 {
		t.Errorf("the sentences of the page are not where they were: %d are found", n)
	}
}

// TestOneMistakeHasOneSentence: written in one place, for the pages of both.
func TestOneMistakeHasOneSentence(t *testing.T) { // ORG-AC5, ORG-AC29
	t.Parallel()
	templates, code := writtenIn(t)
	for sentence, is := range map[string]*regexp.Regexp{
		"The two passwords are not the same.":  regexp.MustCompile(`(?i)passwords (?:do not|don't|are not) (?:match|the same)`),
		"This is not your current password.":   regexp.MustCompile(`(?i)not your current password`),
		"Accept the terms to go on.":           regexp.MustCompile(`(?i)\baccept the terms\b`),
		"At least so many characters.":         regexp.MustCompile(`(?i)^at least(?: %d characters.*)?$`),
		"Too many failed attempts. Try again.": regexp.MustCompile(`(?i)\btoo many failed attempts\b`),
	} {
		var stands []string
		for _, one := range append(slices.Clone(templates), code...) {
			if is.MatchString(strings.TrimSpace(one.text)) && !strings.HasPrefix(strings.TrimSpace(one.text), "I accept") {
				stands = append(stands, one.where+": "+one.text)
			}
		}
		if len(stands) != 1 {
			t.Errorf("%q is written in %d places, want 1:\n%s", sentence, len(stands), strings.Join(stands, "\n"))
		}
	}
}

// triesInProse is a number of tries, or of minutes until the next, that a sentence has of its
// own: it would stay as it is when the number that is counted with is another.
var triesInProse = regexp.MustCompile(`(?i)\b\d+[ -](?:failed |wrong )?(?:attempts?|tries)\b|(?:lock|attempt|tries|try again)[^.]*\b\d+[ -]minutes?\b|(?:attempt|tries)[^.]*\. [^.]*\b\d+[ -]minutes?\b|\b\d+[ -]minutes? lock`)

func TestTheWordsAboutTriesHaveNoNumberOfTheirOwn(t *testing.T) { // ORG-AC5, ORG-AC7
	t.Parallel()
	templates, code := writtenIn(t)
	for _, one := range append(templates, code...) {
		if found := triesInProse.FindString(one.text); found != "" {
			t.Errorf("%s has the number in the sentence: %q. It is to come from what the tries are counted with", one.where, found)
		}
	}
}

// TestWhatIsLookedForInTheTexts are the patterns above, on what they are for and on what not.
func TestWhatIsLookedForInTheTexts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		is   *regexp.Regexp
		text string
		want bool
	}{
		{signingIn, "Log in", true}, {signingIn, "You are logged out.", true}, {signingIn, "Login — Formward", true}, {signingIn, "log-in", true},
		{signingIn, "Sign in", false}, {signingIn, "Its reason is in the log. In a week it goes.", false}, {signingIn, "catalog in print", false}, {signingIn, "login: could not be read", false},
		{triesInProse, "5 attempts, then a 15-minute lockout on this IP.", true}, {triesInProse, "Too many failed attempts. Try again in 15 minutes.", true},
		{triesInProse, "Try again in 3 minutes.", true}, {triesInProse, "locked for 20 minutes", true}, {triesInProse, "after 3 wrong tries", true},
		{triesInProse, "Too many tries. Try again in a few minutes.", false}, {triesInProse, "Try again in %d minutes.", false},
		{triesInProse, "A link works for 30 minutes.", false}, {triesInProse, "The program waits 30 seconds.", false},
	} {
		if got := tc.is.MatchString(tc.text); got != tc.want {
			t.Errorf("%q is found: %v, want %v", tc.text, got, tc.want)
		}
	}
	const page = `{{/* log in */}}<!-- log in --><p class="login" title="Log in now">Sign {{.Name}} in</p><input name="client_id" value="{{.ClientID}}">{{template "field" (dict "Name" "password" "Label" "Log out")}}`
	got := inTemplate(page)
	slices.Sort(got)
	if want := []string{"Label", "Log in now", "Log out", "Name", "Sign  in"}; !slices.Equal(got, want) {
		t.Errorf("the texts of a template are %q, want %q", got, want)
	}
}
