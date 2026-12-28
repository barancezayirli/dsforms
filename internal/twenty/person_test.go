package twenty_test

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// Who wrote is one contact in Twenty, and what a colleague wrote there stays.

// TestAFirstMessageMakesAContactWithANote, whole: name, address, company, another field, note.
func TestAFirstMessageMakesAContactWithANote(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, d *driver) {
		d.saves(grace("m1"))
		d.texts("a new person", d.the(people), map[string]string{
			"name.firstName": "Grace", "name.lastName": "Hopper", "emails.primaryEmail": "grace@example.com",
			"jobTitle": "Admiral", "companyId": d.the(companies).ID(),
		})
		d.texts("a new company", d.the(companies), map[string]string{"name": "Acme"})
		d.texts("the note", d.the(notes), map[string]string{"title": "Contact"})
		d.noted("a new person", d.the(people).ID(), "Hello from m1")
	})
}

// TestASecondMessageAddsANoteAndFillsWhatWasEmpty, and changes nothing else.
func TestASecondMessageAddsANoteAndFillsWhatWasEmpty(t *testing.T) { // ACT-AC17
	both(t, func(t *testing.T, d *driver) {
		first := grace("m1")
		first.More = nil
		d.saves(first)
		second := grace("m2")
		second.Name, second.Company, second.Email.Text = "Amazing Grace", "Another Inc", " Grace@Example.COM "
		second.More = append(second.More, more(phones, "Phone", "+31 6 1234 5678"))
		d.saves(second)
		third := grace("m3")
		third.More = []twenty.More{more(jobTitle, "Role", "Someone else"), more(phones, "Phone", "+31 20 123 4567")}
		d.saves(third)

		d.texts("after three messages", d.the(people), map[string]string{
			"name.firstName": "Grace", "name.lastName": "Hopper", "emails.primaryEmail": "grace@example.com",
			"jobTitle": "Admiral", "phones.primaryPhoneNumber": "612345678", "phones.primaryPhoneCallingCode": "+31", "companyId": d.the(companies).ID(),
		})
		d.texts("the company", d.the(companies), map[string]string{"name": "Acme"})
		d.noted("after three messages", d.the(people).ID(), "Hello from m1", "Hello from m2", "Hello from m3")
	})
}

// TestOnlyWhatIsEmptyIsFilled: a name is empty when both its parts are, and blanks are nothing,
// here and there.
func TestOnlyWhatIsEmptyIsFilled(t *testing.T) { // ACT-AC17, design D11
	type want struct{ first, last, job, phone string }
	type row struct {
		there      record
		typed, job string // the name and the role in the form, which has a phone too
		want       want
	}
	each(t, map[string]row{
		"a first name alone":   {record{"name": record{"firstName": "Ada", "lastName": ""}}, "Grace Hopper", "", want{"Ada", "", "", "612345678"}},
		"a last name alone":    {record{"name": record{"firstName": "", "lastName": "King"}}, "Grace Hopper", "", want{"", "King", "", "612345678"}},
		"no name":              {record{}, "Grace Hopper", "Admiral", want{"Grace", "Hopper", "Admiral", "612345678"}},
		"a name of blanks":     {record{"name": record{"firstName": "  ", "lastName": "\t"}, "jobTitle": " \n "}, "Grace Hopper", "Admiral", want{"Grace", "Hopper", "Admiral", "612345678"}},
		"blanks in the form":   {record{"name": record{"firstName": "Ada"}, "jobTitle": ""}, "  \t ", "   ", want{"Ada", "", "", "612345678"}},
		"nothing in the form":  {record{"jobTitle": "Countess"}, "", "", want{"", "", "Countess", "612345678"}},
		"a phone and a title":  {record{"jobTitle": "Countess", "phones": record{"primaryPhoneNumber": "+31 20 123 4567"}}, "", "Admiral", want{"", "", "Countess", "201234567"}},
		"a blank before a job": {record{"jobTitle": " Countess"}, "", "Admiral", want{"", "", " Countess", "612345678"}},
	}, func(t *testing.T, d *driver, row row) {
		there := maps.Clone(row.there)
		there["emails"] = record{"primaryEmail": "grace@example.com"}
		id := d.Add(people, there)
		p := grace("m1")
		p.Name, p.More = row.typed, []twenty.More{more(jobTitle, "Role", row.job), more(phones, "Phone", "+31 6 1234 5678")}
		d.saves(p)
		d.texts("who was there", d.the(people), map[string]string{"id": id, "name.firstName": row.want.first, "name.lastName": row.want.last,
			"jobTitle": row.want.job, "phones.primaryPhoneNumber": row.want.phone})
	})
}

