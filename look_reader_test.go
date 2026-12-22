package main

import (
	"fmt"
	"html"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template/parse"
)

// ---- templates ----

// workedOutMark stands for what an action puts into a page. No text has it.
const workedOutMark = "\uE000"

type element struct {
	name  string
	attrs []attribute
	text  string // of a <script>, <style>, <title> or <textarea>
	form  int    // which form it stands in, counted from 1 (0: none)
}

type attribute struct{ name, value string }

// readTemplate returns the elements of each {{define}} in one file, with every
// branch taken, by its name. The file itself has its own name.
func readTemplate(file, text string) (map[string][]element, error) {
	set := map[string]*parse.Tree{}
	tree := parse.New(file)
	tree.Mode = parse.SkipFuncCheck
	if _, err := tree.Parse(text, "", "", set); err != nil {
		return nil, err
	}
	out := map[string][]element{}
	for name, t := range set {
		for _, reading := range readings(t.Root) {
			elements, _ := readHTML(reading)
			out[name] = append(out[name], elements...)
		}
	}
	return out, nil
}

// readings writes a template out as often as its widest choice has branches, so
// that each branch is in one of them at least.
func readings(list *parse.ListNode) []string {
	if list == nil {
		return []string{""}
	}
	var parts [][]string
	widest := 1
	for _, node := range list.Nodes {
		choice := []string{""}
		branch := func(b *parse.BranchNode) { choice = append(readings(b.List), readings(b.ElseList)...) }
		switch n := node.(type) {
		case *parse.TextNode:
			choice = []string{string(n.Text)}
		case *parse.ActionNode:
			if len(n.Pipe.Decl) == 0 {
				choice = []string{workedOutMark}
			}
		case *parse.IfNode:
			branch(&n.BranchNode)
		case *parse.RangeNode:
			branch(&n.BranchNode)
		case *parse.WithNode:
			branch(&n.BranchNode)
		}
		parts = append(parts, choice)
		widest = max(widest, len(choice))
	}
	out := make([]string, widest)
	for i := range out {
		var b strings.Builder
		for _, choice := range parts {
			b.WriteString(choice[i%len(choice)])
		}
		out[i] = b.String()
	}
	return out
}

// blank is what stands between the parts of a tag, and notAName ends the name of
// an attribute, notBare a value without quotes.
const blank, notAName, notBare = " \t\n\f\r", " \t\n\f\r\"'<>/=", " \t\n\f\r\"'=<>`"

// startOf is the longest start of text without one of these characters.
func startOf(text, without string) string {
	if end := strings.IndexAny(text, without); end >= 0 {
		return text[:end]
	}
	return text
}

// tagName is the name of the element that a tag opens, or "" when it opens none.
// It and nextAttr read letter by letter: every page of every test comes by here,
// and patterns took an eighth of the time of all of them.
func tagName(tag string) string {
	letter := func(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }
	if len(tag) < 2 || tag[0] != '<' || !letter(tag[1]) {
		return ""
	}
	end := 2
	for end < len(tag) && (letter(tag[end]) || '0' <= tag[end] && tag[end] <= '9' || tag[end] == '_' || tag[end] == '-') {
		end++
	}
	return tag[1:end]
}

// nextAttr is the first attribute in what is left of a tag, as it is written, and
// what stands after it. The name is "" when there is none.
func nextAttr(tag string) (name, value, rest string) {
	tag = strings.TrimLeft(tag, blank+"/")
	name = startOf(tag, notAName)
	rest = tag[len(name):]
	is, found := strings.CutPrefix(strings.TrimLeft(rest, blank), "=")
	if name == "" || !found {
		return name, "", rest
	}
	is = strings.TrimLeft(is, blank)
	if is != "" && (is[0] == '"' || is[0] == '\'') {
		if value, after, closed := strings.Cut(is[1:], is[:1]); closed {
			return name, value, after
		}
		return name, "", rest
	}
	if value = startOf(is, notBare); value == "" {
		return name, "", rest
	}
	return name, value, is[len(value):]
}

