package main

import (
	"html"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// What may go wrong with the link that ends the emails to an address outside, and what keeps its no
// and its key (T45 of phase 4; after-a-submit.md R22 and AC47). The driver is in
// hosted_notify_end_test.go.

// TestANoThatCantBeStoredIsNotSaidToBeDone: with each question to the main database refused in its
// turn, the page of the link and its button say that something went wrong, and never that the emails
// ended or that the link is wrong. A look is no no, whether it fails or not.
func TestANoThatCantBeStoredIsNotSaidToBeDone(t *testing.T) { // ACT-AC47, E13
	t.Parallel()
	for how, ask := range map[string]func(v *visitor, link, at string, fields url.Values) answer{
		"opened":     func(v *visitor, link, _ string, _ url.Values) answer { return v.get(link) },
		"the button": func(v *visitor, _, at string, fields url.Values) answer { return v.post(at, fields) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			link := w.hasEndLink(w.acme, stranger)
			v, page := w.question(link)
			at, fields := v.fills(must(t, page, http.StatusOK), endThem, nil)
			presses := how == "the button"
			q := &queries{dbfail.Watch(t, w.main.DB())}
			q.eachRefused(v, func() answer {
				q.Unwatched(func() {
					if w.saysNo(w.acme, stranger) {
						w.hasEndLink(w.acme, stranger) // each press is the first since a yes
					}
				})
				return v.lands(ask(v, link, at, fields))
			}, func(where string, a answer) {
				var stored bool
				q.Unwatched(func() { stored = w.saysNo(w.acme, stranger) })
				if stored && !presses {
					t.Errorf("ACT-R22 %s: a look is a no", where)
				}
				if strings.Contains(a.words, endedThem) && !stored {
					t.Errorf("ACT-AC47 %s: the page says that the emails ended, and there is no no", where)
				}
				if a.status < 500 && !(a.status == http.StatusOK && stored) || strings.Contains(a.words, noLink) {
					t.Errorf("ACT-AC47 %s: it is answered %d: %.300q; want that something went wrong", where, a.status, a.words)
				}
			})
			if w.saysNo(w.acme, stranger) != presses {
				t.Errorf("ACT-AC47 once nothing is refused there is a no: %v, want %v", !presses, presses)
			}
		})
	}
}

// TestANoStaysWhenAnOrganizationIsPutBack from a copy from before it: the step has the address, says
// so, and no link goes by itself.
func TestANoStaysWhenAnOrganizationIsPutBack(t *testing.T) { // ACT-R22, ORG-AC31
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "quotes")
	w.message("quotes", "zz-first.")
	link := w.newest(stranger)
	p, backups := w.beside()
	given := w.copies(p, backups)
	w.ends(link)
	had := w.links()
	p.command(t, "org", "restore", w.acme, given)
	w.runs()

	if on := w.toldBy(w.acme); !strings.Contains(on, "Form quotes="+stranger) {
		t.Fatalf("ACT-R22 once it is put back the forms write to %q, want the address on its form", on)
	}
	w.saysOfNo("once it is put back", ada, "quotes", true)
	w.gets("once it is put back", "quotes", 0)
	w.saves(ada, "quotes", stranger)
	if n := w.links() - had; n != 0 {
		t.Errorf("ACT-R22 once it is put back %d links went by themselves", n)
	}
	_, page := w.question(link)
	asSaid(t, "ACT-R22", "the link once it is put back", plainly(page).reads(), endedThem)
}

// TestACopyOfTheServiceHasTheNo, and the links in the emails from before it still end them there.
func TestACopyOfTheServiceHasTheNo(t *testing.T) { // ACT-R22, ORG-R19
	t.Parallel()
	w := newWritesTo(t)
	const goesOn = "other@lind.example"
	no, yes := w.hasEndLink(w.acme, stranger), w.hasEndLink(w.acme, goesOn)
	w.ends(no)
	p, backups := w.beside()
	given := w.copies(p, backups)
	there := w.onAFolderLike(given, withContact)
	if !there.saysNo(there.acme, stranger) || there.saysNo(there.acme, goesOn) {
		t.Fatal("ACT-R22 the copy has another no than the service")
	}
	v := newVisitor(t, there)
	v.lands(v.press(must(t, v.get(yes), http.StatusOK), endThem, nil)).saysAll(t, "ACT-R22 on the copy", endedThem)
	if !there.saysNo(there.acme, goesOn) {
		t.Error("ACT-R22 on the copy a link from before it does not end the emails")
	}
}

