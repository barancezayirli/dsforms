package main

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template/parse"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/handler"
)

// The guard of the look (T5-AC1, T5-AC2; planning/decisions/0002-shared-parts.md).
//
// notMoved is every template that is not made from the shared parts yet, with
// the task that does it. It only gets shorter: a page is taken off by its task,
// and one that follows the rules and is still here fails. Nothing is added.
var notMoved = map[string]string{}

// templateParts are the parts of design §3a that take only values. Each is one
// {{define}} in templates/parts.html, and the class it is drawn with has its
// name. A task that adds one changes this list and says so.
var templateParts = []string{
	"page-head", "notice", "empty", "field", "person", "number", "code", "pager", "question", "bare-start", "bare-end",
	"message-fields", "reasons", "field-tick", "styles", "plan-has", "plan-head", "extra-rows", "extras-box", "step", "step-kind", "connection", "stops",
	"made-with", "settings-tabs", "run-for", "head",
	"web-start", "web-end", // the frame of every page of the website: its header, its footer and what is between (T61)
	"pay-shut", "card-note", "cost-unknown", "change-waits", // what two or three pages of payment say, once each (P11)
}

// madeOfAnother are pieces that two pages have and that are no part: each is the words of this part
// with a button under it, and has no look beside theirs.
var madeOfAnother = map[string]string{"bank-waits": "notice"}

// drawnAs are parts that have the look of this other one and none of their own, so no class has their name. Those of
// the pages of payment are words of one notice each, and card-note is a line of quiet text (P11).
var drawnAs = map[string]string{"settings-tabs": "field-choice", "pay-shut": "notice", "cost-unknown": "notice", "change-waits": "notice", "card-note": "muted",
	"run-for": "field-pick"} // the choice of messages, on the page of each kind and on that of Twenty (T52)

// classParts are the ones that hold other content, and the layout: one class each.
var classParts = []string{"card", "list", "side-panel", "when", "lines", "stack", "cluster", "split"}

