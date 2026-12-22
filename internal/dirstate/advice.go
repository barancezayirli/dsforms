package dirstate

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Advice is one way to do what a message says about files, step by step, as
// somebody does who follows it to the word and knows nothing else.
//
// These are the words it knows, each FILE with its whole path. Anything else
// about moving or putting is a fault: it could be read in two ways.
//
//	move FILE back to FILE            and more after it: , FILE back to FILE and FILE back to FILE
//	move FILE to FILE                 also: or to another folder
//	move FILE to another folder       and more before it: move FILE and FILE to …
//	put FILE back                     from where the owner has it
//	set DB_PATH to FILE               also: to it
//	leave FILE where it is
//
// "…, or …" is another way for the whole sentence. "To use FILE, …" begins a way
// of its own. "If you moved FILE back to FILE, …. If not, …." is for the reader
// to answer.
type Advice struct {
	Uses  string // from "To use FILE", or a file of "the one to use"
	Other bool   // it is what comes after an "or"
	steps []step
}

type step struct{ does, file, to string }

var sentenceEnd = regexp.MustCompile(`[.;](?:\s+|$)`)

// Advised reads a message. movedBack answers "If you moved … back". It fails when
// the message tells nothing to do.
func Advised(t testing.TB, said string, movedBack bool) []Advice {
	t.Helper()
	var uses []Advice
	main, other := Advice{}, Advice{Other: true}
	sentences := sentenceEnd.Split(strings.Join(strings.Fields(said), " "), -1)
	add := func(s string) {
		first, second, either := strings.Cut(s, ", or ")
		steps := stepsOf(t, first, "", nil)
		main.steps = append(main.steps, steps...)
		if either {
			more := stepsOf(t, second, "", steps)
			if len(more) > 0 {
				other.steps, steps = append(other.steps, more...), nil
			}
		}
		if len(steps) > 0 {
			other.steps = append(other.steps, steps...)
		}
	}
	for i := 0; i < len(sentences); i++ {
		s := strings.TrimPrefix(sentences[i], "If none is, ")
		switch {
		case strings.HasPrefix(s, "If you moved "):
			_, then, ok := strings.Cut(s, ", ")
			i++
			if !ok || i == len(sentences) || !strings.HasPrefix(sentences[i], "If not, ") {
				t.Fatalf("it does not say what to do when nothing was moved back:\n%s", said)
			}
			if !movedBack {
				then = strings.TrimPrefix(sentences[i], "If not, ")
			}
			add(then)
		case strings.HasPrefix(s, "To use "):
			file, rest, _ := strings.Cut(strings.TrimPrefix(s, "To use "), ", ")
			first, second, either := strings.Cut(rest, ", or ")
			steps := stepsOf(t, first, file, nil)
			uses = append(uses, Advice{Uses: file, steps: steps})
			if either {
				uses = append(uses, Advice{Uses: file, steps: stepsOf(t, second, file, steps)})
			}
		case strings.Contains(s, "Set DB_PATH to the one to use"):
			both := regexp.MustCompile(`Found both (\S+) and (\S+?)\.? `).FindStringSubmatch(strings.Join(strings.Fields(said), " "))
			if both == nil {
				t.Fatalf("it does not say which files there are:\n%s", said)
			}
			for _, file := range both[1:] {
				uses = append(uses, Advice{Uses: file, steps: []step{{does: "set", file: file}}})
			}
		default:
			add(s)
		}
	}
	ways := uses
	// What is to be left alone is no way of its own.
	leaves := !slices.ContainsFunc(main.steps, func(s step) bool { return s.does != "leave" })
	for i := range uses {
		if leaves {
			uses[i].steps = append(uses[i].steps, main.steps...)
		}
	}
	if len(main.steps) > 0 && !(leaves && len(uses) > 0) {
		if len(uses) > 0 {
			t.Fatalf("it says what to do for a file, and also what to do in every case:\n%s", said)
		}
		if ways = append(ways, main); !slices.Equal(main.steps, other.steps) {
			ways = append(ways, other)
		}
	}
	if len(ways) == 0 {
		t.Fatalf("it does not say what to do, or not in words that can be followed:\n%s", said)
	}
	return ways
}

