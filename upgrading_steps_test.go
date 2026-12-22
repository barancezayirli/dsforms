package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template"
)

// A reader of the guide who types its lines one by one, looks where it says to
// look, and does what it says after an error. Here the containers are only names:
// T12-docker.sh gives the same lines to real ones, from the plans written below.

var containerPart = regexp.MustCompile(`(?i)one container`)

// box is one container on the reader's computer. Each has the data.
type box struct {
	running bool
	rule    string // what starts it: with the computer, or "no"
	removes bool   // itself, when it stops (--rm)
	image   string
}

// walk is where the reader is.
type walk struct {
	boxes  map[string]*box
	files  map[string]bool // written by a command, and whether the settings are in it
	seen   bool            // the reader was told to look since the last start
	unsafe []string        // what would lose data, whatever Docker answers
}

const noContainer = "No such container"

var inspectWord = regexp.MustCompile(`^"?\$\(docker inspect (.*?)\)"?$`)

var shellWord = regexp.MustCompile(`(?:"(?:\$\([^()]*(?:\([^()]*\)[^()]*)*\)|[^"])*"|\$\((?:'[^']*'|[^()'])*\)|'[^']*'|[^\s"'])+`)

// wordsOf splits a command as a shell does: a text in quotes and a $(…) are one
// word each.
func wordsOf(command string) []string { return shellWord.FindAllString(command, -1) }

// inspected is the container a $(docker inspect …) asks, for a field.
func inspected(word, field string) string {
	m := inspectWord.FindStringSubmatch(word)
	if m == nil || !strings.Contains(m[1], field) {
		return ""
	}
	words := wordsOf(m[1])
	return words[len(words)-1]
}

// typedLine is a command, read once: a journey types it many times.
type typedLine struct {
	text   string
	words  []string
	verb   string            // of docker
	values map[string]string // of the options that matter here
	plain  []string          // the words that are no option
	writes string            // the file it makes
	// The containers it asks for their options, or for their restart rule.
	optionsOf, ruleOf string
	changes           bool // see changing
}

func readLine(text string) typedLine {
	l := typedLine{text: text, words: wordsOf(text), values: map[string]string{}, changes: changing.MatchString(text)}
	if l.words[0] != "docker" || len(l.words) < 3 {
		return l
	}
	l.verb = l.words[1]
	for i := 2; i < len(l.words); i++ {
		word := l.words[i]
		switch name, value, joined := strings.Cut(word, "="); {
		case word == ">":
			i++
			l.writes = strings.TrimPrefix(l.words[i], "./")
		case joined && strings.HasPrefix(name, "--"):
			l.values[name] = value
		case slices.Contains([]string{"--name", "--volumes-from", "--env-file", "--restart", "-f", "--format", "-t", "--time", "-e", "-p", "-v", "--network"}, word) && i+1 < len(l.words):
			l.values[word] = l.words[i+1]
			i++
		case inspected(word, "PortBindings") != "":
			l.optionsOf = inspected(word, "PortBindings")
		case !strings.HasPrefix(word, "-"):
			l.plain = append(l.plain, word)
		}
	}
	l.ruleOf = inspected(l.values["--restart"], "RestartPolicy.Name")
	return l
}

func readLines(commands []string) (lines []typedLine) {
	for _, command := range commands {
		lines = append(lines, readLine(command))
	}
	return lines
}

