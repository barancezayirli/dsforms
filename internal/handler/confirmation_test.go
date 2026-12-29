package handler

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// ourSite is where the program is, which an email to a waitlist names in its way out alone.
const ourSite = "https://forms.example.com"

// confirmed is the email a visitor gets who joins this waitlist with these
// fields, after two others have joined.
func confirmed(t *testing.T, wl store.Waitlist, fields url.Values) postbox.Email {
	t.Helper()
	wl.Redirect = "https://boxworks.example/joined"
	s, id := aList(t, wl)
	for _, email := range []string{"first@example.com", "second@example.com"} {
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: id + email, WaitlistID: id, Email: email}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	box := postbox.Open(t)
	h := &WaitlistSubmitHandler{
		Limits:  NoLimits{},
		Store:   s,
		Mailer:  &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: ourSite},
		BaseURL: ourSite,
	}
	r := chi.NewRouter()
	r.Post("/w/{waitlistID}", h.Handle)
	if fields.Get("email") == "" {
		fields.Set("email", "hannah@example.com")
	}
	if w := postWaitlist(r, id, fields, "application/json"); w.Code != http.StatusOK {
		t.Fatalf("joining answered %d: %s", w.Code, w.Body)
	}
	box.Wait(t, 1)
	return box.Only(t)
}

var workshop = store.Waitlist{
	Name: "Workshop places", ConfirmSubject: "You are number {{position}}",
	ConfirmBody: "Hi {{name}},\n\nyou are number {{position}} on the list. We write to {{email}} when places open.\n\nAda, Boxworks",
}

// GRD-R14, GRD-AC36, GRD-D9, GRD-D10, GRD-R21: email.waitlist, confirmation
func TestTheConfirmationOfASignup(t *testing.T) {
	t.Parallel()
	e := confirmed(t, workshop, url.Values{"name": {"Hannah"}})
	if e.Subject != "You are number 3" || e.To.Address != "hannah@example.com" {
		t.Errorf("GRD-R21 %q to %v", e.Subject, e.To)
	}
	e.Says(t, "Workshop places", "You are number 3", "Hi Hannah,", "you are number 3 on the list. We write to hannah@example.com when places open.", "Ada, Boxworks",
		"You get this because you joined Workshop places")
	e.LoadsNothing(t, e.WayOut(t, ourSite)) // GRD-D9: that alone names the service
	e.NeverSays(t, "Formward", "Made with", "{{")
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		if !strings.HasPrefix(strings.TrimSpace(text), "Workshop places\n") {
			t.Errorf("GRD-D10 the %s version does not begin with the waitlist's name:\n%s", version, text)
		}
		if !strings.Contains(text, "Hi Hannah,\n\nyou are number 3") {
			t.Errorf("GRD-AC37 the %s version lost the owner's line breaks:\n%s", version, text)
		}
	}
}

// GRD-R21
func TestTheConfirmationForSomeoneWithoutAName(t *testing.T) {
	t.Parallel()
	e := confirmed(t, workshop, url.Values{})
	e.Says(t, "Hi, you are number 3") // T10-S5
	e.NeverSays(t, "{{", "Hi ,")
}

// GRD-R21, GRD-AC38, GRD-D17, design E8. T10-N1: a name with a web address in it
// is left out, so an address that is there is the owner's. E31: so is one with a line break, a slash or
// more than 60 letters.
func TestWhatAVisitorTypesIsTextInTheConfirmation(t *testing.T) {
	t.Parallel()
	wl := workshop
	wl.ConfirmSubject = "Welcome, {{name}}"
	wl.ConfirmBody = "Hi {{name}}, see https://boxworks.example/places for more."
	harmless := confirmed(t, wl, url.Values{"name": {"Hannah"}})
	for typed, name := range map[string]string{
		`<a href="https://evil.example">claim it</a>`:                 "",
		"https://evil.example/claim":                                  "",
		"Ada, claim it at evil.example":                               "",
		"Ada, claim it at evil\u3002\u200bexample":                    "", // T10-N5
		"Ada, claim it at Evil.Example":                               " Ada, claim it at Evil. Example",
		"{{email}}":                                                   " {{email}}",
		"{{position}} {{name}}":                                       " {{position}} {{name}}",
		"</style><img src=x>":                                         "",
		"<style><img src=x>":                                          " <style><img src=x>",
		"Ada\r\n\r\n--x\r\nContent-Type: text/html\r\n\r\n<b>eve</b>": "",
		"Ada --x Content-Type: html <b>eve":                           " Ada --x Content-Type: html <b>eve",
		strings.Repeat("ğ", 60):                                       " " + strings.Repeat("ğ", 60),
		strings.Repeat("ğ", 61):                                       "",
	} {
		e := confirmed(t, wl, url.Values{"name": {typed}, "city": {"https://evil.example/city"}})
		e.Says(t, "Workshop places", "Welcome,"+name+" Hi"+name+", see https://boxworks.example/places for more.")
		e.NeverSays(t, "evil.example")
		if e.Subject != "Welcome,"+name {
			t.Errorf("T10-N1 with the name %q the subject is %q, want %q", typed, e.Subject, "Welcome,"+name)
		}
		if got, want := e.Page.Shape(), harmless.Page.Shape(); got != want {
			t.Errorf("GRD-AC38 %q changed the elements to\n%s\nwant\n%s", typed, got, want)
		}
		// GRD-D17: the links are the owner's and the way out, whatever was typed.
		e.LoadsNothing(t, "https://boxworks.example/places", e.WayOut(t, ourSite, "https://boxworks.example/places"))
		postbox.SameHeaders(t, e, harmless)
	}
}

