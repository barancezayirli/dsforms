package stripetest

import (
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The pages of Stripe that a customer comes to in a browser: the payment page, that of an
// invoice that is open, and the one of their card. They are none of Stripe's look: they have the
// sums that are asked for, a choice of the cards, and the way back. What is done on them is Pays,
// Picks and Adds, as a test without a browser does it.
//
//	/c/<id>  a payment page     /i/<id>  an open invoice     /p/<id>  the card
//	/i/<id>/pdf  an invoice as a file

// Begins sets its clock to a moment, before anything is in it: for a program or a browser, whose
// clock can't be held.
func (s *Stripe) Begins(at time.Time) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) > 0 {
		s.t.Fatalf("stripetest: it has %d things already, and begins with none", len(s.order))
	}
	s.now = at.UTC().Truncate(time.Second)
}

// At has it answer below an address, its pages too. Whoever serves that takes the address off
// before it asks the handler. Serve does both.
func (s *Stripe) At(address string) http.Handler {
	s.mu.Lock()
	s.URL = address
	s.mu.Unlock()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			s.shows(w, r)
			return
		}
		got, err := s.answer(r)
		if err != nil {
			panic(http.ErrAbortHandler) // the connection is cut
		}
		defer got.Body.Close()
		for name, all := range got.Header {
			w.Header()[name] = all
		}
		w.WriteHeader(got.StatusCode)
		_, _ = io.Copy(w, got.Body)
	})
}

// place is where a page is. Without a server it is an address that nobody has.
func (s *Stripe) place(host, page string) string {
	if s.URL == "" {
		return "https://" + host + ".example" + page
	}
	return s.URL + page
}

// Choices are the cards that somebody can choose in a browser, each with what comes of it.
var Choices = []struct {
	Card Card
	Says string
}{{Good, "is always charged"}, {Refused, "is refused"}, {Asks, "the bank asks first"}, {ByLink, "no card, but Link"}, {Disputed, "is disputed later"}, {PoorLink, "no card, but Link, and refused from the next payment on"}}

type shown struct {
	Kind, Title, Alert, Said string
	Sum, Monthly             string // "12.50 usd"
	Lines                    []string
	Asks                     Card // the bank wants to know whether it is you
	Open                     bool
	Back                     string
}

var look = template.Must(template.New("").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Title}}</title></head>
<body><main data-stripe="{{.Kind}}"><h1>{{.Title}}</h1>
{{with .Alert}}<p role="alert">{{.}}</p>{{end}}{{with .Said}}<p role="status">{{.}}</p>{{end}}
{{range .Lines}}<p data-line>{{.}}</p>{{end}}
{{with .Sum}}<p>To pay now: <strong data-sum>{{.}}</strong></p>{{end}}{{with .Monthly}}<p>Each month: <strong data-monthly>{{.}}</strong></p>{{end}}
{{if .Asks}}<form method="post"><input type="hidden" name="card" value="{{.Asks}}"><p>Your bank asks whether this is you.</p><button name="do" value="yes">Yes, it is me</button> <button name="do" value="no">No</button></form>
{{else if .Open}}<form method="post"><label>Card <select name="card">{{range $.Choices}}<option value="{{.Card}}">{{.Card}} {{.Says}}</option>{{end}}</select></label> <button name="do" value="pay">{{if eq .Kind "card"}}Save card{{else}}Pay{{end}}</button>{{if eq .Kind "card"}} <button name="do" value="add">Only add it</button>{{end}}</form>{{end}}
{{with .Back}}<p><a href="{{.}}">Go back</a></p>{{end}}</main></body></html>`))

func (shown) Choices() any { return Choices }

func sum(cents any, currency any) string {
	return fmt.Sprintf("%d.%02d %v", whole(cents)/100, whole(cents)%100, currency)
}

// shows answers a browser.
func (s *Stripe) shows(w http.ResponseWriter, r *http.Request) {
	_, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if id, is := strings.CutSuffix(id, "/pdf"); is {
		s.loads(w, id)
		return
	}
	see := func(status int, page shown) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = look.Execute(w, page)
	}
	page, back, there := s.seen(id)
	if !there {
		see(http.StatusNotFound, shown{Title: "Nothing here"})
		return
	}
	if r.Method != http.MethodPost {
		see(http.StatusOK, page)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
	form, err2 := url.ParseQuery(string(body))
	if err != nil || err2 != nil || !page.Open {
		see(http.StatusConflict, page)
		return
	}
	card, do := Card(form.Get("card")), form.Get("do")
	switch {
	case page.Kind == "card" && do == "add":
		s.Adds(id, card)
		page.Said = "The card was added. The plan is still paid with the other one."
		see(http.StatusOK, page)
		return
	case page.Kind == "card":
		s.Picks(id, card)
		page.Said, page.Open = "The card was saved.", false
		see(http.StatusOK, page)
		return
	case card == Asks && do != "yes" && do != "no":
		page.Asks = card
		see(http.StatusOK, page)
		return
	case do == "no":
		err = ErrRefused
	default:
		err = s.Pays(id, card)
	}
	switch {
	case err != nil:
		page, _, _ = s.seen(id)
		page.Alert = "The card was refused. Nothing was paid."
		see(http.StatusPaymentRequired, page)
	case back != "":
		http.Redirect(w, r, back, http.StatusSeeOther)
	default:
		page, _, _ = s.seen(id)
		see(http.StatusOK, page)
	}
}

// loads answers with the file of an invoice that isn't a draft, which a browser puts among the
// downloads. It is a PDF with nothing on it.
func (s *Stripe) loads(w http.ResponseWriter, id string) {
	s.mu.Lock()
	o := s.objects[id]
	name := text(o["number"])
	s.mu.Unlock()
	if o["object"] != "invoice" || name == "" {
		http.Error(w, "Nothing here", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="Invoice-`+name+`.pdf"`)
	_, _ = io.WriteString(w, "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
}

// seen is a page as it is now, and where it leads after a payment.
func (s *Stripe) seen(id string) (page shown, back string, there bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[id]
	switch text(o["object"]) {
	case "checkout.session":
		page = shown{Kind: "payment", Title: "Payment page", Open: o["status"] == "open", Back: text(o["cancel_url"])}
		switch o["status"] {
		case "expired":
			page.Alert = "This page has run out."
			return page, "", true
		case "complete":
			page.Said = "This was paid already."
			page.Back = text(o["success_url"])
			return page, "", true
		}
		monthly := int64(0)
		prices, _ := o["_prices"].([]string)
		for _, id := range prices {
			page.Lines = append(page.Lines, s.called(s.objects[id]))
			monthly += whole(s.objects[id]["unit_amount"])
		}
		page.Sum, page.Monthly = sum(o["amount_total"], o["currency"]), sum(monthly, o["currency"])
		return page, text(o["success_url"]), true
	case "invoice":
		page = shown{Kind: "invoice", Title: "Invoice", Open: o["status"] == "open", Said: map[bool]string{true: "This was paid."}[o["status"] == "paid"]}
		lines, _ := o["_lines"].([]obj)
		for _, one := range lines {
			page.Lines = append(page.Lines, text(one["description"]))
		}
		page.Sum = sum(o["amount_remaining"], o["currency"])
		return page, "", true
	case "billing_portal.session":
		return shown{Kind: "card", Title: "Your card", Open: true, Back: text(o["return_url"])}, "", true
	}
	return shown{}, "", false
}
