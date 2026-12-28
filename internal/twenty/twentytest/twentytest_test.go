package twentytest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// These hold the Twenty of the tests to what a real one answered: the tables of
// planning/progress/phase-4/T33-source.md, for both versions. What is expected here is copied
// from there, never from running this Twenty.

// deaf is a test that notes what it would have failed for.
type deaf struct {
	testing.TB
	said []string
}

func (d *deaf) Helper()                        {}
func (d *deaf) Errorf(format string, a ...any) { d.said = append(d.said, fmt.Sprintf(format, a...)) }

type asks struct {
	t *testing.T
	*Twenty
	by *http.Client
}

func both(t *testing.T, does func(t *testing.T, a *asks)) {
	t.Parallel()
	for name, version := range Versions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			does(t, asking(t, New(t, version)))
		})
	}
}

func asking(t *testing.T, tw *Twenty) *asks {
	return &asks{t, tw, &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return tw.Net.Connect(new(net.Dialer), ctx, network, address)
	}}}}
}

// old picks what the old one says, or today's.
func (a *asks) old(old, today string) string {
	if a.is == Old {
		return old
	}
	return today
}

// ask sends one request, and gives the status with the message, or with the names in the data.
func (a *asks) ask(method, path string, body any) (status int, answer string) {
	a.t.Helper()
	return a.with(a.Key, method, path, body)
}

func (a *asks) with(key, method, path string, body any) (status int, answer string) {
	a.t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	req, err := http.NewRequest(method, Address+path, strings.NewReader(string(text)))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := a.by.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return resp.StatusCode, string(got)
}

// says holds one request to its status and to a piece of the answer.
func (a *asks) says(what, method, path string, body any, want string) (answer string) {
	a.t.Helper()
	status, answer := a.ask(method, path, body)
	number, piece, _ := strings.Cut(want, " ")
	if fmt.Sprint(status) != number || !strings.Contains(answer, piece) {
		a.t.Errorf("ACT-R8 %s: it answers %d %.300s, want %s", what, status, answer, want)
	}
	return answer
}

func where(filter string) string {
	return "?order_by=" + url.QueryEscape("createdAt[AscNullsFirst]") + "&filter=" + url.QueryEscape(filter)
}

const (
	one, two, three = "11111111-1111-5111-8111-111111111111", "22222222-2222-5222-8222-222222222222", "33333333-3333-5333-8333-333333333333"
)

func address(a string) Record { return Record{"primaryEmail": a} }

func TestAKeyIsAnsweredAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		ended, withdrawn := a.KeyWithout(), a.KeyWithout()
		a.EndKey(ended)
		a.WithdrawKey(withdrawn)
		for what, tt := range map[string]struct{ key, want string }{
			"no key":                      {"", `403 "messages":["Missing authentication token"]`},
			"not a key":                   {"not-a-key", a.old(`401 "messages":["No payload"]`, `401 "messages":["Token invalid."]`)},
			"another server's":            {"zz.other.server", `401 "messages":["Token invalid."]`},
			"characters lost at its end":  {a.Key[:len(a.Key)-4], a.old(`401 "messages":["Token invalid."]`, `400 "messages":["Unknown token error."]`)},
			"characters added at its end": {a.Key + "AAAA", a.old(`401 "messages":["Token invalid."]`, `400 "messages":["Unknown token error."]`)},
			"other characters at its end": {a.Key[:len(a.Key)-4] + "AAAA", `401 "messages":["Token invalid."]`},
			"without its last part":       {a.Key[:strings.LastIndex(a.Key, ".")+1], `401 "messages":["Token invalid."]`},
			"ended":                       {ended, a.old(`401 "messages":["Token invalid."]`, `401 "messages":["Token has expired."]`)},
			"withdrawn":                   {withdrawn, `403 "messages":["This API Key is revoked"]`},
			"with a blank behind it":      {a.Key + " ", "200 "},
		} {
			status, answer := a.with(tt.key, "GET", "/rest/people?limit=1", nil)
			if got := fmt.Sprint(status, " ", answer); !strings.HasPrefix(got, tt.want[:4]) || !strings.Contains(got, tt.want[4:]) {
				t.Errorf("ACT-R8 %s: it answers %s, want %s", what, got, tt.want)
			}
		}
		// At /metadata it is 200 with the same words.
		if status, answer := a.with(a.Key+"AAAA", "POST", "/metadata", nil); status != 200 || !strings.Contains(answer, a.old("Token invalid.", "Unknown token error.")) {
			t.Errorf("ACT-R8 /metadata answers a key with characters added %d %s", status, answer)
		}
		if status, answer := a.with(ended, "POST", "/metadata", nil); status != 200 || !strings.Contains(answer, `"code":"UNAUTHENTICATED"`) {
			t.Errorf("ACT-R8 /metadata answers an ended key %d %s", status, answer)
		}
		if status, answer := a.with(withdrawn, "POST", "/metadata", nil); status != 200 || !strings.Contains(answer, `"code":"FORBIDDEN"`) {
			t.Errorf("ACT-R8 /metadata answers a withdrawn key %d %s", status, answer)
		}
		a.says("its version", "GET", "/client-config", nil, `200 "appVersion":"`+a.old("v1.17.0", "v2.75.3")+`"`)
		for _, path := range []string{"/", "/nothing/rest/people", "/objects/people", "/api/rest/people", "//rest/people"} {
			a.says("a wrong path", "GET", path, nil, "200 <!doctype html>")
		}
		a.says("a wrong object", "GET", "/rest/nothing", nil, "400 not found")
	})
}

func TestAMissingRightIsAnsweredAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		denied := a.old("400", "403") + ` "code":"PERMISSION_DENIED"`
		company, person := a.Add(Companies, Record{"name": "Acme"}), a.Add(People, Record{"emails": address("ada@example.com")})
		note := a.Add(Notes, Record{"title": "One"})
		for _, tt := range []struct {
			without, method, path string
			body                  any
			want                  string
		}{
			{"edit people", "GET", "/rest/people?limit=1", nil, "200 "},
			{"edit people", "POST", "/rest/people", Record{}, denied},
			{"edit people", "PATCH", "/rest/people/" + person, Record{"jobTitle": "x"}, denied},
			{"see people", "GET", "/rest/people?limit=1", nil, denied},
			{"see people", "POST", "/rest/noteTargets", Record{"noteId": note, "targetPersonId": person}, a.old("201 ", `400 "code":"RLS_VALIDATION_FAILED"`)},
			{"see companies", "GET", "/rest/companies?limit=1", nil, denied},
			{"see companies", "PATCH", "/rest/people/" + person, Record{"companyId": company}, a.old("200 ", `400 "code":"RLS_VALIDATION_FAILED"`)},
			{"edit companies", "POST", "/rest/companies", Record{"name": "x"}, denied},
			{"edit notes", "POST", "/rest/notes", Record{"title": "x"}, denied},
		} {
			key := a.Key
			a.Key = a.KeyWithout(tt.without)
			a.says("without "+tt.without+", "+tt.method+" "+tt.path, tt.method, tt.path, tt.body, tt.want)
			a.Key = key
		}
		if a.is == Today {
			a.Key = a.KeyWithout("edit noteTargets")
			a.says("without edit noteTargets", "POST", "/rest/noteTargets", Record{"noteId": note, "targetPersonId": person}, denied)
		}
	})
}

func TestPeopleAreMadeAndFoundAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		none := `200 "people":[]`
		a.says("nobody", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"ada+x@example.com"`), nil, none)
		a.says("a person", "POST", "/rest/people", Record{"id": one, "name": Record{"firstName": "Ada"}, "emails": address("Ada+X@Example.com")}, `201 "createPerson"`)
		a.says("in small letters", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"ada+x@example.com"`), nil, `200 "id":"`+one)
		a.says("in capitals", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"Ada+X@Example.com"`), nil, none)
		a.says("a bare plus", "GET", `/rest/people?filter=emails.primaryEmail[eq]:%22ada+x@example.com%22`, nil, none)
		a.says("by its id", "GET", "/rest/people/"+one, nil, `200 "person":{`)
		a.says("an unknown id", "GET", "/rest/people/"+two, nil, `404 "Record not found"`)

		dup := `400 "messages":["A duplicate entry was detected` + a.old(`"]`, `: unique constraint person.person_pkey was violated"]`)
		a.says("the same id", "POST", "/rest/people", Record{"id": one, "emails": address("other@example.com")}, dup)
		taken := `400 "messages":["A duplicate entry was detected` + a.old(`"]`, `: unique constraint person.IDX_UNIQUE_`)
		a.says("the same address", "POST", "/rest/people", Record{"emails": address("ADA+x@example.com")}, taken)
		a.says("the empty id", "POST", "/rest/people", Record{"id": "00000000-0000-0000-0000-000000000000"}, `400 "code":"INVALID_QUERY_INPUT"`)
		a.says("an unknown field", "POST", "/rest/people", Record{"foo": "x"}, `400 Object person doesn't have any \"foo\" field.`)
		for range 2 {
			a.says("no address", "POST", "/rest/people", Record{}, "201 ")
		}
		if n := len(a.Live(People)); n != 3 {
			t.Errorf("ACT-R8 there are %d people, want Ada and two without an address", n)
		}

		a.says("a change", "PATCH", "/rest/people/"+one, Record{"name": Record{"lastName": "Lovelace"}, "emails": Record{"primaryEmail": "ada@example.com", "additionalEmails": []string{"second@example.com"}}}, `200 "updatePerson"`)
		if ada := a.Live(People)[0]; ada.Text("name.firstName") != "Ada" || ada.Text("name.lastName") != "Lovelace" {
			t.Errorf("ACT-R8 a part of the name that was not sent is changed: %v", ada["name"])
		}
		a.says("a second address", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"second@example.com"`), nil, none)
		a.says("a second address", "POST", "/rest/people", Record{"emails": address("second@example.com")}, "201 ")
		a.says("over what is there", "POST", "/rest/people?upsert=true", Record{"emails": address("ada@example.com"), "name": Record{"firstName": "Over"}}, `201 "firstName":"Over"`)
	})
}

func TestAnAddressIsFoundByAPatternAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		for _, at := range []string{"a)b.1@example.com", "axb.1@example.com", "a(b.1@example.com", "a_b.1@example.com", "a%b.1@example.com", "a[b].1@example.com", "a'o.1@example.com", "ada+x.1@example.com"} {
			a.Add(People, Record{"emails": address(at)})
		}
		finds := func(filter string, want ...string) {
			t.Helper()
			status, answer := a.ask("GET", "/rest/people"+where(filter), nil)
			var got struct {
				Data struct {
					People []struct{ Emails struct{ PrimaryEmail string } }
				}
			}
			if err := json.Unmarshal([]byte(answer), &got); err != nil || status != 200 {
				t.Fatalf("ACT-R8 %s is answered %d %s, %v", filter, status, answer, err)
			}
			var all []string
			for _, p := range got.Data.People {
				all = append(all, p.Emails.PrimaryEmail)
			}
			if !slices.Equal(all, want) {
				t.Errorf("ACT-R8 %s finds %q, want %q", filter, all, want)
			}
		}
		alike := []string{"a)b.1@example.com", "axb.1@example.com", "a(b.1@example.com", "a_b.1@example.com", "a%b.1@example.com"}
		finds(`emails.primaryEmail[ilike]:"a_b.1@example.com"`, alike...)
		finds(`emails.primaryEmail[ilike]:"A_B.1@EXAMPLE.COM"`, alike...)
		finds(`emails.primaryEmail[ilike]:"a%b.1@example.com"`, "a)b.1@example.com", "axb.1@example.com", "a(b.1@example.com", "a_b.1@example.com", "a%b.1@example.com")
		finds(`emails.primaryEmail[ilike]:"axb.1@example.com"`, "axb.1@example.com")
		finds(`emails.primaryEmail[ilike]:"a_b_.1@example.com"`, "a[b].1@example.com")
		finds(`emails.primaryEmail[ilike]:"a_o.1@example.com"`, "a'o.1@example.com")
		finds(`emails.primaryEmail[ilike]:"ada+x.1@example.com"`, "ada+x.1@example.com")
		finds(`emails.primaryEmail[ilike]:"1@example.com"`)
		finds(`emails.primaryEmail[ilike]:"a_b.1"`)
		for _, p := range a.Live(People)[3:5] {
			a.Delete(People, p.ID())
		}
		finds(`emails.primaryEmail[ilike]:"a_b.1@example.com"`, alike[:3]...)
		finds(`emails.primaryEmail[ilike]:"a_b.1@example.com",deletedAt[is]:NOT_NULL`, alike[3:]...)
	})
}

func TestADeletedPersonIsAnsweredAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		gone := func(id, at string) {
			a.Add(People, Record{"id": id, "name": Record{"firstName": "Grace"}, "jobTitle": "Admiral", "emails": address(at)})
			a.Delete(People, id)
		}
		gone(one, "a@example.com")
		a.says("found", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"a@example.com"`), nil, `200 "people":[]`)
		a.says("found among the deleted", "GET", "/rest/people"+where(`emails.primaryEmail[eq]:"a@example.com",deletedAt[is]:NOT_NULL`), nil, `200 "id":"`+one)
		a.says("by its id", "GET", "/rest/people/"+one, nil, "404 ")
		a.says("written to", "PATCH", "/rest/people/"+one, Record{"jobTitle": "x"}, "200 ")
		a.says("the same id", "POST", "/rest/people", Record{"id": one, "emails": address("b@example.com")}, `400 A duplicate entry was detected`)
		a.says("the same address", "POST", "/rest/people", Record{"id": two, "emails": address("a@example.com")}, a.old(`400 A duplicate entry was detected`, `201 "id":"`+two))

		gone(three, "c@example.com")
		a.says("put back by its address", "POST", "/rest/people?upsert=true", Record{"emails": address("c@example.com")}, "201 ")
		live := a.Live(People)
		back := live[len(live)-1]
		if want := a.old("Grace", ""); back.Text("name.firstName") != want || (back.ID() == three) != (a.is == Old) {
			t.Errorf("ACT-R8 after an upsert with the address alone there is %v, want the old one with its name on 1.17 and an empty one today", back)
		}

		const four = "44444444-4444-5444-8444-444444444444"
		gone(four, "d@example.com")
		a.says("with a name", "POST", "/rest/people?upsert=true", Record{"id": "55555555-5555-5555-8555-555555555555", "emails": address("d@example.com"), "name": Record{"firstName": "New"}},
			a.old(`201 "id":"`+four, `201 "id":"55555555`))
		const six = "66666666-6666-5666-8666-666666666666"
		gone(six, "f@example.com")
		a.says("put back by its id", "POST", "/rest/people?upsert=true", Record{"id": six, "emails": address("f@example.com")}, `201 "jobTitle":"Admiral"`)
		if back := a.find(People, six); back["deletedAt"] != nil {
			t.Error("ACT-R8 an upsert with the id of a deleted person leaves them deleted")
		}
	})
}

func TestCompaniesAreFoundAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		for _, name := range []string{"Acme, Inc", "Acme)", `x", y`, `",' both, (`, `] [ , ) "`, "  padded  ", "MÜNCHEN", `back\slash`, "Twin", "TWIN"} {
			a.says("a company", "POST", "/rest/companies", Record{"name": name}, "201 ")
		}
		names := func(filter string) string {
			t.Helper()
			status, answer := a.ask("GET", "/rest/companies"+where(filter), nil)
			if status != 200 {
				return fmt.Sprint(status)
			}
			var got struct {
				Data struct{ Companies []struct{ Name string } }
			}
			if err := json.Unmarshal([]byte(answer), &got); err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, c := range got.Data.Companies {
				all = append(all, c.Name)
			}
			return strings.Join(all, "|")
		}
		for filter, want := range map[string]string{
			`name[eq]:"Acme, Inc"`:      "Acme, Inc",
			`name[eq]:Acme, Inc`:        "400",
			`name[eq]:"Acme)"`:          a.old("400", "Acme)"),
			`name[eq]:"x", y"`:          "400",
			`name[eq]:'x", y'`:          `x", y`,
			`name[ilike]:"x__ y"`:       `x", y`,
			`name[eq]:"",' both, ("`:    "400",
			`name[eq]:'",' both, ('`:    "400",
			`name[eq]:"] [ , ) ""`:      a.old("400", `] [ , ) "`),
			`name[ilike]:"___ both_ _"`: `",' both, (`,
			"name[eq]:\"a\nb\"":         "400",
			`name[eq]:"padded"`:         "",
			`name[ilike]:"%padded%"`:    "  padded  ",
			`or(name[ilike]:"padded",name[ilike]:"padded %",name[ilike]:" %padded%")`: "  padded  ",
			`name[ilike]:"münchen"`:     "MÜNCHEN",
			`name[eq]:"münchen"`:        "",
			`name[ilike]:"back\slash"`:  "",
			`name[ilike]:"back\\slash"`: `back\slash`,
			`name[ilike]:"slash\"`:      "500",
			"name[ilike]:\"a\x00b\"":    "500",
			`name[ilike]:"twin"`:        "Twin|TWIN",
			`name[ilike]:"____"`:        "Twin|TWIN",
		} {
			if got := names(filter); got != want {
				t.Errorf("ACT-R8 the filter %q finds %q, want %q", filter, got, want)
			}
		}
		if got := names(`name[ilike]:"%"`); strings.Count(got, "|") != 9 {
			t.Errorf(`ACT-R8 "%%" finds %q, want all ten`, got)
		}
		twin := a.Live(Companies)[8].ID()
		a.Delete(Companies, twin)
		if got := names(`name[ilike]:"twin"`); got != "TWIN" {
			t.Errorf("ACT-R8 with the oldest deleted it finds %q", got)
		}
		person := a.Add(People, Record{})
		a.says("a link to a deleted company", "PATCH", "/rest/people/"+person, Record{"companyId": twin}, "200 ")
		a.says("a link to no company", "PATCH", "/rest/people/"+person, Record{"companyId": one}, a.old(`500 "Data validation error."`, "400 violates foreign key constraint"))
		a.says("the id of a deleted company", "POST", "/rest/companies", Record{"id": twin, "name": "x"}, "400 A duplicate entry was detected")
	})
}