// does takes one line, and returns the error Docker answers. After an error
// nothing has changed. fails is an error from outside, such as a full disk.
func (w *walk) does(l typedLine, fails bool) string {
	if l.words[0] == "rm" {
		for _, file := range l.words[1:] {
			if file = strings.TrimPrefix(file, "./"); !fails && !strings.HasPrefix(file, "-") {
				if _, there := w.files[file]; !there {
					return "No such file: " + file
				}
				delete(w.files, file)
			}
		}
		return ""
	}
	if l.verb == "" {
		return ""
	}
	command, values, plain := l.text, l.values, l.plain
	if l.writes != "" {
		w.files[l.writes] = false // the shell makes the file first
	}
	if fails {
		return ""
	}
	if plain == nil {
		return "it names nothing"
	}
	b := w.boxes[plain[0]]
	missing := func(name string) string { return noContainer + ": " + name }
	if l.verb != "create" && l.verb != "run" && l.verb != "pull" && b == nil {
		return missing(plain[0])
	}
	ruleOf := func(name string) string {
		if w.boxes[name] == nil {
			return ""
		}
		return w.boxes[name].rule
	}
	start := func(name string) {
		for other, one := range w.boxes {
			if other != name && one.running {
				w.unsafe = append(w.unsafe, other+" and "+name+" run on the same data: "+command)
			}
		}
		if !w.boxes[name].running {
			w.boxes[name].running, w.seen = true, false
		}
	}
	switch l.verb {
	case "inspect":
		if l.writes != "" {
			w.files[l.writes] = strings.Contains(command, ".Config.Env")
		}
	case "create", "run":
		name, from := values["--name"], values["--volumes-from"]
		switch {
		case w.boxes[name] != nil:
			return "Conflict. The name is in use: " + name
		case from == "":
			w.unsafe = append(w.unsafe, "it does not take the data over from the other container: "+command)
		case w.boxes[from] == nil:
			return missing(from)
		}
		if l.optionsOf != "" && w.boxes[l.optionsOf] == nil {
			return missing(l.optionsOf)
		}
		if !w.files[strings.TrimPrefix(values["--env-file"], "./")] {
			return fmt.Sprintf("no step wrote the settings %q", values["--env-file"])
		}
		w.boxes[name] = &box{image: plain[0], rule: ruleOf(l.optionsOf)}
		if l.verb == "run" {
			start(name)
		}
	case "start":
		start(plain[0])
	case "stop":
		if b.running = false; b.removes {
			delete(w.boxes, plain[0])
		}
	case "update":
		rule, given := values["--restart"]
		if l.ruleOf != "" {
			rule = ruleOf(l.ruleOf)
		}
		if !given || rule == "" {
			return "invalid restart policy"
		}
		b.rule = rule
	case "rename":
		if len(plain) != 2 {
			return "it takes two names"
		}
		if w.boxes[plain[1]] != nil {
			return "Conflict. The name is in use: " + plain[1]
		}
		delete(w.boxes, plain[0])
		w.boxes[plain[1]] = b
	case "rm":
		if b.running {
			return "it still runs"
		}
		if !w.seen {
			w.unsafe = append(w.unsafe, "nobody has looked yet whether the messages are there: "+command)
		}
		delete(w.boxes, plain[0])
		if len(w.boxes) == 0 {
			w.unsafe = append(w.unsafe, "no other container has the data: "+command)
		}
	}
	return ""
}

// is describes the containers.
func (w *walk) is() string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(w.boxes)) {
		out = append(out, fmt.Sprintf("%s %+v", name, *w.boxes[name]))
	}
	return strings.Join(out, ", ")
}

// step is one piece of a section: a block to type, or words, and what a reader
// takes from them.
type step struct {
	commands []typedLine
	looks    bool        // it says to sign in and look
	names    []typedLine // lines in the words
	told     *recipe     // after an error in the block above
}

func stepsOf(section string) (steps []step) {
	at := 0
	for _, m := range fence.FindAllStringIndex(section, -1) {
		steps = append(steps, readWords(section[at:m[0]]))
		if commands := commandsIn(section[m[0]:m[1]]); len(commands) > 0 {
			steps = append(steps, step{commands: readLines(commands)})
		}
		at = m[1]
	}
	return append(steps, readWords(section[at:]))
}

func (s step) has(verb string) bool {
	return slices.ContainsFunc(s.commands, func(l typedLine) bool { return l.verb == verb })
}

var (
	looks = regexp.MustCompile(`(?i)sign(?:ed)? in\b(?:[^.]|\.\s)*\bmessages?\b|\bmessages?\b(?:[^.]|\.\s)*\bsign(?:ed)? in\b`)
	// changes: what a reader has to be told after an error in one of these.
	changing = regexp.MustCompile(`^(?:docker (?:update|rename|create|start|stop|run) |docker compose (?:pull|up|down)\b|git )`)
	anError  = regexp.MustCompile(`(?i)\berrors?\b`)
	goBack   = regexp.MustCompile(`(?i)\bgo back\b`)
	again    = regexp.MustCompile(`(?i)\bagain\b`)
	// ownName is the line for a container with a name of its own.
	ownName = regexp.MustCompile(`^docker rename ([a-z]\w*) dsforms$`)
)

// recipe is what the guide says to do after an error in a block.
type recipe struct {
	undo []typedLine
	back bool // go back to the version there was, or type the block again
}

