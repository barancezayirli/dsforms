package setup_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// What each rule gives to be stored, and what it asks of others (T48 of phase 5). Every refusal is
// asked of the pages and of this package at once, with its sentence, in the root's setup_rules_test.go.

// refusing is a guard that says no to these addresses, and notes what it was asked.
type refusing struct {
	inside []string
	asked  []string // "looked up <address>" or "read <address>"
}

func (g *refusing) Judge(address string, lookingUp bool) error {
	how := "read "
	if lookingUp {
		how = "looked up "
	}
	g.asked = append(g.asked, how+address)
	if slices.Contains(g.inside, address) {
		return reach.ErrRefused
	}
	return nil
}

const isInside = "This address is inside a private network, so it can't be used."

// texts are the sentences of some mistakes, each behind its field.
func texts(all []setup.Mistake) (out []string) {
	for _, one := range all {
		out = append(out, one.Field+": "+one.Text)
	}
	return out
}

// saysOnly fails unless these are all the mistakes there are.
func saysOnly(t *testing.T, what string, got []setup.Mistake, want ...string) {
	t.Helper()
	if !slices.Equal(texts(got), want) {
		t.Errorf("TAG-R13 %s: it says %q, want %q", what, texts(got), want)
	}
}

func TestANewFormIsStoredAsItWasMeant(t *testing.T) { // TAG-R13, TAG-R5
	t.Parallel()
	typed := store.Form{Name: `Contact "us" <b>`, EmailTo: " Two <Ada+news@X.Example> ", Redirect: "https://shop.example/thanks?a=1",
		WebhookURL: "https://hooks.example/x?y=1", WebhookFormat: "discord"}
	want := typed
	want.EmailTo = "Ada+news@x.example"
	got, wrong := setup.Rules{}.Form(typed)
	saysOnly(t, "a whole form", wrong)
	if got != want {
		t.Errorf("TAG-R13 the form is %+v, want %+v", got, want)
	}
	for _, one := range []struct{ url, format, want string }{
		{"https://hooks.example/x", "slack", "slack"},
		{"https://hooks.example/x", "generic", "generic"},
		{"https://hooks.example/x", "", "generic"},
		{"https://hooks.example/x", "zz", "generic"},
		{"https://hooks.example/x", "Slack", "generic"},
		{"", "slack", ""},
	} {
		got, wrong := setup.Rules{}.Form(store.Form{Name: "A", WebhookURL: one.url, WebhookFormat: one.format})
		saysOnly(t, "the format "+one.format, wrong)
		if got.WebhookFormat != one.want {
			t.Errorf("TAG-R13 with the address %q the format %q is stored as %q, want %q", one.url, one.format, got.WebhookFormat, one.want)
		}
	}
}

// TestTheNameOfAFormHasTwoHundredLetters, however many bytes each has.
func TestTheNameOfAFormHasTwoHundredLetters(t *testing.T) { // TAG-R13, TAG-R5
	t.Parallel()
	for _, letter := range []string{"a", "ü", "字"} {
		if _, wrong := (setup.Rules{}).Form(store.Form{Name: strings.Repeat(letter, 200)}); len(wrong) > 0 {
			t.Errorf("TAG-R13 200 times %q is refused: %v", letter, wrong)
		}
		if _, wrong := (setup.Rules{}).Form(store.Form{Name: strings.Repeat(letter, 201)}); len(wrong) != 1 || wrong[0].Field != "name" || wrong[0].Text == "" {
			t.Errorf("TAG-R13 201 times %q: %v, want one mistake at the name", letter, wrong)
		}
	}
}

