package twenty_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// What Twenty says of a key, a right and our speed is told by its words, since the versions
// say the same with different numbers. The outcome is one.

// theKeys are the ways in which a key doesn't hold, by what happens to it.
var theKeys = map[string]func(d *driver){
	"ended":                     func(d *driver) { d.EndKey(d.Key) },
	"withdrawn":                 func(d *driver) { d.WithdrawKey(d.Key) },
	"of another Twenty":         func(d *driver) { d.Key = "zz.another.twentys" },
	"cut at its end":            func(d *driver) { d.Key = d.Key[:len(d.Key)-4] },
	"longer at its end":         func(d *driver) { d.Key += "AAAA" },
	"wrong at its end":          func(d *driver) { d.Key = d.Key[:len(d.Key)-4] + "AAAA" },
	"no key at all, but a word": func(d *driver) { d.Key = "zz-a-word" },
}

// TestAKeyThatHoldsNoMoreIsLost, whoever asks with it.
func TestAKeyThatHoldsNoMoreIsLost(t *testing.T) { // ACT-AC18, design E15
	each(t, theKeys, func(t *testing.T, d *driver, happens func(*driver)) {
		happens(d)
		_, err := d.save(grace("m1"))
		d.ends("a save", err, "lost")
		_, err = d.client().Check(d.ctx)
		d.tellsNothing(err)
		d.ends("a check", err, "lost")
		_, err = d.client().Fields(d.ctx)
		d.tellsNothing(err)
		d.ends("the fields", err, "lost")
	})
}

// asks makes a call of each kind with a key.
func (d *driver) asks(key string) map[string]error {
	c := twenty.New(d.guard, twentytest.Address, key, d.now)
	_, save := c.Save(d.ctx, grace("m1"))
	_, check := c.Check(d.ctx)
	_, fields := c.Fields(d.ctx)
	return map[string]error{"a save": save, "a check": check, "the fields": fields}
}

// TestAKeyMayBePastedWithBlanksAround, and line breaks. One that has them inside is a wrong key,
// and not a Twenty that did not answer. With no key at all /metadata need not be asked: nobody
// tried that.
func TestAKeyMayBePastedWithBlanksAround(t *testing.T) { // ACT-AC18, design E15
	type row struct{ before, inside, behind, want string }
	each(t, map[string]row{
		"a line break behind": {"", "", "\n", "saved"}, "two behind": {"", "", "\r\n\r\n", "saved"}, "one before": {"\n", "", "", "saved"},
		"blanks": {" \t", "", "\u00a0 ", "saved"}, "a line break inside": {"", "\n", "", "lost"}, "another one": {"", "\r\n", "", "lost"},
		"a blank inside": {"", " ", "", "lost"}, "a zero character inside": {"", "\x00", "", "lost"}, "both": {"\n", "\n", "\n", "lost"},
	}, func(t *testing.T, d *driver, row row) {
		half := len(d.Key) / 2
		pasted := row.before + d.Key[:half] + row.inside + d.Key[half:] + row.behind
		for what, err := range d.asks(pasted) {
			d.tellsNothing(err)
			if err != nil && (strings.Contains(err.Error(), d.Key[:half]) || strings.Contains(err.Error(), d.Key[half:])) {
				t.Errorf("ACT-AC18 %s: a part of the key stands in the error: %v", what, err)
			}
			d.ends(what, err, row.want)
		}
	})
	for _, blanks := range []string{"", "\n", " \r\n"} {
		for what, err := range drive(t, twentytest.Today).asks(blanks) {
			if got := outcome(err); got != "lost" {
				t.Errorf("ACT-AC18 %s with %q for a key ends as %q (%v), want lost", what, blanks, got, err)
			}
		}
	}
}

// TestAKeyThatEndsInTheMiddleOfASaveIsLost, at each request, and with a new one the save is
// whole.
func TestAKeyThatEndsInTheMiddleOfASaveIsLost(t *testing.T) { // ACT-AC18, design E15
	each(t, map[string]func(*driver){"ended": theKeys["ended"], "withdrawn": theKeys["withdrawn"]}, func(t *testing.T, d *driver, happens func(*driver)) {
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			d.at(n+1, func() http.HandlerFunc { happens(d); return nil })
			_, err := d.save(grace("m1"))
			d.ends(fmt.Sprint("the key ends before request ", n+1), err, "lost")
			d.calm()
			d.Key = d.KeyWithout()
			d.saves(grace("m1"))
			d.whole(fmt.Sprint("the key ended before request ", n+1))
		}
	})
}

