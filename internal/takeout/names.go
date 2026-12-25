package takeout

// The names of the files: what somebody called a form, a waitlist or an organization, as
// every computer keeps it.

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/screen"
)

type rule = screen.Rule

const (
	// A name of Linux has 255 bytes, and Windows counts 260 signs with the folders: what is left
	// of a name is well inside both, with its number and ending.
	mostBytes, mostSigns = 180, 100
	// The name of the file itself is shorter still.
	mostOfAnOrganization = 60
)

// reserved are the names that Windows keeps for itself, whatever follows a dot in them.
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³])\s*(\.|$)`)

// cut is s as far as it has at most so many bytes, and as many UTF-16 units.
func cut(s string, bytes, signs int) string {
	n := 0
	for i, r := range s {
		if n += utf16.RuneLen(r); n > signs || i+utf8.RuneLen(r) > bytes {
			return s[:i]
		}
	}
	return s
}

// kept is a name as a part of a path that Windows, macOS and Linux take, or "".
func kept(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError || !unicode.IsGraphic(r) || strings.ContainsRune(`\/:*?"<>|`, r):
			return '-'
		}
		return r
	}, strings.ToValidUTF8(name, "-"))
	// Windows drops a dot or a blank at the end.
	name = strings.Trim(cut(strings.Trim(name, " ."), mostBytes, mostSigns), " .")
	if reserved.MatchString(name) {
		name = "_" + name
	}
	return name
}

// names gives each form or waitlist of a folder a file of its own.
type names struct {
	none  string // for one without a name that can be kept
	given map[string]bool
}

func newNames(none string) *names { return &names{none, map[string]bool{}} }

// next is the name of the file for what is called name. Two that differ in capitals alone are one
// file on Windows and macOS, so they get a number.
func (n *names) next(name string) string {
	base := kept(name)
	if base == "" {
		base = n.none
	}
	out := base
	for i := 2; n.given[strings.ToLower(strings.ToUpper(out))]; i++ {
		out = base + " (" + strconv.Itoa(i) + ")"
	}
	n.given[strings.ToLower(strings.ToUpper(out))] = true
	return out + ".csv"
}

// Name is what the file of an organization is called: its name in small letters and the day.
func Name(organization string, made time.Time) string {
	words := strings.FieldsFunc(strings.ToLower(organization), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	name := strings.Trim(cut(strings.Join(words, "-"), mostBytes, mostOfAnOrganization), "-")
	if name == "" {
		name = "organization"
	}
	return name + "-" + made.UTC().Format(time.DateOnly) + ".zip"
}