// TestALongNameThatIsKeptStays, so that such a form can still be saved, and no other long one is taken for it.
func TestALongNameThatIsKeptStays(t *testing.T) { // TAG-R13, T58
	t.Parallel()
	old := strings.Repeat("a", 300)
	kept := func() (string, error) { return old, nil }
	address := func() (string, error) { return "", nil }
	unread := func() (string, error) { return "", errors.New("zz-disk") }
	for what, r := range map[string]setup.Rules{"an install": {}, "the service": {Hosted: true}} {
		for typed, want := range map[string]int{old: 0, " " + old + " ": 0, "Orders": 0, old + "a": 1, strings.Repeat("b", 201): 1} {
			if _, wrong, err := r.Basics(store.Form{Name: typed}, kept, address); err != nil || len(wrong) != want || want > 0 && wrong[0].Field != "name" {
				t.Errorf("TAG-R13 %s: with an old long name %.9q, of %d letters, is refused for %q, %v; want %d mistakes", what, typed, len(typed), texts(wrong), err, want)
			}
		}
		// Whether it was changed is not known: nobody is told that it is wrong, and it is not saved.
		if _, wrong, err := r.Basics(store.Form{Name: old}, unread, address); err == nil || len(wrong) > 0 {
			t.Errorf("TAG-R13 %s: the kept name can't be read: %q, %v; want the error alone", what, texts(wrong), err)
		}
		if _, wrong, err := r.Basics(store.Form{Name: "Orders"}, unread, address); err != nil || len(wrong) > 0 {
			t.Errorf("TAG-R13 %s: a short name needs nothing that is kept: %q, %v", what, texts(wrong), err)
		}
	}
}

// TestAnAddressThatIsKeptStaysWhateverItIs: an older version took more, and nobody is kept from
// giving such a form another name.
func TestAnAddressThatIsKeptStaysWhateverItIs(t *testing.T) { // TAG-R13, PAY-AC39
	t.Parallel()
	const old = "sales, and ada@x.example"
	kept := func() (string, error) { return old, nil }
	unread := func() (string, error) { return "", errors.New("zz-disk") }
	for what, r := range map[string]setup.Rules{"an install": {}, "the service": {Hosted: true}} {
		got, wrong, err := r.Basics(store.Form{Name: "New name", EmailTo: " " + old}, nil, kept)
		if err != nil || len(wrong) > 0 || got.EmailTo != old || got.Name != "New name" {
			t.Errorf("TAG-R13 %s: a kept address gives %+v, %q, %v", what, got, texts(wrong), err)
		}
		_, wrong, err = r.Basics(store.Form{Name: "New name", EmailTo: "another, two"}, nil, kept)
		if err != nil {
			t.Error(err)
		}
		saysOnly(t, what+", another one", wrong, "email_to: Type one email address.")
		// Whether it was changed is not known: nobody is told that it is wrong.
		if _, wrong, err = r.Basics(store.Form{Name: "New name", EmailTo: old}, nil, unread); err == nil || len(wrong) > 0 {
			t.Errorf("TAG-R13 %s: the kept address can't be read: %q, %v; want the error alone", what, texts(wrong), err)
		}
		// One that is right needs nothing that is kept.
		if got, wrong, err = r.Basics(store.Form{Name: "A", EmailTo: "ada@x.example"}, nil, unread); err != nil || len(wrong) > 0 || got.EmailTo != "ada@x.example" {
			t.Errorf("TAG-R13 %s: a good address gives %+v, %q, %v", what, got, texts(wrong), err)
		}
	}
	// So it is with a step that is there.
	step := store.Step{ID: "s1", Kind: store.StepEmail, Target: old}
	if to, wrong := (setup.Rules{}).Step(setup.Step{Kind: store.StepEmail, Target: old, Stored: step}); to != old || len(wrong) > 0 {
		t.Errorf("TAG-R13 a step that is kept gives %q, %q", to, texts(wrong))
	}
}