// partClasses is what a class of the stylesheet's Parts section may start with:
// the parts of design §3a, by the class each has, and nothing else.
var partClasses = []string{
	"page-head", "card", "list", "person", "btn", "field", "tag", "notice", "empty", "number", "message", "question",
	"code", "side-panel", "bar", "tabs", "pager", "bare", "when", "lines", "line",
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
			hasOwnClass, as := false, drawnAs[name]
			for _, el := range page[name] {
				for _, a := range el.attrs {
					if as == "" || a.name != "class" && a.name != "style" {
						continue
					}
					for _, c := range strings.Fields(a.value) {
						if a.name == "style" || c != as && !strings.HasPrefix(c, as+"-") {
							note("the part %q has a look of its own, %s=%q: it is drawn as %q", name, a.name, a.value, as)
							break
						}
					}
				}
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
			if file == "parts.html" && !hasOwnClass && !strings.HasPrefix(name, "bare-") && !strings.HasPrefix(name, "web-") && name != "styles" && name != "head" && as == "" && slices.Contains(templateParts, name) {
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

	tabs := func(markup string) func(*look) {
		return both(inSection("Pages", `.field-choice, .field-choice-opt { top: 0 }`), func(l *look) {
			l.templates["parts.html"] += `{{define "settings-tabs"}}` + markup + `{{end}}`
		})
	}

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
		{"a part that is drawn as another", tabs(`<nav class="field-choice"><a class="field-choice-opt">x</a></nav>`), nil},
		{"a part that is drawn as another, with a class beside it", tabs(`<nav class="field-choice card"><a class="field-choice-opt">x</a></nav>`),
			[]string{`the part "settings-tabs" has a look of its own, class="field-choice card"`}},
		{"a part that is drawn as another, with a class of its name", both(inSection("Pages", `.settings-tabs { top: 0 }`), tabs(`<nav class="settings-tabs"><a class="field-choice field-choice-opt">x</a></nav>`)),
			[]string{`the part "settings-tabs" has a look of its own, class="settings-tabs"`}},
		{"a part that is drawn as another, with a style", tabs(`<nav class="field-choice" style="width:{{.W}}%"><a class="field-choice-opt">x</a></nav>`),
			[]string{`the part "settings-tabs" has a look of its own, style=`}},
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
			if of := madeOfAnother[name]; of != "" {
				is := set[name].Root.String()
				if !strings.Contains(is, `{{template "`+of+`"`) {
					t.Errorf("T5-AC2 %q is not made of %q: %s", name, of, is)
				}
				for _, class := range regexp.MustCompile(`(?:class|style)="([^"]*)"`).FindAllStringSubmatch(is, -1) {
					if class[1] != "btn btn-primary" {
						t.Errorf("T5-AC2 %q has a look of its own, %s, want that of %q and a button alone", name, class[0], of)
					}
				}
			}
		}
		for _, m := range regexp.MustCompile(`\{\{-?\s*template\s+"([^"]+)"`).FindAllStringSubmatch(text, -1) {
			callers[m[1]] = append(callers[m[1]], file)
		}
	}
	for name := range drawnAs {
		if !slices.Contains(templateParts, name) {
			t.Errorf("T5-AC2 %q is drawn as another part, and is none", name)
		}
	}
	for name := range madeOfAnother {
		if files := definedIn[name]; len(files) != 1 {
			t.Errorf("T5-AC2 %q is written in %q, want in one file: with none, nothing above looked at it", name, files)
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
	// are none: the frame, the pictures, one question two pages ask, the fields of
	// a waitlist, what a page of letting an app in posts back, the tables of the apps that were let in and the card
	// that the agents of the owner of the service have (made of parts), and the words of one notice, twice: that something can't be shown, and that the
	// bank waits.
	shared := []string{"base", "content", "header-actions", "icons", "icons-hosted", "access-fields", "consent-fields", "connected-apps", "service-agents", "waitlist-fields", "degraded-notice", "delete-account", "bank-waits"}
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
		"the tabs of the settings":   `aria-label="Settings"`, // which have no class of their own
		"what a plan costs":          `class="price"`, "the box of the extras": "Added to any plan.",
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
		"plan-head": {"plan_choose.html", "web_pricing.html"}, "extras-box": {"plan.html", "plan_choose.html", "web_pricing.html"},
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
	// Whichever file of package main it is in.
	_, files := astcheck.Package(t, ".")
	var named []string
	for _, file := range files {
		named = append(named, astcheck.Strings(file)...)
	}
	if !slices.Contains(named, "404.html") {
		t.Fatal("package main names no page at all, so this looks past it")
	}
	for _, p := range handler.Pages {
		if p.File != "404.html" && p.File != "500.html" && slices.Contains(named, p.File) {
			t.Errorf("package main names %s itself; it reads handler.Pages", p.File)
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

// A marked row has round corners by the radius of its outer cells. Firefox cuts the
// background of a cell by it and never that of the row, and Chromium, which the browser
// tests run in, cuts both. So where a list is a table its cells have the tint, and the row
// has nothing under them. Stacked rows have a radius of their own (e2e/parts.spec.ts).
func TestAMarkedRowHasItsTintOnItsCells(t *testing.T) { // T7, U8
	t.Parallel()
	css := blankNonCode(allCSS(t))
	narrow := regexp.MustCompile(`@(?:media|container)[^{};]*(?:max-width|<=)[^{};]*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}`)
	css = narrow.ReplaceAllString(css, "")
	background := regexp.MustCompile(`(?:^|[;\s])background(?:-color)?\s*:\s*([^;]+)`)
	for _, state := range []string{".on", ":hover"} {
		last := map[string]string{} // of the row and of its cells, what the last rule says
		for _, rule := range regexp.MustCompile(`([^{};]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1) {
			says := background.FindAllStringSubmatch(rule[2], -1)
			if says == nil {
				continue
			}
			// ":is(a, b)" has a comma too, and stays whole.
			for _, selector := range regexp.MustCompile(`(?:[^,()]|\([^()]*\))+`).FindAllString(rule[1], -1) {
				m := regexp.MustCompile(`^\.list(?: |:not\([^()]*\) ).*\btr((?:[.:][\w-]+(?:\([^()]*\))?)+)(\s*>\s*td|\s+td)?$`).FindStringSubmatch(strings.TrimSpace(selector))
				if m == nil || !strings.Contains(m[1], state) {
					continue
				}
				part := "row"
				if m[2] != "" {
					part = "cells"
				}
				last[part] = strings.TrimSpace(says[len(says)-1][1])
			}
		}
		bare := regexp.MustCompile(`^(?:none|transparent|0)?$`)
		if row, said := last["row"]; !said || !bare.MatchString(row) {
			t.Errorf("U8 the row of a table that is %q has the background %q, want none said there", state, row)
		}
		if bare.MatchString(last["cells"]) {
			t.Errorf("U8 the cells of a row that is %q have no tint: %q", state, last["cells"])
		}
	}
}
