package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template"
)

// The steps of the guide for one container, taken one after another without
// Docker: which containers there are, which one runs, and who still has the
// data. T12-docker.sh types the same steps on real ones.

var containerPart = regexp.MustCompile(`(?i)one container`)

// box is one container on the reader's computer. Each has the data.
type box struct {
	running, starts bool // starts: with the computer
	removes         bool // itself, when it stops (--rm)
	image           string
}

// walk is where the reader is.
type walk struct {
	boxes    map[string]*box
	files    map[string]bool // written by a command, with the secret key in it
	seen     bool            // the reader was told to look since the last start
	problems []string
}

func newWalk(removes bool) *walk {
	return &walk{boxes: map[string]*box{"dsforms": {running: true, starts: !removes, removes: removes, image: oldImage}}, files: map[string]bool{}}
}

func (w *walk) wrong(command, format string, args ...any) {
	w.problems = append(w.problems, fmt.Sprintf(format, args...)+": "+command)
}

// wordsOf splits a command as a shell does: a text in quotes and a $(…) are one
// word each.
func wordsOf(command string) (words []string) {
	return shellWord.FindAllString(command, -1)
}

var shellWord = regexp.MustCompile(`(?:"(?:\$\([^()]*(?:\([^()]*\)[^()]*)*\)|[^"])*"|\$\((?:'[^']*'|[^()'])*\)|'[^']*'|[^\s"'])+`)

// does takes one step.
func (w *walk) does(command string) {
	words := wordsOf(command)
	for _, inner := range regexp.MustCompile(`\$\((docker inspect (?:'[^']*'|[^()'])*)\)`).FindAllStringSubmatch(command, -1) {
		w.does(inner[1])
	}
	if words[0] == "rm" {
		for _, file := range words[1:] {
			if !w.files[strings.TrimPrefix(file, "./")] && !strings.HasPrefix(file, "-") {
				w.wrong(command, "no step wrote %s", file)
			}
			delete(w.files, strings.TrimPrefix(file, "./"))
		}
		return
	}
	if words[0] != "docker" || len(words) < 3 {
		return
	}
	// The plain words, and the values of the options that matter here.
	values, plain := map[string]string{}, []string{}
	for i := 2; i < len(words); i++ {
		switch name, value, joined := strings.Cut(words[i], "="); {
		case words[i] == ">":
			i++
			w.files[strings.TrimPrefix(words[i], "./")] = true
		case joined && strings.HasPrefix(name, "--"):
			values[name] = value
		case slices.Contains([]string{"--name", "--volumes-from", "--env-file", "--restart", "-f", "--format", "-t", "--time", "-e", "-p", "-v", "--network"}, words[i]) && i+1 < len(words):
			values[words[i]] = words[i+1]
			i++
		case !strings.HasPrefix(words[i], "-") && !strings.HasPrefix(words[i], "$("):
			plain = append(plain, words[i])
		}
	}
	box1 := func(name string) *box {
		if w.boxes[name] == nil {
			w.wrong(command, "there is no container %s", name)
			return &box{}
		}
		return w.boxes[name]
	}
	start := func(name string) {
		for other, b := range w.boxes {
			if other != name && b.running {
				w.wrong(command, "%s and %s run on the same data", other, name)
			}
			if other != name && b.starts {
				w.wrong(command, "%s starts again with the computer, beside %s", other, name)
			}
		}
		box1(name).running, w.seen = true, false
	}
	switch words[1] {
	case "inspect", "exec":
		box1(plain[0])
	case "create", "run":
		name, from := values["--name"], values["--volumes-from"]
		if w.boxes[name] != nil {
			w.wrong(command, "there is a container %s already", name)
		}
		if from == "" {
			w.wrong(command, "it does not take the data over from the other container")
		} else {
			box1(from)
		}
		if file := strings.TrimPrefix(values["--env-file"], "./"); !w.files[file] {
			w.wrong(command, "no step wrote the settings %q", file)
		}
		if plain == nil {
			w.wrong(command, "it names no image")
			plain = []string{""}
		}
		w.boxes[name] = &box{image: plain[0], starts: true}
		if words[1] == "run" {
			start(name)
		}
	case "start":
		start(plain[0])
	case "stop":
		b := box1(plain[0])
		b.running = false
		if b.removes {
			delete(w.boxes, plain[0])
		}
	case "update":
		if b := w.boxes[plain[0]]; b != nil {
			b.starts = values["--restart"] != "no"
		} else {
			box1(plain[0])
		}
	case "rename":
		b := box1(plain[0])
		delete(w.boxes, plain[0])
		if w.boxes[plain[1]] != nil {
			w.wrong(command, "there is a container %s already", plain[1])
		}
		w.boxes[plain[1]] = b
	case "rm":
		if box1(plain[0]).running {
			w.wrong(command, "it still runs")
		}
		if !w.seen {
			w.wrong(command, "nobody has looked yet whether the messages are there")
		}
		delete(w.boxes, plain[0])
		if !slices.ContainsFunc(slices.Collect(maps.Values(w.boxes)), func(b *box) bool { return b.running }) {
			w.wrong(command, "no other container has the data")
		}
	}
}