func TestAStepIsStoredWithoutTheBlanksAroundIt(t *testing.T) { // TAG-R13, ACT-AC3
	t.Parallel()
	for _, one := range []struct {
		step setup.Step
		want string
	}{
		{setup.Step{Kind: store.StepSlack, Target: " HTTPS://Chat.Example/ZZ4\t"}, "HTTPS://Chat.Example/ZZ4"},
		{setup.Step{Kind: store.StepDiscord, Target: "http://localhost:3000/hooks"}, "http://localhost:3000/hooks"},
		{setup.Step{Kind: store.StepWebhook, Target: "https://10.0.0.5/in\n"}, "https://10.0.0.5/in"},
		{setup.Step{Kind: store.StepEmail, Target: " Ops <Ops@X.Example.> "}, "Ops@x.example"},
		{setup.Step{Kind: store.StepPage, Target: " /thanks "}, "/thanks"},
		{setup.Step{Kind: store.StepPage, Target: "https://shop.example/a?b=<2>#c"}, "https://shop.example/a?b=<2>#c"},
		{setup.Step{Kind: store.StepPage, Target: "javascript:alert(1)", Ours: true}, ""},
		{setup.Step{Kind: store.StepWaitlist, Target: " w2 ", Among: []string{"w1", "w2"}}, "w2"},
	} {
		to, wrong := setup.Rules{}.Step(one.step)
		saysOnly(t, string(one.step.Kind)+" "+one.step.Target, wrong)
		if to != one.want {
			t.Errorf("TAG-R13 %s %q is stored as %q, want %q", one.step.Kind, one.step.Target, to, one.want)
		}
	}
	for _, kind := range []store.StepKind{"", "zz", "Slack"} {
		if to, wrong := (setup.Rules{}).Step(setup.Step{Kind: kind, Target: "https://hooks.example/x"}); to != "" || len(wrong) != 1 || strings.Contains(texts(wrong)[0], "todo") {
			t.Errorf("TAG-R5 a step of the kind %q, which nobody knows, goes to %q and says %q; want it refused", kind, to, texts(wrong))
		}
	}
}

// TestTheGuardIsAskedOnceAndOnlyWhereSomethingIsCalled: nothing is looked up for a text that is no
// address, nor for a test, which would tell whoever tries names which of them are there.
func TestTheGuardIsAskedOnceAndOnlyWhereSomethingIsCalled(t *testing.T) { // TAG-R5, ACT-AC49, E14
	t.Parallel()
	const at = "https://crm.internal-by-name.example/in"
	calls := []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook}
	for _, kind := range append(calls, store.StepPage) {
		for _, trying := range []bool{false, true} {
			g := &refusing{inside: []string{at}}
			to, wrong := setup.Rules{Hosted: true, Judge: g.Judge}.Step(setup.Step{Kind: kind, Target: " " + at + " ", Trying: trying})
			saysOnly(t, string(kind)+" to an address inside", wrong, "target: "+isInside)
			how := "looked up "
			if trying {
				how = "read "
			}
			if to != "" || !slices.Equal(g.asked, []string{how + at}) {
				t.Errorf("TAG-R5 %s, a test %v: it goes to %q, and the guard was asked %q", kind, trying, to, g.asked)
			}
			// Another address of the same server is asked for by itself, and taken.
			if to, wrong = (setup.Rules{Hosted: true, Judge: g.Judge}).Step(setup.Step{Kind: kind, Target: at + "2", Trying: trying}); to != at+"2" || len(wrong) > 0 {
				t.Errorf("TAG-R5 %s to an address outside gives %q, %q", kind, to, texts(wrong))
			}
		}
		g := &refusing{}
		for _, typed := range []string{"", "hooks.example/x", "ftp://hooks.example/x", "https://"} {
			setup.Rules{Hosted: true, Judge: g.Judge}.Step(setup.Step{Kind: kind, Target: typed})
		}
		if len(g.asked) > 0 {
			t.Errorf("TAG-R5 %s: for what is no address the guard is asked %q", kind, g.asked)
		}
	}
	g := &refusing{inside: []string{at}}
	r := setup.Rules{Hosted: true, Judge: g.Judge}
	_, _, wrong := r.Link(at, "")
	saysOnly(t, "a link to an address inside", wrong, "link: "+isInside)
	_, wrong = r.Form(store.Form{Name: "A", Redirect: at, WebhookURL: at})
	saysOnly(t, "a new form with addresses inside", wrong, "redirect: "+isInside, "webhook_url: "+isInside)
	// Nothing is refused where nobody is asked.
	if _, _, wrong = (setup.Rules{}).Link("http://localhost:8080/list.pdf", ""); len(wrong) > 0 {
		t.Errorf("ORG-AC29 an install refuses a link to itself: %q", texts(wrong))
	}
}

