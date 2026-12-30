package legal

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// What holds each sentence of the legal texts (LCH-R3, LCH-AC3). Beside texts/terms.txt is
// texts/terms.held: the text once more, in its order and without its headings, cut where another
// thing begins to hold it, each piece on one line. Under it stands, indented, one line for each thing that does:
//
//	test TestSomething            a test of this program
//	constant internal/pay.Name    a name that this program declares
//	setting NAME                  a setting of the hosted service
//	guide some words              what docs/hosted.md says, in these words
//	promise why                   the program can't hold it: whoever runs the service has to
//	rule why                      it says nothing of the program: what is asked of the reader, or what a law says
//	outside address               what another company does, with where it says so
//	waits T65 what                a task of this phase brings it; it is in waiting, below
//	untrue what is true           the program does something else: the sentence or the program has to change
//
// So a word that is added to a text, a test that gets another name and a sentence that nothing holds
// each fail here.

// waiting are the tasks that sentences may wait for, each with what it brings. It has to be empty at the end of
// phase 6: a task that is done and still stands here fails, and so does one that no list names.
var waiting = map[string]string{
	"T62": "a suspended organization: what is closed, that nothing is sent or charged, the emails and the export",
	"T64": `the page "Prices"`,
	"T65": "what is told before it changes, and accepting the terms once more",
	"T66": "suspending with a reason, by a person or by the owner's agent",
	"T69": `visits, and "Don't count my visits"`,
	"T72": "the postal address in every email to a waitlist",
}

// piece is some words of a text with what holds them.
type piece struct {
	words string
	held  []string
}

// piecesOf reads a list.
func piecesOf(list string) (all []piece) {
	for _, line := range strings.Split(list, "\n") {
		switch {
		case strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, "\t"):
			if len(all) > 0 {
				last := &all[len(all)-1]
				last.held = append(last.held, strings.TrimSpace(line))
			}
		default:
			all = append(all, piece{words: strings.TrimSpace(line)})
		}
	}
	return all
}

// oneSpace is a text without its headings, each gap in it one blank.
func oneSpace(text string) string {
	text = regexp.MustCompile(`(?m)^## .*$`).ReplaceAllString(text, "")
	return strings.Join(strings.Fields(text), " ")
}

// program is what a list can name.
type program struct {
	tests    map[string]bool
	settings map[string]bool
	guide    string
	declares func(name string) bool
	done     func(task string) bool
}

// wrongIn is what is wrong between the body of a text and its list, and which tasks the list waits for.
func wrongIn(body, list string, p program) (wrong []string, waits map[string]bool) {
	say := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }
	waits = map[string]bool{}
	left, held := oneSpace(body), piecesOf(list)
	for _, one := range held {
		rest, is := strings.CutPrefix(left, one.words)
		if !is {
			say("the text goes on with %.90q, and the list with %.90q", left, one.words)
			break
		}
		left = strings.TrimSpace(rest)
	}
	if n := len(held); n > 0 && len(wrong) == 0 && left != "" {
		say("nothing holds %.90q and what follows it", left)
	} else if n == 0 {
		say("the list is empty")
	}
	for _, one := range held {
		if len(one.held) == 0 {
			say("nothing holds %q", one.words)
		}
		for _, line := range one.held {
			kind, what, _ := strings.Cut(line, " ")
			there := what != ""
			switch kind {
			case "test":
				there = p.tests[what]
			case "constant":
				there = p.declares(what)
			case "setting":
				there = p.settings[what]
			case "guide":
				there = len(what) > 15 && strings.Contains(p.guide, what)
			case "promise", "rule":
			case "outside":
				there = strings.HasPrefix(what, "https://")
			case "waits":
				task, _, _ := strings.Cut(what, " ")
				waits[task] = true
				if p.done(task) {
					say("%s is done, and %q still waits for it: name what holds it now", task, one.words)
				}
				there = waiting[task] != ""
			case "untrue":
				say("%q is not so: %s", one.words, what)
			default:
				say("%q is held by %q, which is no kind of thing", one.words, line)
				continue
			}
			if !there {
				say("%q is held by the %s %q, which is not there", one.words, kind, what)
			}
		}
	}
	return wrong, waits
}

