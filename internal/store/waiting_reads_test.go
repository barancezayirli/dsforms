package store

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
)

// Of what waits nothing is told but how many, and of a held one that is hidden no word.
// That is asked of every method of the store, a new one too, without knowing its queries.

// late are what waits in a world: a message, one that was held, hidden and given back, and a
// sign-up. A rule matched each of the messages.
var late = []string{"late1", "late2", "late3"}

// someWait has these come to a world: they wait whatever the day is.
func (w *world) someWait(t *testing.T) {
	t.Helper()
	b := &box{Store: w.Store, t: t, now: time.Now().UTC().Truncate(time.Second)}
	full := Allow(b.now, 0, 1000, 14)
	message := b.typed(late[0], "f1")
	message.RuleID = w.rule
	got, err := w.TakeSubmission(message, full)
	b.must(err)
	b.want("a message", got, Waits)
	spam := b.typed(late[1], "f1")
	spam.RuleID = w.rule
	held, err := w.TakeHeldSubmission(spam, 9, 6, reasons, Allow(b.now, 0, 0, 14))
	b.must(err)
	b.want("a held one", held, HeldHidden)
	back, err := w.ReleaseHeld(late[1:2], full)
	b.must(err)
	b.want("given back", back, Released{Waiting: 1})
	joined, err := w.TakeEntry(b.person(late[2], "w1"), full)
	b.must(err)
	if !joined.Waits {
		t.Errorf("a sign-up is %+v, want one that waits", joined)
	}
}

// tellsOfWaiting are the reads that may answer otherwise when something waits.
var tellsOfWaiting = map[string]string{
	"Waiting":       "it is what tells how many",
	"OldestWaiting": "it is since when they wait, for what a page says of their emails",
	"NextPosition":  "a position counts all who signed up before (ORG-D3)",
}

// tellsOfHidden are those that may when a hidden one is held: that it is there, its score,
// and the kinds of its reasons.
var tellsOfHidden = map[string]string{
	"HeldSubmissions": "it is on the list", "HeldSubmissionsWhere": "it is on the list", "NewestHeld": "it is the newest",
	"HeldCount": "how many", "HeldCountForForm": "how many", "CountHeld": "how many", "HeldSince": "how many", "NavCounts": "how many",
	"PerFormStats": "how many", "SubmissionsPerDay": "how many", "Contents": "how many", "TopSpamSignals": "the kinds of reasons",
}

// answers is what every read says now, each by its name.
func (w *world) answers(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, ask := range reads(access.AllForms()) {
		got, err := ask(w)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = fmt.Sprintf("%+v", got)
	}
	return out
}

// onlyThese fails when a read that is not among may answers otherwise than before, and when
// one of may does not, which has no reason to be there then.
func onlyThese(t *testing.T, what string, before, after, may map[string]string) {
	t.Helper()
	for name, was := range before {
		if why := may[name]; (after[name] != was) != (why != "") {
			t.Errorf("%s, %s answers\n%.600s\nand before\n%.600s\nmay it differ: %q", what, name, after[name], was, why)
		}
	}
	for name := range may {
		if _, there := before[name]; !there {
			t.Errorf("%s is no read any more", name)
		}
	}
}

// TestWhatWaitsIsLeftOutByEveryRead: each answers as it did before it came. The list of
// reads is held to be whole by TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble.
func TestWhatWaitsIsLeftOutByEveryRead(t *testing.T) { // ORG-AC19, design E7
	t.Parallel()
	w := aWorld(t)
	before := w.answers(t)
	w.someWait(t)
	after := w.answers(t)
	onlyThese(t, "ORG-AC19 when some wait", before, after, tellsOfWaiting)
	for name, said := range after {
		if told := toldOf(said); told != "" {
			t.Errorf("ORG-AC19 %s has %s of what waits:\n%.600s", name, told, said)
		}
	}
}

// toldOf is what a visitor sent that stands in a text, "" for nothing.
func toldOf(text string) string {
	for _, one := range []string{secret, visitor} {
		if strings.Contains(strings.ToLower(text), one) {
			return one
		}
	}
	return ""
}

// call is one way to ask a method.
type call struct {
	name string
	args []reflect.Value
}