// TestAnAddressIsFoundHoweverItIsWritten, and one that only looks like it is somebody else's.
func TestAnAddressIsFoundHoweverItIsWritten(t *testing.T) { // ACT-AC17
	each(t, map[string]struct {
		there, typed string
		same         bool
	}{
		"capitals":                      {"grace@example.com", "GRACE@Example.com", true},
		"blanks around":                 {"grace@example.com", "\t grace@example.com \r\n", true},
		"a plus":                        {"grace+news@example.com", "Grace+News@example.com", true},
		"signs that a pattern has":      {"g%r_ace@example.com", "g%r_ace@example.com", true},
		"a sign that stands for others": {"graxce@example.com", "gra_ce@example.com", false},
		"one that begins alike":         {"grace@example.com.org", "grace@example.com", false},
		"a quotation mark of one kind":  {"o'hara@example.com", "O'Hara@example.com", true},
	}, func(t *testing.T, d *driver, row struct {
		there, typed string
		same         bool
	}) {
		d.Add(people, record{"name": record{"firstName": "Already"}, "emails": record{"primaryEmail": row.there}})
		p := grace("m1")
		p.Email.Text = row.typed
		d.saves(p)
		want := 2
		if row.same {
			want = 1
		}
		d.count(row.typed+" beside "+row.there, people, want)
		d.texts("who was there", d.Live(people)[0], map[string]string{"name.firstName": "Already", "name.lastName": ""})
	})
}

// TestTheSecondAddressOfSomebodyIsAContactOfItsOwn, as Twenty itself does it.
func TestTheSecondAddressOfSomebodyIsAContactOfItsOwn(t *testing.T) { // ACT-AC17
	both(t, func(t *testing.T, d *driver) {
		d.Add(people, record{"name": record{"firstName": "Ada"}, "emails": record{"primaryEmail": "ada@example.com", "additionalEmails": []string{"grace@example.com"}}})
		d.saves(grace("m1"))
		d.count("a second address", people, 2)
		d.noted("a second address", d.Live(people)[1].ID(), "Hello from m1")
		d.texts("a second address", d.Live(people)[1], map[string]string{"emails.primaryEmail": "grace@example.com", "name.firstName": "Grace"})
	})
}

// TestTwoMessagesOfANewPersonAtOnceMakeOneContact: the second is saved whole at each moment of
// the first.
func TestTwoMessagesOfANewPersonAtOnceMakeOneContact(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, d *driver) {
		first, second := grace("m1"), grace("m2")
		second.Name, second.Company = "G. Hopper", ""
		for n := range d.steps(nil, first) {
			d := drive(t, d.Version())
			d.at(n+1, func() http.HandlerFunc {
				if _, err := d.save(second); err != nil {
					t.Errorf("ACT-R8 the second message is not saved: %v", err)
				}
				return nil
			})
			d.saves(first)
			d.noted("two at once", d.the(people).ID(), "Hello from m1", "Hello from m2")
			d.count("two at once", companies, 1)
			d.texts("two at once", d.the(people), map[string]string{"companyId": d.the(companies).ID(), "jobTitle": "Admiral"})
			if t.Failed() {
				t.Fatalf("ACT-R8 the second came at request %d of the first", n+1)
			}
		}
	})
}