// step is one piece of a section: words, or a block to type.
type step struct {
	prose    string
	commands []string
}

func stepsOf(section string) (steps []step) {
	at := 0
	for _, m := range fence.FindAllStringIndex(section, -1) {
		steps = append(steps, step{prose: section[at:m[0]]})
		if commands := commandsIn(section[m[0]:m[1]]); len(commands) > 0 {
			steps = append(steps, step{commands: commands})
		}
		at = m[1]
	}
	return append(steps, step{prose: section[at:]})
}

func (s step) has(verb string) bool {
	return slices.ContainsFunc(s.commands, func(c string) bool { return strings.HasPrefix(c, "docker "+verb+" ") })
}

var looks = regexp.MustCompile(`(?i)sign(?:ed)? in\b(?:[^.]|\.\s)*\bmessages?\b|\bmessages?\b(?:[^.]|\.\s)*\bsign(?:ed)? in\b`)

// takes walks through the steps, and returns what is wrong with the last end of
// it: one container, with the data, that starts with the computer.
func (w *walk) takes(steps []step) *walk {
	for _, s := range steps {
		if looks.MatchString(strings.Join(strings.Fields(s.prose), " ")) {
			w.seen = true
		}
		for _, command := range s.commands {
			w.does(command)
		}
	}
	running := 0
	for name, b := range w.boxes {
		if b.running {
			running++
			if !b.starts && !b.removes {
				w.wrong("at the end", "%s does not start with the computer", name)
			}
		}
	}
	if running != 1 {
		w.wrong("at the end", "%d containers run", running)
	}
	return w
}

// only says what is wrong unless one container of this image is left, under the
// name that scheduled commands have, and no file with the secret key.
func (w *walk) only(image string) *walk {
	names := slices.Sorted(maps.Keys(w.boxes))
	if !slices.Equal(names, []string{"dsforms"}) || !strings.HasPrefix(w.boxes["dsforms"].image, image) {
		w.wrong("at the end", "the containers are %q, want dsforms alone, from %s", names, image)
	}
	if len(w.files) > 0 {
		w.wrong("at the end", "the secret key is still in %q", slices.Sorted(maps.Keys(w.files)))
	}
	return w
}

// waysOf are the ways for one container: forward until both are there, the step
// that removes the old one, and back before and after that step.
func waysOf(guide string) (forward, clean, before, after []step) {
	section, _ := partOf(guide, runPart)
	for _, s := range stepsOf(section) {
		if len(clean) > 0 || s.has("rm") {
			clean = append(clean, s)
		} else {
			forward = append(forward, s)
		}
	}
	back, _ := partOf(guide, backPart)
	section, _ = partOf(back, containerPart)
	for _, s := range stepsOf(section) {
		if len(after) > 0 || s.has("create") || s.has("inspect") || s.has("pull") || s.has("run") {
			after = append(after, s)
		} else {
			before = append(before, s)
		}
	}
	return
}

// guideProblems walks every way through the guide.
func guideProblems(guide string) (problems []string) {
	forward, clean, before, after := waysOf(guide)
	if len(clean) == 0 || len(after) == 0 || !slices.ContainsFunc(before, func(s step) bool { return s.has("start") }) {
		return []string{"it needs, for one container: a block that removes the old one after the others; and to go back, a block that starts the old one again, then the blocks that make it anew"}
	}
	// Each way ends as it began, with one container called dsforms, so the next
	// one starts from there.
	ways := map[string]func(w *walk){
		"forward": func(w *walk) { w.takes(forward); w.takes(clean).only(newImage) },
		"back before the old one is removed, and forward again": func(w *walk) {
			w.takes(forward)
			w.takes(before).only(oldImage)
			w.takes(forward)
			w.takes(clean).only(newImage)
		},
		"back after it is removed, and forward again": func(w *walk) {
			w.takes(forward)
			w.takes(clean)
			w.takes(after).only(oldImage + ":")
			w.takes(forward)
			w.takes(clean).only(newImage)
		},
	}
	for _, name := range slices.Sorted(maps.Keys(ways)) {
		w := newWalk(false)
		ways[name](w)
		for _, problem := range w.problems {
			problems = append(problems, name+": "+problem)
		}
	}
	return problems
}