// TestANameThatLeadsInsideIsAnAddressInside, by the guard that the service has. One that nothing is
// found for is taken, since each call is judged again.
func TestANameThatLeadsInsideIsAnAddressInside(t *testing.T) { // TAG-R5, ACT-AC49, E14
	t.Parallel()
	names := map[string]string{"inside.example": "10.0.0.5", "outside.example": "93.184.215.14"}
	guard := reach.Guard{Lookup: func(_ context.Context, name string) ([]netip.Addr, error) {
		if at := names[strings.TrimSuffix(name, ".")]; at != "" {
			return []netip.Addr{netip.MustParseAddr(at)}, nil
		}
		return nil, errors.New("no such name")
	}}
	r := setup.Rules{Hosted: true, Judge: func(address string, _ bool) error { return guard.Judge(address) }}
	for host, says := range map[string][]string{"inside.example": {isInside}, "outside.example": nil, "nobody.example": nil} {
		for _, kind := range []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook, store.StepPage} {
			_, wrong := r.Step(setup.Step{Kind: kind, Target: "https://" + host + "/x"})
			if len(wrong) != len(says) || len(says) > 0 && wrong[0] != (setup.Mistake{Field: "target", Text: says[0]}) {
				t.Errorf("TAG-R5 %s to %s says %q, want %q", kind, host, texts(wrong), says)
			}
		}
		if _, _, wrong := r.Link("https://"+host+"/x", ""); len(wrong) != len(says) || len(says) > 0 && wrong[0] != (setup.Mistake{Field: "link", Text: says[0]}) {
			t.Errorf("TAG-R5 a link to %s says %q, want %q", host, texts(wrong), says)
		}
	}
	// A path of ours is no address to look at.
	if to, wrong := r.Step(setup.Step{Kind: store.StepPage, Target: "/thanks"}); to != "/thanks" || len(wrong) > 0 {
		t.Errorf("TAG-R13 on the service a page of ours gives %q, %q", to, texts(wrong))
	}
}

func TestWhatAFormGivesIsStoredWithoutBlanksAndInOneLine(t *testing.T) { // TAG-R13, ACT-AC32
	t.Parallel()
	to, called, wrong := setup.Rules{}.Link(" https://boxworks.example/guide?b=2&a=%2f#Top\n", "  The box guide ")
	saysOnly(t, "a link", wrong)
	if to != "https://boxworks.example/guide?b=2&a=%2f#Top" || called != "The box guide" {
		t.Errorf("TAG-R13 the link is %q, called %q", to, called)
	}
	line, body, wrong := setup.Letter(" Your list\r\nBcc: mallory@evil.example ", "Hello {{name}},\r\n\r\nhere it is.\r\n")
	saysOnly(t, "an email", wrong)
	if strings.ContainsAny(line, "\r\n") || !strings.HasPrefix(line, "Your list") || line != strings.TrimSpace(line) {
		t.Errorf("TAG-R13 the subject is %q, want one line without blanks around it", line)
	}
	if body != "Hello {{name}},\n\nhere it is.\n" {
		t.Errorf("TAG-R13 the text is %q, want its lines as they were typed", body)
	}
	f, wrong := setup.Ready(store.Form{ID: "f1", Name: "Contact", ReadyTitle: " Ask us ", ReadyButton: "Ask\t", ReadyThanks: " Thank you", ReadyColours: `zz"><b>`})
	saysOnly(t, "a ready-made form", wrong)
	if want := (store.Form{ID: "f1", Name: "Contact", ReadyTitle: "Ask us", ReadyButton: "Ask", ReadyThanks: "Thank you"}); f != want {
		t.Errorf("TAG-R13 the ready-made form is %+v, want %+v", f, want)
	}
	for _, colours := range []string{"light", "dark", "visitor"} {
		if f, _ := setup.Ready(store.Form{ReadyColours: colours}); f.ReadyColours != colours {
			t.Errorf("TAG-R13 the colours %q are stored as %q", colours, f.ReadyColours)
		}
	}
}