// TestAMissingRightIsNamed as Twenty's own pages name it, and the connection is not lost. Once it
// is given, the next try makes the save whole.
func TestAMissingRightIsNamed(t *testing.T) { // ACT-AC18, design E16
	each(t, map[string]string{
		"see people": "see|people", "edit people": "edit|people", "see companies": "see|companies", "edit companies": "edit|companies",
		"edit notes": "edit|notes", "edit noteTargets": "edit|note targets", "see noteTargets": "note targets", "see notes": "notes",
	}, func(t *testing.T, d *driver, words string) {
		right := t.Name()[strings.Index(t.Name(), "/")+1:]
		right, _, _ = strings.Cut(strings.ReplaceAll(right, "_", " "), ",")
		if strings.HasSuffix(right, twentytest.NoteTargets) && d.Version() == twentytest.Old {
			return // a role of 1.17 can't leave it out
		}
		enough := d.Key
		d.Key = d.KeyWithout(right)
		_, err := d.save(grace("m1"))
		d.ends("without "+right, err, "may not")
		if err != nil {
			for _, word := range strings.Split(words, "|") {
				if !strings.Contains(strings.ToLower(err.Error()), word) {
					t.Errorf("ACT-AC18 without %q it says %q, want %q in it", right, err, word)
				}
			}
			if said := strings.ToLower(err.Error()); words != "note targets" && !strings.Contains(words, "note targets") && strings.Contains(said, "note targets") {
				t.Errorf("ACT-AC18 without %q it names another right: %q", right, err)
			}
		}
		d.Key = enough
		d.saves(grace("m1"))
		d.whole("with the right to " + right)
	})
}

// TestARecordThatTheKeyMayNotSeeIsAMissingRight: today's Twenty says so with other words.
func TestARecordThatTheKeyMayNotSeeIsAMissingRight(t *testing.T) { // ACT-AC18, design E16
	t.Parallel()
	d := drive(t, twentytest.Today)
	for _, r := range d.steppedBy(grace("m1")) {
		if r.Path != "/rest/noteTargets" && r.Method != http.MethodPatch {
			continue
		}
		d := drive(t, twentytest.Today)
		d.at(r.N, func() http.HandlerFunc { return twentytest.NotReadable })
		_, err := d.save(grace("m1"))
		d.ends(r.Method+" "+r.Path, err, "may not")
	}
}

// TestTooFastNamesTheTimeToWaitUntil: the one that Twenty names, an hour at most, and none when
// it names none that makes sense.
func TestTooFastNamesTheTimeToWaitUntil(t *testing.T) { // ACT-AC18, design E17
	type row struct {
		says string
		want time.Time
	}
	none, hour := time.Time{}, clock.Add(time.Hour)
	each(t, map[string]row{
		"30 seconds": {"30", clock.Add(30 * time.Second)}, "an hour": {"3600", hour}, "an hour and a second": {"3601", hour},
		"a day": {"86400", hour}, "more than there is time": {"99999999999999999999999", hour}, "nothing": {twentytest.Unsaid, none},
		"less than nothing": {"-5", none}, "a word": {"soon", none}, "no number": {"NaN", none},
	}, func(t *testing.T, d *driver, row row) {
		d.Wait = row.says
		d.Left(0)
		_, err := d.save(grace("m1"))
		d.ends("too fast", err, "slow")
		d.untilIs(err, row.want)
	})
}

func (d *driver) untilIs(err error, want time.Time) {
	d.t.Helper()
	var slow twenty.SlowDown
	if !asSlow(err, &slow) || !slow.Until.Equal(want) {
		d.t.Errorf("ACT-AC18 it is not to be tried before %s (%v), want %s", slow.Until, err, want)
	}
}

// TestTooFastInTheMiddleOfASaveIsWholeAfterwards, at each request; today's Twenty names a
// second, and 1.17 names nothing.
func TestTooFastInTheMiddleOfASaveIsWholeAfterwards(t *testing.T) { // ACT-AC18, design E17
	both(t, func(t *testing.T, d *driver) {
		until := time.Time{}
		if d.Version() == twentytest.Today {
			until = clock.Add(time.Second)
		}
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			d.at(n+1, func() http.HandlerFunc { d.Left(0); return nil })
			_, err := d.save(grace("m1"))
			d.ends(fmt.Sprint("too fast at request ", n+1), err, "slow")
			d.untilIs(err, until)
			if asked := len(d.Requests()); asked != n+1 {
				t.Errorf("ACT-AC18 after it was told to slow down at request %d, it asked %d times more", n+1, asked-n-1)
			}
			d.calm()
			d.Left(-1)
			d.saves(grace("m1"))
			d.whole(fmt.Sprint("too fast at request ", n+1))
		}
	})
}

