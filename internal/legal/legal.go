// Package legal is the four legal texts of the hosted service: the terms, the privacy page, what
// is not acceptable, and who is responsible for the data. An install has none of them.
//
// The texts are files in texts/, each with a version, the day it holds from and what changed. Who
// runs the service comes from the settings and every number from whoever keeps to it, so this
// package is given both and writes down neither. Beside each text is a list, <name>.held, of what
// holds each of its sentences.
package legal

import (
	"embed"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/barancezayirli/formward/internal/date"
)

//go:embed texts/*.txt
var texts embed.FS

// NoticeDays is how long before a change that matters everybody is told of it.
const NoticeDays = 30

// Values is what the texts are filled in with. None of it may be missing, and none of it is ever
// markup: a name with two stars in it shows two stars.
type Values struct {
	Name     string // who runs the service
	Kind     string // "a person" or "a company"
	Address  string // where they get post, on one line
	Contact  string // their email address
	Site     string // the address of the service, which each link of the plain text is made of
	Law      string // the place whose law holds
	Currency string // of the smallest sum that is answered for

	Helpers []Helper // the companies that help to run it, in this order

	NoticeDays, BackupDays, LogDays, VisitDays            int
	TriesAgainDays, UnpaidEndsDays                        int
	SessionDays, KnownBrowserDays, InviteDays, ExportDays int
	VerifyHours, QuestionHours, UsedLinkMinutes           int
	MarkDays, LetterDays                                  int

	Counts bool // the visits to the website are counted
}

// Helper is a company that helps to run the service.
type Helper struct {
	Name, Place, For string
	Messages         bool // it may come near what is sent through a form
}

// Page is one text, filled in.
type Page struct {
	Path    string // its address on the website
	Title   string
	Version string        // a day, as 2027-01-15
	From    time.Time     // the day it holds from
	Day     string        // From as a sentence has it
	Changed string        // what is new in this version
	HTML    template.HTML // without the title
	Text    string        // the whole of it for an email, with its title
	Summary string        // the first sentence of its first paragraph
}

// fourTexts are the four pages in the order in which they are drawn, each with the name of its file.
var fourTexts = []struct {
	path, file string
	terms      bool // it is the terms, or part of them
}{
	{termsPath, "terms", true}, {"/privacy", "privacy", false}, {"/acceptable-use", "use", true}, {"/data", "data", true},
}

const termsPath = "/terms"

// WithTerms are the terms and, after them, the pages that are part of them and newer than the
// version accepted: what somebody who accepted that one has not seen. accepted is "" for none.
// pages are those of Pages, or none.
func WithTerms(pages []Page, accepted string) []Page {
	if _, err := time.Parse(time.DateOnly, accepted); err != nil {
		accepted = ""
	}
	var all []Page
	for _, one := range fourTexts {
		for _, page := range pages {
			if page.Path == one.path && one.terms && (one.path == termsPath || page.Version > accepted) {
				all = append(all, page)
			}
		}
	}
	return all
}

var aHeading = regexp.MustCompile(`<h2>(.*?)</h2>`)

// Headings are the headings of the text, as its plain text has them.
func (p Page) Headings() []string {
	var all []string
	for _, one := range aHeading.FindAllStringSubmatch(string(p.HTML), -1) {
		all = append(all, html.UnescapeString(one[1]))
	}
	return all
}

// Pages are the four of them as they are drawn, the terms first. It gives an error where a value is
// missing or a text can't be read.
func Pages(v Values) ([]Page, error) {
	if err := v.whole(); err != nil {
		return nil, err
	}
	all := make([]Page, 0, len(fourTexts))
	for _, one := range fourTexts {
		raw, err := texts.ReadFile("texts/" + one.file + ".txt")
		if err != nil {
			return nil, err
		}
		page, err := Read(string(raw), v)
		if err != nil {
			return nil, fmt.Errorf("the text %s: %w", one.file, err)
		}
		page.Path = one.path
		all = append(all, page)
	}
	return all, nil
}

// whole says which value is missing.
func (v Values) whole() error {
	of := reflect.ValueOf(v)
	for i := range of.NumField() {
		name, field := of.Type().Field(i).Name, of.Field(i)
		switch field.Kind() {
		case reflect.String:
			if strings.TrimSpace(field.String()) == "" {
				return fmt.Errorf("legal: %s is missing", name)
			}
		case reflect.Int:
			if field.Int() <= 0 {
				return fmt.Errorf("legal: %s is %d", name, field.Int())
			}
		}
	}
	near := false
	for _, h := range v.Helpers {
		for _, one := range []string{h.Name, h.Place, h.For} {
			if strings.TrimSpace(one) == "" {
				return errors.New("legal: one of Helpers has no name, place or purpose")
			}
		}
		near = near || h.Messages
	}
	if !near {
		return errors.New("legal: none of Helpers comes near the messages, and the server always does")
	}
	return nil
}

