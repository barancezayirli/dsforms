package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The commands where plans are sold in Stripe (T20 of phase 3): "plan check" says at once what
// the service would say of what is set up there, and changes nothing; and a plan is changed there
// alone. What is expected comes from planning/specs/payments.md, the design's §2 and §3, and the
// epic's T20. Every name, number and price is made up.

// sells sets Stripe up for the commands: with three plans and an extra that are all right.
// It gives their ids there, by a short name.
func sells(t *testing.T) (*stripetest.Stripe, map[string]string) {
	t.Helper()
	s := stripetest.New(t).Serve()
	real := askStripe
	t.Cleanup(func() { askStripe = real })
	askStripe = func(key, secret string) (*stripepay.Client, error) {
		return stripepay.New(stripepay.Options{Key: key, Secret: secret, URL: s.URL})
	}
	t.Setenv("STRIPE_KEY", stripetest.Key)
	t.Setenv("STRIPE_WEBHOOK_SECRET", stripetest.Secret)
	id := map[string]string{}
	id["start"], _ = s.Sells("Start", 0, map[string]string{"formward": "plan", "first": "yes", "place": "1", "forms": "3", "users": "2", "submissions": "70", "held_days": "9", "emails": "0", "agents": "no"})
	id["small"], _ = s.Sells("Small", 1100, map[string]string{"formward": "plan", "place": "2", "forms": "13", "users": "12", "submissions": "170", "held_days": "19", "emails": "40", "agents": "yes"})
	id["big"], _ = s.Sells("Big", 3300, map[string]string{"formward": "plan", "place": "3", "forms": "31", "users": "21", "submissions": "710", "held_days": "29", "emails": "410", "agents": "yes"})
	id["mail"], _ = s.Sells("Email", 700, map[string]string{"formward": "extra", "place": "1", "emails": "430"})
	return s, id
}

// noSecret fails if a command shows one of the two settings.
func noSecret(t *testing.T, what, said string) {
	t.Helper()
	if strings.Contains(said, stripetest.Key) || strings.Contains(said, stripetest.Secret) {
		t.Errorf("PAY-R15 %s shows a secret", what)
	}
}

// asksOnly fails if Stripe was asked to change something.
func asksOnly(t *testing.T, s *stripetest.Stripe, from int) {
	t.Helper()
	for _, one := range s.Asked()[from:] {
		if one.Method != "GET" {
			t.Errorf("PAY-AC3 a check sends Stripe %s %s", one.Method, one.Path)
		}
	}
}

func TestPlanCheckOfAListThatIsRight(t *testing.T) { // PAY-AC3, PAY-AC1
	h := newHosted(t)
	s, _ := sells(t)
	before, files, asked := h.all(), dirstate.Of(t, h.dir), len(s.Asked())
	said := works(t, "plan", "check")
	last := -1
	for _, name := range []string{"Start", "Small", "Big", "Email"} { // in the order they are sold in
		at := strings.Index(said, name)
		if at <= last {
			t.Errorf("PAY-AC1 it doesn't name %s after those before it:\n%s", name, said)
		}
		last = at
	}
	for _, number := range []string{"13", "170", "19", "40", "430"} {
		if !strings.Contains(said, number) {
			t.Errorf("PAY-AC3 it doesn't show the limit %s:\n%s", number, said)
		}
	}
	noSecret(t, "plan check", said)
	if h.all() != before || dirstate.Of(t, h.dir) != files {
		t.Error("PAY-AC3 a check changed something")
	}
	if len(s.Asked()) == asked {
		t.Error("PAY-AC3 Stripe wasn't asked")
	}
	asksOnly(t, s, asked)
}

