package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// The commands for plans and organizations are there on the hosted service alone, which is
// where HOSTED_DIR is set. What a plan has is said as setting=value: a number is named by
// what it counts. The numbers here are made up.
//
// None of these is parallel: a command reads its settings from the environment.

// hosted is a running service, whose database the commands write to beside it.
type hosted struct {
	*service.Main
	t   *testing.T
	dir string
}

func newHosted(t *testing.T) *hosted {
	t.Helper()
	return hostedIn(t, t.TempDir())
}

// hostedIn is a running service on a folder that may have one already.
func hostedIn(t *testing.T, dir string) *hosted {
	t.Helper()
	h := &hosted{t: t, dir: dir}
	t.Setenv("HOSTED_DIR", h.dir)
	t.Setenv("DB_PATH", "")
	t.Setenv("SECRET_KEY", "") // no command needs it
	m, err := service.Open(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	h.Main = m
	return h
}

func (h *hosted) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

// organization is one that somebody made on the first plan.
func (h *hosted) organization(name, email string) string {
	h.t.Helper()
	u, err := h.CreateAccount(email, passphrase, "2027-01")
	h.must(err)
	o, err := h.CreateOrganization(name, u.ID)
	h.must(err)
	return o.ID
}

func (h *hosted) forms(organization string) int {
	h.t.Helper()
	p, err := h.InForce(organization)
	h.must(err)
	return p.Forms
}

// all is what the commands could have changed.
func (h *hosted) all() string {
	h.t.Helper()
	plans, err := h.Plans()
	h.must(err)
	organizations, err := h.Organizations()
	h.must(err)
	exceptions, err := h.Exceptions()
	h.must(err)
	out := fmt.Sprintf("%+v\n%+v\n", plans, organizations)
	for _, e := range exceptions {
		out += fmt.Sprintln(e.Organization, e.Why, e.LastDay.UTC(), e.Forms != nil, e.Users != nil)
	}
	return out
}

var (
	smallPlan = []string{"plan", "set", "small", "name=Small", "forms=3", "users=2", "messages=70", "held-days=9", "emails=40", "agents=yes", "twenty=yes", "freebie=no", "own-name=yes"}
	bigPlan   = []string{"plan", "set", "big", "name=Big & more", "forms=31", "users=21", "messages=71", "held-days=11", "emails=41", "agents=no", "twenty=no", "freebie=yes", "own-name=no"}
)

// row is the line of a list that begins with a word, in fields.
func row(t *testing.T, list, begins string) []string {
	t.Helper()
	var found [][]string
	for line := range strings.Lines(list) {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == begins {
			found = append(found, fields)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d lines begin with %q, want one:\n%s", len(found), begins, list)
	}
	return found[0]
}

func TestTheCommandsForPlansOnARunningService(t *testing.T) { // ORG-AC16
	h := newHosted(t)
	if list := works(t, "plan", "list"); !strings.Contains(list, "no plan") {
		t.Errorf("ORG-AC16 of a new service it lists:\n%s", list)
	}
	works(t, smallPlan...)
	works(t, bigPlan...)
	id := h.organization("Boxworks", "ada@x.example")
	if got := h.forms(id); got != 3 {
		t.Fatalf("ORG-AC16 the first plan made opens the service: it has %d forms, want 3", got)
	}

	works(t, "plan", "set", "small", "forms=5")
	if got := h.forms(id); got != 5 {
		t.Errorf("ORG-AC16 the running service still has %d forms, want 5", got)
	}
	works(t, "plan", "set", "small", "agents=no", "users=0")

	list := works(t, "plan", "list")
	// id, forms, users, messages, held days, emails, agents, twenty, freebie, own name, first, organizations, name
	for _, want := range []string{"small 5 0 70 9 40 no yes no yes yes 1 Small", "big 31 21 71 11 41 no no yes no no 0 Big & more"} {
		if got := strings.Join(row(t, list, strings.Fields(want)[0]), " "); got != want {
			t.Errorf("ORG-AC16 the list has %q, want %q", got, want)
		}
	}

	works(t, "plan", "set", "big", "first=yes")
	other := h.organization("Other", "omar@x.example")
	if h.forms(id) != 5 || h.forms(other) != 31 {
		t.Errorf("ORG-D10 with another first plan the old one has %d forms and a new one %d, want 5 and 31", h.forms(id), h.forms(other))
	}

	works(t, "org", "plan", id, "big")
	if h.forms(id) != 31 {
		t.Errorf("ORG-AC16 on the other plan it has %d forms, want 31", h.forms(id))
	}
}

// TestAPlanThatIsMadeSmallerSaysHowManyAreOverIt, and nothing of theirs is deleted (E10).
func TestAPlanThatIsMadeSmallerSaysHowManyAreOverIt(t *testing.T) { // ORG-AC16
	h := newHosted(t)
	works(t, smallPlan...)
	for i, email := range []string{"ada@x.example", "omar@x.example", "mia@x.example"} {
		id := h.organization("Boxworks", email)
		for n := range i + 1 { // one, two and three forms
			h.must(h.AddAddress(id, service.AForm, fmt.Sprint(id, "-", n)))
		}
	}
	for _, step := range []struct{ set, says string }{
		{"forms=3", ""},
		{"forms=2", "1 organization is over it now"},
		{"forms=1", "2 organizations are over it now"},
		{"messages=0", "2 organizations are over it now"},
		{"users=0", "3 organizations are over it now"},
	} {
		said := works(t, "plan", "set", "small", step.set)
		if step.says == "" && regexp.MustCompile(`[1-9]\d* organizations? (is|are) over`).MatchString(said) || !strings.Contains(said, step.says) {
			t.Errorf("E10 after %s it says %q, want %q", step.set, said, step.says)
		}
	}
	all, err := h.Organizations()
	h.must(err)
	for i, o := range all {
		if u, err := h.Usage(o.ID); err != nil || o.Plan != "small" || u.Forms < 1 || u.Users != 1 {
			t.Errorf("E10 the organization %d is now %+v with %+v, %v", i, o, u, err)
		}
	}
}

func TestAnExceptionByCommand(t *testing.T) { // ORG-AC17
	h := newHosted(t)
	works(t, smallPlan...)
	works(t, bigPlan...)
	id, other := h.organization("Boxworks", "ada@x.example"), h.organization("Greenfield", "omar@x.example")

	works(t, "org", "exception", id, "forms=9", "emails=0", "agents=no", "freebie=yes", "own-name=no", "until=2999-03-31", "why=their campaign, by phone")
	if h.forms(id) != 9 || h.forms(other) != 3 {
		t.Errorf("ORG-AC17 they have %d and %d forms, want 9 and 3", h.forms(id), h.forms(other))
	}
	all, err := h.Exceptions()
	h.must(err)
	if len(all) != 1 || all[0].Why != "their campaign, by phone" || all[0].LastDay.UTC().Format(time.DateOnly) != "2999-03-31" || all[0].Users != nil {
		t.Errorf("ORG-AC17 kept are %+v", all)
	}
	list := works(t, "org", "list")
	mine := strings.Join(row(t, list, id), " ")
	for _, want := range []string{"Boxworks", "small", "forms=9", "emails=0", "agents=no", "freebie=yes", "own-name=no", "2999-03-31", "their campaign, by phone"} {
		if !strings.Contains(mine, want) {
			t.Errorf("ORG-AC17 the list has no %q for it: %q", want, mine)
		}
	}
	if theirs := strings.Join(row(t, list, other), " "); !strings.Contains(theirs, "Greenfield") || strings.Contains(theirs, "campaign") || strings.Contains(theirs, "=") {
		t.Errorf("ORG-AC17 the list says of the other %q", theirs)
	}

	// Another one is in its place, whole.
	works(t, "org", "exception", id, "users=8", "emails=9", "until=2999-04-30", "why=more people")
	if p, err := h.InForce(id); err != nil || p.Forms != 3 || p.Users != 8 || p.Emails != 9 || !p.Agents || p.Freebie || !p.OwnName {
		t.Errorf("ORG-AC17 with another exception it has %+v, %v", p, err)
	}
	works(t, "org", "exception", id, "none")
	if p, err := h.InForce(id); err != nil || p.Users != 2 || p.Emails != 40 {
		t.Errorf("ORG-AC17 without one it has %+v, %v", p, err)
	}
}

// TestTheCommandOfAnExceptionHasItsNewName: the one from before changes nothing, whatever it is
// given, and names the one there is. An extra is something else now, which is paid.
func TestTheCommandOfAnExceptionHasItsNewName(t *testing.T) { // PAY-AC17, design §3
	h := newHosted(t)
	works(t, smallPlan...)
	id := h.organization("Boxworks", "ada@x.example")
	works(t, "org", "exception", id, "users=8", "until=2999-04-30", "why=more people")
	before := h.all()
	for _, args := range [][]string{{"org", "extra"}, {"org", "extra", id}, {"org", "extra", id, "none"}, {"org", "extra", id, "forms=9", "until=2999-01-01", "why=x"}, {"org", "extra", "nobody", "none"}} {
		out, errOut, code := run(args...)
		if code != 1 || out != "" || !strings.Contains(errOut, "formward org exception") {
			t.Errorf("PAY-AC17 %q ended with %d, %q and %q; want 1, nothing and the name of the new command", args, code, out, errOut)
		}
		if after := h.all(); after != before {
			t.Fatalf("PAY-AC17 %q changed something.\nbefore:\n%s\nafter:\n%s", args, before, after)
		}
	}
	for _, args := range [][]string{{"org"}, {"--help"}, {"org", "list"}} {
		if out, errOut, _ := run(args...); regexp.MustCompile(`(?i)\bextras?\b`).MatchString(out + errOut) {
			t.Errorf("PAY-AC17 %q speaks of an extra still: %s%s", args, out, errOut)
		}
	}
}

// TestACommandForPlansThatCannotWork changes nothing, says which word is wrong, and fails.
func TestACommandForPlansThatCannotWork(t *testing.T) { // ORG-AC16
	h := newHosted(t)
	works(t, smallPlan...)
	works(t, bigPlan...)
	id := h.organization("Boxworks", "ada@x.example")
	works(t, "org", "plan", id, "big")
	all, err := h.Organizations()
	h.must(err)
	_, err = h.CreateOrganization("Second", all[0].MadeBy)
	h.must(err)
	works(t, "org", "exception", id, "users=8", "until=2999-04-30", "why=more people")
	before := h.all()

	exception := "org|exception|" + id + "|"
	without := func(setting string) string {
		return strings.Join(slices.DeleteFunc(slices.Clone(append([]string{"plan", "set", "new"}, smallPlan[3:]...)), func(s string) bool { return strings.HasPrefix(s, setting+"=") }), "|")
	}
	for args, says := range map[string][]string{ // words parted by |, and what its error has in it
		"plan":                      {"Usage: formward plan <list|set|check>"},
		"plan|lst":                  {"Unknown command: plan lst"},
		"plan|set":                  {"Usage: formward plan set"},
		"plan|set|small":            {"Usage: formward plan set"},
		"plan|set|small|forms=-1":   {"forms", "-1"},
		"plan|set|small|forms=many": {"forms", "many"},
		"plan|set|small|forms=":     {"forms"},
		"plan|set|small|forms=1.5":  {"forms", "1.5"},
		"plan|set|small|forms= 7":   {"forms", " 7"},
		"plan|set|small|forms=99999999999999999999":         {"forms", "99999999999999999999"},
		"plan|set|small|held-days=3651":                     {"held", "3650"},
		"plan|set|small|agents=maybe":                       {"agents", "maybe"},
		"plan|set|small|agents=":                            {"agents"},
		"plan|set|small|froms=7":                            {"froms"},
		"plan|set|small|7":                                  {`"7"`},
		"plan|set|small|forms=7|forms=8":                    {"forms", "twice"},
		"plan|set|small|forms=7|users=-1":                   {"users", "-1"},
		"plan|set|small|name=":                              {"name"},
		"plan|set|small|first=no":                           {"first"},
		"plan|set|smal|forms=7":                             {"smal"},
		"plan|set|../x|" + strings.Join(smallPlan[3:], "|"): {"../x"},
		without("name"):                                     {"new", "name"},
		without("forms"):                                    {"new", "forms"},
		without("users"):                                    {"new", "users"},
		without("messages"):                                 {"new", "messages"},
		without("held-days"):                                {"new", "held-days"},
		without("emails"):                                   {"new", "emails"},
		"plan|set|small|emails=-1":                          {"emails", "-1"},
		"plan|set|small|emails=yes":                         {"emails", "yes"},
		"plan|set|small|notices=yes":                        {"notices"}, // which a plan had before
		"plan|set|small|waitlist-mail=no":                   {"waitlist-mail"},
		without("agents"):                                   {"new", "agents"},
		without("twenty"):                                   {"new", "twenty"},
		without("freebie"):                                  {"new", "freebie"},
		without("own-name"):                                 {"new", "own-name"},
		"plan|set|small|twenty=Yes":                         {"twenty", "Yes"},
		"plan|set|small|freebie=1":                          {"freebie", "1"},
		"plan|set|small|own-name=":                          {"own-name"},
		"plan|set|small|own_name=yes":                       {"own_name"}, // as Stripe calls it
		"plan|set|small|twenty=yes|twenty=no":               {"twenty", "twice"},

		"org":                       {"Usage: formward org <list|plan|exception|restore|suspend|open>"},
		"org|lst":                   {"Unknown command: org lst"},
		"org|plan":                  {"Usage: formward org plan <organization> <plan>"},
		"org|plan|" + id:            {"Usage: formward org plan <organization> <plan>"},
		"org|plan|" + id + "|bigg":  {`no plan "bigg"`},
		"org|plan|Boxworks|big":     {`no organization "Boxworks"`},
		"org|plan|" + id + "|small": {"first plan"}, // whoever made it has another one there
		"org|exception":             {"Usage: formward org exception"},
		"org|exception|" + id:       {"Usage: formward org exception"},
		exception + "emails=-1|until=2999-01-01|why=x":          {"emails", "-1"},
		exception + "notices=no|until=2999-01-01|why=x":         {"notices"},
		"org|exception|Boxworks|forms=9|until=2999-01-01|why=x": {`no organization "Boxworks"`},
		exception + "own-name=true|until=2999-01-01|why=x":      {"own-name", "true"},
		exception + "forms=9|why=x":                             {"until"},
		exception + "forms=9|until=2999-01-01":                  {"why"},
		exception + "forms=9|until=2999-01-01|why= ":            {"why"},
		exception + "until=2999-01-01|why=x":                    {"setting"},
		exception + "forms=-9|until=2999-01-01|why=x":           {"forms", "-9"},
		exception + "forms=9|until=2999-02-30|why=x":            {"until", "2999-02-30"},
		exception + "forms=9|until=tomorrow|why=x":              {"until", "tomorrow"},
		exception + "forms=9|until=2020-01-01|why=x":            {"until", "2020-01-01"}, // it would never hold
		exception + "forms=9|until=2999-01-01|why=x|name=y":     {"name"},
		exception + "forms=9|until=2999-01-01|why=x|first=yes":  {"first"},
	} {
		out, errOut, code := run(strings.Split(args, "|")...)
		if code != 1 || out != "" {
			t.Errorf("ORG-AC16 %q ended with %d and the result %q, want 1 and none", args, code, out)
		}
		for _, want := range says {
			if !strings.Contains(errOut, want) {
				t.Errorf("ORG-AC16 of %q it says %q, want %q in it", args, errOut, want)
			}
		}
		if strings.Contains(errOut, "sql:") || strings.Contains(errOut, "SQLITE") || strings.Contains(errOut, "constraint") {
			t.Errorf("ORG-AC16 of %q it says how the program is built: %q", args, errOut)
		}
		if after := h.all(); after != before {
			t.Fatalf("ORG-AC16 %q changed something.\nbefore:\n%s\nafter:\n%s", args, before, after)
		}
	}
}

// TestANewPlanSaysEverySettingThatIsLeftOut in one go, as it is typed, and not those that
// were said.
func TestANewPlanSaysEverySettingThatIsLeftOut(t *testing.T) { // ORG-AC16, L2
	newHosted(t)
	every := map[string]string{"name": "New", "forms": "3", "users": "2", "messages": "7", "held-days": "9", "emails": "40", "agents": "yes", "twenty": "yes", "freebie": "no", "own-name": "yes"}
	for _, given := range [][]string{{"name"}, {"forms"}, {"agents", "held-days"}, {"twenty", "own-name"}, {"name", "forms", "users", "messages"}, {"messages", "emails"},
		{"name", "users", "messages", "held-days", "agents", "freebie", "twenty"}, {"first"}, {"first", "name"}} {
		args := []string{"plan", "set", "pro"}
		for _, name := range given {
			value := every[name]
			if name == "first" {
				value = "yes"
			}
			args = append(args, name+"="+value)
		}
		out, errOut, code := run(args...)
		if code != 1 || out != "" || strings.Count(errOut, "\n") != 1 {
			t.Errorf("L2 %q ended with %d, %q and %q; want 1, nothing and one line", args, code, out, errOut)
		}
		words := strings.FieldsFunc(errOut, func(r rune) bool { return !unicode.IsLetter(r) && r != '-' })
		for name := range every {
			if says, left := slices.Contains(words, name), !slices.Contains(given, name); says != left {
				t.Errorf("L2 of %q it says %q: %s is named %v, and left out %v", args, errOut, name, says, left)
			}
		}
	}
	if list := works(t, "plan", "list"); !strings.Contains(list, "no plan") {
		t.Errorf("L2 a plan was made:\n%s", list)
	}
}

// TestAStrangersWordsStayOnTheirLine: the name of an organization is typed by anybody, and a
// terminal does what some signs say.
func TestAStrangersWordsStayOnTheirLine(t *testing.T) { // ORG-AC16
	h := newHosted(t)
	works(t, smallPlan...)
	// A name with a line break can't be made any more, so it is written past the check.
	forged := h.organization("Box", "ada@x.example")
	_, err := h.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", "Box\r\nforged  big\x1b[2J\x07\u202eevil\u2028x", forged)
	h.must(err)
	plain := h.organization("Ünïted Bäkers 日本", "omar@x.example")
	list := works(t, "org", "list")
	if got := strings.Count(list, "\n"); got != 3 || !strings.HasSuffix(list, "\n") {
		t.Errorf("ORG-AC16 two organizations and a head stand on %d lines:\n%q", got, list)
	}
	for _, r := range strings.ReplaceAll(list, "\n", "") {
		if !unicode.IsPrint(r) {
			t.Errorf("ORG-AC16 the list has the sign %U in it:\n%q", r, list)
		}
	}
	row(t, list, forged)
	if got := strings.Join(row(t, list, plain), " "); !strings.Contains(got, "Ünïted Bäkers 日本") {
		t.Errorf("ORG-AC16 a name in other letters is shown as %q", got)
	}
}

// TestTheCommandsForPlansAreOfTheHostedServiceAlone: elsewhere they are unknown words as ever,
// the help names neither, and no database is made (ORG-R18).
func TestTheCommandsForPlansAreOfTheHostedServiceAlone(t *testing.T) { // ORG-AC29
	in := newInstall(t)
	words := []string{"plan", "plan|list", "plan|check", strings.Join(smallPlan, "|"), "org", "org|list", "org|restore|a|b", "org|plan|a|b", "org|exception|a|none", "org|suspend|a|why=b", "org|open|a"}
	for _, set := range []string{"not set", "empty"} {
		t.Setenv("HOSTED_DIR", "")
		if set == "not set" {
			os.Unsetenv("HOSTED_DIR")
		}
		before := dirstate.Of(t, filepath.Dir(in.path))
		for _, args := range words {
			words := strings.Split(args, "|")
			out, errOut, code := run(words...)
			if want := fmt.Sprintf("Formward: unknown command %q\n%s", words[0], help); code != 1 || out != "" || errOut != want {
				t.Errorf("ORG-AC29 with HOSTED_DIR %s %q ended with %d, %q and said:\n%s\nwant:\n%s", set, args, code, out, errOut, want)
			}
		}
		if after := dirstate.Of(t, filepath.Dir(in.path)); after != before {
			t.Errorf("ORG-AC29 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
		}
	}

	newHosted(t)
	_, errOut, code := run("plann")
	if code != 1 || !strings.HasPrefix(errOut, "Formward: unknown command \"plann\"\n") {
		t.Errorf("ORG-AC16 on the hosted service a wrong word ends with %d and %q", code, errOut)
	}
	for _, line := range []string{"  formward plan <cmd> [args]    list, set, check\n", "  formward org <cmd> [args]     list, plan, exception, restore, suspend, open\n",
		"  formward backup <cmd>         create\n"} {
		if !strings.Contains(errOut, line) {
			t.Errorf("ORG-AC16 on the hosted service the help has no %q:\n%s", line, errOut)
		}
	}
}

// TestACommandForPlansWithoutItsDatabase is a refusal, and makes none where it was lost.
func TestACommandForPlansWithoutItsDatabase(t *testing.T) { // ORG-AC29, E15
	folder := t.TempDir()
	lost := filepath.Join(folder, "lost")
	if err := errors.Join(os.MkdirAll(filepath.Join(lost, "orgs"), 0o755), os.WriteFile(filepath.Join(lost, "orgs", "a1.db"), []byte("x"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for what, dir := range map[string]string{"a folder that isn't there": filepath.Join(folder, "typo"), "organizations without the main database": lost} {
		t.Setenv("HOSTED_DIR", dir)
		before := dirstate.Of(t, folder)
		for _, args := range [][]string{{"plan", "list"}, smallPlan, {"org", "list"}, {"org", "plan", "a", "b"}, {"org", "exception", "a", "none"}, {"org", "suspend", "a", "why=b"}, {"org", "open", "a"}} {
			out, errOut, code := run(args...)
			if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, dir) {
				t.Errorf("E15 with %s %q ended with %d, %q, %q; want 1 and the folder named", what, args, code, out, errOut)
			}
		}
		if after := dirstate.Of(t, folder); after != before {
			t.Errorf("E15 with %s the folder changed.\nbefore:\n%s\nafter:\n%s", what, before, after)
		}
	}
}

// TestTheCommandsOfAnInstallOnTheHostedService refuse in one sentence: people and tokens are
// not in an install's file there, and opening that would make one, with a first admin whose
// password everybody knows. What "backup" does there is in backup_service_test.go.
func TestTheCommandsOfAnInstallOnTheHostedService(t *testing.T) { // ORG-AC29, ORG-AC15
	in := newInstall(t)
	real := resolve
	t.Cleanup(func() { resolve = real })
	resolve = func() (config.DataFile, error) {
		t.Error("ORG-AC29 it looks for an install's data file")
		return real()
	}
	h := newHosted(t)
	h.must(h.Close()) // the service is stopped, so its files change only by a command
	for what, path := range map[string]string{"an install is there": in.path, "none is there": filepath.Join(filepath.Dir(in.path), "new.db"), "no path is set": ""} {
		t.Setenv("DB_PATH", path)
		before := dirstate.Of(t, filepath.Dir(in.path)) + dirstate.Of(t, h.dir)
		for _, args := range [][]string{
			{"user"}, {"user", "list"}, {"user", "add", "eve", passphrase}, {"user", "set-password", "ada", passphrase}, {"user", "delete", "ada"}, {"user", "lst"},
			{"token"}, {"token", "list", "ada"}, {"token", "create", "ada", "laptop", "read"}, {"token", "revoke", "ada", "1"},
		} {
			out, errOut, code := run(args...)
			if code != 1 || out != "" {
				t.Errorf("ORG-AC29 %s: %q ended with %d and %q, want 1 and nothing", what, args, code, out)
			}
			if !strings.HasPrefix(errOut, "Error: ") || !strings.HasSuffix(errOut, ".\n") || strings.Count(errOut, "\n") != 1 ||
				!strings.Contains(errOut, "formward "+args[0]) || !strings.Contains(errOut, "hosted service") {
				t.Errorf("ORG-AC29 %s: %q says %q, want one sentence with the command and the hosted service in it", what, args, errOut)
			}
			// A token is of one organization, and made by whoever it is of.
			if args[0] == "token" && (!strings.Contains(errOut, "API tokens") || !strings.Contains(errOut, "organization")) {
				t.Errorf("ORG-AC15 %q says %q, want that a token is made on the page API tokens of an organization", args, errOut)
			}
		}
		if after := dirstate.Of(t, filepath.Dir(in.path)) + dirstate.Of(t, h.dir); after != before {
			t.Errorf("ORG-AC29 %s: the folders changed.\nbefore:\n%s\nafter:\n%s", what, before, after)
		}
	}
}

// TestTheListSaysWhichExceptionHolds: one holds through its last day in UTC, wherever the
// computer stands, and what the list says of it changes at the moment at which the plan does.
func TestTheListSaysWhichExceptionHolds(t *testing.T) { // ORG-AC17, ORG-D6
	h := newHosted(t)
	works(t, smallPlan...)
	id, other := h.organization("Boxworks", "ada@x.example"), h.organization("Greenfield", "omar@x.example")
	nine := 9
	for organization, day := range map[string]string{id: "2027-03-31", other: "2999-03-31"} {
		last, err := time.Parse(time.DateOnly, day)
		h.must(err)
		h.must(h.SetException(service.Exception{Organization: organization, Exception: plan.Exception{Change: plan.Change{Forms: &nine}, LastDay: last}, Why: "their campaign"}))
	}
	real := now
	t.Cleanup(func() { now = real })
	over := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	for _, one := range []struct {
		at    time.Time
		holds bool
	}{
		{over.AddDate(0, -1, 0), true}, {over.Add(-24 * time.Hour), true}, {over.Add(-time.Nanosecond), true},
		{over, false}, {over.Add(time.Nanosecond), false}, {over.AddDate(1, 0, 0), false},
	} {
		for _, zone := range []*time.Location{time.UTC, time.FixedZone("east", 14*3600), time.FixedZone("west", -11*3600)} {
			at := one.at.In(zone)
			now = func() time.Time { return at }
			h.Now = now
			if holds := h.forms(id) == 9; holds != one.holds {
				t.Fatalf("at %s the exception holds: %v, so this tests something else", at, holds)
			}
			says, not := "until 2027-03-31", "ended"
			if !one.holds {
				says, not = "ended 2027-03-31", "until"
			}
			list := works(t, "org", "list")
			mine := strings.Join(row(t, list, id), " ")
			if !strings.Contains(mine, "forms=9 "+says+", because") || strings.Contains(mine, not) {
				t.Errorf("ORG-AC17 at %s the list says %q, want %q and not %q", at, mine, says, not)
			}
			if theirs := strings.Join(row(t, list, other), " "); !strings.Contains(theirs, "forms=9 until 2999-03-31, because") {
				t.Errorf("ORG-AC17 at %s the list says of one that holds %q", at, theirs)
			}
		}
	}
}

// TestAnExceptionThatReplacesAnotherSaysWhatNoLongerHolds: by command it is replaced as ever, and what goes with that
// isn't unseen.
func TestAnExceptionThatReplacesAnotherSaysWhatNoLongerHolds(t *testing.T) { // LCH-R11, ORG-AC17
	h := newHosted(t)
	works(t, smallPlan...)
	id := h.organization("Boxworks", "ada@x.example")
	sets := func(settings ...string) string {
		return works(t, append(append([]string{"org", "exception", id}, settings...), "why=made up")...)
	}
	if out := sets("forms=9", "agents=no", "own-name=yes", "until=2999-03-31"); strings.Contains(out, "No longer") {
		t.Errorf("the first one says %q", out)
	}
	if out, want := sets("forms=3", "users=8", "until=2999-04-30"), "No longer holding, though they held until 2999-03-31: agents=no own-name=yes\n"; !strings.Contains(out, want) {
		t.Errorf("another says %q, want %q", out, want)
	}
	if _, err := h.DB().Exec("UPDATE exceptions SET last_day = 'soon'"); err != nil {
		t.Fatal(err)
	}
	if out := sets("forms=3", "until=2999-04-30"); !strings.Contains(out, "could not be read") || strings.Contains(out, "soon") {
		t.Errorf("in place of one that can't be read it says %q", out)
	}
}