// TestManyMessagesOfANewPersonAtTheSameMomentMakeOneContact: all have looked before the first
// of them is made.
func TestManyMessagesOfANewPersonAtTheSameMomentMakeOneContact(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, d *driver) {
		const many = 8
		var looked sync.WaitGroup
		looked.Add(many)
		all := make(chan struct{})
		go func() { looked.Wait(); close(all) }()
		var mu sync.Mutex
		came := map[string]bool{} // by what is sent, which has the id of its message's person in it
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if r.Method != http.MethodPost || r.Path != "/rest/people" {
				return nil
			}
			mu.Lock()
			seen := came[r.Body]
			came[r.Body] = true
			mu.Unlock()
			if !seen {
				looked.Done()
			}
			select {
			case <-all:
			case <-time.After(20 * time.Second):
				t.Error("ACT-R8 not all of them came to make a person within 20 seconds")
			}
			return nil
		}
		var done sync.WaitGroup
		var want []string
		for i := range many {
			p := grace(string(rune('a' + i)))
			p.Company = ""
			want = append(want, p.Note)
			done.Go(func() {
				if _, err := d.client().Save(d.ctx, p); err != nil {
					t.Errorf("ACT-R8 the message %s is not saved: %v", p.Message, err)
				}
			})
		}
		done.Wait()
		d.noted("many at once", d.the(people).ID(), want...)
	})
}

// TestAColleagueWhoAddsThePersonMeanwhileIsNotWrittenOver, at each moment of the save.
func TestAColleagueWhoAddsThePersonMeanwhileIsNotWrittenOver(t *testing.T) { // ACT-R8, ACT-AC17
	both(t, func(t *testing.T, d *driver) {
		added := 0
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			theirs := d.Add(companies, record{"name": "Navy"})
			var id string
			d.at(n+1, func() http.HandlerFunc {
				id = d.Add(people, record{"name": record{"firstName": "Amazing"}, "emails": record{"primaryEmail": "grace@example.com"}, "companyId": theirs})
				return nil
			})
			d.saves(grace("m1"))
			if d.noted("a colleague was faster", d.the(people).ID(), "Hello from m1"); id == "" {
				continue // we were faster, and Twenty told the colleague so
			}
			added++
			d.texts("a colleague was faster", d.the(people), map[string]string{"id": id, "name.firstName": "Amazing", "name.lastName": "", "companyId": theirs, "jobTitle": "Admiral"})
		}
		if added < 2 {
			t.Errorf("ACT-R8 a colleague was faster %d times, want before our look and between it and our save", added)
		}
	})
}

// TestADeletedPersonWhoWritesAgain: today's Twenty makes a new contact, and 1.17, which has an
// address once, gives the old one back as it was.
func TestADeletedPersonWhoWritesAgain(t *testing.T) { // ACT-R8, design E18, E20
	both(t, func(t *testing.T, d *driver) {
		old := d.Add(people, record{"name": record{"firstName": "Amazing", "lastName": ""}, "phones": record{"primaryPhoneNumber": "+31 20 123 4567"},
			"emails": record{"primaryEmail": "grace@example.com", "additionalEmails": []string{"second@example.com"}}})
		d.Delete(people, old)
		p := grace("m1")
		p.More = append(p.More, more(phones, "Phone", "+31 6 1234 5678"))
		d.Forget()
		d.saves(p)
		is := d.the(people)
		d.noted("who was deleted", is.ID(), "Hello from m1")
		if d.Version() == twentytest.Today {
			d.texts("who was deleted, today", is, map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "jobTitle": "Admiral", "phones.primaryPhoneNumber": "612345678"})
			if gone := d.Gone(people); len(gone) != 1 || gone[0].ID() != old || strings.Contains(d.sent(), "upsert") {
				t.Errorf("ACT-R8 the deleted are %v, want the old one left as it was, and no upsert, which would make an empty contact:\n%s", gone, d.sent())
			}
			return
		}
		d.texts("who was deleted, on 1.17", is, map[string]string{"id": old, "name.firstName": "Amazing", "name.lastName": "", "jobTitle": "Admiral", "phones.primaryPhoneNumber": "201234567"})
		for _, r := range d.Requests() {
			if r.Query.Has("upsert") && !strings.Contains(strings.ReplaceAll(r.Body, " ", ""), `{"emails":{"primaryEmail":"grace@example.com"}}`) {
				t.Errorf("ACT-R8 the old contact is put back with more than its address: %s", r.Body)
			}
		}
		d.saves(grace("m2"))
		d.noted("who was put back and writes again", d.the(people).ID(), "Hello from m1", "Hello from m2")
	})
}

