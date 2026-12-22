package main

import (
	"fmt"
	"html"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template/parse"

	"github.com/barancezayirli/formward/internal/handler"
)

// The guard of the look (T5-AC1, T5-AC2; planning/decisions/0002-shared-parts.md).
//
// notMoved is every template that is not made from the shared parts yet, with
// the task that does it. It only gets shorter: a page is taken off by its task,
// and one that follows the rules and is still here fails. Nothing is added.
var notMoved = map[string]string{
	"waitlists.html":        "T13",
	"waitlist_new.html":     "T13",
	"waitlist_edit.html":    "T13",
	"waitlist_detail.html":  "T13",
	"broadcast_new.html":    "T13",
	"broadcast_detail.html": "T13",
	"users.html":            "T13",
	"users_new.html":        "T13",
	"account.html":          "T13",
	"tokens.html":           "T13",
	"token_new.html":        "T13",
	"access_fields.html":    "T13",
	"oauth_consent.html":    "T13",
	"backups.html":          "T13",
}

// templateParts are the parts of design §3a that take only values. Each is one
// {{define}} in templates/parts.html, and the class it is drawn with has its
// name. A task that adds one changes this list and says so.
var templateParts = []string{
	"page-head", "notice", "empty", "field", "person", "number", "code", "pager", "question", "bare-start", "bare-end",
	"message-fields", "reasons", "field-tick",
}

// classParts are the ones that hold other content, and the layout: one class each.
var classParts = []string{"card", "list", "side-panel", "stack", "cluster", "split"}

// partClasses is what a class of the stylesheet's Parts section may start with:
// the parts of design §3a, by the class each has, and nothing else.
var partClasses = []string{
	"page-head", "card", "list", "person", "btn", "field", "tag", "notice", "empty", "number", "message", "question",
	"code", "side-panel", "bar", "tabs", "pager", "bare",
}

// look is what the guard reads: the stylesheet, the scripts and the templates,
// each by the name of its file, and the templates it leaves out for now.
type look struct {
	css       string
	scripts   map[string]string
	templates map[string]string
	notMoved  map[string]string
}

