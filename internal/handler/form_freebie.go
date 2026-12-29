package handler

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The section of a form's settings where its freebie is set up: a file or a link, and its email.

const freebieSection = "/freebie"

// How much of an upload is read, and how long each of its words may be.
const (
	// mostSent is how much of one post is read: a file that is too large is read on for a
	// while, so that its browser hears the answer and the size can be said.
	mostSent        = 40 << 20
	mostOfAnAddress = 2000
	mostOfAWord     = 64 << 10
	mostOfAName     = 200
	mostOfALetter   = 10000
)

// sentName reads a file's name as a browser sends it: with a quote and a line break written
// as these, and nothing else.
var sentName = strings.NewReplacer("%22", `"`, "%0D", "\r", "%0A", "\n")

// sniffed is how much of a file is looked at before it is put aside.
const sniffed = 512

// What a page says of an upload that did not make it.
const (
	uploadBrokeOff = "The upload broke off, so it was not saved. Send it again."
	// tooLargeToPass is of a file that was chosen before a link, and is too much to read past.
	tooLargeToPass = "The file you had chosen is too large to be sent along, so it was not saved. Take it away, then give the link."
	// didNotArrive is said where the words behind a file were not read, followed by what to do.
	didNotArrive   = "The file was too large to be sent along, so nothing was saved, and what you typed did not arrive."
	uploadTooLong  = "The upload took too long, so it was not saved. Send it again."
	freebieNotKept = "It was not saved, and nothing is wrong with the file. Try again."
	notALink       = "That isn't a full web address. Start it with https:// or http://."
	chooseFile     = "Choose a file."
	// Not drawn: the email has to have both.
	noSubject, noText = "Write a subject.", "Write the text of the email."
	// emailHint is made here: a template would read its braces.
	emailHint = "You can use {{name}} and {{email}}."
)

// freebieData is what stands in that section.
type freebieData struct {
	// None says that nothing is given and nothing is being added.
	None bool
	// Give is "file" or "link".
	Give                          string
	Link, LinkName, Subject, Text string
	// File is the file that is kept, shown with what can be done with it; nil asks for one.
	File *keptFile
	// Exists says that the form gives something already.
	Exists bool
	// Notices stand above, and Sees says who gets it, "" where that can't be told.
	Notices []map[string]any
	Sees    string
	// Page shows what a visitor gets, Email the email of it, and People who got it.
	AddHref, ReplaceHref, Page string
	Email, People              string
	// Got is People where somebody got one that is given no more: the list is still there.
	Got  string
	Hint string
	Max  int64
	// Ask is what a browser asks before the freebie is removed.
	AskTitle, AskText string
}

// keptFile is the file as the page lists it.
type keptFile struct{ Name, Says string }

// FreebiePage renders the section, or for ?see=1 what a visitor gets and for ?file=1 its file.
func (h *AdminHandler) FreebiePage(w http.ResponseWriter, r *http.Request) {
	f, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	q := r.URL.Query()
	if q.Has("see") || q.Has("file") {
		h.seeFreebie(w, r, f.ID, q.Has("file"))
		return
	}
	data := h.settings(w, r, freebieSection, f, nil)
	h.freebieSettings(r, &data, f, nil, q.Has("add"), q.Has("replace"))
	h.Render(w, "form_edit.html", data)
}

// seeFreebie shows its owner the page of thanks with the freebie, or gives them its file.
func (h *AdminHandler) seeFreebie(w http.ResponseWriter, r *http.Request, id string, file bool) {
	given, err := h.Store.Freebie(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		h.Broke(w, err)
	case file && given.Link == "":
		if err := sendFile(w, given, h.Store.FreebieFile, nil); err != nil {
			h.Broke(w, err)
		}
	case file:
		h.NotFound(w, r)
	default:
		to := h.Root + "/admin/forms/" + id + freebieSection + "?file=1"
		page := thanksPage{AssetVer: h.AssetVer, Icon: "check-circle", Title: cameThrough, Text: hereItIs, Gift: giftCard(given, to)}
		if err := writePage(w, h.Templates["thanks.html"], "thanks.html", http.StatusOK, page, func() {}); err != nil {
			h.Broke(w, err)
		}
	}
}

