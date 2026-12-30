// Package tags says what a tag on a message may be, whoever puts it there. It reads and writes
// nothing.
package tags

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Longest is how many letters, digits, blanks and signs a tag has at most.
const Longest = 40

// signs are the characters of a tag that are no letter, digit or blank.
const signs = "-_/&.'"

// Tag is one that may be put on a message.
type Tag struct {
	Key  string // by which it is kept and compared: the name in small letters
	Name string // as it is shown, each row of blanks as one
}

// Refusal says why a name is no tag, as a sentence for whoever typed it. It has nothing of what
// they typed.
type Refusal string

func (r Refusal) Error() string { return string(r) }

var (
	errEmpty   = Refusal("A tag needs at least one letter or digit.")
	errLong    = Refusal(fmt.Sprintf("A tag has %d characters at most.", Longest))
	errLetters = Refusal("A tag has only letters, digits, blanks and - _ / & . ' in it.")
)

// Clean is the tag that somebody typed. The error is a Refusal.
func Clean(name string) (Tag, error) {
	if !utf8.ValidString(name) {
		return Tag{}, errLetters
	}
	shown := composed(joined(name))
	switch {
	case !seen(shown):
		return Tag{}, errLetters
	case !strings.ContainsFunc(shown, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }):
		return Tag{}, errEmpty
	case length(shown) > Longest:
		return Tag{}, errLong
	}
	return Tag{Key: Key(shown), Name: shown}, nil
}

// Key is what the tag of this name is kept by, also where no tag can have the name. The Greek
// letter that ends a word is the same letter as within one, and two marks on a letter are the
// same in either order, as they look.
func Key(name string) string {
	key := []rune(strings.ReplaceAll(strings.ToLower(composed(joined(name))), "ς", "σ"))
	for from := 0; from < len(key); from++ {
		to := from
		for to < len(key) && unicode.IsMark(key[to]) {
			to++
		}
		slices.Sort(key[from:to])
		from = to
	}
	return string(key)
}

// length is how many letters, digits, blanks and signs a name has: a mark is part of its letter.
func length(name string) (n int) {
	for _, r := range name {
		if !unicode.IsMark(r) {
			n++
		}
	}
	return n
}

// marked are the letters that can be typed as a letter and a mark after it, by the mark: the
// letters without it, and in the same order those with it. They are the Latin ones of U+00C0 to
// U+017F, Ș ș Ț ț, the Greek ones with tonos or dialytika, and the Cyrillic й ё ї ў ѓ ќ ѐ ѝ.
var marked = map[rune][2]string{
	0x0300: {"AEIOUaeiouЕИеи", "ÀÈÌÒÙàèìòùЀЍѐѝ"},
	0x0301: {"AEIOUYaeiouyCcLlNnRrSsZzΑΕΗΙΟΥΩϊαεηιϋουωГКгк", "ÁÉÍÓÚÝáéíóúýĆćĹĺŃńŔŕŚśŹźΆΈΉΊΌΎΏΐάέήίΰόύώЃЌѓќ"},
	0x0302: {"AEIOUaeiouCcGgHhJjSsWwYy", "ÂÊÎÔÛâêîôûĈĉĜĝĤĥĴĵŜŝŴŵŶŷ"},
	0x0303: {"ANOanoIiUu", "ÃÑÕãñõĨĩŨũ"},
	0x0304: {"AaEeIiOoUu", "ĀāĒēĪīŌōŪū"},
	0x0306: {"AaEeGgIiOoUuИУиу", "ĂăĔĕĞğĬĭŎŏŬŭЙЎйў"},
	0x0307: {"CcEeGgIZz", "ĊċĖėĠġİŻż"},
	0x0308: {"AEIOUaeiouyYΙΥιυЕІеі", "ÄËÏÖÜäëïöüÿŸΪΫϊϋЁЇёї"},
	0x030A: {"AaUu", "ÅåŮů"},
	0x030B: {"OoUu", "ŐőŰű"},
	0x030C: {"CcDdEeLlNnRrSsTtZz", "ČčĎďĚěĽľŇňŘřŠšŤťŽž"},
	0x0326: {"SsTt", "ȘșȚț"},
	0x0327: {"CcGgKkLlNnRrSsTt", "ÇçĢģĶķĻļŅņŖŗŞşŢţ"},
	0x0328: {"AaEeIiUu", "ĄąĘęĮįŲų"},
}

// composed is a name with each letter and its mark put together, where marked has the two, so
// that a name is one however it was typed.
func composed(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		if with, is := marked[r]; is && len(out) > 0 {
			if at := slices.Index([]rune(with[0]), out[len(out)-1]); at >= 0 {
				out[len(out)-1] = []rune(with[1])[at]
				continue
			}
		}
		out = append(out, r)
	}
	return string(out)
}

// joined is a name without the blanks at its ends, and each row of them as one. A blank is the
// space alone: a line break or a tabulator stays, and is refused.
func joined(name string) string {
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == ' ' }), " ")
}

// mostMarks is how many marks a letter has at most, in a script that writes them.
const mostMarks = 2

// seen says whether every character of a composed name is one that a tag has, and that somebody
// sees: a mark stands on a letter, and on none of the scripts whose letters with
// marks are letters of their own.
func seen(name string) bool {
	var on rune // the letter that a mark would stand on, 0 for none
	marks := 0
	for _, r := range name {
		switch {
		case unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			return false
		case unicode.IsMark(r):
			marks++
			if on == 0 || marks > mostMarks || unicode.In(on, unicode.Latin, unicode.Greek, unicode.Cyrillic) {
				return false
			}
		case unicode.IsLetter(r):
			on, marks = r, 0
		case unicode.IsDigit(r), r == ' ', strings.ContainsRune(signs, r):
			on = 0
		default:
			return false
		}
	}
	return true
}