// TestWhomAColleagueDeletedBetweenTwoTriesStaysDeleted: the first try made the contact and was
// cut off. The second has nothing to do, and nothing to say.
func TestWhomAColleagueDeletedBetweenTwoTriesStaysDeleted(t *testing.T) { // ACT-R8, ACT-AC18, design E18
	each(t, map[string]string{"with an address": "grace@example.com", "without one": ""}, func(t *testing.T, d *driver, address string) {
		p := grace("m1")
		p.Email.Text = address
		d.After = func(r twentytest.Request) http.HandlerFunc {
			if len(d.Live(people)) == 1 {
				return twentytest.Lost
			}
			return nil
		}
		if _, err := d.save(p); err == nil {
			t.Fatal("ACT-R8 nothing was cut off")
		}
		made := d.the(people).ID()
		d.Delete(people, made)
		for range 2 {
			d.calm()
			if _, err := d.save(p); err != nil {
				t.Errorf("ACT-R8 the second try says %v, want it done", err)
			}
		}
		d.count("a deleted contact", people, 0)
		d.count("a deleted contact", notes, 0)
		if gone := d.Gone(people); len(gone) != 1 || gone[0].ID() != made {
			t.Errorf("ACT-R8 the deleted are %v, want the one of the first try", gone)
		}
	})
}

// TestWhoseAddressAColleagueChangedBetweenTwoTriesIsStillTheOne that the first try made.
func TestWhoseAddressAColleagueChangedBetweenTwoTriesIsStillTheOne(t *testing.T) { // ACT-AC18
	both(t, func(t *testing.T, d *driver) {
		d.After = func(twentytest.Request) http.HandlerFunc {
			if len(d.Live(people)) == 1 {
				return twentytest.Lost
			}
			return nil
		}
		if _, err := d.save(grace("m1")); err == nil {
			t.Fatal("ACT-AC18 nothing was cut off")
		}
		made := d.the(people).ID()
		d.Change(people, made, record{"emails": record{"primaryEmail": "hopper@example.com"}})
		d.calm()
		d.saves(grace("m1"))
		d.texts("a changed address", d.the(people), map[string]string{"id": made, "emails.primaryEmail": "hopper@example.com"})
		d.noted("a changed address", made, "Hello from m1")
	})
}

// TestSomebodyWithoutAnAddressIsAContactOfTheirMessage: the same one at a second try, and
// another one for another message, whose name may be somebody else's.
func TestSomebodyWithoutAnAddressIsAContactOfTheirMessage(t *testing.T) { // ACT-R8, design E19
	both(t, func(t *testing.T, d *driver) {
		p := grace("m1")
		p.Email.Text = " \t"
		d.saves(p)
		d.saves(p)
		d.texts("without an address", d.the(people), map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "emails.primaryEmail": "", "jobTitle": "Admiral"})
		d.noted("without an address", d.the(people).ID(), "Hello from m1")
		p.Message, p.Note = "m2", "Hello from m2"
		d.saves(p)
		d.count("another message without an address", people, 2)
	})
}

// TestAnAddressThatCantBeReadStandsInTheNote, with the name of its field, and is not sent as an
// address: 1.17 would take it for one.
func TestAnAddressThatCantBeReadStandsInTheNote(t *testing.T) { // ACT-R8, design E19, E63
	each(t, map[string]string{
		"words": "call me", "one word": "none", "a blank inside": "grace hopper@example.com", "two signs": "grace@@example.com",
		"two addresses": "grace@example.com, ada@example.com", "a line break": "grace@example.com\nBcc: ada@example.com",
	}, func(t *testing.T, d *driver, typed string) {
		p := grace("m1")
		p.Email.Text = typed
		for range 2 {
			if saved := d.saves(p); !slices.Equal(saved.Refused, []string{"Your email"}) {
				t.Errorf("ACT-R8 the run says that %q stand in the note, want the address", saved.Refused)
			}
		}
		d.texts("an address that can't be read", d.the(people), map[string]string{"emails.primaryEmail": "", "name.firstName": "Grace"})
		d.keeps(p.Note, "Your email", typed)
		for _, r := range d.Requests() {
			if r.Writes() && r.Path == "/rest/people" && decoded(t, r.Body).Text("emails.primaryEmail") != "" {
				t.Errorf("ACT-R8 it is sent as an address: %s", r.Body)
			}
		}
	})
}