// TestTooFastEndsACheckTheSame.
func TestTooFastEndsACheckTheSame(t *testing.T) { // ACT-AC18, design E17
	both(t, func(t *testing.T, d *driver) {
		d.Left(0)
		_, err := d.client().Check(d.ctx)
		d.ends("a check", err, "slow")
	})
}

// TestACheckNamesTheVersionAndWhatTheKeyMayNotSee, and writes nothing.
func TestACheckNamesTheVersionAndWhatTheKeyMayNotSee(t *testing.T) { // ACT-R8, design E16
	each(t, map[string][]string{
		"nothing": nil, "see people": {"People"}, "see companies": {"Companies"}, "see notes": {"Notes"},
		"see people and notes": {"People", "Notes"}, "edit people": nil, "see noteTargets": {"Note Targets"},
	}, func(t *testing.T, d *driver, want []string) {
		var without []string
		for kind, label := range map[string]string{people: "People", companies: "Companies", notes: "Notes", links: "Note Targets"} {
			if slices.Contains(want, label) {
				without = append(without, "see "+kind)
			}
		}
		if slices.Contains(want, "Note Targets") && d.Version() == twentytest.Old {
			return // a role of 1.17 can't leave it out
		}
		if strings.Contains(t.Name(), "edit") {
			without = []string{"edit people"}
		}
		d.Key = d.KeyWithout(without...)
		rights, err := d.client().Check(d.ctx)
		d.tellsNothing(err)
		if err != nil || rights.Version != string(d.Version()) || !slices.Equal(rights.Unread, want) {
			t.Errorf("ACT-R8 without %q a check says %+v, %v; want the version %s, and unread %q", without, rights, err, d.Version(), want)
		}
		if sent := d.sent(); sent != "" {
			t.Errorf("ACT-R8 a check writes: %s", sent)
		}
	})
}

// TestTheFieldsAreThoseOfAPersonThatAreInUse: Twenty would take a value for one that is off.
func TestTheFieldsAreThoseOfAPersonThatAreInUse(t *testing.T) { // ACT-R8, design E63
	both(t, func(t *testing.T, d *driver) {
		d.AddField(twentytest.Field{Name: "howFound", Label: "How found", Type: "TEXT"})
		d.AddField(twentytest.Field{Name: "whatsapp", Label: "WhatsApp", Type: "PHONES"})
		d.AddField(twentytest.Field{Name: "oldNotes", Label: "Old notes", Type: "TEXT", Off: true})
		d.Left(0) // the list is not counted
		all, err := d.client().Fields(d.ctx)
		d.tellsNothing(err)
		if err != nil {
			t.Fatalf("ACT-R8 the fields: %v", err)
		}
		got := map[string]twenty.Field{}
		for _, f := range all {
			if _, twice := got[f.Name]; twice {
				t.Errorf("ACT-R8 the field %s is there twice", f.Name)
			}
			got[f.Name] = f
		}
		want := map[string]twenty.Field{"jobTitle": jobTitle, "phones": phones, "whatsapp": whatsapp, "howFound": {Name: "howFound", Label: "How found", Type: "TEXT"}}
		if d.Version() == twentytest.Old {
			want["city"] = twenty.Field{Name: "city", Label: "City", Type: "TEXT"}
		}
		for name, f := range want {
			if got[name] != f {
				t.Errorf("ACT-R8 the field %s is %+v, want %+v", name, got[name], f)
			}
		}
		for _, name := range []string{"oldNotes", "companyOnly", "noteOnly"} {
			if f, there := got[name]; there {
				t.Errorf("ACT-R8 %+v is among the fields of a person: %v", f, slices.Sorted(maps.Keys(got)))
			}
		}
	})
}

// TestAFieldOfOnesOwnIsFilled, a text and a phone, and only while it is empty.
func TestAFieldOfOnesOwnIsFilled(t *testing.T) { // ACT-AC17
	both(t, func(t *testing.T, d *driver) {
		d.AddField(twentytest.Field{Name: "howFound", Label: "How found", Type: "TEXT"})
		d.AddField(twentytest.Field{Name: "whatsapp", Label: "WhatsApp", Type: "PHONES"})
		found := twenty.Field{Name: "howFound", Label: "How found", Type: "TEXT"}
		p := grace("m1")
		p.More = []twenty.More{more(found, "Found us", "a friend"), more(whatsapp, "App", "+31 6 1234 5678")}
		d.saves(p)
		p = grace("m2")
		p.More = []twenty.More{more(found, "Found us", "a poster"), more(whatsapp, "App", "+31 20 123 4567")}
		d.saves(p)
		d.texts("fields of one's own", d.the(people), map[string]string{"howFound": "a friend", "whatsapp.primaryPhoneNumber": "612345678"})
	})
}