// T10-AC1, design E7
func TestANameInTheSubjectOfTheConfirmation(t *testing.T) {
	t.Parallel()
	wl := workshop
	wl.ConfirmSubject = "Welcome, {{name}}"
	harmless := confirmed(t, wl, url.Values{"name": {"Hannah"}})
	for _, br := range postbox.Breaks {
		e := confirmed(t, wl, url.Values{"name": {"Hannah" + br + "Bcc: eve"}})
		postbox.SameHeaders(t, e, harmless)
		postbox.Unbroken(t, "the subject", e.Subject)
		if e.Subject != "Welcome," { // E31: a name of two lines is left out whole
			t.Errorf("T10-AC1 with %q the subject is %q, want it without the name", br, e.Subject)
		}
	}
	wl.ConfirmSubject = "{{name}}"
	for name, want := range map[string]string{ // T10-4: the letters typed
		"Çağla Yılmaz":          "Çağla Yılmaz",
		"=?utf-8?q?x?=":         "=?utf-8?q?x?=",
		"=?koi8-r?q?=C1?=":      "=?koi8-r?q?=C1?=",
		"=?iso-8859-9?q?Y=FD?=": "Workshop places", // E31: five digits are no name; T10-N6
	} {
		if e := confirmed(t, wl, url.Values{"name": {name}}); e.Subject != want {
			t.Errorf("T10-AC1 with the name %q the subject is %q, want %q", name, e.Subject, want)
		}
	}
}

// T10-N6
func TestAConfirmationWithNothingInItsSubject(t *testing.T) {
	t.Parallel()
	wl := workshop
	wl.ConfirmSubject = "{{name}}"
	for _, name := range []string{"", "evil.example"} {
		e := confirmed(t, wl, url.Values{"name": {name}})
		if e.Subject != "Workshop places" {
			t.Errorf("T10-N6 with the name %q the subject is %q, want the waitlist's name", name, e.Subject)
		}
		e.Says(t, "Workshop places", "Workshop places Hi, you are number 3") // at the top, and as the title
	}
}

// GRD-D10, T10-AC1, GRD-AC38
func TestTheWaitlistsNameIsText(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Yılmaz & Söhne", `<b>Places</b> "now"`, "https://boxworks.example", "{{name}}"} {
		wl := workshop
		wl.Name = name
		e := confirmed(t, wl, url.Values{"name": {"Hannah"}})
		e.Says(t, name, "You are number 3", "You get this because you joined "+name)
		e.LoadsNothing(t, e.WayOut(t, ourSite))
	}
}

// T10-AC1: an address in quotes can hold a comma, and is still one person.
func TestTheConfirmationGoesToThePersonWhoJoinedAlone(t *testing.T) {
	t.Parallel()
	e := confirmed(t, workshop, url.Values{"email": {`"ada, eve"@example.com`}})
	if e.To.Address != "ada, eve@example.com" {
		t.Errorf("T10-AC1 the confirmation says it is to %q", e.To.Address)
	}
}

// One rule says who somebody is, for the list and for the emails (internal/sender).
func TestTheConfirmationNamesAPersonAsTheListDoes(t *testing.T) { // M4, GRD-D23
	t.Parallel()
	for _, tt := range []struct {
		fields url.Values
		greets string
	}{
		{url.Values{"Name": {"Hannah"}}, "Hi Hannah,"},
		{url.Values{"NAME": {"Hannah"}}, "Hi Hannah,"},
		{url.Values{"full_name": {"Hannah Meyer"}}, "Hi Hannah Meyer,"},
		{url.Values{"Full Name": {"Hannah Meyer"}}, "Hi Hannah Meyer,"},
		{url.Values{"fullName": {"Hannah Meyer"}}, "Hi Hannah Meyer,"},
		{url.Values{"name": {"Hannah"}, "full_name": {"Hannah Meyer"}}, "Hi Hannah,"},
		{url.Values{"name": {" "}, "full_name": {"Hannah Meyer"}}, "Hi Hannah Meyer,"},
		{url.Values{"name": {"\uFEFF"}, "Full-Name": {"Hannah Meyer"}}, "Hi Hannah Meyer,"},
		// None of these is a person's name.
		{url.Values{"username": {"hm"}, "company name": {"Boxworks"}, "from": {"Berlin"}, "subject": {"Places"}}, "Hi,"},
		// What an email leaves out of a name stays out, whatever the field is called.
		{url.Values{"full_name": {"www.example.org"}}, "Hi,"},
		{url.Values{"Name": {"https://example.org"}}, "Hi,"},
	} {
		e := confirmed(t, workshop, tt.fields)
		if !strings.Contains(e.Text, tt.greets) {
			t.Errorf("M4 with %v the email does not say %q:\n%s", tt.fields, tt.greets, e.Text)
		}
		e.NeverSays(t, "example.org", "Boxworks,")
		data := map[string]string{}
		for name, typed := range tt.fields {
			if name != "email" {
				data[name] = typed[0]
			}
		}
		if listed, under, _ := namePerson(store.WaitlistEntry{Email: "hannah@example.com", Data: data}); under != "" && tt.greets != "Hi," && tt.greets != "Hi "+listed+"," {
			t.Errorf("M4 with %v the list says %q, and this test wants %q in the email", tt.fields, listed, tt.greets)
		}
	}
}
