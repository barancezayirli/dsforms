package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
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