// readHTML returns the elements of a piece of HTML in their order, and the
// words between them. An example to copy is words, or the value of an
// attribute, so the tags in it are not elements.
func readHTML(text string) ([]element, string) {
	var out []element
	var words strings.Builder
	forms, form := 0, 0
	for len(text) > 0 {
		next := strings.IndexByte(text, '<')
		if next < 0 {
			next = len(text)
		}
		words.WriteString(html.UnescapeString(text[:next]))
		text = text[next:]
		if strings.HasPrefix(text, "<!--") {
			_, text, _ = strings.Cut(text, "-->")
			continue
		}
		tag := firstTag(text)
		name := tagName(tag)
		if name == "" { // an end tag, a doctype, or a lone "<"
			if len(text) > 1 && (text[1] == '/' || text[1] == '!') {
				if len(text) > 6 && strings.EqualFold(text[:6], "</form") && strings.IndexByte(blank+">", text[6]) >= 0 {
					form = 0
				}
				_, text, _ = strings.Cut(text, ">")
				words.WriteByte(' ')
			} else if text != "" {
				words.WriteByte('<')
				text = text[1:]
			}
			continue
		}
		el := element{name: strings.ToLower(name)}
		if el.name == "form" {
			forms++
			form = forms
		}
		el.form = form
		left := tag[1+len(name):]
		for {
			name, value, rest := nextAttr(left)
			if name == "" {
				break
			}
			el.attrs = append(el.attrs, attribute{strings.ToLower(name), html.UnescapeString(value)})
			left = rest
		}
		_, text, _ = strings.Cut(text[len(tag)-len(left):], ">")
		words.WriteByte(' ')
		if slices.Contains([]string{"script", "style", "title", "textarea"}, el.name) {
			end := endOf(text, el.name)
			el.text, text = text[:end], text[end:]
			if el.name == "title" || el.name == "textarea" {
				el.text = html.UnescapeString(el.text)
			}
		}
		out = append(out, el)
	}
	return out, strings.Join(strings.Fields(words.String()), " ")
}

// endOf is where the element with this name ends in text: at its end tag, or
// where the text does.
func endOf(text, name string) int {
	for at := 0; ; {
		next := strings.Index(text[at:], "</")
		if next < 0 {
			return len(text)
		}
		at += next
		if from := at + 2; len(text) >= from+len(name) && strings.EqualFold(text[from:from+len(name)], name) {
			return at
		}
		at += 2
	}
}

// firstTag is text up to the first ">" that is not in quotes. The patterns are
// many times quicker on a tag than on all the rest of a page.
func firstTag(text string) string {
	var quote rune
	for i, c := range text {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return text[:i+1]
		}
	}
	return text
}

func (e element) attr(name string) string {
	for _, a := range e.attrs {
		if a.name == name {
			return a.value
		}
	}
	return ""
}

// ---- scripts ----

var (
	classCall = regexp.MustCompile(`classList\.(add|remove|toggle|replace)\(([^)]*)`)
	classWord = regexp.MustCompile(`^['"]([\w-]+)['"]$`)
	classSet  = regexp.MustCompile(`\.className\s*\+?=[^=][^\n]*|setAttribute\(\s*['"]class['"][^\n]*|class=[^\n]*`)
)

func scriptClasses(js string) (classes, unread []string) {
	for _, m := range classCall.FindAllStringSubmatch(js, -1) {
		args := strings.Split(m[2], ",")
		if m[1] == "toggle" {
			args = args[:1]
		}
		for _, arg := range args {
			if w := classWord.FindStringSubmatch(strings.TrimSpace(arg)); w != nil {
				classes = append(classes, w[1])
			} else {
				unread = append(unread, m[0]+")")
			}
		}
	}
	return classes, append(unread, classSet.FindAllString(js, -1)...)
}