func (c call) String() string {
	var args []string
	for _, a := range c.args {
		args = append(args, fmt.Sprintf("%+v", a))
	}
	return c.name + "(" + strings.Join(args, ", ") + ")"
}

// notOfTheWork are methods of the store that ask nothing about messages. Those about people
// are left out by their type.
var notOfTheWork = map[string]string{
	"Close": "ends it", "DB": "gives the handle", "BringUpToDate": "another file", "Usable": "another file", "CopyFrom": "another file",
}

// again is a file that can be read any number of times.
type again struct{ over bool }

func (a *again) Read(p []byte) (int, error) {
	if a.over = !a.over; a.over {
		return copy(p, "new"), nil
	}
	return 0, io.EOF
}

// callsWith are the ways to ask every method about id, with everything a stranger to the
// store could put beside it: any text is id at least once, a list holds it, and the times
// and numbers are those that take in the most.
func callsWith(t *testing.T, w *world, id string) (all []call) {
	t.Helper()
	far, room := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), Allow(time.Now(), 1000, 1000, 14)
	var told bytes.Buffer
	given := map[reflect.Type]any{
		reflect.TypeFor[[]string]():         []string{id, "s1", "h1"},
		reflect.TypeFor[time.Time]():        far,
		reflect.TypeFor[access.FormScope](): access.AllForms(),
		reflect.TypeFor[ReadFilter]():       ReadAny,
		reflect.TypeFor[TagFilter]():        AnyTag(),
		reflect.TypeFor[Place]():            Place{At: far, ID: id},
		reflect.TypeFor[HeldFilter]():       HeldFilter{Forms: access.AllForms()},
		reflect.TypeFor[HeldMark]():         HeldMark{Since: "9999", Count: 1000},
		reflect.TypeFor[Allowance]():        room,
		reflect.TypeFor[Form]():             Form{ID: "f1", Name: "Renamed"},
		reflect.TypeFor[Waitlist]():         Waitlist{ID: "w1", Name: "Renamed"},
		reflect.TypeFor[Submission]():       Submission{ID: "new", FormID: "f1", RawData: "{}"},
		reflect.TypeFor[WaitlistEntry]():    WaitlistEntry{ID: "new", WaitlistID: "w1", Email: "new@example.com"},
		reflect.TypeFor[Broadcast]():        Broadcast{ID: "new", WaitlistID: "w1", Subject: "News"},
		reflect.TypeFor[[]SpamSignal]():     []SpamSignal{{Check: "markup", Field: "a", Match: "x", Weight: 9}},
		reflect.TypeFor[fields.Rules]():     chosenAnew,
		reflect.TypeFor[*int]():             (*int)(nil),
		reflect.TypeFor[Step]():             Step{ID: "zz", FormID: "f1", Kind: StepEmail, On: true, Target: "new@example.com"},
		reflect.TypeFor[Mapping]():          Mapping(""),
		reflect.TypeFor[StepKind]():         StepTwenty,
		reflect.TypeFor[Connection]():       aConnection(4, far),
		reflect.TypeFor[Why]():              WhyPlan,
		reflect.TypeFor[bool]():             true,
		reflect.TypeFor[Freebie]():          w.given,
		reflect.TypeFor[io.Reader]():        &again{},
		reflect.TypeFor[io.Writer]():        &told,
		reflect.TypeOf(always):              always,
		reflect.TypeFor[Change](): Change{Shape: func(now FormNow) (Form, fields.Rules, bool, error) {
			return Form{ID: "f1", Name: "Renamed"}, chosenAnew, true, nil
		}},
		reflect.TypeFor[func(Step, []Step, bool) Step]():  func(one Step, _ []Step, _ bool) Step { return one },
		reflect.TypeFor[func(Freebie, Freebie) Freebie](): func(_, asked Freebie) Freebie { return asked },
		reflect.TypeFor[func([]Step, bool) bool]():        func([]Step, bool) bool { return true },
		reflect.TypeFor[func(Step, Step) bool]():          func(Step, Step) bool { return false },
	}
	text, number := reflect.TypeFor[string](), reflect.TypeFor[int]()
	people, store := reflect.TypeFor[*access.Accounts](), reflect.ValueOf(w.Store)
	for i := range store.NumMethod() {
		name, of := store.Type().Method(i).Name, store.Method(i).Type()
		if _, isOne := people.MethodByName(name); isOne || notOfTheWork[name] != "" {
			continue
		}
		texts := 0
		for i := range of.NumIn() {
			if of.In(i) == text {
				texts++
			}
		}
		// Each text is id once, with a form's id or a waitlist's in the others; then all are.
		var ways [][]string
		for at := range texts {
			for _, other := range []string{"f1", "w1"} {
				way := slices.Repeat([]string{other}, texts)
				way[at] = id
				ways = append(ways, way)
			}
		}
		// And none is: what is asked of a form or a waitlist as a whole.
		ways = append(ways, slices.Repeat([]string{id}, texts), slices.Repeat([]string{"f1"}, texts), slices.Repeat([]string{"w1"}, texts))
		for i, way := range ways {
			if slices.ContainsFunc(ways[:i], func(was []string) bool { return slices.Equal(was, way) }) {
				continue
			}
			for _, numbers := range [][]int{{50, 0}, {3, 3}} { // a page of a list; as many as are held
				c, nthText, nthNumber := call{name: name}, 0, 0
				for i := range of.NumIn() {
					switch in := of.In(i); {
					case in == text:
						c.args = append(c.args, reflect.ValueOf(way[nthText]))
						nthText++
					case in == number:
						c.args = append(c.args, reflect.ValueOf(numbers[min(nthNumber, 1)]))
						nthNumber++
					default:
						v, known := given[in]
						if !known {
							t.Fatalf("%s takes a %v: write in callsWith what to give it", name, in)
						}
						c.args = append(c.args, reflect.ValueOf(v))
					}
				}
				all = append(all, c)
				if nthNumber == 0 {
					break
				}
			}
		}
	}
	return all
}