// readWords reads what stands between two blocks.
func readWords(prose string) step {
	s := step{looks: looks.MatchString(strings.Join(strings.Fields(prose), " ")), names: readLines(commandsIn(prose))}
	for _, paragraph := range paragraphsOf(prose) {
		if !anError.MatchString(paragraph) {
			continue
		}
		told := &recipe{back: goBack.MatchString(paragraph)}
		if !told.back && !again.MatchString(paragraph) {
			continue
		}
		for _, l := range readLines(commandsIn(paragraph)) {
			if strings.HasPrefix(l.text, "docker rename dsforms") {
				told.undo = append(told.undo, l)
			}
		}
		s.told = told
	}
	return s
}

// recipeAfter is the last one in the words between a block and the next one.
func recipeAfter(steps []step, block int) (told *recipe) {
	for _, s := range steps[block+1:] {
		if s.commands != nil {
			break
		}
		if s.told != nil {
			told = s.told
		}
	}
	return told
}

// reader follows a guide.
type reader struct {
	*walk // nil with Compose, where only Docker knows what happens
	ways
	own      string // the name of the container, before the upgrade
	rule     string // and what starts it
	old      bool   // types docker-compose, the old one
	breaks   int    // the line that answers with an error, counted from 0
	typed    int
	plan     []string
	problems []string
}

func newReader(w ways, own string, removes bool, breaks int) *reader {
	one := &box{running: true, rule: "always", removes: removes, image: oldImage}
	if removes {
		one.rule = "no" // Docker takes only one of the two
	}
	return &reader{ways: w, own: own, rule: one.rule, breaks: breaks, walk: &walk{boxes: map[string]*box{own: one}, files: map[string]bool{}}}
}

func (r *reader) note(what, line string) { r.plan = append(r.plan, what+"\t"+line) }