// TestNoStepOfTheGuideLosesTheData is GRD-R9 and GRD-AC15: the old container
// stays until the reader has seen the messages in the new one, the two never run
// together, and one that is left starts with the computer.
func TestNoStepOfTheGuideLosesTheData(t *testing.T) {
	t.Parallel()
	guide := contentOf(t, "docs/upgrading.md")
	for _, problem := range guideProblems(guide) {
		t.Errorf("GRD-R9 %s", problem)
	}

	forward, _, _, _ := waysOf(guide)
	w := newWalk(true).takes(forward)
	for _, problem := range w.problems {
		t.Errorf("GRD-R9 started with --rm: %s", problem)
	}
	matches(t, guide, "GRD-R9", "what is different for a container that was started with --rm", `--rm\b`)
	matches(t, guide, "GRD-R9", "never to run both on the same data", `(?i)\b(?:never|do not|don't|must not)\b`, `(?i)\bboth\b`, `(?i)\bsame (?:data|time)\b|\bat once\b|\btogether\b`)
	matches(t, guide, "GRD-R9", "why the file with the settings is deleted", `formward\.env`, `(?i)\b(?:delete|remove)`, `(?i)\bsecret\b|SECRET_KEY`)
}

// optionLines are the templates that print the options of a container.
func optionLines(text string) (templates []string) {
	for _, m := range regexp.MustCompile(`docker inspect (?:-f|--format)[ =]'([^']*PortBindings[^']*)'`).FindAllStringSubmatch(text, -1) {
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

// goodSteps is one way to do it right, for the test of the test.
const goodSteps = `# Up

## Two: one container, started with docker run

~~~bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker rename dsforms dsforms-old
docker create --name dsforms --volumes-from dsforms-old --env-file formward.env $(docker inspect -f 'x (y)' dsforms-old) NEW:latest
~~~

~~~bash
docker update --restart no dsforms-old
docker stop dsforms-old
docker start dsforms
~~~

Sign in. Are your messages there?

~~~bash
docker rm dsforms-old
rm formward.env
~~~

## Go back

### One container

~~~bash
docker stop dsforms
docker rename dsforms dsforms-new
docker rename dsforms-old dsforms
docker update --restart no dsforms-new
docker update --restart unless-stopped dsforms
docker start dsforms
~~~

Sign in: the messages are there.

~~~bash
docker rm dsforms-new
rm formward.env
~~~

If you removed it:

~~~bash
docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' dsforms > formward.env
docker rename dsforms dsforms-new
docker create --name dsforms --volumes-from dsforms-new --env-file formward.env $(docker inspect -f 'x' dsforms-new) OLD:1.1.0
docker update --restart no dsforms-new
docker stop dsforms-new
docker start dsforms
~~~

Look whether you can sign in and your messages are there.

~~~bash
docker rm dsforms-new
rm formward.env
~~~
`

// TestAStepThatLosesTheDataIsSeen breaks good steps in each way that matters.
func TestAStepThatLosesTheDataIsSeen(t *testing.T) {
	t.Parallel()
	good := strings.NewReplacer("~~~", "```", "NEW", newImage, "OLD", oldImage).Replace(goodSteps)
	if problems := guideProblems(good); len(problems) > 0 {
		t.Fatalf("good steps have problems:\n%s", strings.Join(problems, "\n"))
	}
	forward, _, _, _ := waysOf(good)
	if w := newWalk(true).takes(forward); len(w.problems) > 0 {
		t.Errorf("good steps, started with --rm, have problems: %q", w.problems)
	}
	for what, change := range map[string][2]string{
		"nobody looks":                      {"Sign in. Are your messages there?", "Fine."},
		"nobody looks after going back":     {"Look whether you can sign in and your messages are there.", ""},
		"both run":                          {"docker stop dsforms-old\n", ""},
		"the old one starts again":          {"docker update --restart no dsforms-old\n", ""},
		"the new one starts again":          {"docker update --restart no dsforms-new\ndocker update --restart unless", "docker update --restart unless"},
		"nothing starts after a restart":    {"docker update --restart unless-stopped dsforms\n", ""},
		"the old one goes first":            {"docker create --name dsforms --vol", "docker rm dsforms-old\ndocker create --name dsforms --vol"},
		"the data by hand":                  {"--volumes-from dsforms-old", "-v dsforms_data:/data"},
		"the data of nobody":                {"--volumes-from dsforms-old", "--volumes-from formward"},
		"no settings":                       {"--env-file formward.env ", ""},
		"settings nobody wrote":             {"' dsforms > formward.env", "' dsforms"},
		"the key stays":                     {"docker rm dsforms-old\nrm formward.env\n", "docker rm dsforms-old\n"},
		"the old one stays":                 {"docker rm dsforms-old\n", "docker inspect dsforms-old\n"},
		"the name of the schedule is gone":  {"docker rm dsforms-old\n", "docker rm dsforms-old\ndocker rename dsforms formward\n"},
		"back to the new image":             {oldImage + ":1.1.0", newImage},
		"started at once, beside the other": {"docker create", "docker run -d"},
	} {
		text := strings.Replace(good, change[0], change[1], 1)
		if text == good {
			t.Fatalf("%s: nothing was changed", what)
		}
		if len(guideProblems(text)) == 0 {
			t.Errorf("%s: not seen", what)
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