// keeps holds the one note to what was typed, whole, and below it what Twenty can't take, each
// with the name of its field: label, text, label, text.
func (d *driver) keeps(note string, refused ...string) {
	d.t.Helper()
	text := d.NoteText(d.the(notes))
	if text != note && !strings.HasPrefix(text, note+"\n") {
		d.t.Errorf("ACT-R8 the note is %q, want it to begin with all of %q", text, note)
	}
	rest := strings.TrimPrefix(text, note)
	for i := 0; i < len(refused); i += 2 {
		at := strings.Index(rest, refused[i])
		if at < 0 || !strings.Contains(rest[at:], refused[i+1]) {
			d.t.Errorf("ACT-R8 the note is %q, want %q in it behind the name %q", text, refused[i+1], refused[i])
		}
	}
}

// TestWithoutANameAndAnAddressThereIsNobodyToSave, and Twenty is not asked.
func TestWithoutANameAndAnAddressThereIsNobodyToSave(t *testing.T) { // ACT-R8, design D12
	both(t, func(t *testing.T, d *driver) {
		p := grace("m1")
		p.Name, p.Email.Text = " \t\n", "  "
		_, err := d.save(p)
		d.ends("neither a name nor an address", err, "nobody")
		if err == nil || !strings.Contains(err.Error(), "Nobody to save") {
			t.Errorf("ACT-R8 it says %v, want: Nobody to save", err)
		}
		if asked := d.Requests(); len(asked) > 0 {
			t.Errorf("ACT-R8 Twenty was asked %d times", len(asked))
		}
	})
}

// TestAValueThatTwentyRefusesStandsInTheNote, and all the others are saved: on whichever field
// it is, and when there are two.
func TestAValueThatTwentyRefusesStandsInTheNote(t *testing.T) { // ACT-R8, design E63
	type row struct {
		phone, whatsapp string
		refused         []string // labels and texts
		want            map[string]string
	}
	const good, plain = "+31 6 1234 5678", "612345678"
	each(t, map[string]row{
		"none":                       {good, good, nil, map[string]string{"phones": plain, "whatsapp": plain}},
		"words for a phone":          {"call me", good, []string{"Phone", "call me"}, map[string]string{"phones": "", "whatsapp": plain}},
		"words for the other phone":  {good, "call me", []string{"App", "call me"}, map[string]string{"phones": plain, "whatsapp": ""}},
		"two":                        {"call me", "06 12345678", []string{"Phone", "call me", "App", "06 12345678"}, map[string]string{"phones": "", "whatsapp": ""}},
		"a number with words behind": {"+31612345678 or call", good, []string{"Phone", "+31612345678 or call"}, map[string]string{"phones": "", "whatsapp": plain}},
		"an extension":               {good, "+1 (415) 555-2671 ext. 5", []string{"App", "+1 (415) 555-2671 ext. 5"}, map[string]string{"phones": plain, "whatsapp": ""}},
		"a number nobody has":        {"+31 6 9999 9999", good, []string{"Phone", "+31 6 9999 9999"}, map[string]string{"phones": "", "whatsapp": plain}},
		"two that nobody has":        {"+31 6 9999 9999", "+31 6 8888 8888", []string{"Phone", "+31 6 9999 9999", "App", "+31 6 8888 8888"}, map[string]string{"phones": "", "whatsapp": ""}},
	}, func(t *testing.T, d *driver, row row) {
		for _, there := range []string{"", "grace@example.com"} { // a new person, and one who is there
			d := drive(t, d.Version())
			d.AddField(twentytest.Field{Name: "whatsapp", Label: "WhatsApp", Type: "PHONES"})
			d.Refuse("+31699999999")
			d.Refuse("+31688888888")
			if there != "" {
				d.Add(people, record{"emails": record{"primaryEmail": there}})
			}
			p := grace("m1")
			p.More = append(p.More, more(phones, "Phone", row.phone), more(whatsapp, "App", row.whatsapp))
			var labels []string // in the order of the form
			for i := 0; i < len(row.refused); i += 2 {
				labels = append(labels, row.refused[i])
			}
			for range 2 { // a second try says the same
				if saved := d.saves(p); !slices.Equal(saved.Refused, labels) {
					t.Errorf("ACT-R8 the run says that %q stand in the note, want %q", saved.Refused, labels)
				}
			}
			is := d.the(people)
			d.texts("beside a refused value", is, map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "emails.primaryEmail": "grace@example.com",
				"jobTitle": "Admiral", "phones.primaryPhoneNumber": row.want["phones"], "whatsapp.primaryPhoneNumber": row.want["whatsapp"], "companyId": d.the(companies).ID()})
			d.keeps(p.Note, row.refused...)
			if n := len(d.Live(links)); n != 1 {
				t.Errorf("ACT-R8 there are %d links, want one", n)
			}
		}
	})
}

