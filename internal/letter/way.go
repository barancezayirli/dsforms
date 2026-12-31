package letter

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Which way a line of an email runs. A mail program takes that from the first letter of a line,
// so a line of ours that begins with a name which is written from right to left would be turned
// round as a whole. Every line that Formward writes reads from left to right, with the name set
// apart in it; what a person wrote runs its own way, and is left as it is. A line with no letter
// of such a script gets no sign at all.

const (
	leftMark = "\u200E" // a letter that is not seen, and runs from left to right
	setApart = '\u2068' // to endApart it takes its direction by itself
	endApart = '\u2069'
)

var rightToLeft = []*unicode.RangeTable{unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko,
	unicode.Samaritan, unicode.Mandaic, unicode.Adlam, unicode.Hanifi_Rohingya}

func runsLeft(r rune) bool { return isTurned(r) && unicode.IsLetter(r) }

func runsRight(r rune) bool { return unicode.IsLetter(r) && !isTurned(r) }

// isTurned says whether r belongs to a script of rightToLeft. None of them has a sign before U+0590, so
// that a long text in Latin letters is not looked up sign by sign.
func isTurned(r rune) bool { return r >= '\u0590' && unicode.In(r, rightToLeft...) }

// isTurnedIn says whether a letter of such a script stands in text. A text of plain letters, which most are, is only counted.
func isTurnedIn(text string) bool {
	return utf8.RuneCountInString(text) != len(text) && strings.ContainsFunc(text, runsLeft)
}

// Apart is a name that somebody typed, as it goes into a line of ours: set apart where it needs
// that, so that its numbers and marks stay with it.
func Apart(name string) string {
	if !isTurnedIn(name) {
		return name
	}
	if strings.HasPrefix(name, string(setApart)) && strings.HasSuffix(name, string(endApart)) {
		return name
	}
	return string(setApart) + name + string(endApart)
}

// Line is a line of our own as it is sent: where letters of both directions stand in it, it reads
// from left to right, and what runs the other way is set apart.
func Line(line string) string {
	if !isTurnedIn(line) || !strings.ContainsFunc(line, runsRight) {
		return line
	}
	// What no writer has set apart is set apart here, so that no line can be forgotten.
	all := []rune(line)
	var out strings.Builder
	deep := 0
	for i := 0; i < len(all); i++ {
		switch r := all[i]; {
		case r >= '\u2066' && r <= setApart:
			deep++
		case r == endApart:
			deep = max(0, deep-1)
		case deep == 0 && runsLeft(r):
			last := i
			for j := i + 1; j < len(all) && !runsRight(all[j]) && !(all[j] >= '\u2066' && all[j] <= endApart); j++ {
				if runsLeft(all[j]) || j == last+1 && unicode.Is(unicode.Mn, all[j]) {
					last = j
				}
			}
			out.WriteString(string(setApart) + string(all[i:last+1]) + string(endApart))
			i = last
			continue
		}
		out.WriteRune(all[i])
	}
	return leftFirst(out.String())
}

// leftFirst has a text of both directions that begins from right to left begin with leftMark.
func leftFirst(text string) string {
	if !strings.ContainsFunc(text, runsRight) {
		return text
	}
	for _, r := range text {
		if runsRight(r) || string(r) == leftMark {
			return text
		}
		if runsLeft(r) {
			return leftMark + text
		}
	}
	return text
}

func ourLines(text string) string {
	if !isTurnedIn(text) {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, one := range lines {
		lines[i] = Line(one)
	}
	return strings.Join(lines, "\n")
}

// SubjectLine is the subject as it is sent with this letter.
func (l Letter) SubjectLine(subject string) string {
	if l.Theirs {
		return subject
	}
	return Line(subject)
}

// marked is the letter with our lines in it as Line has them. Brand, the values of the fields,
// the titles of a list, the long text, who writes and the postal address stand by themselves, as
// somebody typed them.
func (l Letter) marked() Letter {
	for _, v := range []*string{&l.Intro, &l.MoreFacts, &l.MoreBody, &l.MoreItems, &l.After, &l.Foot} {
		*v = ourLines(*v)
	}
	if !l.Theirs {
		l.Title = Line(l.Title)
	}
	l.Items = slices.Clone(l.Items)
	for i, it := range l.Items {
		l.Items[i].Note, l.Items[i].Value = Line(it.Note), Line(it.Value)
	}
	for _, link := range []**Link{&l.Button, &l.FootLink} {
		if *link != nil {
			*link = &Link{Text: Line((*link).Text), URL: (*link).URL}
		}
	}
	// A body of ours is a list: it is one block, which takes its direction from its first line.
	if !l.Theirs && !l.Quoted && len(l.Body) > 0 {
		l.Body = slices.Clone(l.Body)
		var whole strings.Builder
		for i := range l.Body {
			l.Body[i].Text = ourLines(l.Body[i].Text)
			whole.WriteString(l.Body[i].Text)
		}
		if all := whole.String(); leftFirst(all) != all {
			l.Body[0].Text = leftMark + l.Body[0].Text
		}
	}
	return l
}

// labelled is a field as a line of the plain version: its name, and what was filled in, which
// runs its own way.
func labelled(name, value string) string {
	line := name + ": " + value
	if !isTurnedIn(line) || !strings.ContainsFunc(line, runsRight) {
		return line
	}
	values := strings.Split(value, "\n")
	for i := range values {
		values[i] = Apart(values[i])
	}
	return leftFirst(Apart(name) + ": " + strings.Join(values, "\n"))
}