// freebieSettings is that section. typed is what a save was sent with, nil for what is kept.
func (h *AdminHandler) freebieSettings(r *http.Request, data *formEditData, form store.Form, typed *freebiePost, add, replace bool) {
	at := h.Root + "/admin/forms/" + form.ID + freebieSection
	d := &freebieData{Give: "file", AddHref: at + "?add=1", ReplaceHref: at + "?replace=1",
		Page: at + "?see=1", Email: at + "/email", People: at + "/recipients", Hint: emailHint, Max: freebie.Most}
	data.Freebie = d
	given, err := h.Store.Freebie(form.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		d.None = !add && typed == nil
		lines, _, err := h.Store.GiftLines(form.ID, 0, 1, h.Limits.Now())
		if err != nil {
			log.Printf("freebie settings: who got it of %s: %v", logline.ID(form.ID), err)
		}
		// One that can't be read may have somebody.
		if err != nil || len(lines) > 0 {
			d.Got = d.People
		}
	case err != nil:
		log.Printf("freebie settings: %s: %v", logline.ID(form.ID), err)
		data.Degraded, data.Unread = true, true
	default:
		d.Exists = true
		d.Subject, d.Text = given.Subject, given.Text
		if given.Link != "" {
			d.Give, d.Link, d.LinkName = "link", given.Link, given.Name
		} else if !replace {
			d.File = &keptFile{Name: given.Name, Says: freebie.Size(given.Size) + ", added " + Day(given.Since)}
		}
		d.AskTitle = "Remove the freebie?"
		d.AskText = "Whoever has it can no longer get it. This cannot be undone."
	}
	if typed != nil {
		typed.fill(given)
		d.Link, d.LinkName, d.Subject, d.Text = typed.link, typed.linkName, typed.subject, typed.text
		if typed.give != "" {
			d.Give = typed.give
		}
	}
	// A form that gives nothing yet has nothing to say of emails or of the page after a submit.
	if d.None {
		h.freebieInPlan(r, data, d)
		return
	}
	h.whoGetsIt(r, data, d, form)
}

// freebieInPlan says so where the plan has no freebie. has is false there, and err is why the
// plan could not be asked.
func (h *AdminHandler) freebieInPlan(r *http.Request, data *formEditData, d *freebieData) (has bool, err error) {
	box, has, err := h.NotInPlan(r, plan.Freebie)
	logged("freebie settings: the plan", err)
	if box != nil {
		d.Notices = append(d.Notices, box)
	}
	data.Degraded = data.Degraded || err != nil
	return has, err
}

// whoGetsIt says what of the plan, the mail server and the page after a submit keeps the
// freebie from the visitor or from their email.
func (h *AdminHandler) whoGetsIt(r *http.Request, data *formEditData, d *freebieData, form store.Form) {
	has, err := h.freebieInPlan(r, data, d)
	// An install has a plan for nothing, and on the hosted service one that can't be read says
	// nothing of emails.
	mails, known := h.Mailer != nil, true
	var emails map[string]any
	if mails {
		why, read := h.noEmail()
		if known = read; why == store.WhyPlan {
			mails = false
			var degraded bool
			emails, degraded = h.Base.noEmail(r, "")
			data.Degraded = data.Degraded || degraded
		}
	}
	own := form.Redirect != ""
	switch {
	case err == nil && !has:
		d.Sees = "Nobody gets it for now."
	case !known || err != nil:
	case own && mails:
		d.Sees = "Visitors go to a page of your own after a submit, so they get it only by email."
	case own:
		d.Sees = "Visitors go to a page of your own after a submit, and no email can be sent, so nobody gets it."
	case mails:
		d.Sees = "The visitor gets it on the thank-you page and by email."
	default:
		d.Sees = "The visitor gets it on the thank-you page."
	}
	const shows = "so the freebie shows only on the thank-you page."
	switch {
	case own || err != nil || !has:
	case emails != nil:
		// The one sentence that is drawn, with whom to ask behind it.
		emails["Title"], emails["Text"] = "", noEmailTitle+", "+shows
		delete(emails, "Above")
		if _, asks := emails["Words"]; asks {
			emails["Text"] = noEmailTitle + ", " + shows + " "
		}
		d.Notices = append(d.Notices, emails)
	case h.Mailer == nil && h.Hosted:
		d.Notices = append(d.Notices, map[string]any{"Kind": "info", "Icon": "envelope", "Text": "Email sending is off just now, " + shows})
	case h.Mailer == nil:
		d.Notices = append(d.Notices, map[string]any{"Kind": "info", "Icon": "envelope",
			"Words": []Piece{{Text: "Email is not set up on this server, " + shows + " Set "}, {Text: "SMTP_HOST", Code: true}, {Text: " to send it too."}}})
	}
}