// TestPlanCheckNamesEveryMistake as the service does, and changes nothing.
func TestPlanCheckNamesEveryMistake(t *testing.T) { // PAY-AC3, design E13
	h := newHosted(t)
	works(t, "plan", "list")
	s, id := sells(t)
	s.Does("POST", "products/"+id["small"], "metadata[forms]", "1,000", "metadata[agents]", "maybe")
	s.Does("POST", "products/"+id["mail"], "metadata[emails]", "1.5")
	before, files, asked := h.all(), dirstate.Of(t, h.dir), len(s.Asked())
	out, errOut, code := run("plan", "check")
	if code != 1 {
		t.Errorf("PAY-AC3 with mistakes it ends with %d, want 1", code)
	}
	for _, parts := range [][]string{{"Small", "forms", "1,000"}, {"Small", "agents", "maybe"}, {"Email", "emails", "1.5"}} {
		found := false
		for line := range strings.Lines(errOut) {
			found = found || strings.Contains(line, parts[0]) && strings.Contains(line, parts[1]) && strings.Contains(line, parts[2])
		}
		if !found {
			t.Errorf("PAY-AC3 no line names %q:\n%s", parts, out+errOut)
		}
	}
	noSecret(t, "plan check", out+errOut)
	if h.all() != before || dirstate.Of(t, h.dir) != files {
		t.Error("PAY-AC3 a check with mistakes changed something")
	}
	asksOnly(t, s, asked)
}

// TestPlanCheckNamesWhatHasNoTaxCode: Stripe opens no payment page for it. A plan that costs nothing needs none.
func TestPlanCheckNamesWhatHasNoTaxCode(t *testing.T) { // PAY-AC3, design E13, Q7
	newHosted(t)
	s, id := sells(t)
	if had, is := s.Does("GET", "products/"+id["start"])["tax_code"]; had != nil || !is {
		t.Fatalf("the plan that costs nothing has the tax code %v, so this tests nothing of it", had)
	}
	works(t, "plan", "check")
	s.NeverTaxed(id["small"])
	s.NeverTaxed(id["mail"])
	asked := len(s.Asked())
	out, errOut, code := run("plan", "check")
	if code != 1 {
		t.Errorf("Q7 with two that have no tax code it ends with %d, want 1", code)
	}
	for name, want := range map[string]int{"Small": 1, "Email": 1, "Start": 0, "Big": 0} {
		got := 0
		for line := range strings.Lines(errOut) {
			if strings.Contains(line, name) && strings.Contains(line, "tax code") {
				got++
			}
		}
		if got != want {
			t.Errorf("Q7 %d lines name %s and its tax code, want %d:\n%s", got, name, want, out+errOut)
		}
	}
	noSecret(t, "plan check", out+errOut)
	asksOnly(t, s, asked)
	for _, short := range []string{"small", "mail"} {
		s.Does("POST", "products/"+id[short], "tax_code", stripetest.Taxed)
	}
	works(t, "plan", "check")
}

// TestPlanCheckWithoutAnAnswer: that Stripe doesn't answer is said as that, and as no mistake of
// whoever set it up.
func TestPlanCheckWithoutAnAnswer(t *testing.T) { // PAY-AC3, PAY-R16
	newHosted(t)
	s, _ := sells(t)
	for what, how := range map[string]stripetest.Trouble{"away": stripetest.Away, "failing": stripetest.Fails, "answering half": stripetest.Garbled} {
		mended := s.Breaks("* *", how)
		out, errOut, code := run("plan", "check")
		mended()
		if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, "Stripe") || strings.Contains(errOut, "first") {
			t.Errorf("PAY-AC3 with Stripe %s it ends with %d, %q and %q", what, code, out, errOut)
		}
		noSecret(t, "plan check", out+errOut)
	}
	wrong := stripetest.Key + "zz"
	t.Setenv("STRIPE_KEY", wrong)
	out, errOut, code := run("plan", "check")
	if code != 1 || !strings.Contains(errOut, "Stripe") {
		t.Errorf("PAY-AC3 with a wrong key it ends with %d and %q", code, errOut)
	}
	if strings.Contains(out+errOut, wrong) {
		t.Error("PAY-R15 with a wrong key it shows the key")
	}
}

func TestPlanCheckWhereStripeIsNotSetUp(t *testing.T) { // PAY-AC5, PAY-R4
	newHosted(t)
	t.Setenv("STRIPE_KEY", "")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "")
	out, errOut, code := run("plan", "check")
	if code != 1 || out != "" || !strings.Contains(errOut, "STRIPE_KEY") || strings.Contains(errOut, "Unknown command") {
		t.Errorf("PAY-AC5 without Stripe it ends with %d, %q and %q; want 1 and the setting that is missing", code, out, errOut)
	}
	s, _ := sells(t)
	t.Setenv("STRIPE_WEBHOOK_SECRET", "")
	out, errOut, code = run("plan", "check")
	if code != 1 || !strings.Contains(errOut, "STRIPE_WEBHOOK_SECRET") {
		t.Errorf("PAY-R15 with one of the two settings it ends with %d and %q", code, errOut)
	}
	noSecret(t, "plan check", out+errOut)
	if n := len(s.Asked()); n != 0 {
		t.Errorf("PAY-R15 with one of the two settings Stripe is asked %d times", n)
	}
}