// ---- the stylesheet ----

type stylesheet struct {
	classes  map[string]bool
	tokens   map[string]bool
	problems []string
}

// sections are the stylesheet's, in their order. Each starts with a comment
// whose first line is its name and nothing else but ornament: /* == Parts == */
var sections = []string{"tokens", "layout", "parts", "pages"}

var (
	sectionHead   = regexp.MustCompile(`(?i)/\*[\s=—–-]*(tokens|layout|parts|pages)[ \t=—–-]*(?:\n|\*/)`)
	classSelector = regexp.MustCompile(`\.(-?[A-Za-z_][\w-]*)`)
)

// startsFile is the line that allCSS puts before each file.
var startsFile = regexp.MustCompile(`(?m)^/\* file (static/\S+) \*/\n`)

func readCSS(css string) stylesheet {
	s := stylesheet{classes: map[string]bool{}, tokens: map[string]bool{}}
	add := func(at int, format string, args ...any) {
		file, from := "static/app.css", 0
		if all := startsFile.FindAllStringSubmatchIndex(css[:at], -1); all != nil {
			last := all[len(all)-1]
			file, from = css[last[2]:last[3]], last[1]
		}
		s.problems = append(s.problems, fmt.Sprintf("%s:%d: ", file, 1+strings.Count(css[from:at], "\n"))+fmt.Sprintf(format, args...))
	}
	heads := sectionHead.FindAllStringSubmatchIndex(css, -1)
	var found []string
	for _, h := range heads {
		found = append(found, strings.ToLower(css[h[2]:h[3]]))
	}
	if !slices.Equal(found, sections) {
		add(0, "its sections are %q, want %q, each once and in this order", found, sections)
	}
	section := func(at int) string {
		name := ""
		for i, h := range heads {
			if h[0] <= at {
				name = found[i]
			}
		}
		return name
	}

	code := blankNonCode(css)
	statement := func(from, to int) {
		text := strings.TrimSpace(code[from:to])
		if strings.HasPrefix(strings.ToLower(text), "@import") {
			add(from, "can't read what @import brings in")
		}
		name, value, ok := strings.Cut(text, ":")
		if !ok || strings.HasPrefix(text, "@") {
			return
		}
		name = strings.ToLower(strings.TrimSpace(name))
		at := from + strings.Index(code[from:to], text)
		if strings.HasPrefix(name, "--") {
			s.tokens[name] = true
			if section(at) == "tokens" {
				return
			}
		}
		if wordValues.MatchString(name) {
			return
		}
		for _, c := range colours(value) {
			add(at, "%s: %q is a colour outside the tokens", name, c)
		}
	}
	prelude := func(from, to int) {
		text := strings.TrimSpace(code[from:to])
		if strings.HasPrefix(text, "@") {
			return
		}
		at := from + strings.Index(code[from:to], text)
		if strings.Contains(text, `\`) {
			add(at, "can't read the escape in %q", text)
		}
		if regexp.MustCompile(`\[\s*class`).MatchString(text) {
			add(at, "can't read which classes %q means", text)
		}
		for _, m := range classSelector.FindAllStringSubmatch(text, -1) {
			s.classes[m[1]] = true
		}
		if section(at) != "parts" {
			return
		}
		for _, one := range strings.Split(text, ",") {
			if m := classSelector.FindStringSubmatch(one); m != nil && !slices.ContainsFunc(partClasses, func(p string) bool {
				return m[1] == p || strings.HasPrefix(m[1], p+"-")
			}) {
				add(at, "%q starts with %q, which is no part of design §3a", strings.TrimSpace(one), m[1])
			}
		}
	}

	// A block, a rule, or a rule in a rule: what ends with ";" says something,
	// what ends with "{" opens one.
	from, open := 0, 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '(':
			for depth := 1; depth > 0 && i+1 < len(code); {
				i++
				switch code[i] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
		case ';', '}':
			statement(from, i)
			if from = i + 1; code[i] == '}' {
				open--
			}
		case '{':
			prelude(from, i)
			from = i + 1
			open++
		}
	}
	if open != 0 {
		add(len(css), "%d more { than }", open)
	}
	return s
}

// wordValues are the properties whose words are names, not colours.
var wordValues = regexp.MustCompile(`^(font|animation|transition|grid|will-change|content|src|unicode-range|container|view-transition)`)

var (
	colourCode = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(`)
	cssURL     = regexp.MustCompile(`(?i)url\([^)]*\)`)
	cssWord    = regexp.MustCompile(`[A-Za-z0-9-]+`)
)

// colours returns the colours a value writes out. What follows the text, or
// shows what is behind it, is not one.
func colours(value string) []string {
	value = cssURL.ReplaceAllString(value, " ")
	out := colourCode.FindAllString(value, -1)
	for _, w := range cssWord.FindAllString(value, -1) {
		if colourNames[strings.ToLower(w)] {
			out = append(out, w)
		}
	}
	return out
}

// colourNames are the names of CSS Color 4.
var colourNames = func() map[string]bool {
	names := map[string]bool{}
	for _, n := range strings.Fields(`aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue
		blueviolet brown burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue
		darkcyan darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid
		darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey darkturquoise darkviolet deeppink
		deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite gold
		goldenrod gray green greenyellow grey honeydew hotpink indianred indigo ivory khaki lavender lavenderblush
		lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey
		lightpink lightsalmon lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow lime
		limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid mediumpurple mediumseagreen
		mediumslateblue mediumspringgreen mediumturquoise mediumvioletred midnightblue mintcream mistyrose moccasin
		navajowhite navy oldlace olive olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise
		palevioletred papayawhip peachpuff peru pink plum powderblue purple rebeccapurple red rosybrown royalblue
		saddlebrown salmon sandybrown seagreen seashell sienna silver skyblue slateblue slategray slategrey snow
		springgreen steelblue tan teal thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen`) {
		names[n] = true
	}
	return names
}()

// blankNonCode replaces the contents of comments and quoted strings with
// spaces, keeping every offset and line, so that a brace, a dot or a colour in
// one is not read as code.
func blankNonCode(css string) string {
	b := []byte(css)
	blank := func(i int) {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
	for i := 0; i < len(b); {
		switch {
		case b[i] == '/' && i+1 < len(b) && b[i+1] == '*':
			for ; i < len(b) && (b[i] != '*' || i+1 == len(b) || b[i+1] != '/' || css[i-1:i+1] == "/*"); i++ {
				blank(i)
			}
			for end := min(i+2, len(b)); i < end; i++ {
				blank(i)
			}
		case b[i] == '"' || b[i] == '\'':
			quote := b[i]
			for i++; i < len(b) && b[i] != quote; i++ {
				if b[i] == '\\' && i+1 < len(b) {
					blank(i)
					i++
				}
				blank(i)
			}
			i++
		default:
			i++
		}
	}
	return string(b)
}

// ---- the tests ----

// shipped is the look as it is built into the program.
func shipped(t *testing.T) look {
	t.Helper()
	read := func(fsys fs.FS, pattern string) map[string]string {
		names, err := fs.Glob(fsys, pattern)
		if err != nil || len(names) == 0 {
			t.Fatalf("no file is %s: %v", pattern, err)
		}
		out := map[string]string{}
		for _, name := range names {
			text, err := fs.ReadFile(fsys, name)
			if err != nil {
				t.Fatal(err)
			}
			out[strings.TrimPrefix(name, "templates/")] = string(text)
		}
		return out
	}
	return look{
		css:       allCSS(t),
		scripts:   read(staticFS, "static/*.js"),
		templates: read(templateFS, "templates/*.html"),
		notMoved:  notMoved,
	}
}
