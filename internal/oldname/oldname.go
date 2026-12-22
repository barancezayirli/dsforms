// Package oldname finds the name this product had before it was called Formward,
// wherever it is still written, and holds the one list of places that keep it.
//
// It exists only for tests, like internal/astcheck: nothing outside a _test.go
// file imports it, so it is never linked into the binary.
package oldname

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Kept is one place where the old name stays.
type Kept struct {
	// Place is a file's path from the repository's root, or a folder's with a
	// slash at its end, which stands for everything below it.
	Place string
	// Text is what stays, with enough around the name to say which mention is
	// meant: "docker compose exec dsforms", never "dsforms" alone. Everything
	// keeps all of a place, its file names included.
	Text string
	// Reason is why, for whoever wants to remove it.
	Reason string
	// Until is the task that removes the entry, "T6". Empty: it stays for good.
	Until string
}

// Everything as a Text keeps every mention in a place.
const Everything = "*"

// File is one file to search, with its path from the repository's root.
type File struct{ Path, Text string }

// Hit is one mention of the old name.
type Hit struct {
	Line  int
	Found string

	start, end int
}

// spelled matches the name in any case. In one word it is found inside other
// words too: a service, a cookie or a setting can be named after it. In two, a
// letter before it means another word, as in "fields forms", so there it is not
// the name. What parts the two can be a tag, which is how a logo is written.
var spelled = regexp.MustCompile(`(?i)dsforms|(?:^|[^a-z])(ds(?:[\s\p{Z}\p{Pd}\p{Cf}_]|&nbsp;|<[^<>]*>)+forms)`)

// Find returns every mention of the old name in text.
func Find(text string) []Hit {
	var hits []Hit
	for _, m := range spelled.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		if m[2] >= 0 {
			start, end = m[2], m[3]
		}
		hits = append(hits, Hit{
			Line: 1 + strings.Count(text[:start], "\n"), Found: text[start:end],
			start: start, end: end,
		})
	}
	return hits
}

// Replace returns text with every mention of the old name replaced.
func Replace(text, with string) string {
	var b strings.Builder
	last := 0
	for _, h := range Find(text) {
		b.WriteString(text[last:h.start])
		b.WriteString(with)
		last = h.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// Unkept returns the mentions of the old name in one text that the list does
// not keep at that place, one line for each.
func Unkept(place, text string) []string {
	return unkept(File{Path: place, Text: text}, List, make([]bool, len(List)))
}

// Check searches the files and holds the list to them. It returns one line for
// each mention no entry keeps, each entry that keeps nothing any more, and each
// entry that does not say what it must.
func Check(files []File, kept []Kept) []string {
	var problems []string
	used := make([]bool, len(kept))
	for _, f := range files {
		// A place kept whole needs one mention, not a search of every file.
		if i := whole(kept, f.Path); i >= 0 && used[i] {
			continue
		}
		problems = append(problems, unkept(f, kept, used)...)
	}
	for i, k := range kept {
		entry := fmt.Sprintf("the kept list's entry %d (%s, %q)", i+1, k.Place, k.Text)
		if missing := k.missing(); missing != "" {
			problems = append(problems, entry+" "+missing)
			continue
		}
		if !used[i] {
			problems = append(problems, entry+" keeps nothing any more; remove it")
		}
	}
	return problems
}

// whole is the entry that keeps everything in a file, -1 when none does.
func whole(kept []Kept, path string) int {
	return slices.IndexFunc(kept, func(k Kept) bool {
		return k.Text == Everything && k.missing() == "" && k.at(path)
	})
}

func unkept(f File, kept []Kept, used []bool) []string {
	var problems []string
	for _, h := range Find(f.Path) {
		if !keeps(kept, used, f.Path, "", h) {
			problems = append(problems, fmt.Sprintf("%s: the file's own name has the old name %q", f.Path, h.Found))
		}
	}
	for _, h := range Find(f.Text) {
		if !keeps(kept, used, f.Path, f.Text, h) {
			problems = append(problems, fmt.Sprintf("%s:%d: the old name %q in: %s", f.Path, h.Line, h.Found, line(f.Text, h)))
		}
	}
	return problems
}

// keeps reports whether an entry covers the hit, and marks every one that does.
// text is empty for a hit in a file's name, which only Everything keeps.
func keeps(kept []Kept, used []bool, path, text string, h Hit) bool {
	found := false
	for i, k := range kept {
		if k.missing() == "" && k.at(path) && k.covers(text, h) {
			used[i], found = true, true
		}
	}
	return found
}

func (k Kept) at(path string) bool {
	return path == k.Place || strings.HasSuffix(k.Place, "/") && strings.HasPrefix(path, k.Place)
}

func (k Kept) covers(text string, h Hit) bool {
	if k.Text == Everything {
		return true
	}
	for from := 0; ; {
		i := strings.Index(text[from:], k.Text)
		if i < 0 || from+i > h.start {
			return false
		}
		if h.end <= from+i+len(k.Text) {
			return true
		}
		from += i + 1
	}
}

var task = regexp.MustCompile(`^T[0-9]+$`)

// missing says what the entry leaves out, "" when nothing.
func (k Kept) missing() string {
	switch {
	case strings.TrimSpace(k.Place) == "":
		return "names no place"
	case strings.TrimSpace(k.Text) == "":
		return "does not say what it keeps"
	case Replace(strings.TrimSpace(k.Text), "") == "":
		return "keeps every mention in its place; put the words around the name in it"
	case strings.TrimSpace(k.Reason) == "":
		return "has no reason"
	case k.Until != "" && !task.MatchString(k.Until):
		return "names " + k.Until + " as the task that removes it, which is not a task"
	}
	return ""
}

// line is the line a hit starts on, shortened for a message.
func line(text string, h Hit) string {
	from := strings.LastIndexByte(text[:h.start], '\n') + 1
	from = max(from, h.start-60)
	to := len(text)
	if i := strings.IndexByte(text[h.end:], '\n'); i >= 0 {
		to = h.end + i
	}
	return strings.TrimSpace(strings.ToValidUTF8(text[from:min(to, h.end+60)], ""))
}