// TestAPlanIsNotChangedByCommandWhereItIsSold: it says where it is changed. What is agreed with
// one organization stays a command.
func TestAPlanIsNotChangedByCommandWhereItIsSold(t *testing.T) { // PAY-AC5, PAY-R4, design §3
	h := newHosted(t)
	works(t, smallPlan...)
	works(t, bigPlan...)
	org := h.organization("Boxworks", "ada@x.example")
	s, _ := sells(t)
	before := h.all()
	for _, args := range [][]string{smallPlan, {"plan", "set", "small", "forms=9"}, {"plan", "set", "small"}, {"plan", "set"}, {"plan", "set", "big", "first=yes"}, {"org", "plan", org, "big"}, {"org", "plan"}} {
		out, errOut, code := run(args...)
		if code != 1 || out != "" || !strings.Contains(errOut, "Stripe") || strings.Contains(errOut, "Usage") {
			t.Errorf("PAY-AC5 %q ends with %d, %q and %q; want 1 and that plans are changed in Stripe", args, code, out, errOut)
		}
		noSecret(t, args[0], errOut)
		if after := h.all(); after != before {
			t.Fatalf("PAY-AC5 %q was refused and changed something.\nbefore:\n%s\nafter:\n%s", args, before, after)
		}
	}
	works(t, "org", "exception", org, "forms=9", "until=2999-03-31", "why=their campaign")
	if got := h.forms(org); got != 9 {
		t.Errorf("PAY-AC5 with an exception it has %d forms, want 9", got)
	}
	works(t, "org", "list")
	works(t, "plan", "list")
	if n := len(s.Asked()); n != 0 {
		t.Errorf("PAY-R1 commands that need nothing of Stripe asked it %d times", n)
	}

	// Without the two settings it is as ever.
	t.Setenv("STRIPE_KEY", "")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "")
	works(t, "plan", "set", "small", "forms=8")
}

// TestTheNameOfAPlanFromStripeStaysInItsLine, whatever was typed there: a terminal obeys what it
// is sent.
func TestTheNameOfAPlanFromStripeStaysInItsLine(t *testing.T) { // PAY-AC1
	h := newHosted(t)
	s, id := sells(t)
	const odd = "Small\x1b[2J\r\u202e <b>& 日本"
	s.Does("POST", "products/"+id["small"], "name", odd)
	offer := func(id string, cents int64, place int) pay.Offer {
		return pay.Offer{Product: id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
	}
	said := map[string]string{"plan check": works(t, "plan", "check")}
	s.Does("POST", "products/"+id["small"], "metadata[forms]", "\x1b[2Jabc")
	_, errOut, _ := run("plan", "check")
	said["plan check with a mistake"] = errOut
	h.must(h.TakeCatalogue(pay.Catalogue{Plans: []pay.Plan{
		{Offer: offer("prod_a", 0, 1), Name: "Start", First: true, Forms: 3},
		{Offer: offer("prod_b", 1100, 2), Name: odd, Forms: 13},
	}}))
	said["plan list"] = works(t, "plan", "list")
	for what, text := range said {
		if !strings.Contains(text, "Small") || !strings.Contains(text, "<b>& 日本") {
			t.Errorf("PAY-AC1 %s doesn't show the name as it was typed:\n%q", what, text)
		}
		for _, r := range text {
			if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
				t.Errorf("PAY-AC1 %s has the sign %U in it:\n%q", what, r, text)
				break
			}
		}
	}
}

// TestPlanCheckNeedsNoDatabase: somebody sets Stripe up before the service has ever run, and
// a folder that isn't there isn't made.
func TestPlanCheckNeedsNoDatabase(t *testing.T) { // PAY-AC3
	folder := t.TempDir()
	t.Setenv("HOSTED_DIR", filepath.Join(folder, "new"))
	t.Setenv("DB_PATH", "")
	t.Setenv("SECRET_KEY", "")
	sells(t)
	before := dirstate.Of(t, folder)
	if said := works(t, "plan", "check"); !strings.Contains(said, "Small") {
		t.Errorf("PAY-AC3 before the first start it says %q", said)
	}
	if after := dirstate.Of(t, folder); after != before {
		t.Errorf("PAY-AC3 a check before the first start has made something:\n%s", after)
	}
}