// TestAnAddressThatTodaysTwentyRefusesIsNoFailure: we read some that it doesn't.
func TestAnAddressThatTodaysTwentyRefusesIsNoFailure(t *testing.T) { // ACT-R8, design E63
	each(t, map[string]string{
		"quotation marks": `"grace hopper"@example.com`, "a sign that turns the direction": "gra\u202ece@example.com",
		"65 letters before the @": strings.Repeat("g", 65) + "@example.com", "a bracket": "gra)ce@example.com",
	}, func(t *testing.T, d *driver, typed string) {
		p := grace("m1")
		p.Email.Text = typed
		saved := d.saves(p)
		if d.the(people).Text("emails.primaryEmail") == typed {
			d.keeps(p.Note)
			return
		}
		if !slices.Equal(saved.Refused, []string{"Your email"}) {
			t.Errorf("ACT-R8 the address is not saved, and the run says that %q stand in the note", saved.Refused)
		}
		d.keeps(p.Note, "Your email", typed)
	})
}

// TestWhoIsDeletedWhileTheyAreSavedStaysDeleted: a colleague deletes the new contact before we
// look at them again. That try is no save, nothing is made for them, and the next one is done.
func TestWhoIsDeletedWhileTheyAreSavedStaysDeleted(t *testing.T) { // ACT-R8, ACT-AC18, design E18
	both(t, func(t *testing.T, d *driver) {
		deleted := false
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if living := d.Live(people); !deleted && len(living) == 1 && r.Method+" "+r.Path == "GET /rest/people/"+living[0].ID() {
				deleted = true
				d.Delete(people, living[0].ID())
			}
			return nil
		}
		_, err := d.save(grace("m1"))
		d.ends("who is deleted meanwhile", err, "away")
		if !deleted {
			t.Fatal("ACT-AC17 nobody looked at the contact again, so this tests nothing")
		}
		d.saves(grace("m1"))
		for _, kind := range []string{people, companies, notes, links} {
			d.count("who is deleted meanwhile", kind, 0)
		}
	})
}

// TestAFieldThatHoldsAnythingIsNotEmpty: a colleague may have made it another kind of field since
// it was chosen, and what stands there is theirs.
func TestAFieldThatHoldsAnythingIsNotEmpty(t *testing.T) { // ACT-AC17, ACT-R8, design D11
	each(t, map[string]struct {
		holds string
		fills bool
	}{
		"null": {`null`, true}, "no text": {`""`, true}, "blanks": {`"  "`, true},
		"a text": {`"Countess"`, false}, "a number": {`5`, false}, "zero": {`0`, false}, "no": {`false`, false},
		"a list": {`["a"]`, false}, "parts": {`{"a":1}`, false},
	}, func(t *testing.T, d *driver, row struct {
		holds string
		fills bool
	}) {
		id := d.Add(people, record{"name": record{"firstName": "Grace", "lastName": "Hopper"}, "emails": record{"primaryEmail": "grace@example.com"}})
		is := `{"id":"` + id + `","name":{"firstName":"Grace","lastName":"Hopper"},"emails":{"primaryEmail":"grace@example.com"},"companyId":null,"jobTitle":` + row.holds + `}`
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			switch r.Method + " " + r.Path {
			case "GET /rest/people":
				return twentytest.Page(200, text, `{"data":{"people":[`+is+`]},"pageInfo":{"hasNextPage":false}}`)
			case "GET /rest/people/" + id:
				return twentytest.Page(200, text, `{"data":{"person":`+is+`}}`)
			}
			return nil
		}
		d.saves(grace("m1"))
		if filled := d.the(people).Text("jobTitle") == "Admiral"; filled != row.fills {
			t.Errorf("ACT-AC17 a field that holds %s is filled: %t, want %t", row.holds, filled, row.fills)
		}
	})
}