// freebiePost is what a save was sent with.
type freebiePost struct {
	give, link, linkName, subject, text string

	// The file, where one was sent: its name, and what was put aside of it or why not.
	sent    string
	aside   *store.Aside
	size    int64
	program bool
	empty   bool
	large   bool

	// broke says why the body was not read to its end, "" where it was.
	broke string
	// failed says that the file could not be put aside, which is nothing wrong with it.
	failed bool
	// came are the words that arrived. skipped says that the file was passed over, putOff why it
	// was not taken, and release gives back its place and room.
	came    map[string]bool
	skipped bool
	putOff  string
	release func()
}

func (p *freebiePost) close() {
	if p.aside != nil {
		p.aside.Close()
	}
	if p.release != nil {
		p.release()
	}
}

// word sets the field that is called name. Line breaks of a form are made one kind.
func (p *freebiePost) word(name, value string) {
	if p.came == nil {
		p.came = map[string]bool{}
	}
	p.came[name] = true
	switch name {
	case "give":
		p.give = value
	case "link":
		p.link = strings.TrimSpace(value)
	case "link_name":
		p.linkName = strings.TrimSpace(value)
	case "subject":
		p.subject = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(value))
	case "text":
		p.text = strings.ReplaceAll(value, "\r\n", "\n")
	}
}

// readCount says how much was read of what it reads, and what ended it.
type readCount struct {
	io.Reader
	n   int64
	err error
}

func (c *readCount) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n += int64(n)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

// why is what the page says of a body that ended with err.
func why(err error) string {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return uploadTooLong
	}
	return uploadBrokeOff
}

// readFreebie reads a save: its words, and its file beside the database. The words may stand
// before the file or behind it.
func (h *AdminHandler) readFreebie(w http.ResponseWriter, r *http.Request, post *freebiePost, there func() bool) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, mostOfAWord)
		if err := r.ParseForm(); err != nil {
			post.broke = why(err)
		}
		for name := range r.PostForm {
			post.word(name, r.PostForm.Get(name))
		}
		return
	}
	r.Body = &atMost{ReadCloser: r.Body, left: mostSent}
	parts, err := r.MultipartReader()
	if err != nil {
		post.broke = uploadBrokeOff
		return
	}
	for {
		part, err := parts.NextPart()
		// Not errors.Is: a body that ends early is an error that holds io.EOF.
		if err == io.EOF {
			return
		}
		if err != nil {
			post.cut(r, err)
			return
		}
		from := &readCount{Reader: part}
		if part.FormName() == "file" && !post.skipped && post.sent == "" && part.FileName() != "" {
			if post.give != "link" {
				// Nothing is read of a file for a form that is not there.
				if !there() {
					return
				}
				post.release, post.putOff = h.Uploads.take(r.ContentLength)
			}
			// One that is passed over is read for what stands behind it.
			if post.give == "link" || post.putOff != "" {
				post.skipped = true
			}
			if h.Unhurried != nil {
				h.Unhurried(w)
			}
			if !post.skipped {
				h.takeFile(post, part.FileName(), from)
			}
		} else if part.FileName() == "" && part.FormName() != "file" {
			// One that broke off counts as not arrived: what is kept stands for it.
			if value, err := io.ReadAll(io.LimitReader(from, mostOfAWord)); err == nil {
				post.word(part.FormName(), string(value))
			}
		}
		// What is left of the part is read, and counted: the next one stands behind it.
		if _, err := io.Copy(io.Discard, from); err != nil {
			from.err = err
		}
		if post.large && post.size == 0 {
			post.size = from.n
		}
		if from.err != nil {
			post.cut(r, from.err)
			return
		}
	}
}

// cut notes a body that was not read to its end. A file that is past what is read is too large,
// and as long as its request says. Of one that was passed over nothing says that it broke off,
// and one that was put off is said why. The words are said not to have arrived only where the
// ones behind the file have not.
func (p *freebiePost) cut(r *http.Request, err error) {
	over := errors.Is(err, errNoRoom) && (p.skipped || p.sent != "")
	behind := !p.came["subject"] || !p.came["text"]
	switch {
	case over && p.putOff != "": // why it was put off is what the page says
	case over && behind && p.give == "link":
		p.broke = didNotArrive + " Give the link again."
	case over && behind:
		p.broke = didNotArrive + " Choose a file up to " + freebie.Size(freebie.Most) + "."
	case over && p.skipped:
		p.broke = tooLargeToPass
	case over:
		p.large, p.size = true, max(r.ContentLength, p.size)
	default:
		p.broke = why(err)
	}
}

