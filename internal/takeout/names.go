package takeout

// The names of the files: what somebody called a form, a waitlist or an organization, as
// every computer keeps it.

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// A name of Linux has 255 bytes, and Windows counts 260 signs with the folders: what is left
	// of a name is well inside both, with its number and ending.
	mostBytes, mostSigns = 180, 100
	// The name of the file itself is shorter still.
	mostOfAnOrganization = 60
)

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
	return strings.Trim(cut(strings.Trim(name, " ."), mostBytes, mostSigns), " .")
}

// fileName is the name of the file for the n-th of a list, which is called name. The number
// stands first, so that no two are ever one file, on whatever computer, and none has a name that
// Windows keeps for itself. none stands for a name of which nothing can be kept.
func fileName(n int, name, none string) string {
	base := kept(name)
	if base == "" {
		base = none
	}
	return strconv.Itoa(n) + " " + base + ".csv"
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