// The two signs that stand round the number of a value while the marks of a text are read, so
// that nothing of a value is read as a mark.
const before, after = "\uE000", "\uE001"

// marked is v with a stand-in for every string, and what puts the values back.
func (v Values) marked() (Values, *strings.Replacer) {
	var pairs []string
	stand := func(s reflect.Value) {
		mark := before + strconv.Itoa(len(pairs)/2) + after
		pairs = append(pairs, mark, s.String())
		s.SetString(mark)
	}
	v.Helpers = slices.Clone(v.Helpers)
	of := reflect.ValueOf(&v).Elem()
	for i := range of.NumField() {
		if field := of.Field(i); field.Kind() == reflect.String {
			stand(field)
		}
	}
	for i := range v.Helpers {
		helper := reflect.ValueOf(&v.Helpers[i]).Elem()
		for j := range helper.NumField() {
			if field := helper.Field(j); field.Kind() == reflect.String {
				stand(field)
			}
		}
	}
	return v, strings.NewReplacer(pairs...)
}

// Read fills in and reads one text. After a head of lines "key: value" come paragraphs, headings
// ("## "), lists ("- "), **bold** and [links](/terms). Whatever else looks like markup, a key that
// it doesn't know and a value that it isn't given are errors.
func Read(text string, v Values) (Page, error) {
	head, body, _ := strings.Cut(text, "\n\n")
	page, err := readHead(head)
	if err != nil {
		return Page{}, err
	}
	if strings.ContainsAny(body, before+after) {
		return Page{}, errors.New("the text has a sign that stands for a value")
	}
	filling, err := texttemplate.New("").Parse(body)
	if err != nil {
		return Page{}, err
	}
	marked, values := v.marked()
	var filled strings.Builder
	if err := filling.Execute(&filled, marked); err != nil {
		return Page{}, err
	}
	r := reading{values: values, site: strings.TrimRight(v.Site, "/")}
	if err := r.blocks(filled.String()); err != nil {
		return Page{}, err
	}
	if len(r.text) == 0 {
		return Page{}, errors.New("the text says nothing")
	}
	page.HTML = template.HTML(strings.Join(r.html, "\n")) // every word of it was escaped by inline
	page.Summary = r.summary
	page.Text = strings.Join(append([]string{page.Title, "From " + page.Day}, r.text...), "\n\n") + "\n"
	return page, nil
}

// readHead reads the lines "key: value" before the first empty line.
func readHead(head string) (Page, error) {
	said := map[string]string{"title": "", "version": "", "from": "", "changed": ""}
	for _, line := range strings.Split(head, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		was, known := said[key]
		if !known || was != "" || value == "" {
			return Page{}, fmt.Errorf("the head has the line %q: it takes title, version, from and changed, each once", line)
		}
		said[key] = value
	}
	for key, value := range said {
		if value == "" {
			return Page{}, fmt.Errorf("the head has no %s", key)
		}
	}
	if _, err := time.Parse(time.DateOnly, said["version"]); err != nil {
		return Page{}, fmt.Errorf("the version is no day: %w", err)
	}
	from, err := time.Parse(time.DateOnly, said["from"])
	if err != nil {
		return Page{}, fmt.Errorf("from is no day: %w", err)
	}
	return Page{Title: said["title"], Version: said["version"], From: from, Day: date.WithYear(from), Changed: said["changed"]}, nil
}

// reading is one body while it is read: each block once as a page has it and once as plain text.
type reading struct {
	values     *strings.Replacer
	site       string
	html, text []string

	paragraph, items []string // the lines of the block that is open
	summary          string
}