// TestTheLinkThatEndsTheEmailsStaysWithItsPerson: no browser keeps its pages, they name its address
// to no other site and lead nowhere, and none stands in a frame.
func TestTheLinkThatEndsTheEmailsStaysWithItsPerson(t *testing.T) { // ACT-R22
	t.Parallel()
	w := newWritesTo(t)
	link, ours := w.hasEndLink(w.acme, stranger), w.hasEndLink(w.acme, w.jon.Username)
	w.joins(w.jon, w.acme, w.ada)
	v, asked := w.question(link)
	after := v.press(asked, endThem, nil)
	for what, a := range map[string]answer{"the question": asked, "the answer to the button": after, "the page after it": v.lands(after), "opened again": v.get(link),
		"of a member": v.get(ours), "of nobody": v.get(link + "x")} {
		framed(t, "ACT-R22 "+what, a, false)
		if got := a.header.Values("Cache-Control"); len(got) != 1 || !strings.Contains(got[0], "no-store") {
			t.Errorf("ACT-R22 %s: Cache-Control is %q, want that no browser keeps it", what, got)
		}
		if got := a.header.Get("Referrer-Policy"); !slices.Contains([]string{"no-referrer", "same-origin", "origin", "strict-origin"}, got) {
			t.Errorf("ACT-R22 %s: Referrer-Policy is %q", what, got)
		}
		for _, el := range a.elements {
			for _, name := range []string{"href", "src", "action", "formaction"} {
				if to := el.attr(name); strings.Contains(to, "//") || strings.Contains(to, "/admin") {
					t.Errorf("ACT-R22 %s: <%s %s=%q> leads away", what, el.name, name, to)
				}
			}
		}
	}
}

// TestANameOnThePagesThatEndTheEmailsIsAName: somebody typed the name of the organization.
func TestANameOnThePagesThatEndTheEmailsIsAName(t *testing.T) { // ACT-R22, ORG-AC32
	t.Parallel()
	w := newWritesTo(t)
	link, ours := w.hasEndLink(w.acme, stranger), w.hasEndLink(w.acme, w.jon.Username)
	w.joins(w.jon, w.acme, w.ada)
	// Not by the page, which refuses some of it now.
	if _, err := w.main.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", "zq<b>x</b> is closed. ” Call “us", w.acme); err != nil {
		t.Fatal(err)
	}
	v, asked := w.question(link)
	for where, page := range map[string]answer{"question": asked, "page after the button": v.lands(v.press(asked, endThem, nil)), "page of a member": v.get(ours)} {
		told := html.UnescapeString(must(t, page, http.StatusOK).body)
		if n := setApart.FindAllString(told, -1); strings.Contains(page.body, "zq<b>") || len(n) == 0 || strings.Count(told, "zq") != len(n) {
			t.Errorf("ORG-AC32 the name on the %s is set apart %d times of %d, or is code: %.700s", where, len(n), strings.Count(told, "zq"), page.words)
		}
	}
}

// quotesTheEnd is a mail server that refuses every email about a message with the links in it.
func quotesTheEnd() *postbox.Box {
	return &postbox.Box{Answer: func(m postbox.Mail) string {
		e, err := postbox.Read(m.Raw)
		if err != nil || !strings.Contains(e.Text, "zz-refused") {
			return ""
		}
		return "550 5.7.1 refused, for it leads to " + strings.Join(e.Page.Links(), " ")
	}}
}