// fill has what is kept stand for what did not arrive: a browser sends the words of the email
// after the file, and what broke off has none of them.
func (p *freebiePost) fill(given store.Freebie) {
	// A file that came without the choice, as from a script, is meant to be given.
	if !p.came["give"] && p.sent != "" {
		p.word("give", "file")
	}
	if given.ID == "" {
		return
	}
	link, name, give := given.Link, given.Name, "link"
	if given.Link == "" {
		name, give = "", "file"
	}
	for _, one := range []struct {
		field, stored string
		typed         *string
	}{{"give", give, &p.give}, {"link", link, &p.link}, {"link_name", name, &p.linkName}, {"subject", given.Subject, &p.subject}, {"text", given.Text, &p.text}} {
		if !p.came[one.field] {
			*one.typed = one.stored
		}
	}
}

// takeFile puts the file aside, unless it is one that is not taken.
func (h *AdminHandler) takeFile(post *freebiePost, sent string, from *readCount) {
	sent = sentName.Replace(sent)
	post.sent = freebie.Name(sent)
	file := bufio.NewReader(from)
	first, _ := file.Peek(sniffed)
	if from.err != nil {
		return
	}
	if len(first) > 0 && freebie.Program(sent, first) {
		post.program = true
		return
	}
	aside, err := h.SetAside(file)
	switch {
	case errors.Is(err, store.ErrFileEmpty):
		post.empty = true
	case errors.Is(err, store.ErrFileTooLarge):
		post.large = true
	case err != nil && from.err == nil:
		log.Printf("freebie: put a file aside: %v", err)
		post.failed = true
	case err == nil:
		post.aside = aside
	}
}

// nothingToRead says whether a reader would see nothing: blanks and signs that are not seen.
func nothingToRead(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return !sender.IsBlank(r) && !sender.Unseen(r) }) < 0
}

// wrong is what is wrong with a save of a form that gives given, the zero one for nothing.
func (p *freebiePost) wrong(given store.Freebie) (out mistakes) {
	if p.give != "link" && p.give != "file" {
		p.give = "file"
		if p.link != "" {
			p.give = "link"
		}
	}
	switch {
	case p.give == "link":
		switch {
		case utf8.RuneCountInString(p.link) > mostOfAnAddress:
			out = append(out, mistake{"link", "That is too long."})
		case !freebie.Link(p.link):
			out = append(out, mistake{"link", notALink})
		}
		if utf8.RuneCountInString(p.linkName) > mostOfAName {
			out = append(out, mistake{"link_name", "That name is too long."})
		}
	case p.program:
		out = append(out, mistake{"file", p.sent + " is a program or a script, which can't be given. Choose another file, or give a link."})
	case p.empty:
		out = append(out, mistake{"file", p.sent + " is empty. Choose another file."})
	case p.large:
		size := freebie.Over(p.size)
		if p.size <= freebie.Most {
			size = "over " + freebie.Size(freebie.Most)
		}
		out = append(out, mistake{"file", p.sent + " is " + size + ". Choose a file up to " + freebie.Size(freebie.Most) + ", or give a link."})
	case p.aside == nil && !p.failed && (given.ID == "" || given.Link != ""):
		out = append(out, mistake{"file", chooseFile})
	}
	for _, one := range []struct{ field, value, missing string }{{"subject", p.subject, noSubject}, {"text", p.text, noText}} {
		if p.came[one.field] && nothingToRead(one.value) {
			out = append(out, mistake{one.field, one.missing})
		}
	}
	for _, one := range []struct {
		field, value string
		most         int
	}{{"subject", p.subject, mostOfAName}, {"text", p.text, mostOfALetter}} {
		if utf8.RuneCountInString(one.value) > one.most {
			out = append(out, mistake{one.field, "That is too long."})
		}
	}
	return out
}