func (r *reading) blocks(body string) error {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		var err error
		switch {
		case line == "":
			err = r.end()
		case strings.HasPrefix(line, "#"):
			words, is := strings.CutPrefix(line, "## ")
			if !is || strings.TrimSpace(words) == "" {
				return fmt.Errorf("%q is no heading of the kind \"## \"", line)
			}
			if err = r.end(); err == nil {
				err = r.block("h2", words)
			}
		case strings.HasPrefix(line, "* "), strings.HasPrefix(line, "+ "), strings.HasPrefix(line, "> "):
			return fmt.Errorf("%q begins with a mark that no text has", line)
		case strings.HasPrefix(line, "- "):
			if len(r.paragraph) > 0 {
				err = r.end()
			}
			r.items = append(r.items, line[2:])
		default:
			if len(r.items) > 0 {
				err = r.end()
			}
			r.paragraph = append(r.paragraph, line)
		}
		if err != nil {
			return err
		}
	}
	return r.end()
}

// end closes the block that is open.
func (r *reading) end() error {
	paragraph, items := r.paragraph, r.items
	r.paragraph, r.items = nil, nil
	if len(paragraph) > 0 {
		return r.block("p", strings.Join(paragraph, " "))
	}
	if len(items) == 0 {
		return nil
	}
	list, plain := "<ul>", make([]string, len(items))
	for i, item := range items {
		page, text, err := r.inline(item)
		if err != nil {
			return err
		}
		list, plain[i] = list+"<li>"+page+"</li>", "- "+text
	}
	r.html, r.text = append(r.html, list+"</ul>"), append(r.text, strings.Join(plain, "\n"))
	return nil
}

// block adds a paragraph or a heading.
func (r *reading) block(tag, words string) error {
	page, text, err := r.inline(words)
	if err != nil {
		return err
	}
	r.html, r.text = append(r.html, "<"+tag+">"+page+"</"+tag+">"), append(r.text, text)
	if tag == "p" && r.summary == "" {
		// Cut before the values are in: a full stop in a name ends no sentence. A search shows
		// it, so a link is its words alone.
		said := linkIn.ReplaceAllString(strings.ReplaceAll(words, "**", ""), "$1")
		first, _, more := strings.Cut(said, ". ")
		if more {
			first += "."
		}
		r.summary = r.values.Replace(first)
	}
	return nil
}

// aLinkAs is a link as a text writes it: its words, then where it leads.
const aLinkAs = `\[([^\[\]]+)\]\(([^()\s\\]*)\)`

var (
	linkIn = regexp.MustCompile(aLinkAs)
	aLink  = regexp.MustCompile("^" + aLinkAs)
	markup = regexp.MustCompile(`<[A-Za-z/!?]`)
)

// inline reads bold and links in the words of one block.
func (r *reading) inline(words string) (page, text string, err error) {
	var p, t strings.Builder
	plain := func(s string) error {
		if markup.MatchString(s) || strings.Contains(s, "](") {
			return fmt.Errorf("%q has a tag or half a link", s)
		}
		s = r.values.Replace(s)
		p.WriteString(template.HTMLEscapeString(s))
		t.WriteString(s)
		return nil
	}
	for words != "" {
		at := len(words)
		for _, mark := range []string{"**", "["} {
			if i := strings.Index(words, mark); i >= 0 && i < at {
				at = i
			}
		}
		if err := plain(words[:at]); err != nil {
			return "", "", err
		}
		switch words = words[at:]; {
		case words == "":
		case strings.HasPrefix(words, "**"):
			strong, rest, closed := strings.Cut(words[2:], "**")
			if !closed || strong == "" {
				return "", "", fmt.Errorf("%q has bold that isn't closed", words)
			}
			inside, said, err := r.inline(strong)
			if err != nil {
				return "", "", err
			}
			p.WriteString("<strong>" + inside + "</strong>")
			t.WriteString(said)
			words = rest
		default:
			link := aLink.FindStringSubmatch(words)
			if link == nil {
				return "", "", fmt.Errorf("%q is no link", words)
			}
			to, err := r.address(link[2])
			if err != nil {
				return "", "", err
			}
			inside, said, err := r.inline(link[1])
			if err != nil {
				return "", "", err
			}
			p.WriteString(`<a href="` + template.HTMLEscapeString(link[2]) + `">` + inside + "</a>")
			t.WriteString(said + " (" + to + ")")
			words = words[len(link[0]):]
		}
	}
	return p.String(), t.String(), nil
}

// address is the whole address that a link of a text leads to: a path of the service, or another
// site with https.
func (r *reading) address(href string) (string, error) {
	if strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") && !strings.Contains(href, before) {
		return r.site + href, nil
	}
	if at, err := url.Parse(href); err == nil && at.Scheme == "https" && at.Host != "" && !strings.Contains(href, before) {
		return href, nil
	}
	return "", fmt.Errorf("the link %q leads to no page of ours and to no site with https", href)
}