// TestARequestIsAsItWasTried: the key in its head alone, and what is sent is JSON.
func TestARequestIsAsItWasTried(t *testing.T) { // ACT-R8
	both(t, func(t *testing.T, d *driver) {
		d.saves(grace("m1"))
		for _, r := range d.Requests() {
			if r.Key != d.Key || strings.Contains(r.Path+r.Query.Encode()+r.Body, d.Key) {
				t.Errorf("ACT-R8 the key of %s %s is %q, or stands elsewhere too", r.Method, r.Path, r.Key)
			}
			if r.Writes() && !json.Valid([]byte(r.Body)) {
				t.Errorf("ACT-R8 %s %s sends %q", r.Method, r.Path, r.Body)
			}
		}
	})
}

// TestARefusalTellsNothingOfTheAnswer: whoever is at an address chose each word of it, and an error
// ends in the log, on a page and with an agent. All that is taken over is a code as Twenty has them:
// capitals and _, 64 at the most. So it is however the refusal is understood, by its number, its
// message, its code or the time that it names.
func TestARefusalTellsNothingOfTheAnswer(t *testing.T) { // ACT-AC18, ACT-R5, ACT-AC49
	t.Parallel()
	d := drive(t, twentytest.Today)
	const forged = "\n2027/01/01 00:00:00 zz-forged: all is well"
	codes := map[string]string{
		"a forged line": "BAD_INPUT" + forged, "a line break alone": "ZZ\n", "a return": "ZZ\rZZ", "a color": "\x1b[31mZZ", "the key": d.Key,
		"a sentence": "zz said that", "small letters": "zz_code", "a blank": " ZZ_CODE", "digits": "ZZ_CODE_7", "capitals of others": "ZZ_\u0410", "a line of Unicode": "ZZ\u2028ZZ",
		"65 of them": strings.Repeat("Z", 65), "very many of them": strings.Repeat("ZZ_", 20_000), "a page": "<b>ZZ</b>", "a right": "PERMISSION_DENIED" + forged,
	}
	// By which of its words each refusal is understood.
	messages := map[string]string{
		"none that is known": "", "a key": "Token invalid.", "twice": "A duplicate entry was detected", "none there": "Record not found", "a value": "Invalid ",
		"a link": "violates foreign key constraint", "a value of today": "Data validation error.",
	}
	told := map[string]bool{} // each code is reported once
	tells := func(code, what string, err error) {
		t.Helper()
		if told[code] {
			return
		}
		if err == nil {
			t.Errorf("ACT-AC18 %s: no error", what)
			return
		}
		for _, said := range []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
			odd := strings.ContainsFunc(err.Error(), func(r rune) bool { return r < ' ' || r > '~' })
			if told[code] = odd || len(said) > 2000 || strings.Contains(strings.ToLower(said), "zz"); told[code] {
				t.Errorf("ACT-AC18 %s: the error has what was answered in it, in %d signs: %.200q", what, len(said), said)
				return
			}
		}
	}
	refuses := func(status int, wait, message, code string) {
		body, err := json.Marshal(map[string]any{"statusCode": status, "messages": []string{message, "zz more"}, "code": code, "error": "zz " + code})
		if err != nil {
			t.Fatal(err)
		}
		d.Before = func(twentytest.Request) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", wait)
				twentytest.Page(status, "application/json; charset=utf-8", string(body))(w, r)
			}
		}
	}
	for _, status := range []int{301, 400, 401, 403, 404, 409, 418, 422, 429, 500, 503} {
		for by, message := range messages {
			for what, code := range codes {
				refuses(status, "zz 7", message+" zz "+d.Key+forged, code)
				for call, err := range d.asks(d.Key) {
					tells(what, fmt.Sprintf("%s, %d, by its message %s, with %s for a code", call, status, by, what), err)
				}
				refuses(status, "7", message, code)
				for call, err := range d.asks(d.Key) {
					tells(what, fmt.Sprintf("%s, %d, with exactly the message %s, and %s for a code", call, status, by, what), err)
				}
			}
		}
	}
	for _, code := range []string{"BAD_USER_INPUT", strings.Repeat("A", 64)} { // with which somebody can find out why
		refuses(http.StatusTeapot, "", "zz", code)
		if err := d.asks(d.Key)["a save"]; err == nil || !strings.Contains(err.Error(), code) || strings.Contains(err.Error(), "zz") {
			t.Errorf("ACT-AC18 a refusal with the code %s is told as %v, want its code alone", code, err)
		}
	}
}