var byChance = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}|\d{4}-\d\d-\d\d[ T][0-9:.]+( \+0000 UTC)?( m=\S+)?`)

// ask makes the call and gives all it answers as one text, without id, and without the time
// and the ids that are another each time.
func (w *world) ask(c call, id string) string {
	var said []string
	for _, v := range reflect.ValueOf(w.Store).MethodByName(c.name).Call(c.args) {
		said = append(said, fmt.Sprintf("%+v", v))
	}
	return byChance.ReplaceAllString(strings.ReplaceAll(strings.Join(said, ", "), id, "(id)"), "(new)")
}

// rowsThatWait is every column of them, as the database has them.
func (w *world) rowsThatWait(t *testing.T) string {
	t.Helper()
	var out []string
	for _, table := range []string{"submissions", "waitlist_entries"} {
		rows, err := w.DB().Query("SELECT * FROM " + table + " WHERE id IN ('" + strings.Join(late, "', '") + "') ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			row, into := make([]any, len(columns)), make([]any, len(columns))
			for i := range row {
				into[i] = &row[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprint(row))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	return strings.Join(out, "\n")
}

// TestWhatWaitsCanNotBeReachedByItsID: whatever is asked with it, by any method, the answer
// is the one for an id that never was, no word of it stands in there or is written down
// elsewhere, and it goes on waiting.
func TestWhatWaitsCanNotBeReachedByItsID(t *testing.T) { // ORG-AC19, design E1
	t.Parallel()
	// The ones that are there to end the waiting.
	ends := map[string]string{
		"ReleaseWaiting": "lets it in", "DropWaiting": "its month is over",
		"DeleteForm": "goes with its form", "DeleteWaitlist": "goes with its waitlist",
	}
	const never = "never"
	w := aWorld(t)
	w.someWait(t)
	kept, waits := dbfail.Keep(t, w.DB()), w.rowsThatWait(t)
	if n := strings.Count(waits, "\n"); n != 2 {
		t.Fatalf("%d rows wait, want 3:\n%s", n+1, waits)
	}
	var wants []string
	for _, c := range callsWith(t, w, never) {
		wants = append(wants, w.ask(c, never))
		kept.Back()
	}
	ended, asked := map[string]bool{}, map[string]bool{}
	for _, id := range late {
		for i, c := range callsWith(t, w, id) {
			asked[c.name] = true
			got, want := w.ask(c, id), wants[i]
			after, changed := w.rowsThatWait(t), kept.Changed()
			kept.Back()
			if after != waits {
				ended[c.name] = true
				if ends[c.name] == "" {
					t.Errorf("ORG-AC19 %v changed what waits. It is\n%s\nwas\n%s", c, after, waits)
				}
			}
			if ends[c.name] != "" {
				continue
			}
			if got != want {
				t.Errorf("ORG-AC19 %v answers\n%.400s\nand for an id that never was\n%.400s", c, got, want)
			}
			if told := toldOf(got); told != "" {
				t.Errorf("ORG-AC19 %v has %s of what waits: %.400s", c, told, got)
			}
			if told := toldOf(changed); told != "" && after == waits {
				t.Errorf("ORG-AC19 %v writes %s of what waits:\n%.400s", c, told, changed)
			}
		}
	}
	for name, why := range ends {
		if !ended[name] {
			t.Errorf("%s did not end the waiting, and may because it %s", name, why)
		}
	}
	if len(asked) < 60 {
		t.Errorf("only %d methods are asked: %q", len(asked), slices.Sorted(maps.Keys(asked)))
	}
}

// TestAHiddenOneIsToldByNoMethod: one above the allowance for spam is in the quarantine with
// its score and the kinds of reasons and their points. Its text, the names of its fields,
// its address and the words that matched are given out by nothing, until it is let in.
func TestAHiddenOneIsToldByNoMethod(t *testing.T) { // ORG-AC21, design E8
	t.Parallel()
	letsIn := map[string]string{"ReleaseHeld": ""}
	w := aWorld(t)
	b := &box{Store: w.Store, t: t, now: time.Now().UTC().Truncate(time.Second)}
	before := w.answers(t)
	spam := b.typed("hidden", "f1")
	spam.RuleID = w.rule
	got, err := w.TakeHeldSubmission(spam, 9, 6, reasons, Allow(b.now, 9, 0, 14))
	b.must(err)
	b.want("ORG-AC21 above the allowance", got, HeldHidden)
	onlyThese(t, "ORG-AC21 with a hidden one", before, w.answers(t), tellsOfHidden)

	for _, read := range []func(id string) (Submission, error){w.GetSubmission, w.GetHeldSubmission, func(string) (Submission, error) {
		held, err := w.HeldSubmissions(access.AllForms(), 1, 0)
		if err != nil || len(held) != 1 {
			return Submission{}, fmt.Errorf("held are %+v, %v", held, err)
		}
		return held[0], nil
	}} {
		sub, err := read("hidden")
		b.must(err)
		if sub.ID != "hidden" || !sub.Hidden || !sub.IsHeld || sub.SpamScore != 9 || sub.HeldThreshold != 6 || sub.FormID != "f1" || !sub.HeldAt.Equal(b.now) || !sub.CreatedAt.Equal(b.now) {
			t.Errorf("ORG-AC21 it is %+v; want its form, its score and its times", sub)
		}
		if len(sub.Data) != 0 || sub.RawData != "" || sub.IP != "" {
			t.Errorf("ORG-AC21 it has the text %q, %q and the address %q; want none", sub.Data, sub.RawData, sub.IP)
		}
	}
	signals, err := w.SubmissionSignals("hidden")
	b.must(err)
	b.want("ORG-AC21 the reasons", signals, []SpamSignal{{Check: screen.Check("markup"), Weight: 5}, {Check: screen.Check("repeat"), Weight: 4}})

	kept := dbfail.Keep(t, w.DB())
	told := map[string]bool{}
	for _, c := range callsWith(t, w, "hidden") {
		said := w.ask(c, "hidden")
		changed := kept.Changed()
		kept.Back()
		if _, may := letsIn[c.name]; may {
			told[c.name] = told[c.name] || toldOf(said) != ""
			continue
		}
		if word := toldOf(said); word != "" {
			t.Errorf("ORG-AC21 %v has %s of a hidden one: %.400s", c, word, said)
		}
		for line := range strings.Lines(changed) {
			if strings.HasPrefix(line, "+ ") && !strings.Contains(line, "hidden") && toldOf(line) != "" {
				t.Errorf("ORG-AC21 %v writes down of a hidden one: %.400s", c, line)
			}
		}
	}
	for name := range letsIn {
		if !told[name] {
			t.Errorf("ORG-AC21 %s lets it in and gives nothing to send", name)
		}
	}
}

// TestWhatCanNotBeReadCouldBeAnything: two of one kind that differ in all a visitor chose, and
// in the rule that matched, are answered alike by every method. So whoever sets up rules, or
// searches, or counts, learns nothing of one that waits or is hidden.
func TestWhatCanNotBeReadCouldBeAnything(t *testing.T) { // ORG-AC19, ORG-AC21, design E7, E8
	t.Parallel()
	w := aWorld(t)
	b := &box{Store: w.Store, t: t, now: time.Now().UTC().Truncate(time.Second)}
	other, err := w.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "price", "")
	b.must(err)
	kept := dbfail.Keep(t, w.DB())
	const id = "unread7"
	none := Allow(b.now, 0, 0, 14)
	// One has the words that reads searches for, and the other has not.
	one := Submission{ID: id, FormID: "f1", RawData: `{"email":"ada@one.example","message":"a price list"}`, IP: "198.51.100.1", CreatedAt: b.now, RuleID: w.rule}
	two := Submission{ID: id, FormID: "f1", RawData: `{"phone":"555 0100","sub":"hi","more":"buy it now, and again"}`, IP: "198.51.100.2", CreatedAt: b.now, RuleID: other.ID}
	why := func(field, match string) []SpamSignal {
		return []SpamSignal{{Check: "markup", Field: field, Match: match, Weight: 5}, {Check: "rule", Field: field, Match: match, Weight: 4}}
	}
	for what, tc := range map[string]struct {
		first, second func() error
		letsIn        map[string]bool // what gives it out, or ends the waiting
	}{
		"a hidden one": {
			func() error { return second(w.TakeHeldSubmission(one, 9, 6, why("message", "price"), none)) },
			func() error { return second(w.TakeHeldSubmission(two, 9, 6, why("more", "again"), none)) },
			map[string]bool{"ReleaseHeld": true},
		},
		"a message that waits": {
			func() error { return second(w.TakeSubmission(one, none)) },
			func() error { return second(w.TakeSubmission(two, none)) },
			map[string]bool{"ReleaseWaiting": true},
		},
		"a sign-up that waits": {
			func() error {
				return second(w.TakeEntry(WaitlistEntry{ID: id, WaitlistID: "w1", Email: "ada@one.example", RawData: `{"name":"Ada"}`, CreatedAt: b.now}, none))
			},
			func() error {
				return second(w.TakeEntry(WaitlistEntry{ID: id, WaitlistID: "w1", Email: "omar@two.example", RawData: `{"note":"a price"}`, IP: "198.51.100.2", CreatedAt: b.now}, none))
			},
			map[string]bool{"ReleaseWaiting": true},
		},
	} {
		said := func(comes func() error) (reads map[string]string, calls []string, names []call) {
			b.must(comes())
			reads, names = w.answers(t), callsWith(t, w, id)
			// Each is asked of one that has just come: after a call that wrote, it comes again.
			written := func() string { return value(t, w.Store, "SELECT total_changes()") }
			was := written()
			for _, c := range names {
				calls = append(calls, w.ask(c, id))
				if written() != was {
					kept.Back()
					b.must(comes())
					was = written()
				}
			}
			kept.Back()
			return reads, calls, names
		}
		firstReads, firstCalls, names := said(tc.first)
		secondReads, secondCalls, _ := said(tc.second)
		onlyThese(t, "ORG-AC21 "+what+" and then another", firstReads, secondReads, nil)
		shown := map[string]bool{}
		for i, c := range names {
			if firstCalls[i] == secondCalls[i] {
				continue
			}
			if shown[c.name] = true; !tc.letsIn[c.name] {
				t.Errorf("ORG-AC21 of %s, %v answers\n%.400s\nand of another\n%.400s", what, c, firstCalls[i], secondCalls[i])
			}
		}
		for name := range tc.letsIn {
			if !shown[name] {
				t.Errorf("ORG-AC21 %s: %s gives neither out, so it is no exception", what, name)
			}
		}
	}
}