func (r *reader) wrong(format string, args ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

// types one line, and returns its error.
func (r *reader) types(l typedLine) string {
	fails := r.typed == r.breaks
	r.typed++
	answer := ""
	if r.walk != nil {
		answer = r.does(l, fails)
	}
	command := l.text
	if r.old {
		command = strings.ReplaceAll(command, "docker compose", "docker-compose")
	}
	switch {
	case fails:
		r.note("breaks", command)
		return "an error"
	case answer != "":
		r.note("error", command)
	default:
		r.note("type", command)
	}
	return answer
}

// follow takes the steps. It returns false when the guide sent the reader back.
func (r *reader) follow(steps []step) bool {
	for i := 0; i < len(steps); i++ {
		s := steps[i]
		if r.walk != nil && s.commands == nil {
			r.reads(s)
			continue
		}
		for n := 0; n < len(s.commands); n++ {
			l := s.commands[n]
			if r.old && r.downFirst && strings.Contains(l.text, " up ") {
				r.note("type", "docker-compose down")
			}
			answer := r.types(l)
			if answer == "" || r.mayBeGone && l.verb == "rm" && strings.HasPrefix(answer, noContainer) {
				continue
			}
			if answer != "an error" {
				r.wrong("%s: %s", answer, l.text)
				return true
			}
			if !l.changes {
				n-- // the rule at the top: put it right, and type the line again
				continue
			}
			told := recipeAfter(steps, i)
			if told == nil {
				r.wrong("after an error, the words below the block do not say to type it again or to go back: %s", l.text)
				return true
			}
			for _, undo := range told.undo {
				r.types(undo)
			}
			if told.back {
				return false
			}
			n = -1
		}
	}
	return true
}

// reads does what the words say: look, or give the container the name for the
// upgrade, or its own name again.
func (r *reader) reads(s step) {
	if s.looks {
		r.looks()
	}
	if r.own == "dsforms" {
		return
	}
	for _, l := range s.names {
		if l.verb == "rename" && len(l.plain) == 2 && (l.plain[0] == "dsforms" && l.plain[1] == r.own || l.plain[0] == r.own && l.plain[1] == "dsforms" && r.boxes[r.own] != nil) {
			for r.types(l) == "an error" { // the line again
			}
		}
	}
}

// looks: one container runs, and it alone starts with the computer.
func (r *reader) looks() {
	r.seen = true
	running := ""
	for _, name := range slices.Sorted(maps.Keys(r.boxes)) {
		switch b := r.boxes[name]; {
		case b.running:
			running += name
			if b.rule != r.rule {
				r.wrong("%s starts with the computer: %q, and the one before it: %q", name, b.rule, r.rule)
			}
			r.note("look", map[bool]string{true: "new", false: "old"}[strings.HasPrefix(b.image, newImage)])
		case b.rule != "no":
			r.wrong("%s starts again with the computer, beside the other", name)
		}
	}
	if r.boxes[running] == nil {
		r.wrong("the containers that run when the reader looks: %q", running)
	}
}

// ends: one container of this image is left, with the name it had, and no file
// with the secret key.
func (r *reader) ends(image string) {
	if b := r.boxes[r.own]; b == nil || len(r.boxes) != 1 || !b.running || b.rule != r.rule || !strings.HasPrefix(b.image, image) {
		r.wrong("at the end there is %s; want %s alone, running, from %s", r.is(), r.own, image)
	}
	if len(r.files) > 0 {
		r.wrong("at the end the secret key is still in %q", slices.Sorted(maps.Keys(r.files)))
	}
	r.note("end", map[bool]string{true: "new", false: "old"}[image == newImage])
}

// ways are the steps for one container: forward until the new one runs, the one
// that removes the old one, and back, where the block that makes the old one
// again is for a reader who has none.
type ways struct {
	forward, clean, back []step
	mayBeGone            bool // the guide says that docker rm may find nothing
	downFirst            bool // and that the old docker-compose needs a down
}

func waysOf(guide string) (w ways) {
	_, at := partOf(guide, copyPart)
	section, _ := partOf(guide, runPart)
	w.mayBeGone = strings.Contains(strings.ToLower(guide), strings.ToLower(noContainer))
	w.downFirst = strings.Contains(guide, "`docker-compose down`")
	for _, s := range append([]step{readWords(guide[:max(at, 0)])}, stepsOf(section)...) {
		if len(w.clean) > 0 || s.has("rm") {
			w.clean = append(w.clean, s)
		} else {
			w.forward = append(w.forward, s)
		}
	}
	section, _ = partOf(guide, backPart)
	section, _ = partOf(section, containerPart)
	w.back = stepsOf(section)
	return w
}

func (r *reader) hasOld() bool { return r.boxes["dsforms-old"] != nil }

func (r *reader) goesBack() {
	r.follow(slices.DeleteFunc(slices.Clone(r.back), func(s step) bool { return s.has("create") && r.hasOld() }))
	r.ends(oldImage)
}

func (r *reader) goesForward(clean bool) {
	for r.follow(r.forward[:1]); ; r.follow(r.forward[:1]) {
		r.note("copy", "") // T12-docker.sh makes it, once
		if r.follow(r.forward[1:]) {
			break
		}
		r.goesBack()
	}
	if clean {
		r.follow(r.clean)
		r.ends(newImage)
	}
}

// rounds begin and end with the old version.
var rounds = map[string]func(*reader){
	"back before the old one is removed": func(r *reader) { r.goesForward(false); r.goesBack() },
	"back after the old one is removed":  func(r *reader) { r.goesForward(true); r.goesBack() },
	"forward to stay": func(r *reader) {
		r.goesForward(false)
		r.goesBack()
		r.goesForward(true)
		r.goesBack()
		r.goesForward(true)
	},
}

// ownNameIn is the guide's example of a container with another name.
func ownNameIn(guide string) string {
	for _, command := range commandsIn(guide) {
		if m := ownName.FindStringSubmatch(command); m != nil {
			return m[1]
		}
	}
	return ""
}

// journeys walks each round for each reader: without an error, and then once for
// each line, with an error there. It returns what goes wrong, and the plans.
func journeys(guide string) ([]string, map[string][]string) {
	var problems []string
	w, plans := waysOf(guide), map[string][]string{}
	has := func(steps []step, verb string) int {
		return slices.IndexFunc(steps, func(s step) bool { return s.has(verb) })
	}
	if len(w.clean) == 0 || has(w.forward, "create") < 0 || has(w.back, "create") < 0 || has(w.back, "start") <= has(w.back, "create") {
		return []string{"it needs, for one container: forward, a block that removes the old one after the others; to go back, first a block that makes dsforms-old again, for a reader who has none, then one block that starts it, for everybody"}, plans
	}
	own := ownNameIn(guide)
	if own == "" {
		problems = append(problems, "it has no line like `docker rename web dsforms` for a container with another name")
		own = "dsforms"
	}
	seen := map[string]bool{}
	for _, round := range slices.Sorted(maps.Keys(rounds)) {
		for _, name := range slices.Compact([]string{"dsforms", own}) {
			for _, removes := range []bool{false, true} {
				for breaks, lines := -1, 0; breaks < lines; breaks++ {
					r := newReader(w, name, removes, breaks)
					rounds[round](r)
					if breaks < 0 {
						lines = r.typed
					}
					for _, problem := range append(r.problems, r.unsafe...) {
						if !seen[problem] {
							seen[problem] = true
							problems = append(problems, fmt.Sprintf("%s (container %s, --rm %v, error at line %d): %s", round, name, removes, breaks+1, problem))
						}
					}
					plans[strings.Join([]string{strings.ReplaceAll(round, " ", "-"), name, map[bool]string{true: "rm", false: "stays"}[removes], fmt.Sprintf("%02d", breaks+1)}, ".")] = r.plan
				}
			}
		}
	}
	return append(problems, wrongWay(w)...), plans
}

// wrongWay: whoever has dsforms-old and makes it again, or has none and starts
// it, meets an error at once, and nothing has changed.
func wrongWay(w ways) (problems []string) {
	for _, clean := range []bool{false, true} {
		r := newReader(w, "dsforms", false, -1)
		r.goesForward(clean)
		before := r.is()
		block := w.back[slices.IndexFunc(w.back, func(s step) bool { return s.has("create") != clean && (s.has("create") || s.has("start")) })]
		if !slices.ContainsFunc(block.commands, func(l typedLine) bool { return r.types(l) != "" }) || r.is() != before {
			problems = append(problems, fmt.Sprintf("going back with the wrong block, when dsforms-old is there: %v, changes %s to %s", !clean, before, r.is()))
		}
	}
	return problems
}

// composeWaysOf are the steps of one kind of Compose install. A second block
// that starts it, in the section for going back, is for coming forward again.
func composeWaysOf(guide string, part *regexp.Regexp) (w ways) {
	w.downFirst = strings.Contains(guide, "`docker-compose down`")
	section, _ := partOf(guide, part)
	w.forward = stepsOf(section)
	section, _ = partOf(guide, backPart)
	section, _ = partOf(section, part)
	w.back, w.clean = stepsOf(section), w.forward
	ups := []int{}
	for i, s := range w.back {
		if slices.ContainsFunc(s.commands, func(l typedLine) bool { return strings.HasPrefix(l.text, "docker compose up ") }) {
			ups = append(ups, i)
		}
	}
	if len(ups) > 1 {
		w.back, w.clean = w.back[:ups[1]], w.back[ups[1]:]
	}
	return w
}

// composed walks one kind of Compose install forward, back and forward again.
// The lines "file" are for the reader's editor.
func composed(w ways, old bool, breaks int) *reader {
	r := &reader{ways: w, old: old, breaks: breaks}
	goesBack := func() {
		r.note("file", "old")
		r.follow(w.back)
		r.note("look", "old")
	}
	r.note("file", "new")
	for !r.follow(w.forward) {
		goesBack()
		r.note("file", "new")
	}
	r.note("look", "new")
	goesBack()
	r.note("file", "new")
	for !r.follow(w.clean) {
		goesBack()
		r.note("file", "new")
	}
	r.note("look", "new")
	return r
}

// composePlans has every line of both kinds with an error once, and one plan
// with the old docker-compose.
func composePlans(guide string) (problems []string, plans map[string][]string) {
	plans = map[string][]string{}
	for name, part := range map[string]*regexp.Regexp{"image": composePart, "source": sourcePart} {
		w := composeWaysOf(guide, part)
		if name == "image" {
			plans["compose-old.image.00"] = composed(w, true, -1).plan
		}
		for breaks, lines := -1, 0; breaks < lines; breaks++ {
			r := composed(w, false, breaks)
			if breaks < 0 {
				lines = r.typed
			}
			for _, problem := range r.problems {
				problems = append(problems, name+": "+problem)
			}
			plans[fmt.Sprintf("compose.%s.%02d", name, breaks+1)] = r.plan
		}
	}
	slices.Sort(problems)
	return slices.Compact(problems), plans
}

// TestNoStepOfTheGuideLosesTheData is GRD-R9 and GRD-AC15: the old container
// stays until the reader has seen the messages in the new one, the two never run
// together, and an error at any line leaves a next step that works. With
// T12_PLANS set to a folder it writes there what each reader typed.
func TestNoStepOfTheGuideLosesTheData(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	problems, plans := journeys(guide)
	more, compose := composePlans(guide)
	for _, problem := range append(problems, more...) {
		t.Errorf("GRD-R9 %s", problem)
	}
	if folder := os.Getenv("T12_PLANS"); folder != "" {
		maps.Copy(plans, compose)
		for name, lines := range plans {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	matches(t, guide, "GRD-R9", "that docker rm may answer that there is no such container", `(?i)\bno such container\b`, "`docker rm`")
	matches(t, guide, "GRD-R9", "never to run both on the same data", `(?i)\b(?:never|do not|don't|must not)\b`, `(?i)\bboth\b`, `(?i)\bsame (?:data|time)\b|\bat once\b|\btogether\b`)
	matches(t, guide, "GRD-R9", "why the file with the settings is deleted", `formward\.env`, `(?i)\b(?:delete|remove)`, `(?i)\bsecret\b|SECRET_KEY`)
}

// optionLines are the templates that print the options of a container, or its
// restart rule alone.
func optionLines(text string) (templates []string) {
	for _, m := range regexp.MustCompile(`docker inspect (?:-f|--format)[ =]'([^']*(?:PortBindings|RestartPolicy)[^']*)'`).FindAllStringSubmatch(text, -1) {
		templates = append(templates, m[1])
	}
	return templates
}

// printed is what docker inspect prints with a template for this HostConfig.
func printed(line, hostConfig string) (string, error) {
	read, err := template.New("").Parse(line)
	if err != nil {
		return "", err
	}
	var container any
	d := json.NewDecoder(strings.NewReader(`{"HostConfig":` + hostConfig + `}`))
	d.UseNumber() // as Docker reads it
	if err := d.Decode(&container); err != nil {
		return "", err
	}
	var out strings.Builder
	err = read.Execute(&out, container)
	return strings.Join(strings.Fields(strings.NewReplacer("[", "", "]", "", `"`, "").Replace(out.String())), " "), err
}

// hostConfigs are what docker inspect has for a container, and its options.
var hostConfigs = map[string]string{
	`{"PortBindings":{"8080/tcp":[{"HostIp":"","HostPort":"8080"}]},"RestartPolicy":{"Name":"no","MaximumRetryCount":0},"NetworkMode":"bridge"}`:                                        "-p 8080:8080/tcp --restart no --network bridge",
	`{"PortBindings":{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"80"}]},"RestartPolicy":{"Name":"always","MaximumRetryCount":0},"NetworkMode":"web"}`:                                "-p 127.0.0.1:80:8080/tcp --restart always --network web",
	`{"PortBindings":{"8080/tcp":[{"HostIp":"::1","HostPort":"81"},{"HostIp":"","HostPort":"82"}]},"RestartPolicy":{"Name":"on-failure","MaximumRetryCount":5},"NetworkMode":"bridge"}`: "-p ::1:81:8080/tcp -p 82:8080/tcp --restart on-failure:5 --network bridge",
	`{"PortBindings":{},"RestartPolicy":{"Name":"unless-stopped","MaximumRetryCount":0},"NetworkMode":"host"}`:                                                                          "--restart unless-stopped --network host",
}

// TestTheNewContainerGetsTheOldOnesOptions is GRD-R9: ports with an address in
// front, more than one, an IPv6 one, a restart rule with a number, and a network.
func TestTheNewContainerGetsTheOldOnesOptions(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	lines := optionLines(guide)
	if len(lines) == 0 {
		t.Error("GRD-R9 the guide does not print the options of the old container")
	}
	for _, line := range lines {
		for hostConfig, want := range hostConfigs {
			if !strings.Contains(line, "PortBindings") {
				want = regexp.MustCompile(`--restart (\S+)`).FindStringSubmatch(want)[1]
			}
			if got, err := printed(line, hostConfig); err != nil || got != want {
				t.Errorf("GRD-R9 it prints %q (%v), want %q, with %s", got, err, want, line)
			}
		}
	}
	// What a person has to put in by hand cannot be typed as it stands, and a
	// variable with several options in it is one word in zsh, which Macs have.
	for _, command := range commandsIn(guide) {
		plain := regexp.MustCompile(`'[^']*'`).ReplaceAllString(command, "''")
		if strings.HasPrefix(command, "docker create ") && regexp.MustCompile(` <[^(]| "?\$[\w{]| [A-Z]+ | …`).MatchString(plain) {
			t.Errorf("GRD-R9 this does not work as it is typed: %s", command)
		}
	}
	sections := []string{}
	for _, part := range []*regexp.Regexp{runPart, backPart} {
		section, _ := partOf(guide, part)
		sections = append(sections, section)
	}
	for i, section := range sections {
		if !slices.ContainsFunc(commandsIn(section), regexp.MustCompile(`^docker inspect (?:-f|--format)[ =]'\{\{range \.Config\.Env\}\}\{\{println \.\}\}\{\{end\}\}' \S+ > \S*formward\.env$`).MatchString) {
			t.Errorf("GRD-R9 %s has no command that writes the settings to formward.env", []string{"the way forward", "the way back"}[i])
		}
	}
}

// goodSteps is a guide that does it right, for the test of the test.
const goodSteps = `# Up

Another name? Type ~docker rename web dsforms~.

## Make a copy

## One container, started with docker run

~~~bash
ENV dsforms > formward.env
docker rename dsforms dsforms-old
docker create --name dsforms --volumes-from dsforms-old --env-file formward.env $(docker inspect -f 'PortBindings (y)' dsforms-old) NEW:latest
~~~

After an error, type ~docker rename dsforms-old dsforms~, and then these lines again.

~~~bash
docker update --restart no dsforms-old
docker stop dsforms-old
docker start dsforms
~~~

After an error, see "Go back".

Sign in. Are your messages there?

~~~bash
docker rm dsforms-old
rm formward.env
~~~

"No such container" is fine. Then ~docker rename dsforms web~.

## Compose with the image

~~~bash
docker compose pull
docker compose up -d
~~~

After an error, go back.

## Compose with the source

~~~bash
git pull
docker compose up -d --build
~~~

After an error, go back.

## Go back

### One container

Another name? Type ~docker rename web dsforms~. No dsforms-old?

~~~bash
ENV dsforms > formward.env
docker create --name dsforms-old --volumes-from dsforms --env-file formward.env $(docker inspect -f 'PortBindings' dsforms) OLD:1.1.0
~~~

After an error, type both again.

~~~bash
docker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' dsforms) dsforms-old
docker stop dsforms
docker rename dsforms dsforms-new
docker rename dsforms-old dsforms
docker start dsforms
docker update --restart no dsforms-new
~~~

After an error, type ~docker rename dsforms dsforms-old~ and ~docker rename dsforms-new dsforms~, then these lines again.

Sign in: the messages are there.

~~~bash
docker rm dsforms-new
rm formward.env
~~~

Then ~docker rename dsforms web~.

### Compose with the image

~~~bash
docker compose up -d
~~~

After an error, type it again.

### Compose with the source

~~~bash
git checkout v1.3.0
docker compose up -d --build
~~~

After an error, type both again.
`

// TestAStepThatLosesTheDataIsSeen breaks good steps in each way that matters.
func TestAStepThatLosesTheDataIsSeen(t *testing.T) {
	t.Parallel()
	good := strings.NewReplacer("~~~", "```", "~", "`", "NEW", newImage, "OLD", oldImage, "ENV", "docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}'").Replace(goodSteps)
	all := func(guide string) []string {
		one, _ := journeys(guide)
		more, _ := composePlans(guide)
		return append(one, more...)
	}
	if problems := all(good); len(problems) > 0 {
		t.Fatalf("good steps have problems:\n%s", strings.Join(problems, "\n"))
	}
	undoBack := "type `docker rename dsforms dsforms-old` and `docker rename dsforms-new dsforms`, then these lines again"
	for what, change := range map[string][3]string{
		"nobody looks":                       {"Sign in. Are your messages there?", "Fine.", "nobody has looked yet whether the messages are there: docker rm dsforms-old"},
		"nobody looks after going back":      {"Sign in: the messages are there.", "", "nobody has looked yet whether the messages are there: docker rm dsforms-new"},
		"both run":                           {"docker stop dsforms-old\n", "", "dsforms-old and dsforms run on the same data"},
		"the old one starts again":           {"docker update --restart no dsforms-old\n", "", "dsforms-old starts again with the computer"},
		"the new one starts again":           {"docker update --restart no dsforms-new\n", "", "dsforms-new starts again with the computer"},
		"nothing starts after a restart":     {"docker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' dsforms) dsforms-old\n", "", "dsforms starts with the computer: \"no\""},
		"the old one goes first":             {"docker create --name dsforms --vol", "docker rm dsforms-old\ndocker create --name dsforms --vol", "it needs, for one container"},
		"the data by hand":                   {"--volumes-from dsforms-old", "-v dsforms_data:/data", "it does not take the data over"},
		"the data of nobody":                 {"--volumes-from dsforms-old", "--volumes-from formward", "No such container: formward"},
		"no settings":                        {"--env-file formward.env ", "", "no step wrote the settings \"\""},
		"settings nobody wrote":              {"' dsforms > formward.env", "' dsforms", "no step wrote the settings \"formward.env\""},
		"the key stays":                      {"docker rm dsforms-old\nrm formward.env\n", "docker rm dsforms-old\n", "the secret key is still in"},
		"the old one stays":                  {"docker rm dsforms-old\n", "", "it needs, for one container"},
		"back to the new image":              {oldImage + ":1.1.0", newImage, "want dsforms alone, running, from " + oldImage},
		"started at once, beside the other":  {"docker create", "docker run -d", "it needs, for one container"},
		"no line for another name":           {"Another name? Type `docker rename web dsforms`.\n\n## Make", "## Make", "No such container: dsforms: docker inspect"},
		"another name, not given back":       {"Then `docker rename dsforms web`.\n\n## Compose", "\n\n## Compose", "want web alone, running, from " + newImage},
		"another name, going back":           {"Another name? Type `docker rename web dsforms`. No", "No", "No such container: dsforms:"},
		"another name, not given after back": {"Then `docker rename dsforms web`.\n\n### Compose", "\n\n### Compose", "want web alone, running, from " + oldImage},
		"no way out of the first block":      {"After an error, type `docker rename dsforms-old dsforms`, and then these lines again.", "", "to go back: docker create --name dsforms "},
		"a way out that leaves the name":     {"type `docker rename dsforms-old dsforms`, and then", "type", "No such container: dsforms:"},
		"no way out of the second block":     {"After an error, see \"Go back\".", "", "to go back: docker stop dsforms-old"},
		"a way out that cannot work":         {"After an error, see \"Go back\".", "After an error, type `docker rename dsforms-old dsforms`, and then these lines again.", "No such container: dsforms-old: docker update --restart no"},
		"no way out of going back":           {undoBack, "stop", "to go back: docker start dsforms"},
		"going back again, with new names":   {undoBack, "type these lines again", "at the end there is dsforms-new"},
		"half of the way out of going back":  {"`docker rename dsforms dsforms-old` and ", "", "No such container: dsforms-old: docker update"},
		"a rule that is lost by going again": {"docker start dsforms\ndocker update --restart no dsforms-new", "docker update --restart no dsforms-new\ndocker start dsforms", "dsforms starts with the computer: \"no\""},
		"the wrong block changes something":  {"docker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' dsforms) dsforms-old\ndocker stop dsforms\n", "docker stop dsforms\ndocker update --restart $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' dsforms) dsforms-old\n", "going back with the wrong block"},
		"no word that it may be gone":        {"\"No such container\" is fine.", "", "No such container: dsforms-old: docker rm dsforms-old"},
		"no way out with Compose":            {"docker compose pull\ndocker compose up -d\n```\n\nAfter an error, go back.", "docker compose pull\ndocker compose up -d\n```\n", "to go back: docker compose up -d"},
		"no way out of the source":           {"git checkout v1.3.0\ndocker compose up -d --build\n```\n\nAfter an error, type both again.", "git checkout v1.3.0\ndocker compose up -d --build\n```\n", "to go back: git checkout v1.3.0"},
	} {
		text := strings.Replace(good, change[0], change[1], 1)
		if text == good {
			t.Fatalf("%s: nothing was changed", what)
		}
		if problems := all(text); !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, change[2]) }) {
			t.Errorf("%s: want a problem with %q, got:\n%s", what, change[2], strings.Join(problems, "\n"))
		}
	}
	want := []string{"docker", "create", "--env-file", "a.env", "$(docker inspect -f '{{x (y) }} -p' b)", "--name='c d'", `"e f"`}
	if got := wordsOf(strings.Join(want, " ")); !slices.Equal(got, want) {
		t.Errorf("the words are %q, want %q", got, want)
	}
	for _, line := range []string{
		`{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}} --network {{.HostConfig.NetworkMode}}`,
		`{{range $p,$b := .HostConfig.PortBindings}}{{range $b}}-p {{.HostPort}}:{{$p}} {{end}}{{end}}--restart {{.HostConfig.RestartPolicy.Name}}{{if eq .HostConfig.RestartPolicy.Name "on-failure"}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}}{{end}} --network {{.HostConfig.NetworkMode}}`,
	} {
		same := 0
		for hostConfig, want := range hostConfigs {
			if got, err := printed(line, hostConfig); err == nil && got == want {
				same++
			}
		}
		if same == 0 || same == len(hostConfigs) {
			t.Errorf("%d of %d containers keep their options, and this line loses some: %s", same, len(hostConfigs), line)
		}
	}
}