// thisProgram is what there is to name in the repository.
func thisProgram(t *testing.T) program {
	t.Helper()
	const root = "../.."
	p := program{tests: map[string]bool{}, settings: map[string]bool{}, guide: oneSpace(contentOf(t, root+"/docs/hosted.md"))}
	aTest := regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\)`)
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch name := ""; {
		case err != nil:
			return err
		case d.IsDir():
			if name = d.Name(); path != root && name != ".." && (strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "planning", "work", "testdata"}, name)) {
				return fs.SkipDir
			}
		case strings.HasSuffix(path, "_test.go"):
			for _, m := range aTest.FindAllStringSubmatch(contentOf(t, path), -1) {
				p.tests[m[1]] = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, files := astcheck.Package(t, root+"/internal/config")
	for _, f := range files {
		for _, name := range astcheck.Strings(f) {
			p.settings[name] = true
		}
	}
	p.declares = func(name string) bool {
		dot := strings.LastIndex(name, ".")
		if dot < 0 {
			return false
		}
		for _, one := range astcheck.Folders(t, root) {
			if one == filepath.Join(root, name[:dot]) {
				return t.Run(name, func(t *testing.T) { astcheck.Declared(t, root, "github.com/barancezayirli/formward/"+name) })
			}
		}
		return false
	}
	epic := contentOf(t, root+"/planning/epics/phase-6-ready-to-launch.md")
	p.done = func(task string) bool {
		_, of, there := strings.Cut(epic, "\n### "+task+" ")
		_, status, says := strings.Cut(of, "\nStatus: ")
		if !there || !says {
			t.Fatalf("the epic of phase 6 has no %s with a status", task)
		}
		return strings.HasPrefix(status, "done")
	}
	if len(p.tests) < 1000 || len(p.settings) < 20 || len(p.guide) < 5000 {
		t.Fatalf("this looks at the wrong folder: %d tests, %d settings, a guide of %d letters", len(p.tests), len(p.settings), len(p.guide))
	}
	return p
}

func TestEverySentenceNamesWhatHoldsIt(t *testing.T) { // LCH-R3, LCH-AC3
	t.Parallel()
	is, named := thisProgram(t), map[string]bool{}
	for _, one := range filesOf {
		_, body, _ := strings.Cut(contentOf(t, one.file), "\n\n")
		wrong, waits := wrongIn(body, contentOf(t, strings.TrimSuffix(one.file, ".txt")+".held"), is)
		for _, w := range wrong {
			t.Errorf("LCH-R3 %s: %s", one.file, w)
		}
		for task := range waits {
			named[task] = true
		}
	}
	for task := range waiting {
		if !named[task] {
			t.Errorf("no sentence waits for %s any more: take it off waiting", task)
		}
	}
}

// TestTheListSeesWhatIsWrong: a guard that is never seen to fail holds nothing.
func TestTheListSeesWhatIsWrong(t *testing.T) { // LCH-R3
	t.Parallel()
	p := program{tests: map[string]bool{"TestOne": true}, settings: map[string]bool{"SERVICE_NAME": true}, guide: "each copy is removed once it is too old",
		declares: func(name string) bool { return name == "internal/pay.There" }, done: func(task string) bool { return task == "T61" }}
	const body = "## Kept\nWe keep it. **For\nsome days,** and then it is gone.\n\n- Ask us.\n"
	const right = "We keep it.\n\ttest TestOne\n\tconstant internal/pay.There\n**For some days,**\n\tsetting SERVICE_NAME\nand then it is gone.\n\tguide each copy is removed\n\n- Ask us.\n\tpromise it is answered\n\trule for the reader\n\toutside https://other.example/\n\twaits T65 the email\n"
	if wrong, waits := wrongIn(body, right, p); len(wrong) != 0 || !waits["T65"] {
		t.Fatalf("LCH-R3 a list with all in it is wrong: %q, waits for %v", wrong, waits)
	}
	for what, one := range map[string]struct{ body, list, says string }{
		"an empty list":              {body, "", "empty"},
		"a sentence more":            {body + "And one more.\n", right, "And one more."},
		"a sentence more in between": {strings.Replace(body, "**For", "New. **For", 1), right, "New."},
		"a word that changed":        {strings.Replace(body, "some", "many", 1), right, "many"},
		"a sentence that is gone":    {strings.Replace(body, "- Ask us.\n", "", 1), right, "Ask us."},
		"a piece that nothing holds": {body, strings.Replace(right, "\tsetting SERVICE_NAME\n", "", 1), "nothing holds"},
		"the last without anything":  {body, right[:strings.Index(right, "\tpromise")], "Ask us."},
		"a test that isn't there":    {body, strings.Replace(right, "TestOne", "TestTwo", 1), "TestTwo"},
		"a constant that is gone":    {body, strings.Replace(right, "pay.There", "pay.Gone", 1), "pay.Gone"},
		"a setting that is gone":     {body, strings.Replace(right, "SERVICE_NAME", "SERVICE_NOTE", 1), "SERVICE_NOTE"},
		"words the guide hasn't":     {body, strings.Replace(right, "is removed", "stays there", 1), "stays there"},
		"a word of the guide":        {body, strings.Replace(right, "guide each copy is removed", "guide each", 1), "each"},
		"a promise of nothing":       {body, strings.Replace(right, "promise it is answered", "promise", 1), "promise"},
		"a task that isn't waited":   {body, strings.Replace(right, "T65", "T99", 1), "T99"},
		"a task that is done":        {body, strings.Replace(right, "T65", "T61", 1), "T61 is done"},
		"what is not so":             {body, strings.Replace(right, "rule for the reader", "untrue nobody answers", 1), "nobody answers"},
		"a kind that is none":        {body, strings.Replace(right, "rule for", "maybe for", 1), "no kind"},
	} {
		if wrong, _ := wrongIn(one.body, one.list, p); !strings.Contains(strings.Join(wrong, "\n"), one.says) {
			t.Errorf("LCH-R3 with %s it says %q, want something with %q", what, wrong, one.says)
		}
	}
}
