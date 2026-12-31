package postbox

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// Which way each line of an email runs. A line in which Latin letters stand beside letters that are written right to left is a
// sentence of ours with a name in it: a test gives the names, and whatever else somebody typed, in Hebrew or Arabic alone.

const (
	leftMark = '\u200E' // a letter that is not seen, and runs from left to right
	rightOne = '\u200F'
)

var toTheLeft = []*unicode.RangeTable{unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko}

// runs is "ltr" or "rtl" for a letter that has a direction, and "" for any other sign.
func runs(r rune) string {
	switch {
	case r == rightOne || unicode.IsLetter(r) && unicode.In(r, toTheLeft...):
		return "rtl"
	case r == leftMark || unicode.IsLetter(r):
		return "ltr"
	}
	return ""
}

// firstWay is the direction of the first letter that has one, "" where none has. That is how dir="auto" and most mail programs
// decide: a name that is set apart by the signs U+2068 and U+2069 counts as any other letters.
func firstWay(text string) string {
	for _, r := range text {
		if way := runs(r); way != "" {
			return way
		}
	}
	return ""
}

// stretch is a piece of a line, and the way of its own that an element gives it, "" for that of the line.
type stretch struct{ text, own string }

// line is what stands on one line, and the way it runs.
type line struct {
	where, way string
	of         []stretch
}

func (l line) text() string {
	var b strings.Builder
	for _, one := range l.of {
		b.WriteString(one.text)
	}
	return strings.TrimSpace(b.String())
}

func hasLatin(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Latin, r) })
}

func hasName(r rune) bool { return r != rightOne && runs(r) == "rtl" }

// wrong says what is wrong with a line, "" for nothing.
func (l line) wrong() string {
	if !hasLatin(l.text()) {
		return ""
	}
	if l.way == "rtl" || slices.ContainsFunc(l.of, func(one stretch) bool { return one.own == "rtl" && hasLatin(one.text) }) {
		return "runs from right to left"
	}
	deep := 0
	for _, one := range l.of {
		for _, r := range one.text {
			switch {
			case r >= '\u2066' && r <= '\u2068':
				deep++
			case r == '\u2069':
				deep = max(0, deep-1)
			case one.own == "" && deep == 0 && hasName(r):
				return "has a name in it that isn't set apart, and is mixed with what stands beside it"
			}
		}
	}
	return ""
}

// lines are those of the subject, the plain version and the styled one.
func (e Email) lines() (all []line) {
	if e.Subject != "" {
		all = append(all, line{"the subject", firstWay(e.Subject), []stretch{{e.Subject, ""}}})
	}
	for _, one := range strings.Split(e.Text, "\n") {
		all = append(all, line{"a line of the plain version", firstWay(one), []stretch{{one, ""}}})
	}
	for _, body := range e.Page.All("body") {
		all = append(all, body.lines("ltr")...)
	}
	return all
}

// lines are those of an element whose surroundings run this way.
func (p *Page) lines(way string) (all []line) {
	way = p.way(way)
	now := line{where: "a line of the styled version, in <" + p.Name + ">", way: way}
	ends := func() {
		if now.text() != "" {
			all = append(all, now)
		}
		now.of = nil
	}
	var walk func(p *Page, own string)
	walk = func(p *Page, own string) {
		for _, kid := range p.Kids {
			_, set := kid.Attrs["dir"]
			switch {
			case kid.Name == "":
				for i, text := range strings.Split(kid.Data, "\n") {
					if i > 0 {
						ends()
					}
					now.of = append(now.of, stretch{text, own})
				}
			case kid.Name == "br":
				ends()
			case kid.Name == "td" || slices.Contains(blocks, kid.Name):
				ends()
				all = append(all, kid.lines(way)...)
			case kid.Name == "bdi" && !set:
				walk(kid, firstWay(kid.ownWords()))
			case set:
				walk(kid, kid.way(way))
			default:
				walk(kid, own)
			}
		}
	}
	walk(p, "")
	ends()
	return all
}

// way is how an element runs in surroundings that run this way (HTML, "the directionality").
func (p *Page) way(around string) string {
	switch dir := strings.ToLower(p.Attrs["dir"]); dir {
	case "ltr", "rtl":
		return dir
	case "auto":
		if way := firstWay(p.ownWords()); way != "" {
			return way
		}
		return "ltr"
	}
	return around
}

// ownWords are those that decide of dir="auto": not what is in an element with a direction of its own.
func (p *Page) ownWords() string {
	var b strings.Builder
	for _, kid := range p.Kids {
		if _, own := kid.Attrs["dir"]; own || kid.Name == "bdi" {
			continue
		}
		b.WriteString(kid.Data)
		b.WriteString(kid.ownWords())
	}
	return b.String()
}

// RunsRight fails the test where a line of ours runs from right to left, or a name in one isn't set apart from it. typed are
// texts that stand by themselves in the styled version as somebody typed them: each runs its own way.
func (e Email) RunsRight(t testing.TB, item string, typed ...string) {
	t.Helper()
	for _, one := range e.turned(typed) {
		t.Errorf("%s %s", item, one)
	}
}

func (e Email) turned(typed []string) (wrong []string) {
	all := e.lines()
	for _, one := range all {
		if why := one.wrong(); why != "" {
			wrong = append(wrong, one.where+" "+why+": "+one.text())
		}
	}
	for _, text := range typed {
		n := 0
		for _, one := range all {
			if one.text() != text || !strings.HasPrefix(one.where, "a line of the styled version") {
				continue
			}
			way := one.way
			for _, part := range one.of {
				if strings.TrimSpace(part.text) != "" && part.own != "" {
					way = part.own
				}
			}
			if n++; way != firstWay(text) {
				wrong = append(wrong, one.where+" doesn't run its own way: "+text)
			}
		}
		if n == 0 {
			wrong = append(wrong, "the styled version has no line that somebody typed: "+text)
		}
	}
	return wrong
}