func TestPagesAreAsTheRealOnesWere(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		for i := range 250 {
			a.Add(Companies, Record{"name": fmt.Sprint("No. ", i)})
		}
		page := func(limit string) (names []string, next string) {
			t.Helper()
			_, answer := a.ask("GET", "/rest/companies"+where(`name[ilike]:"No%"`)+limit, nil)
			var got struct {
				Data     struct{ Companies []struct{ Name string } }
				PageInfo struct {
					EndCursor   string
					HasNextPage bool
				}
				TotalCount int
			}
			if err := json.Unmarshal([]byte(answer), &got); err != nil || got.TotalCount != 250 || !got.PageInfo.HasNextPage {
				t.Errorf("ACT-R8 a page is %.200s, %v; want it to say that there are 250 and more to come", answer, err)
			}
			for _, c := range got.Data.Companies {
				names = append(names, c.Name)
			}
			return names, got.PageInfo.EndCursor
		}
		if first, _ := page(""); len(first) != 60 || first[0] != "No. 0" {
			t.Errorf("ACT-R8 a page is %q, want 60 from the oldest", first)
		}
		first, next := page("&limit=1000")
		if len(first) != 200 {
			t.Errorf("ACT-R8 with limit=1000 a page has %d, want 200", len(first))
		}
		_, answer := a.ask("GET", "/rest/companies"+where(`name[ilike]:"No%"`)+"&limit=200&starting_after="+url.QueryEscape(next), nil)
		if strings.Contains(answer, `"No. 199"`) != (a.is == Old) || !strings.Contains(answer, `"No. 200"`) {
			t.Errorf("ACT-R8 the next page is %.200s, want it from 200 today, and with 199 once more on 1.17", answer)
		}
	})
}