// TestPlanCheckNamesAProductOfAnotherKind: the service sells it as a plan or an extra already, and at Stripe it is
// the other by now. Mended, all is right. With no service there it is what Stripe says.
func TestPlanCheckNamesAProductOfAnotherKind(t *testing.T) { // PAY-AC3, PAY-R1, design E13, phase 3 M6
	plan := []string{"formward", "plan", "place", "4", "forms", "14", "users", "13", "submissions", "180", "held_days", "20", "emails", "430", "agents", "yes"}
	extra := []string{"formward", "extra", "place", "2", "forms", "", "users", "", "submissions", "", "held_days", "", "emails", "40", "agents", ""}
	for _, one := range []struct {
		short, name string
		becomes     []string
	}{{"mail", "Email", plan}, {"small", "Small", extra}} {
		t.Run(one.name, func(t *testing.T) {
			h := newHosted(t)
			s, id := sells(t)
			client, err := askStripe(stripetest.Key, stripetest.Secret)
			h.must(err)
			products, err := client.Catalogue(t.Context())
			h.must(err)
			list, mistakes := pay.ReadCatalogue(products)
			if len(mistakes) > 0 {
				t.Fatalf("the list is wrong at first: %v", mistakes)
			}
			h.must(h.TakeCatalogue(list))
			var form []string
			for n := 0; n < len(one.becomes); n += 2 {
				form = append(form, "metadata["+one.becomes[n]+"]", one.becomes[n+1])
			}
			s.Does("POST", "products/"+id[one.short], form...)
			before, asked := h.all(), len(s.Asked())
			out, errOut, code := run("plan", "check")
			if code != 1 || !strings.Contains(errOut, one.name) || !strings.Contains(errOut, "formward") {
				t.Errorf("PAY-AC3 of another kind it ends with %d, want 1 and a line that names %s and its setting formward:\n%s", code, one.name, out+errOut)
			}
			if h.all() != before {
				t.Error("PAY-AC3 a check changed something")
			}
			asksOnly(t, s, asked)
			t.Setenv("HOSTED_DIR", filepath.Join(t.TempDir(), "new"))
			works(t, "plan", "check")
		})
	}
}

// TestPlanCheckOnAFolderFromBeforePlansWereSold: nothing was sold there, so it says what it says without a
// database, and leaves the folder as it was for the start that makes it new.
func TestPlanCheckOnAFolderFromBeforePlansWereSold(t *testing.T) { // PAY-AC3, phase 3 N3
	phase2, err := os.ReadFile(filepath.Join("..", "service", "testdata", "phase-2.sql")) // what phase 2 left
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	db, err := support.Open(filepath.Join(folder, "service.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, one := range []string{"PRAGMA foreign_keys = OFF", string(phase2)} {
		if _, err := db.Exec(one); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_PATH", "")
	t.Setenv("SECRET_KEY", "")
	s, id := sells(t)
	t.Setenv("HOSTED_DIR", filepath.Join(t.TempDir(), "new"))
	want := works(t, "plan", "check")
	t.Setenv("HOSTED_DIR", folder)
	before, asked := dirstate.Of(t, folder), len(s.Asked())
	if out, errOut, code := run("plan", "check"); code != 0 || out != want {
		t.Errorf("PAY-AC3 on a folder from before it ends with %d and says %q, %q, want %q", code, out, errOut, want)
	}
	asksOnly(t, s, asked)
	s.Does("POST", "products/"+id["small"], "metadata[forms]", "1,000")
	if out, errOut, code := run("plan", "check"); code != 1 || !strings.Contains(errOut, "Error in Stripe: ") || !strings.Contains(errOut, "1,000") {
		t.Errorf("PAY-AC3 with a mistake it ends with %d and says %q, %q, want 1 and the mistake", code, out, errOut)
	}
	if after := dirstate.Of(t, folder); after != before {
		t.Errorf("PAY-AC3 a check has changed the folder:\n%s\nwas\n%s", after, before)
	}
}