// TestWhatGoesWhereInTwenty is mapped as the page of the step maps it.
func TestWhatGoesWhereInTwenty(t *testing.T) { // TAG-R13, ACT-R9
	t.Parallel()
	places := []setup.Place{
		{Name: "name", To: store.ToName, Label: "Name"}, {Name: "email", To: store.ToEmail, Label: "Email"},
		{Name: "company", To: store.ToCompany, Label: "Company"}, {Name: "note", To: store.ToNote, Label: "Note"},
		{Name: "", Label: "Do not save"},
		{Name: "field:name", To: "name", Type: "TEXT", Label: "Nickname"}, {Name: "field:budget", To: "budget", Type: "NUMBER", Label: "Budget"},
	}
	from := []string{"first", "last", "email", "wishes", "size"}
	rows := func(pairs ...string) (all []setup.Row) {
		for _, pair := range pairs {
			f, to, _ := strings.Cut(pair, ">")
			all = append(all, setup.Row{From: f, Place: to})
		}
		return all
	}
	all, wrong := setup.Map(rows("last>name", "first>name", "email>email", "size>field:budget", "first>field:name", "wishes>", "wishes>note", "last>name"), from, places)
	saysOnly(t, "what goes where", wrong)
	want := []store.Mapped{{From: "last", To: "name"}, {From: "first", To: "name"}, {From: "email", To: "email"},
		{From: "size", To: "budget", Type: "NUMBER", Label: "Budget"}, {From: "first", To: "name", Type: "TEXT", Label: "Nickname"}, {From: "wishes", To: "note"}}
	if store.MapTo(all) != store.MapTo(want) {
		t.Errorf("TAG-R13 it saves %+v, want %+v", all, want)
	}
	const pick, person = ": Choose a place from the list.", ": Choose a field for Name or Email."
	twice := func(place, label string) string {
		return place + ": " + label + " is chosen twice. Only Name and Note can take two fields."
	}
	for what, one := range map[string]struct {
		rows []setup.Row
		says string
	}{
		"nothing":                        {nil, person},
		"nobody's name or address":       {rows("wishes>note", "size>company"), person},
		"nothing saved":                  {rows("first>", "email>"), person},
		"a field of one's own for Name":  {rows("first>field:name"), person},
		"two for Email":                  {rows("first>email", "email>email"), twice("email", "Email")},
		"two for Company":                {rows("first>name", "last>company", "size>company"), twice("company", "Company")},
		"two for a field of one's own":   {rows("first>name", "last>field:budget", "size>field:budget"), twice("field:budget", "Budget")},
		"a place that is not there":      {rows("first>name", "size>field:zz"), pick},
		"a place by what it is called":   {rows("first>Name"), pick},
		"a field that is not there":      {rows("first>name", "zz>note"), pick},
		"one that is not there, unsaved": {rows("first>name", "zz>"), pick},
	} {
		all, wrong := setup.Map(one.rows, from, places)
		saysOnly(t, what, wrong, one.says)
		if all != nil {
			t.Errorf("TAG-R13 %s: it still saves %+v", what, all)
		}
	}
	if all, wrong = setup.Map(rows("email>email"), from, places); len(all) != 1 || len(wrong) > 0 {
		t.Errorf("TAG-R13 an address alone gives %+v, %q", all, texts(wrong))
	}
}

// TestWhatTheStoreRefusesHasASentence, and another error of it has none: that is no mistake of
// whoever typed.
func TestWhatTheStoreRefusesHasASentence(t *testing.T) { // TAG-R13, ACT-AC4
	t.Parallel()
	const full = "This form has 10 actions, and can have no more. Remove one to add another."
	for _, kind := range store.StepKinds {
		if got := setup.StepRefused(kind, errors.Join(errors.New("add step"), store.ErrStepsFull)); got != full {
			t.Errorf("TAG-R13 a full list and one more %s: %q, want %q", kind, got, full)
		}
		for _, err := range []error{nil, store.ErrNotFound, errors.New("zz-disk")} {
			if got := setup.StepRefused(kind, err); got != "" {
				t.Errorf("TAG-R13 of the error %v it says %q, want nothing", err, got)
			}
		}
	}
	for kind, want := range map[store.StepKind]string{
		store.StepPage:   "Already in the list. A form shows one page.",
		store.StepTwenty: "Already in the list. A form saves people in Twenty once.",
	} {
		if got := setup.StepRefused(kind, store.ErrStepTwice); got != want {
			t.Errorf("TAG-R13 a second %s: %q, want %q", kind, got, want)
		}
	}
	saysOnly(t, "a notify address and a full list", setup.AddressRefused(store.ErrStepsFull), "email_to: This form has 10 actions. Remove one to add an address.")
	for _, err := range []error{nil, store.ErrNotFound, errors.New("zz-disk")} {
		saysOnly(t, "a notify address and another error", setup.AddressRefused(err))
	}
}