func written(lines ...string) Record {
	var blocks []any
	for _, line := range lines {
		content := []any{}
		if line != "" {
			content = append(content, Record{"type": "text", "text": line, "styles": Record{}})
		}
		blocks = append(blocks, Record{"type": "paragraph", "content": content})
	}
	text, err := json.Marshal(blocks)
	if err != nil {
		panic(err)
	}
	return Record{"blocknote": string(text)}
}

func TestNotesAndLinksAreAnsweredAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		person := a.Add(People, Record{})
		note := Record{"id": one, "title": "Contact", "bodyV2": written("# Big", "", "see [x](https://example.com)")}
		a.says("a note", "POST", "/rest/notes", note, "201 ")
		if got := a.NoteText(a.Live(Notes)[0]); got != "# Big\n\nsee [x](https://example.com)" {
			t.Errorf("ACT-R8 the note is %q", got)
		}
		link := Record{"id": two, "noteId": one, "targetPersonId": person}
		answer := a.says("a link", "POST", "/rest/noteTargets", link, `201 "noteId":"`+one)
		if strings.Contains(answer, "targetPersonId") != (a.is == Today) {
			t.Errorf("ACT-R8 a link is shown as %s; 1.17 shows the note alone", answer)
		}
		a.says("the same link", "POST", "/rest/noteTargets", link, "400 A duplicate entry was detected")
		a.says("a second link", "POST", "/rest/noteTargets", Record{"id": three, "noteId": one, "targetPersonId": person}, a.old("201 ", "400 A duplicate entry was detected"))
		a.says("a link to no person", "POST", "/rest/noteTargets", Record{"noteId": one, "targetPersonId": two}, a.old(`500 "Data validation error."`, "400 violates foreign key constraint"))
		a.says("an old name", "POST", "/rest/noteTargets", Record{"noteId": one, "personId": person}, `400 Object noteTarget doesn't have any \"personId\" field.`)

		a.Change(Notes, one, Record{"title": "By a colleague"})
		a.says("the same note", "POST", "/rest/notes", note, "400 A duplicate entry was detected")
		a.Delete(Notes, one)
		if n := len(a.Live(NoteTargets)); n != 0 {
			t.Errorf("ACT-R8 a deleted note has %d links, want none", n)
		}
		a.says("a deleted note", "POST", "/rest/notes", note, "400 A duplicate entry was detected")
		a.says("a deleted note", "GET", "/rest/notes/"+one, nil, "404 ")
		a.Destroy(Notes, one)
		a.says("a destroyed note", "POST", "/rest/notes", note, "201 ")

		a.Delete(People, person)
		a.says("a link to a deleted person", "POST", "/rest/noteTargets", Record{"noteId": one, "targetPersonId": person}, "201 ")
	})
}

func TestValuesAreRefusedAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		for phone, want := range map[string]string{
			"call me": "", "06 12345678": "", "0031612345678": "", "(555) 123-4567": "", "+1": "", "+999999999999999999999": "", "1234567890": "",
			"+31 6 1234 5678": "612345678", "+31-6-12.34.56.78": "612345678",
			"+1 (415) 555-2671 ext. 5": a.old("4155552671", ""), "+31612345678 or call": a.old("612345678", ""),
		} {
			says := `201 "primaryPhoneNumber":"` + want + `"`
			if want == "" {
				says = `400 "messages":["Provided phone number is invalid ` + phone + `"]`
			}
			a.says("the phone "+phone, "POST", "/rest/people", Record{"phones": Record{"primaryPhoneNumber": phone}}, says)
		}
		for _, email := range []string{"call me", "a b@example.com", "a@@example.com", "a@example.com, b@example.com", "Ada <ada@example.com>", " blanks@example.com ", `"a b"@example.com`} {
			a.says("the address "+email, "POST", "/rest/people", Record{"emails": address(email)}, a.old("201 ", `400 for email field \"emails.primaryEmail\"`))
		}
		for _, email := range []string{"a@b", "a@example.com.", "é@example.com", "a..b@example.com", "a'o@example.com", "a%b@example.com", "a)b@example.com"} {
			a.says("the address "+email, "POST", "/rest/people", Record{"emails": address(email)}, "201 ")
		}
		for what, tt := range map[string]struct {
			path string
			body Record
		}{
			"a field": {"/rest/people", Record{"jobTitle": "a\x00b"}}, "a name": {"/rest/people", Record{"name": Record{"firstName": "a\x00"}}},
			"a company": {"/rest/companies", Record{"name": "\x00"}}, "a title": {"/rest/notes", Record{"title": "\x00"}},
		} {
			a.says("a zero character in "+what, "POST", tt.path, tt.body, `500 "messages":["Data validation error."]`)
		}
		a.says("a number for a text", "POST", "/rest/people", Record{"jobTitle": 5}, `400 Invalid string value 5 for text field \"jobTitle\"`)
		a.says("signs that turn the direction", "POST", "/rest/people", Record{"jobTitle": "abc\u202ertl"}, "201 abc\u202ertl")
	})
}

func TestFieldsAreListedAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		a.AddField(Field{Name: "found", Label: "How found", Type: "TEXT"})
		a.AddField(Field{Name: "off", Label: "Off", Type: "TEXT", Off: true})
		ask := func(fields string) Record {
			return Record{"query": "{ objects(paging: {first: 200}) { edges { node { nameSingular applicationId fieldsList { " + fields + " } } } } }"}
		}
		answer := a.says("the fields", "POST", "/metadata", ask("name label type isActive applicationId"), `200 "nameSingular":"person"`)
		var got struct {
			Data struct {
				Objects struct {
					Edges []struct {
						Node struct {
							NameSingular, ApplicationID string
							FieldsList                  []struct {
								Name, Label, Type, ApplicationID string
								IsActive                         bool
							}
						}
					}
				}
			}
		}
		if err := json.Unmarshal([]byte(answer), &got); err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, e := range got.Data.Objects.Edges {
			for _, f := range e.Node.FieldsList {
				if e.Node.NameSingular == "person" {
					found[f.Name] = fmt.Sprint(f.Label, " ", f.Type, " ", f.IsActive, " ", f.ApplicationID != e.Node.ApplicationID)
				}
			}
		}
		for name, want := range map[string]string{"found": "How found TEXT true true", "off": "Off TEXT false true", "jobTitle": "Job Title TEXT true false", "phones": "Phones PHONES true false", "city": a.old("City TEXT true false", "")} {
			if found[name] != want {
				t.Errorf("ACT-R8 the field %s is listed as %q, want %q", name, found[name], want)
			}
		}
		a.says("isCustom", "POST", "/metadata", ask("name isCustom"), a.old(`200 "isCustom":true`, `200 Cannot query field \"isCustom\"`))
		a.says("a field that is off", "POST", "/rest/people", Record{"off": "x"}, "201 ")
	})
}

func TestTooFastIsAnsweredAsTheRealOnesDid(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		a.Left(2)
		for range 2 {
			a.says("in time", "GET", "/rest/people?limit=1", nil, "200 ")
		}
		for wait, want := range map[string]string{"": a.old("", "1"), "7": "7", Unsaid: ""} {
			a.Wait = wait
			req, err := http.NewRequest("POST", Address+"/rest/people", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+a.Key)
			resp, err := a.by.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if says := a.old(`"messages":["Limit reached (100 tokens per 60000 ms)"]`, `"error":"RATE_LIMITED"`); resp.StatusCode != 429 || resp.Header.Get("Retry-After") != want || !strings.Contains(string(body), says) {
				t.Errorf("ACT-R8 too fast is answered %d, Retry-After %q, %s; want 429, %q", resp.StatusCode, resp.Header.Get("Retry-After"), body, want)
			}
		}
		if n := len(a.Live(People)); n != 0 {
			t.Errorf("ACT-R8 a refused request made %d people", n)
		}
		a.says("the version is not counted", "GET", "/client-config", nil, "200 ")
		a.Left(-1)
		a.says("after a while", "POST", "/rest/people", Record{}, "201 ")
	})
}