// problems says everything that breaks the rules, each with its file and the
// thing itself.
//
// Templates are read with html/template's own parser, with every branch of
// every {{if}}, {{range}} and {{with}} taken at least once. The HTML and the
// stylesheet are read by the two small readers below, since no Go dependency
// here has one. What they can't read is a problem too, never passed over: an
// escape in a selector, a class matched by [class…], @import, a class or a style
// that is worked out whole, and a script that sets a class in another way than
// classList with a word. Not read, and so not guarded: a style or a colour that
// a script sets, a system colour ("Canvas"), and what a browser makes of a rule.
func (l look) problems() []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	sheet := readCSS(l.css)
	out = append(out, sheet.problems...)

	used := map[string]bool{} // whole classes, and the fixed start of a worked-out one with "*" after it
	tokensUsed := map[string]string{}
	noteTokens := func(where, text string) {
		for _, m := range tokenUse.FindAllStringSubmatch(text, -1) {
			tokensUsed[m[1]] = where
		}
	}
	noteTokens("static/app.css", blankNonCode(l.css))
	for _, m := range tokenSet.FindAllStringSubmatch(strings.Join(slices.Collect(maps.Values(l.scripts)), "\n"), -1) {
		sheet.tokens[m[1]] = true
	}

	script := func(where, js string) {
		classes, unread := scriptClasses(js)
		for _, u := range unread {
			add("%s: can't read the class in %q: use classList with the class as a word", where, u)
		}
		for _, c := range classes {
			used[c] = true
			if !sheet.classes[c] {
				add("%s: sets the class %q, which the stylesheet does not have", where, c)
			}
		}
	}
	for _, file := range slices.Sorted(maps.Keys(l.scripts)) {
		script(file, l.scripts[file])
	}

	for file, task := range l.notMoved {
		if _, ok := l.templates[file]; !ok {
			add("%s is on the list of pages not yet moved (%s) and is not there: take it off", file, task)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(l.templates)) {
		page, err := readTemplate(file, l.templates[file])
		if err != nil {
			add("%s: %v", file, err)
			continue
		}
		var own []string
		note := func(format string, args ...any) { own = append(own, file+": "+fmt.Sprintf(format, args...)) }
		for _, name := range slices.Sorted(maps.Keys(page)) {
			hasOwnClass := false
			for _, el := range page[name] {
				if el.name == "style" {
					note("a <style> of its own: rules belong in the stylesheet")
				}
				if el.name == "html" && file != "base.html" && file != "parts.html" {
					note("writes a whole page by hand: use the part %q", "bare-start")
				}
				if el.name == "script" {
					script(file, el.text)
				}
				for _, a := range el.attrs {
					switch {
					case a.name == "style":
						noteTokens(file, a.value)
						for _, m := range tokenDefined.FindAllStringSubmatch(a.value, -1) {
							sheet.tokens[m[1]] = true
						}
						for _, p := range styleProblems(a.value) {
							note("<%s style>: %s", el.name, p)
						}
					case colourAttrs[a.name]:
						noteTokens(file, a.value)
						for _, c := range colours(a.value) {
							note("<%s %s>: %q is a colour of its own: use a token", el.name, a.name, c)
						}
					case a.name == "class":
						for _, c := range strings.Fields(a.value) {
							start, _, workedOut := strings.Cut(c, workedOutMark)
							if !workedOut {
								used[c] = true
								hasOwnClass = hasOwnClass || c == name
								if !sheet.classes[c] {
									note("<%s>: the class %q is not in the stylesheet", el.name, c)
								}
								if file != "parts.html" && slices.Contains(templateParts, c) {
									note("<%s class=%q>: writes the part %q by hand: use {{template %q}}", el.name, c, c, c)
								}
								continue
							}
							if start == "" {
								note("<%s>: can't read a class that is worked out whole: give it a fixed start", el.name)
								continue
							}
							used[start+"*"] = true
							if !hasPrefix(sheet.classes, start) {
								note("<%s>: no class in the stylesheet starts with %q", el.name, start)
							}
						}
					}
				}
			}
			if file == "parts.html" && !hasOwnClass && !strings.HasPrefix(name, "bare-") && slices.Contains(templateParts, name) {
				note("the part %q has no class %q, so one written by hand would not be seen", name, name)
			}
		}
		if task, ok := l.notMoved[file]; !ok {
			out = append(out, own...)
		} else if len(own) == 0 {
			add("%s follows the rules: take it off the list of pages not yet moved (%s)", file, task)
		}
	}

	for token, where := range tokensUsed {
		if !sheet.tokens[token] {
			add("%s: uses %s, which the stylesheet does not define", where, token)
		}
	}
	for class := range sheet.classes {
		if used[class] {
			continue
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(used)), func(u string) bool {
			start, open := strings.CutSuffix(u, "*")
			return open && strings.HasPrefix(class, start)
		}) {
			add("static/app.css: no page and no script uses the class %q", class)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

var (
	tokenUse     = regexp.MustCompile(`var\(\s*(--[\w-]+)\s*\)`) // one with a fallback needs no definition
	tokenSet     = regexp.MustCompile(`setProperty\(\s*['"](--[\w-]+)`)
	tokenDefined = regexp.MustCompile(`(?:^|;)\s*(--[\w-]+)\s*:`)
	colourAttrs  = map[string]bool{"fill": true, "stroke": true, "stop-color": true, "flood-color": true,
		"lighting-color": true, "color": true, "bgcolor": true}
)

func hasPrefix(classes map[string]bool, start string) bool {
	for c := range classes {
		if strings.HasPrefix(c, start) {
			return true
		}
	}
	return false
}

// styleProblems reads an inline style, which may only hold what the server
// works out, such as the width of a bar.
func styleProblems(style string) []string {
	var out []string
	for _, decl := range strings.Split(style, ";") {
		if strings.TrimSpace(decl) == "" {
			continue
		}
		name, value, ok := strings.Cut(decl, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		switch {
		case !ok || strings.Contains(name, workedOutMark):
			out = append(out, "can't read a style that is worked out whole: write what it sets")
		case regexp.MustCompile(`color|background|fill|stroke|shadow`).MatchString(name) || len(colours(value)) > 0:
			out = append(out, fmt.Sprintf("%s: a colour belongs in the stylesheet", name))
		case !strings.Contains(value, workedOutMark):
			out = append(out, fmt.Sprintf("%s:%s is fixed: use a class", name, value))
		}
	}
	return out
}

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

func readCSS(css string) stylesheet {
	s := stylesheet{classes: map[string]bool{}, tokens: map[string]bool{}}
	add := func(at int, format string, args ...any) {
		s.problems = append(s.problems, fmt.Sprintf("static/app.css:%d: ", 1+strings.Count(css[:at], "\n"))+fmt.Sprintf(format, args...))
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
		css:       read(staticFS, "static/app.css")["static/app.css"],
		scripts:   read(staticFS, "static/*.js"),
		templates: read(templateFS, "templates/*.html"),
		notMoved:  notMoved,
	}
}

// TestEveryPageIsMadeFromTheSharedParts is T5-AC1.
func TestEveryPageIsMadeFromTheSharedParts(t *testing.T) {
	t.Parallel()
	l := shipped(t)
	for _, p := range handler.Pages {
		if _, ok := l.templates[p.File]; !ok {
			t.Errorf("T5-AC1 %s is a page and the guard does not read it", p.File)
		}
	}
	for _, problem := range l.problems() {
		t.Errorf("T5-AC1 %s", problem)
	}
}

// TestTheIconOfTheBrowserTabHasTheColoursOfTheTokens is GRD-R10: the icon is a
// file of its own, which can't use a token, so it repeats their values.
func TestTheIconOfTheBrowserTabHasTheColoursOfTheTokens(t *testing.T) {
	t.Parallel()
	icon, err := staticFS.ReadFile("static/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	css := blankNonCode(shipped(t).css)
	tokens := map[string]bool{}
	for _, m := range regexp.MustCompile(`--[\w-]+:\s*(#[0-9A-Fa-f]{3,8})\b`).FindAllStringSubmatch(css, -1) {
		tokens[strings.ToLower(m[1])] = true
	}
	if len(tokens) == 0 {
		t.Fatal("no colour found in the tokens of static/app.css")
	}
	found := colours(string(icon))
	if len(found) == 0 {
		t.Fatal("no colour found in static/favicon.svg")
	}
	for _, c := range found {
		if !tokens[strings.ToLower(c)] {
			t.Errorf("GRD-R10 static/favicon.svg has the colour %q, which no token of static/app.css has", c)
		}
	}
}

// TestTheGuardOfTheLook is T5-AC1 and T5-AC2: what fails the guard, and what it
// says. Each row changes one thing in a look with nothing wrong.
func TestTheGuardOfTheLook(t *testing.T) {
	t.Parallel()
	const page = "home.html"
	put := func(markup string) func(*look) {
		return func(l *look) {
			l.templates[page] = `{{define "content"}}<div class="card stack">` + markup + `</div>{{end}}`
		}
	}
	inSection := func(name, css string) func(*look) {
		return func(l *look) {
			head := "/* == " + name + " == */\n"
			l.css = strings.Replace(l.css, head, head+css+"\n", 1)
		}
	}
	script := func(js string) func(*look) { return func(l *look) { l.scripts["static/app.js"] += js } }
	both := func(a, b func(*look)) func(*look) { return func(l *look) { a(l); b(l) } }

	for _, tc := range []struct {
		name   string
		change func(*look)
		want   []string // each names the file and the thing; none: the guard passes
	}{
		{"nothing wrong", func(*look) {}, nil},

		// A page.
		{"a fixed style", put(`<p style="margin-top:4px">x</p>`), []string{`home.html: <p style>: margin-top:4px is fixed`}},
		{"a fixed style beside a worked-out one", put(`<p style="width:{{.W}}%;height:9px"></p>`), []string{`home.html: <p style>: height:9px is fixed`}},
		{"a fixed style in the branch hardly ever taken", put(`{{if .A}}x{{else if .B}}y{{else}}<p style="top:0"></p>{{end}}`), []string{`home.html: <p style>: top:0 is fixed`}},
		{"a fixed value that a condition picks", put(`<p style="{{if .A}}opacity:.5{{end}}"></p>`), []string{`home.html: <p style>: opacity:.5 is fixed`}},
		{"a style in single quotes and capitals", put(`<P STYLE='top:0'></P>`), []string{`home.html: <p style>: top:0 is fixed`}},
		{"a style worked out whole", put(`<p style="{{.Style}}"></p>`), []string{`home.html: <p style>: can't read a style`}},
		{"a worked-out width alone", put(`<p style="width:{{.W}}%"></p>`), nil},
		{"a worked-out colour", put(`<p style="background-color:{{.C}}"></p>`), []string{`home.html: <p style>: background-color: a colour belongs`}},
		{"a colour in a drawing", put(`<svg><path fill="none" stroke="#56B0EA"/></svg>`), []string{`home.html: <path stroke>: "#56B0EA" is a colour`}},
		{"a drawing in a token's colour, or the text's", put(`<svg fill="currentColor"><path stroke="var(--ink)"/></svg>`), nil},
		{"rules in a page", put(`<style>.card { top: 0 }</style>`), []string{`home.html: a <style> of its own`}},
		{"a class the stylesheet lacks", put(`<p class="tile">x</p>`), []string{`home.html: <p>: the class "tile" is not in the stylesheet`}},
		{"a class the stylesheet lacks, under a condition", put(`<p class="card {{if .A}}{{else}}tile{{end}}">x</p>`), []string{`home.html: <p>: the class "tile"`}},
		{"a class without quotes", put(`<p class=tile>x</p>`), []string{`home.html: <p>: the class "tile"`}},
		{"a class worked out whole", put(`<p class="{{.Kind}}">x</p>`), []string{`home.html: <p>: can't read a class`}},
		{"a class with a start the stylesheet lacks", put(`<p class="tile-{{.Kind}}">x</p>`), []string{`home.html: <p>: no class in the stylesheet starts with "tile-"`}},
		{"an example to copy, with a style and a class", put(`<pre>&lt;input style="display:none" class="mine"&gt;</pre>` +
			`<button data-copy-text='<input style="display:none" class="mine">'></button><textarea><p style="top:0"></p></textarea>`), nil},
		{"a part written by hand", put(`<div class="notice">x</div>`), []string{`home.html: <div class="notice">: writes the part "notice" by hand`}},
		{"a whole page written by hand", func(l *look) { l.templates["login.html"] = `<!DOCTYPE html><html><body class="card"></body></html>` },
			[]string{`login.html: writes a whole page by hand`}},

		// The stylesheet.
		{"a class nothing uses", inSection("Pages", `.old, .card .older { top: 0 }`), []string{`uses the class "old"`, `uses the class "older"`}},
		{"a class nothing uses, for phones only", inSection("Pages", `@MEDIA (max-width: 640px) { .old { top: 0 } }`), []string{`uses the class "old"`}},
		{"a class that is only the start of others in use", both(inSection("Pages", `.nav { top: 0 } .nav-open, .nav-back { top: 0 }`),
			both(put(`<p class="nav-back">x</p>`), script(`x.classList.add('nav-open');`))), []string{`uses the class "nav"`}},
		{"a class that is only in words and addresses", both(inSection("Pages", `.export { top: 0 }`), put(`<a href="/export" title="export">export</a>`)),
			[]string{`uses the class "export"`}},
		{"a class a condition puts on", both(inSection("Pages", `.on { top: 0 }`), put(`<p class="{{if .A}}on{{end}}"></p>`)), nil},
		{"a class the script puts on", both(inSection("Pages", `.open { top: 0 }`), script(`el.classList.toggle('open', isOpen());`)), nil},
		{"a class a page's own script puts on", both(inSection("Pages", `.open { top: 0 }`), put(`<script>if (1 < 2) document.body.classList.add("open")</script>`)), nil},
		{"a class the script only looks for", both(inSection("Pages", `.open { top: 0 }`), script(`document.querySelector('.open');`)), []string{`uses the class "open"`}},
		{"a colour outside the tokens", inSection("Parts", `.card { border: 1px solid #fff }`), []string{`static/app.css:7: border: "#fff" is a colour`}},
		{"a colour by its name, and as a function", inSection("Pages", `.card { color: White; box-shadow: 0 0 1px rgba(0, 0, 0, .1) }`),
			[]string{`color: "White" is a colour`, `box-shadow: "rgba(" is a colour`}},
		{"a colour that is a new token in the wrong place", inSection("Pages", `.card { --tint: #fff }`), []string{`--tint: "#fff" is a colour`}},
		{"no colour: a mix of tokens, words, names, a comment", inSection("Parts",
			`/* was #fff */ .card { color: inherit; background: color-mix(in srgb, var(--ink) 9%, transparent); font-family: Tan; content: "red"; mask: url(a.svg#fade) }`), nil},
		{"a token that is not defined", inSection("Parts", `.card { color: var(--inc) }`), []string{`static/app.css: uses --inc, which`}},
		{"a token that is not defined, in a page not yet moved", func(l *look) {
			l.templates["old.html"] = `<p style="color:var(--gone)"></p>`
			l.notMoved = map[string]string{"old.html": "T9"}
		}, []string{`old.html: uses --gone, which`}},
		{"a thing in Parts that is no part", both(inSection("Parts", `.tile .card { top: 0 }`), script(`x.classList.add('tile')`)), []string{`".tile .card" starts with "tile", which is no part`}},
		{"a part's own piece, and one inside it", both(inSection("Parts", `.card-title, .card .row { top: 0 }`), put(`<p class="card-title"></p><p class="row"></p>`)), nil},
		{"sections in another order", func(l *look) { l.css = strings.Replace(l.css, "== Layout ==", "== Pages ==", 1) }, []string{`its sections are ["tokens" "pages" "parts" "pages"]`}},
		{"a brace in a string and in an address", inSection("Pages", `.card { content: "}"; mask: url("a}b.png") } .old { top: 0 }`), []string{`uses the class "old"`}},
		{"a rule in a rule", inSection("Pages", `.card { top: 0; .old { color: red } }`), []string{`uses the class "old"`, `color: "red"`}},
		{"what it can't read", inSection("Pages", `@import "more.css"; .a\:b, [class*="tile"] { top: 0 }`),
			[]string{`@import`, `can't read the escape`, `can't read which classes`, `uses the class "a"`}},

		// The script.
		{"a class only the script has", script(`a.classList.add('card', 'tile');`), []string{`static/app.js: sets the class "tile"`}},
		{"a class the script works out", script(`a.classList.add(kind);`), []string{`static/app.js: can't read the class in "classList.add(kind)"`}},
		{"a class set as a whole", script(`a.className = 'card';`), []string{`static/app.js: can't read the class in ".className = 'card';"`}},

		// The list of pages not yet moved.
		{"a page on the list breaks every rule", func(l *look) {
			l.templates["old.html"] = `<style></style><p style="top:0;color:red" class="tile notice">x</p>`
			l.notMoved = map[string]string{"old.html": "T9"}
		}, nil},
		{"a page on the list keeps its classes in the stylesheet", both(inSection("Pages", `.tile { top: 0 }`), func(l *look) {
			l.templates["old.html"] = `<p style="top:0" class="tile">x</p>`
			l.notMoved = map[string]string{"old.html": "T9"}
		}), nil},
		{"a page on the list follows the rules", func(l *look) { l.notMoved = map[string]string{page: "T7"} }, []string{`home.html follows the rules: take it off the list of pages not yet moved (T7)`}},
		{"a page on the list is gone", func(l *look) { l.notMoved = map[string]string{"gone.html": "T7"} }, []string{`gone.html is on the list`}},

		// The parts.
		{"a part that is not drawn with its own class", func(l *look) {
			l.templates["parts.html"] = `{{define "notice"}}<div class="card">{{.Text}}</div>{{end}}`
			l.css = strings.Replace(l.css, ".notice { padding: 4px } .notice-error { font-weight: 700 }", "", 1)
		}, []string{`the part "notice" has no class "notice"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := look{
				css: `/* == Tokens == */
:root { --ink: #102a3b }
@media (prefers-color-scheme: dark) { :root { --ink: rgb(232, 241, 246) } }
/* == Layout == */
.stack { display: grid }
/* == Parts == */
.card { color: var(--ink) }
.notice { padding: 4px } .notice-error { font-weight: 700 }
/* == Pages == */
`,
				scripts: map[string]string{"static/app.js": "var a = document.body;\n"},
				templates: map[string]string{
					"parts.html": `{{define "notice"}}<div class="notice notice-{{.Kind}}">{{.Text}}</div>{{end}}`,
					"forms.html": `{{define "content"}}<div class="card stack">{{template "notice" .}}</div>{{end}}`,
					page:         `{{define "content"}}<div class="card stack">{{template "notice" .}}</div>{{end}}`,
				},
			}
			tc.change(&l)
			got := l.problems()
			for _, want := range tc.want {
				if !slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, want) }) {
					t.Errorf("T5-AC1 no problem says %q", want)
				}
			}
			if len(got) != len(tc.want) {
				t.Errorf("T5-AC1 %d problems, want %d:\n%s", len(got), len(tc.want), strings.Join(got, "\n"))
			}
		})
	}
}

// TestThePartsAreTheOnesOfTheDesign is T5-AC2: which there are, and each once.
func TestThePartsAreTheOnesOfTheDesign(t *testing.T) {
	t.Parallel()
	l := shipped(t)

	definedIn := map[string][]string{}
	callers := map[string][]string{}
	for file, text := range l.templates {
		set := map[string]*parse.Tree{}
		tree := parse.New(file)
		tree.Mode = parse.SkipFuncCheck
		if _, err := tree.Parse(text, "", "", set); err != nil {
			t.Errorf("T5-AC2 %s: %v", file, err) // two of one name in a file, for one
			continue
		}
		for name := range set {
			if name != file {
				definedIn[name] = append(definedIn[name], file)
			}
		}
		for _, m := range regexp.MustCompile(`\{\{-?\s*template\s+"([^"]+)"`).FindAllStringSubmatch(text, -1) {
			callers[m[1]] = append(callers[m[1]], file)
		}
	}
	var parts []string
	for name, files := range definedIn {
		if slices.Contains(files, "parts.html") {
			parts = append(parts, name)
			if len(files) > 1 {
				t.Errorf("T5-AC2 the part %q is written in %v, want in parts.html alone", name, files)
			}
		}
	}
	slices.Sort(parts)
	if want := slices.Sorted(slices.Values(templateParts)); !slices.Equal(parts, want) {
		t.Errorf("T5-AC2 parts.html has %q\nwant exactly %q", parts, want)
	}

	// A piece that several files use is a part, so it is in parts.html. These
	// are none: the frame, the pictures, one question two pages ask, and the
	// words of one notice.
	shared := []string{"base", "content", "header-actions", "icons", "access-fields", "degraded-notice"}
	for name, files := range callers {
		if slices.Contains(shared, name) || slices.Contains(definedIn[name], "parts.html") {
			continue
		}
		for _, file := range files {
			if !slices.Contains(definedIn[name], file) {
				t.Errorf("T5-AC2 %s uses %q of %v: what several files use is a part, in parts.html", file, name, definedIn[name])
			}
		}
	}

	classes := readCSS(l.css).classes
	for _, class := range classParts {
		if !classes[class] {
			t.Errorf("T5-AC2 the stylesheet has no class %q", class)
		}
	}
}

// What both lists have, and what both panels have, is written once (T11's A7 and
// A9), and AGENTS.md names every part there is. The buttons of a bar stay on their
// page, beside their form, so that the check of the questions can read them.
func TestWhatTwoPagesShareIsWrittenOnce(t *testing.T) { // T5-AC2
	t.Parallel()
	l := shipped(t)
	for name, mark := range map[string]string{
		"the bar over a list": "data-bulk-all", "the number that is ticked": "data-bulk-count", "the tick box of a row": "data-bulk-item",
		"a reason a message is held": "ruleLabel",
	} {
		var in []string
		for file, text := range l.templates {
			for range strings.Count(text, mark) {
				in = append(in, file)
			}
		}
		if !slices.Equal(in, []string{"parts.html"}) {
			t.Errorf("T5-AC2 %s (%s) is written in %q, want once, in parts.html", name, mark, slices.Sorted(slices.Values(in)))
		}
	}
	for part, pages := range map[string][]string{
		"reasons": {"quarantine.html", "submission_detail.html"}, "field-tick": {"quarantine.html", "form_detail.html"},
	} {
		for _, page := range pages {
			if !regexp.MustCompile(`\{\{-?\s*template\s+"` + part + `"`).MatchString(l.templates[page]) {
				t.Errorf("T5-AC2 %s does not use the part %q", page, part)
			}
		}
	}
	rules, err := os.ReadFile("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range templateParts {
		if !strings.Contains(string(rules), "`"+part+"`") {
			t.Errorf("T5-AC2 AGENTS.md does not name the part %q", part)
		}
	}
}

// TestAPartShowsWhatItIsGivenAsTyped is T5-AC2. The names of the values are the
// ones every page hands to a part.
func TestAPartShowsWhatItIsGivenAsTyped(t *testing.T) {
	t.Parallel()
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	const name, text = `Ada <b class="x">& "Co"</b>`, `it's <script>alert(1)</script> </textarea></title><img src=x onerror=alert(2)>`
	for part, data := range map[string]map[string]any{
		"page-head":  {"Title": name, "Text": text},
		"notice":     {"Kind": "error", "Text": text},
		"empty":      {"Title": name, "Text": text},
		"field":      {"Name": "city", "Label": name, "Value": text, "Hint": name, "Error": text},
		"person":     {"Name": name, "Email": text},
		"number":     {"Label": name, "Value": text},
		"code":       {"Text": text},
		"question":   {"Title": name, "Text": text},
		"bare-start": {"Title": name},
	} {
		var page strings.Builder
		if err := templates["login.html"].ExecuteTemplate(&page, part, data); err != nil {
			t.Errorf("T5-AC2 %s: %v", part, err)
			continue
		}
		elements, shown := readHTML(page.String())
		for _, el := range elements {
			if el.name == "b" || el.name == "img" || strings.Contains(el.text, "alert") && el.name == "script" {
				t.Errorf("T5-AC2 %s makes a <%s> of what it was given:\n%s", part, el.name, page.String())
			}
			shown += "\n" + el.text
			for _, a := range el.attrs {
				shown += "\n" + a.value
			}
		}
		for key, value := range data {
			if key != "Kind" && key != "Name" || part == "person" {
				if !strings.Contains(shown, value.(string)) {
					t.Errorf("T5-AC2 %s does not show its %s as typed:\n%s", part, key, page.String())
				}
			}
		}
	}
}

// TestMainKeepsNoListOfPages is T5-AC1: a page is named once, in handler.Pages.
func TestMainKeepsNoListOfPages(t *testing.T) {
	t.Parallel()
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range handler.Pages {
		if templates[p.File] == nil {
			t.Errorf("%s is in handler.Pages and the program does not parse it", p.File)
		}
	}
	if len(templates) != len(handler.Pages) {
		t.Errorf("the program parses %d pages, handler.Pages has %d", len(templates), len(handler.Pages))
	}
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range handler.Pages {
		if p.File != "404.html" && p.File != "500.html" && strings.Contains(string(source), `"`+p.File+`"`) {
			t.Errorf("main.go names %s itself; it reads handler.Pages", p.File)
		}
	}
}

// TestCodeIsDrawnByItsPart is T5-AC2: a page that is moved hands what is there
// to be copied to the part "code", and writes no box for it.
func TestCodeIsDrawnByItsPart(t *testing.T) {
	t.Parallel()
	l := shipped(t)
	read := 0
	for file, text := range l.templates {
		// A waitlist's code box came to the part before the rest of its page.
		if _, later := l.notMoved[file]; later && file != "waitlist_edit.html" || file == "parts.html" {
			continue
		}
		page, err := readTemplate(file, text)
		if err != nil {
			t.Fatal(err)
		}
		for _, elements := range page {
			read += len(elements)
			if slices.ContainsFunc(elements, func(el element) bool { return el.name == "pre" }) {
				t.Errorf("T5-AC2 %s writes a <pre> by hand: use the part %q", file, "code")
			}
		}
	}
	if read == 0 {
		t.Fatal("no page was read")
	}
}

// TestTheStylesheetNamesTheTasksThatAreLeft is T5-AC1: what it says of the
// pages still to be moved is what the list says.
func TestTheStylesheetNamesTheTasksThatAreLeft(t *testing.T) {
	t.Parallel()
	l := shipped(t)
	_, says, found := strings.Cut(l.css, "/* == Pages ==")
	says, _, _ = strings.Cut(says, "*/")
	named := regexp.MustCompile(`\bT\d+\b`).FindAllString(says, -1)
	left := slices.Collect(maps.Values(l.notMoved))
	slices.Sort(named)
	slices.Sort(left)
	if named, left = slices.Compact(named), slices.Compact(left); !found || !slices.Equal(named, left) {
		t.Errorf("T5-AC1 over the section Pages static/app.css names %v, and the pages not yet moved are of %v", named, left)
	}
}