// SaveFreebie saves what a form gives, and the words of its email.
func (h *AdminHandler) SaveFreebie(w http.ResponseWriter, r *http.Request) {
	// The form is looked up when a file begins, so that none is read for a form that is not
	// there, and otherwise after the post, which is read before it is answered as every one is.
	var form store.Form
	var looked, there bool
	look := func() bool {
		if !looked {
			form, there = h.readForm(w, r, chi.URLParam(r, "id"))
			looked = true
		}
		return there
	}
	// Before anything is read, so that whatever ends it leaves nothing aside.
	post := &freebiePost{}
	defer post.close()
	h.readFreebie(w, r, post, look)
	if !look() {
		return
	}
	refuse := func(wrong mistakes, failed string, notices ...map[string]any) {
		h.refuse(w, r, freebieSection, form.ID, func(*store.Form) {}, wrong, failed, func(data *formEditData) {
			h.freebieSettings(r, data, data.Kept(), post, true, post.sent != "" || len(wrong) > 0 && wrong[0].Field == "file")
			data.Freebie.Notices = append(data.Freebie.Notices, notices...)
		})
	}
	if post.broke != "" {
		refuse(nil, "", map[string]any{"Kind": "error", "Text": post.broke})
		return
	}
	given, err := h.Store.Freebie(form.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("freebie: %s: %v", logline.ID(form.ID), err)
		refuse(nil, freebieNotKept)
		return
	}
	post.fill(given)
	if post.putOff != "" {
		refuse(nil, "", map[string]any{"Kind": "error", "Text": post.putOff})
		return
	}
	if wrong := post.wrong(given); len(wrong) > 0 {
		refuse(wrong, "")
		return
	}
	if post.failed {
		refuse(nil, freebieNotKept)
		return
	}
	f := store.Freebie{FormID: form.ID, Subject: post.subject, Text: post.text, Since: h.Limits.Now()}
	var file io.Reader
	switch {
	case post.give == "link":
		f.Link, f.Name = post.link, post.linkName
	case post.aside != nil:
		f.Name, file = post.sent, post.aside
	}
	err = h.Store.SaveFreebie(f, file)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case errors.Is(err, store.ErrNoFile):
		refuse(mistakes{{"file", chooseFile}}, "")
	case err != nil:
		log.Printf("freebie: save %s: %v", logline.ID(form.ID), err)
		failed := freebieNotKept
		if file == nil {
			failed = notSaved
		}
		refuse(nil, failed)
	default:
		h.told(w, r, freebieSection, form.ID, "", nil, nil)
	}
}

// RemoveFreebie has a form give nothing.
func (h *AdminHandler) RemoveFreebie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := h.Store.RemoveFreebie(id)
	if errors.Is(err, store.ErrNotFound) {
		if _, ok := h.readForm(w, r, id); !ok {
			return
		}
		err = nil // somebody else removed it first
	}
	h.told(w, r, freebieSection, id, "", err, func(failed string) {
		h.refuse(w, r, freebieSection, id, func(*store.Form) {}, nil, failed, func(data *formEditData) {
			h.freebieSettings(r, data, data.Kept(), nil, false, false)
		})
	})
}

// linkSays is a link as a page shows it: without what every one begins with.
func linkSays(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	return strings.TrimSuffix(u.Host+u.EscapedPath(), "/")
}

// sendFile answers with the file of a freebie, for the disk alone and kept by nobody on the way.
// The error says that nothing was sent yet; one later is logged, and leaves the answer short.
// until, where there is one, is asked before each small piece whether it goes on.
func sendFile(w http.ResponseWriter, f store.Freebie, write func(store.Freebie, io.Writer) error, until func() error) error {
	out := &fileAnswer{w: w, f: f, until: until}
	err := write(f, out)
	switch {
	case err == nil:
		return nil
	case !out.begun:
		return err
	}
	log.Printf("freebie: the file of %s: %v", logline.ID(f.FormID), err)
	return nil
}

// errProgram says that a file that was kept is a program, which nobody is given.
var errProgram = errors.New("it is a program")

// fileAnswer sends the heads with the first piece of a file.
type fileAnswer struct {
	w     http.ResponseWriter
	f     store.Freebie
	begun bool
	until func() error
}

func (a *fileAnswer) Write(p []byte) (int, error) {
	if !a.begun {
		// A copy that was put back can have one, whatever its name says.
		if freebie.Program(a.f.Name, bytes.Clone(p[:min(len(p), sniffed)])) {
			return 0, errProgram
		}
		head := a.w.Header()
		head.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.f.Name}))
		head.Set("Content-Type", "application/octet-stream")
		head.Set("X-Content-Type-Options", "nosniff")
		head.Set("Content-Length", itoa(int(a.f.Size)))
		head.Set("Cache-Control", "no-store")
		mayBeFramed(a.w)
		a.begun = true
	}
	if a.until == nil {
		return a.w.Write(p)
	}
	n := 0
	for len(p) > 0 {
		if err := a.until(); err != nil {
			return n, err
		}
		m, err := a.w.Write(p[:min(len(p), 4<<10)])
		n, p = n+m, p[m:]
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