// TestWhatNobodyTriedFailsTheTest, and does not give an answer that somebody could take for
// Twenty's.
func TestWhatNobodyTriedFailsTheTest(t *testing.T) { // ACT-R8
	t.Parallel()
	for name, version := range Versions {
		loud := &deaf{TB: t}
		a := asking(t, New(loud, version))
		person := a.Add(People, Record{"id": one, "emails": address("ada@example.com")})
		a.Add(People, Record{"id": two, "emails": address("grace@example.com")})
		for what, tt := range map[string]struct {
			method, path string
			body         any
		}{
			"an upsert of two people at once": {"POST", "/rest/people?upsert=true", Record{"id": person, "emails": address("grace@example.com")}},
			"an upsert of a note":             {"POST", "/rest/notes?upsert=true", Record{"id": one}},
			"emails without the first":        {"PATCH", "/rest/people/" + person, Record{"emails": Record{"additionalEmails": []string{}}}},
			"more than the record itself":     {"GET", "/rest/people?depth=1", nil},
			"a note in markdown":              {"POST", "/rest/notes", Record{"bodyV2": Record{"markdown": "x"}}},
			"a note with a link in it":        {"POST", "/rest/notes", Record{"bodyV2": Record{"blocknote": `[{"type":"paragraph","content":[{"type":"link"}]}]`}}},
			"/graphql":                        {"POST", "/graphql", Record{"query": "{people{id}}"}},
			"the fields through REST":         {"GET", "/rest/metadata/objects", nil},
			"another question for the fields": {"POST", "/metadata", Record{"query": "{fields(paging:{first:200}){edges{node{name}}}}"}},
			"another filter":                  {"GET", "/rest/people" + where(`jobTitle[eq]:"x"`), nil},
			"another order":                   {"GET", "/rest/people?order_by=name", nil},
			"a phone of another country":      {"POST", "/rest/people", Record{"phones": Record{"primaryPhoneNumber": "+4930123456"}}},
			"a delete":                        {"DELETE", "/rest/people/" + person, nil},
			"a very long text":                {"POST", "/rest/people", Record{"jobTitle": strings.Repeat("word ", 150_000)}},
		} {
			loud.said = nil
			status, answer := a.ask(tt.method, tt.path, tt.body)
			if status != http.StatusNotImplemented || len(loud.said) != 1 || !strings.Contains(loud.said[0], "nobody tried") {
				t.Errorf("ACT-R8 %s, %s: it answers %d %.100s and says %q, want the test failed", name, what, status, answer, loud.said)
			}
		}
	}
}

// TestSomebodyElseCanStepInAtAnyRequest: what a test does before one or after it.
func TestSomebodyElseCanStepInAtAnyRequest(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, a *asks) {
		var seen []string
		a.Before = func(r Request) http.HandlerFunc {
			seen = append(seen, fmt.Sprint("before ", r.N, " ", r.Method, " ", len(a.Live(People))))
			if r.N == 2 {
				return Page(502, "text/html", "<h1>Bad gateway</h1>")
			}
			return nil
		}
		a.After = func(r Request) http.HandlerFunc {
			seen = append(seen, fmt.Sprint("after ", r.N, " ", r.Method, " ", len(a.Live(People))))
			if r.N == 3 {
				return Lost
			}
			return nil
		}
		a.says("untouched", "POST", "/rest/people", Record{}, "201 ")
		a.says("answered by a proxy", "POST", "/rest/people", Record{}, "502 Bad gateway")
		if resp, err := a.by.Post(Address+"/rest/people", "application/json", strings.NewReader("{}")); err == nil {
			resp.Body.Close()
			t.Errorf("ACT-R8 a lost answer arrives as %d", resp.StatusCode)
		}
		want := []string{"before 1 POST 0", "after 1 POST 1", "before 2 POST 1", "before 3 POST 1", "after 3 POST 1"}
		if !slices.Equal(seen, want) {
			t.Errorf("ACT-R8 it was called %q, want %q", seen, want)
		}
		if all := a.Requests(); len(all) != 3 || all[0].Key != a.Key || all[2].Key != "" || !all[0].Writes() {
			t.Errorf("ACT-R8 it kept %+v", all)
		}
	})
}