// stepsOf reads one sentence. it is the file that "it" means; before are the
// steps whose files a way that begins with "to another folder" is about.
func stepsOf(t testing.TB, sentence, it string, before []step) []step {
	t.Helper()
	words := strings.Fields(sentence)
	at := func(i int) string {
		if i < 0 || i >= len(words) {
			return ""
		}
		return strings.TrimRight(words[i], ",:")
	}
	file := func(i int) string {
		t.Helper()
		if at(i) == "it" && it != "" {
			return it
		}
		if !strings.Contains(at(i), "/") {
			t.Fatalf("%q is not a file's whole name in: %s", at(i), sentence)
		}
		return at(i)
	}
	var steps []step
	if strings.HasPrefix(sentence, "to another folder") {
		for _, s := range before {
			steps = append(steps, step{does: "move", file: s.file})
		}
		return steps
	}
	for i := 0; i < len(words); i++ {
		switch strings.ToLower(at(i)) {
		case "put":
			if at(i+2) != "back" {
				t.Fatalf("it does not say to put a file back: %s", sentence)
			}
			steps = append(steps, step{does: "put", file: file(i + 1)})
		case "leave":
			steps = append(steps, step{does: "leave", file: file(i + 1)})
		case "set":
			if at(i+1) == "DB_PATH" {
				steps = append(steps, step{does: "set", file: file(i + 3)})
			}
		case "move":
			for i++; ; i++ { // one round for every "to"
				files := []string{file(i)}
				for at(i+1) == "and" || strings.HasSuffix(words[i], ",") && strings.Contains(at(i+1), "/") {
					if at(i+1) == "and" {
						i++
					}
					i++
					files = append(files, file(i))
				}
				if at(i+1) == "back" {
					i++
				}
				if at(i+1) != "to" {
					t.Fatalf("it does not say where to move %s: %s", files, sentence)
				}
				to := ""
				if at(i+2) == "another" && at(i+3) == "folder" {
					i += 3
				} else if to, i = file(i+2), i+2; len(files) > 1 {
					t.Fatalf("it moves %d files to one name: %s", len(files), sentence)
				}
				for _, f := range files {
					steps = append(steps, step{"move", f, to})
				}
				if at(i+1) == "and" && strings.Contains(at(i+2), "/") {
					i++
				} else if !strings.HasSuffix(words[i], ",") || !strings.Contains(at(i+1), "/") {
					break
				}
			}
		}
	}
	return steps
}

// Do follows it, and gives what DB_PATH is to be, or "". putBack puts the file
// there that its owner has somewhere else. Moving a file onto one that has
// something in it is a fault: nobody said that it goes.
func (a Advice) Do(t testing.TB, putBack func(file string)) (dbPath string) {
	t.Helper()
	away := t.TempDir()
	for _, s := range a.steps {
		if s.does != "put" && s.does != "set" {
			if _, err := os.Lstat(s.file); err != nil {
				t.Fatalf("it says to %s a file that is not there: %v", s.does, err)
			}
		}
		switch s.does {
		case "put":
			if putBack == nil {
				t.Fatalf("it says to put %s back, and its owner has it nowhere", s.file)
			}
			putBack(s.file)
		case "set":
			dbPath = s.file
		case "move":
			to := s.to
			if to == "" {
				to = filepath.Join(away, filepath.Base(s.file))
			}
			if there, err := os.Lstat(to); err == nil && (!there.Mode().IsRegular() || there.Size() > 0) {
				t.Fatalf("it says to move %s over %s, which has something in it", s.file, to)
			}
			if err := os.Rename(s.file, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dbPath
}

var (
	besideFile = regexp.MustCompile(`(?:\.rollback|-wal|-shm|-journal)$`)
	isForTwo   = regexp.MustCompile(`\S/\S+ and \S*/\S+?(?:, [^.]*?,?)? (?:is|holds|belongs)\b`)
)

// NamesWhatIsThere fails when a message names a file set aside, a log or a
// journal that is not there, or speaks of two files as of one. The names it says
// something is to be moved to, or was moved from, need not be there.
func NamesWhatIsThere(t testing.TB, said string) {
	t.Helper()
	words := strings.Fields(said)
	for i, word := range words {
		name := strings.TrimRight(word, ".,:;")
		if !strings.Contains(name, "/") || !besideFile.MatchString(name) || i > 0 && slices.Contains([]string{"to", "moved"}, words[i-1]) {
			continue
		}
		if _, err := os.Lstat(name); err != nil {
			t.Errorf("it names %s, which is not there:\n%s", name, said)
		}
	}
	if bad := isForTwo.FindString(strings.Join(words, " ")); bad != "" {
		t.Errorf("it speaks of two files as of one, %q:\n%s", bad, said)
	}
}