// TestNoKeyOfALinkThatEndsEmailsIsLeftBehind: after an email that is refused, data that can't be read
// or written, a page that can't be made and one that ends in a panic, the key is in no line of the
// log, and nowhere in the organization's data, which is what its export and an agent have.
func TestNoKeyOfALinkThatEndsEmailsIsLeftBehind(t *testing.T) { // ACT-R22, ACT-R5, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	box := postbox.Open(t, quotesTheEnd())
	var pages map[string]*template.Template
	w := &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d); withAgents(d); pages = d.templates }), t: t, mails: box}
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "f1")
	w.message("f1", "zz-taken.")
	link := w.newest(stranger)

	said.Reset()
	w.message("f1", "zz-refused.")
	keptOut(t, "an email that is refused", said.String(), "550", link)
	if strings.Contains(said.String(), stranger) {
		t.Errorf("ORG-AC34 the log has the address:\n%.2000s", said.String())
	}
	key := strings.TrimPrefix(link, endAt)
	w.in(w.acme, func(s *store.Store) {
		if in := dbfail.Holding(t, s.DB(), key); len(in) > 0 {
			t.Errorf("ACT-R22 the organization's own data has the key of the link, in %q", in)
		}
	})
	token := w.token(w.ada, w.acme)
	id := w.idOf("zz-refused.")
	for what, has := range map[string]string{
		"an agent's answer about the message": w.asks(token, "get_submission", map[string]any{"submission_id": id}),
		"an agent's answer about the forms":   w.asks(token, "list_forms", nil),
		"the page of the message":             ada.at("/forms/f1/submissions/" + id).body, "the page of the step": ada.opensStep("f1", 1).body,
	} {
		if has == "" || strings.Contains(has, key) {
			t.Errorf("ACT-R22 %s has the key of the link, or is empty: %.500s", what, has)
		}
	}

	v := newVisitor(t, w)
	q := &queries{dbfail.Watch(t, w.main.DB())}
	said.Reset()
	q.eachRefused(v, func() answer { return v.post(link, url.Values{}) }, func(string, answer) {})
	keptOut(t, "data that can't be read or written", said.String(), dbfail.Word, link)
	for name, broken := range map[string]*template.Template{
		"a page that can't be made":   template.Must(template.New("base").Parse(`{{index .ZzReason 9}}`)),
		"a page that ends in a panic": nil,
	} {
		for page := range pages {
			pages[page] = broken
		}
		said.Reset()
		if a := v.get(link); a.status != http.StatusInternalServerError {
			t.Errorf("ACT-R22 %s is answered %d", name, a.status)
		}
		keptOut(t, name, said.String(), "\n", link)
	}
}

// TestAnInstallHasNoLinkThatEndsEmails, nor its page: whoever runs it writes to whom they like, and
// each email leads to the settings of its form, as before.
func TestAnInstallHasNoLinkThatEndsEmails(t *testing.T) { // ACT-R22, E41, ORG-AC29
	t.Parallel()
	r, s, box, _ := mailRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: stranger}); err != nil {
		t.Fatal(err)
	}
	must(t, newVisitor(t, r).post("/f/f1", url.Values{"message": {"zz-install"}}), http.StatusFound)
	e := box.Wait(t, 1)[0].Open(t)
	e.Says(t, "Change it")
	e.NeverSays(t, endThem, "/notify/")
	if links := e.Page.Links(); len(links) != 2 || links[1] != site+"/admin/forms/f1/edit" {
		t.Errorf("ACT-R22 the email of an install leads to %q, want the message and the form's settings", links)
	}
	at := endAt + strings.Repeat("a", 64)
	for how, ask := range map[string]func(path string) answer{
		"opened": func(path string) answer { return newVisitor(t, r).get(path) },
		"posted": func(path string) answer { return newVisitor(t, r).post(path, url.Values{}) },
	} {
		none, never := ask(at), ask("/zz-never/there")
		if none.status != http.StatusNotFound || sameAnswer(never, none) != "" || strings.Contains(none.words, noLink) {
			t.Errorf("ACT-R22 on an install such a link, %s, is answered %d: %.300q; want what any address is that is not there", how, none.status, none.words)
		}
	}
}