// ofPlan is a plan as it is read, or can't be.
type ofPlan struct {
	has plan.Plan
	err error
}

func (p ofPlan) InForce() (plan.InForce, error) { return plan.InForce{Plan: p.has}, p.err }

func TestThePlanSaysWhatItLacks(t *testing.T) { // TAG-R5, ACT-R23, E14
	t.Parallel()
	words := map[plan.Feature]setup.Refusal{
		plan.Twenty:  {Title: "Twenty is not in your plan", Text: "With Twenty in your plan you can send the people who write to you to Twenty."},
		plan.Freebie: {Title: "A freebie is not in your plan", Text: "With a freebie in your plan you can give something to whoever signs up."},
	}
	for f, want := range words {
		none := setup.Refusal{}
		for what, tt := range map[string]struct {
			of    setup.Plan
			why   setup.Refusal
			lacks bool
			fails bool
		}{
			"it is in it":                {ofPlan{has: plan.Plan{Twenty: true, Freebie: true}}, none, false, false},
			"everything else is in it":   {ofPlan{has: plan.Plan{Agents: true, OwnName: true, Twenty: f != plan.Twenty, Freebie: f != plan.Freebie}}, want, true, false},
			"an install":                 {nil, none, false, false},
			"the plan can't be read":     {ofPlan{err: errors.New("zz-disk")}, none, false, true},
			"what was read of it is old": {ofPlan{has: plan.Plan{Twenty: true, Freebie: true}, err: errors.New("zz-disk")}, none, false, true},
		} {
			why, lacks, err := setup.Rules{Hosted: tt.of != nil, Plan: tt.of}.Lacks(f)
			if why != tt.why || lacks != tt.lacks || (err != nil) != tt.fails {
				t.Errorf("TAG-R5 %s, %s: %+v, that it lacks it %v, and %v; want %+v, %v, an error %v", f, what, why, lacks, err, tt.why, tt.lacks, tt.fails)
			}
		}
	}
	// A feature that nobody has words for is refused all the same, and never with an empty title.
	for _, f := range append(slices.Clone(plan.AllFeatures), "zz") {
		if why, lacks, err := (setup.Rules{Hosted: true, Plan: ofPlan{}}).Lacks(f); err != nil || !lacks || why.Title == "" {
			t.Errorf("TAG-R5 a plan without %q: %+v, that it lacks it %v, %v", f, why, lacks, err)
		}
	}
}

func TestFormsAreUsedUpInTheWordsOfThePage(t *testing.T) { // TAG-R5, ORG-AC18, E14
	t.Parallel()
	const still = "The forms you have keep working."
	for _, one := range []struct {
		used, of int
		whose    string
		want     setup.Refusal
	}{
		{2, 2, "", setup.Refusal{Title: "You use 2 of 2 forms", Text: still}},
		{2, 1, "", setup.Refusal{Title: "You use 2 of 1 form", Text: still}},
		{0, 0, "", setup.Refusal{Title: "You use 0 of 0 forms"}},
		{1200, 1200, "Acme", setup.Refusal{Title: "Acme uses 1,200 of 1,200 forms", Text: still}},
	} {
		if got := setup.FormsUsedUp(plan.Room{Limit: plan.Forms, Used: one.used, Of: one.of}, one.whose); got != one.want {
			t.Errorf("TAG-R5 %d of %d forms of %q: %+v, want %+v", one.used, one.of, one.whose, got, one.want)
		}
	}
}
