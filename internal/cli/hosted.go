package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
)

// The commands of the hosted service, which is where HOSTED_DIR is set: its plans and
// its organizations. An install knows nothing of them.

// askStripe makes the client of Stripe. It is a variable only for the tests, which put in one of
// their own and never ask the real one.
var askStripe = stripepay.Real

const hostedUsage = `
Usage:
  formward                      start the server
  formward plan <cmd> [args]    list, set, check
  formward org <cmd> [args]     list, plan, exception, restore, suspend, open
  formward backup <cmd>         create
  formward tell <file>          email a text to the owners
`

const (
	orgSuspendUsage = "Usage: formward org suspend <organization> why=<reason>"
	orgOpenUsage    = "Usage: formward org open <organization>"

	planSetUsage = "Usage: formward plan set <plan> <setting=value>...\n" +
		"  settings: name forms users messages held-days emails agents twenty freebie own-name, and first=yes\n" +
		"  messages and emails are for one month. agents, twenty, freebie and own-name are yes or no.\n" +
		"  A new plan needs every setting but first."
	orgExceptionUsage = "Usage: formward org exception <organization> <setting=value>... until=<last day> why=<reason>\n" +
		"       formward org exception <organization> none\n" +
		"  settings: forms users messages held-days emails agents twenty freebie own-name; a last day is as 2030-12-31"
)

// hosted runs a command where the hosted service is, in dir.
func (c command) hosted(dir, name string, args []string) int {
	switch name {
	case "tell":
		return c.tell(dir, args)
	case "plan":
		return c.plans(dir, args)
	case "org":
		return c.organizations(dir, args)
	case "token":
		return c.fail("Error: formward token does not work on the hosted service: a token is made on the page \"API tokens\" of an organization.")
	case "backup":
		return c.hostedBackup(dir, args)
	case "user":
		// Their data is not in an install's file here, and opening one would make it.
		return c.fail("Error: formward %s does not work on the hosted service yet.", name)
	default:
		return c.unknown(name, hostedUsage)
	}
}

// onMain runs what needs the main database.
func (c command) onMain(dir string, run func(m *service.Main) int) int {
	m, err := service.Open(dir)
	if err != nil {
		return c.fail("Error opening the main database: %v", err)
	}
	defer m.Close()
	return run(m)
}

// refused says why something was not done, with a setting named as it is typed.
func (c command) refused(err error) int {
	return c.fail("Error: %s", strings.NewReplacer("held days", "held-days", "own name", "own-name").Replace(err.Error()))
}

func (c command) plans(dir string, args []string) int {
	switch {
	case len(args) == 0:
		return c.fail("Usage: formward plan <list|set|check>")
	case args[0] == "list":
		return c.onMain(dir, c.listPlans)
	case args[0] == "check" && len(args) == 1:
		return c.checkPlans(dir)
	case args[0] == "check":
		return c.fail("Usage: formward plan check")
	case args[0] != "set":
		return c.fail("Unknown command: plan %s", args[0])
	case sellsThroughStripe():
		return c.fail("Error: plans are sold through Stripe, so they are changed there and not by command. Nothing was changed.\n" +
			"\"formward plan check\" says what is set up there.")
	case len(args) < 3:
		return c.fail(planSetUsage)
	}
	id := args[1]
	var change service.PlanChange
	settings, err := readSettings(args[2:], map[string]func(string) error{
		"name": func(v string) error { change.Name = &v; return nil },
		"first": func(v string) error {
			if v != "yes" {
				return errors.New("first can only be yes: mark another plan as the first one")
			}
			change.First = true
			return nil
		},
	})
	if err != nil {
		return c.refused(err)
	}
	change.Change = settings
	return c.onMain(dir, func(m *service.Main) int {
		if _, err := m.SetPlan(id, change); err != nil {
			return c.refused(err)
		}
		fmt.Fprintf(c.out, "Plan %q saved.\n", id)
		over, err := m.Over(id)
		switch {
		case err != nil:
			return c.fail("Error: the plan is saved, and who is over it could not be counted: %v", err)
		case over == 1:
			fmt.Fprintln(c.out, "1 organization is over it now. Nothing of theirs is deleted.")
		case over > 1:
			fmt.Fprintf(c.out, "%d organizations are over it now. Nothing of theirs is deleted.\n", over)
		}
		return 0
	})
}

func (c command) listPlans(m *service.Main) int {
	plans, err := m.Plans()
	if err != nil {
		return c.fail("Error: %v", err)
	}
	if len(plans) == 0 {
		fmt.Fprintln(c.out, "There is no plan yet.")
		return 0
	}
	organizations, err := m.Organizations()
	if err != nil {
		return c.fail("Error: %v", err)
	}
	on := map[string]int{}
	for _, o := range organizations {
		on[o.Plan]++
	}
	const line = "%-12s %-6v %-6v %-9v %-9v %-7v %-7v %-7v %-8v %-9v %-6v %-13v %s\n"
	fmt.Fprintf(c.out, line, "ID", "FORMS", "USERS", "MESSAGES", "HELD-DAYS", "EMAILS", "AGENTS", "TWENTY", "FREEBIE", "OWN-NAME", "FIRST", "ORGANIZATIONS", "NAME")
	for _, p := range plans {
		fmt.Fprintf(c.out, line, p.ID, p.Forms, p.Users, p.Messages, p.HeldDays, p.Emails, yes(p.Agents), yes(p.Twenty), yes(p.Freebie), yes(p.OwnName), yes(p.First), on[p.ID], shown(p.Name))
	}
	return 0
}

// shown is a text that was typed elsewhere as a terminal can be sent it: on one line, with
// nothing that it obeys.
func shown(text string) string { return sender.OneLine(text, sender.BreaksOrTurns) }

// sellsThroughStripe says whether a setting of Stripe is there: then plans are its business,
// also while the other setting is missing.
func sellsThroughStripe() bool {
	key, _, err := config.Stripe()
	return key != "" || err != nil
}

// checkPlans says what the service would take over of what is set up in Stripe, or everything
// that is wrong there. It changes nothing and needs no database: where the folder in dir has one,
// a product that was sold as the other kind is named too.
func (c command) checkPlans(dir string) int {
	key, secret, err := config.Stripe()
	switch {
	case err != nil:
		return c.fail("Error: %v", err)
	case key == "":
		return c.fail("Error: Stripe is not set up: STRIPE_KEY and STRIPE_WEBHOOK_SECRET are not set.")
	}
	client, err := askStripe(key, secret)
	if err != nil {
		return c.fail("Error: %v", err)
	}
	products, err := client.Catalogue(context.Background())
	if err != nil {
		return c.fail("Error: Stripe couldn't be read, so nothing is said about what is set up there: %v", err)
	}
	list, mistakes := pay.ReadCatalogue(products)
	turned, err := service.TurnedIn(dir, list)
	if err != nil {
		return c.fail("Error: what was sold before couldn't be read: %v", err)
	}
	if mistakes = append(mistakes, turned...); len(mistakes) > 0 {
		for _, one := range mistakes {
			fmt.Fprintf(c.errOut, "Error in Stripe: %s\n", shown(one.String()))
		}
		return c.fail("Nothing of the list is taken over until all of this is mended.")
	}
	const line = "%-6v %-6v %-9v %-9v %-7v %-7v %-7v %-8v %-9v %-6v %-14v %s\n"
	fmt.Fprintf(c.out, line, "FORMS", "USERS", "MESSAGES", "HELD-DAYS", "EMAILS", "AGENTS", "TWENTY", "FREEBIE", "OWN-NAME", "FIRST", "A MONTH", "NAME")
	price := func(o pay.Offer) string {
		if !o.OnSale {
			return "not sold"
		}
		return o.Sum.String()
	}
	for _, p := range list.Plans {
		fmt.Fprintf(c.out, line, p.Forms, p.Users, p.Submissions, p.HeldDays, p.Emails, yes(p.Agents), yes(p.Twenty), yes(p.Freebie), yes(p.OwnName), yes(p.First), price(p.Offer), shown(p.Name))
	}
	if len(list.Extras) > 0 {
		fmt.Fprintln(c.out, "Extras, each with what it adds:")
	}
	for _, x := range list.Extras {
		fmt.Fprintf(c.out, line, x.Forms, x.Users, x.Submissions, "-", x.Emails, "-", "-", "-", "-", "-", price(x.Offer), shown(x.Name))
	}
	// Not a mistake: the products from before a setting have none of it.
	for _, one := range pay.NotSet(products) {
		fmt.Fprintf(c.out, "Not set: %s\n", shown(one.String()))
	}
	return 0
}

func yes(on bool) string {
	if on {
		return "yes"
	}
	return "no"
}

func (c command) organizations(dir string, args []string) int {
	switch {
	case len(args) == 0:
		return c.fail("Usage: formward org <list|plan|exception|restore|suspend|open>")
	case args[0] == "list":
		return c.onMain(dir, c.listOrganizations)
	case args[0] == "plan" && sellsThroughStripe():
		return c.fail("Error: where plans are sold through Stripe, an organization has the one it pays for there. Nothing was changed.\n" +
			"To give one more, or less, for a while: formward org exception.")
	case args[0] == "plan":
		if len(args) != 3 {
			return c.fail("Usage: formward org plan <organization> <plan>")
		}
		return c.onMain(dir, func(m *service.Main) int {
			if err := m.PutOnPlan(args[1], args[2]); err != nil {
				return c.refused(err)
			}
			fmt.Fprintf(c.out, "Organization %q is on the plan %q now.\n", args[1], args[2])
			return 0
		})
	case args[0] == "exception":
		return c.exception(dir, args[1:])
	case args[0] == "extra":
		// An extra is what is paid beside a plan now. What was agreed is an exception.
		return c.fail("Error: formward org extra is called formward org exception now. Nothing was changed.\n%s", orgExceptionUsage)
	case args[0] == "restore":
		return c.restore(dir, args[1:])
	case args[0] == "suspend":
		return c.suspendOrganization(dir, args[1:])
	case args[0] == "open":
		return c.openOrganization(dir, args[1:])
	default:
		return c.fail("Unknown command: org %s", args[0])
	}
}

// suspendOrganization and openOrganization do a deed, which the running service then reads in the log: it stops or goes on with the
// charges at Stripe, and tells the owners. Whoever types a command is nobody of the service.
func (c command) suspendOrganization(dir string, args []string) int {
	if len(args) != 2 {
		return c.fail(orgSuspendUsage)
	}
	why, ok := strings.CutPrefix(args[1], "why=")
	if !ok {
		return c.fail(orgSuspendUsage)
	}
	return c.onMain(dir, func(m *service.Main) int {
		changed, err := m.Suspend(args[0], why, service.By{})
		switch {
		case errors.Is(err, service.ErrNoReason):
			return c.fail("Error: why=<reason> is empty, and its owners are told the reason")
		case err != nil:
			return c.refused(err)
		case !changed:
			fmt.Fprintf(c.out, "Organization %q was suspended already: the reason of before stays.\n", args[0])
		default:
			fmt.Fprintf(c.out, "Organization %q is suspended now.\n", args[0])
		}
		return 0
	})
}

func (c command) openOrganization(dir string, args []string) int {
	if len(args) != 1 {
		return c.fail(orgOpenUsage)
	}
	return c.onMain(dir, func(m *service.Main) int {
		changed, err := m.Restore(args[0], service.By{})
		switch {
		case err != nil:
			return c.refused(err)
		case !changed:
			fmt.Fprintf(c.out, "Organization %q was open already.\n", args[0])
		default:
			fmt.Fprintf(c.out, "Organization %q is open again.\n", args[0])
		}
		return 0
	})
}

// listOrganizations shows one on each line. A name is typed by anybody, so it and a reason
// stand in quotes, where a sign that a terminal would obey is written out.
func (c command) listOrganizations(m *service.Main) int {
	organizations, err := m.Organizations()
	if err != nil {
		return c.fail("Error: %v", err)
	}
	exceptions, err := m.Exceptions()
	if err != nil {
		return c.fail("Error: %v", err)
	}
	agreed := map[string]string{}
	for _, e := range exceptions {
		until := "until"
		if !e.Holds(now()) {
			until = "ended"
		}
		agreed[e.Organization] = fmt.Sprintf("  %s %s %s, because %q",
			strings.Join(said(e.Change), " "), until, e.LastDay.UTC().Format(time.DateOnly), e.Why)
	}
	fmt.Fprintf(c.out, "%-36s %-12s %s\n", "ID", "PLAN", "NAME, AND ITS EXCEPTION")
	for _, o := range organizations {
		is, err := m.Suspended(o.ID)
		if err != nil && !errors.Is(err, service.ErrNotFound) { // one that is being deleted is still listed
			return c.fail("Error: %v", err)
		}
		shut := ""
		if !is.At.IsZero() {
			shut = "  suspended"
		}
		fmt.Fprintf(c.out, "%-36s %-12s %q%s%s\n", o.ID, o.Plan, o.Name, shut, agreed[o.ID])
	}
	return 0
}

func (c command) exception(dir string, args []string) int {
	if len(args) < 2 {
		return c.fail(orgExceptionUsage)
	}
	id := args[0]
	if slices.Equal(args[1:], []string{"none"}) {
		return c.onMain(dir, func(m *service.Main) int {
			if _, err := m.Organization(id); errors.Is(err, service.ErrNotFound) {
				return c.fail("Error: there is no organization %q", id)
			}
			if err := m.EndException(id); err != nil {
				return c.refused(err)
			}
			fmt.Fprintf(c.out, "Organization %q has no exception now.\n", id)
			return 0
		})
	}
	e := service.Exception{Organization: id}
	change, err := readSettings(args[1:], map[string]func(string) error{
		"until": func(v string) error {
			day, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return fmt.Errorf("%q: not a day like 2030-12-31", "until="+v)
			}
			if !day.AddDate(0, 0, 1).After(time.Now()) {
				return fmt.Errorf("%q: that day is over, so it would never hold", "until="+v)
			}
			e.LastDay = day
			return nil
		},
		"why": func(v string) error { e.Why = v; return nil },
	})
	switch {
	case err != nil:
		return c.refused(err)
	case change == (plan.Change{}):
		return c.fail("Error: name at least one setting of the plan")
	case e.LastDay.IsZero():
		return c.fail("Error: until=<last day> is left out")
	case sender.TrimBlank(e.Why) == "":
		return c.fail("Error: why=<reason> is left out")
	}
	e.Change = change
	return c.onMain(dir, func(m *service.Main) int {
		lost, err := m.ReplaceException(e)
		if err != nil {
			return c.refused(err)
		}
		fmt.Fprintf(c.out, "Organization %q has this exception now.\n", id)
		switch {
		case lost == nil:
		case lost.Unreadable != nil:
			fmt.Fprintln(c.out, "The one it had could not be read.")
		default:
			fmt.Fprintf(c.out, "No longer holding, though they held until %s: %s\n", lost.LastDay.UTC().Format(time.DateOnly), strings.Join(said(lost.Lost), " "))
		}
		return 0
	})
}

// setting is one of a plan, as it is typed.
type setting struct {
	name string
	// read puts a value into a change. said is its value there, "" when it says none.
	read func(c *plan.Change, value string) error
	said func(c plan.Change) string
}

var errNotANumber = errors.New("not a whole number")

var errNotYesOrNo = errors.New("yes or no")

func number(name string, field func(*plan.Change) **int) setting {
	return setting{name,
		func(c *plan.Change, value string) error {
			n, err := strconv.Atoi(value)
			if err != nil {
				return errNotANumber
			}
			*field(c) = &n
			return nil
		},
		func(c plan.Change) string {
			if n := *field(&c); n != nil {
				return strconv.Itoa(*n)
			}
			return ""
		}}
}

func onOrOff(name string, field func(*plan.Change) **bool) setting {
	return setting{name,
		func(c *plan.Change, value string) error {
			if value != "yes" && value != "no" {
				return errNotYesOrNo
			}
			on := value == "yes"
			*field(c) = &on
			return nil
		},
		func(c plan.Change) string {
			if on := *field(&c); on != nil {
				return yes(*on)
			}
			return ""
		}}
}

var planSettings = []setting{
	number("forms", func(c *plan.Change) **int { return &c.Forms }),
	number("users", func(c *plan.Change) **int { return &c.Users }),
	number("messages", func(c *plan.Change) **int { return &c.Messages }),
	number("held-days", func(c *plan.Change) **int { return &c.HeldDays }),
	number("emails", func(c *plan.Change) **int { return &c.Emails }),
	onOrOff("agents", func(c *plan.Change) **bool { return &c.Agents }),
	onOrOff("twenty", func(c *plan.Change) **bool { return &c.Twenty }),
	onOrOff("freebie", func(c *plan.Change) **bool { return &c.Freebie }),
	onOrOff("own-name", func(c *plan.Change) **bool { return &c.OwnName }),
}

// said is the settings a change names, as setting=value.
func said(c plan.Change) (words []string) {
	for _, s := range planSettings {
		if value := s.said(c); value != "" {
			words = append(words, s.name+"="+value)
		}
	}
	return words
}

// readSettings reads words of the form setting=value, each setting once: those of a plan,
// and those of other, which the caller takes.
func readSettings(words []string, other map[string]func(value string) error) (plan.Change, error) {
	var all plan.Change
	seen := map[string]bool{}
	for _, word := range words {
		name, value, ok := strings.Cut(word, "=")
		if !ok {
			return plan.Change{}, fmt.Errorf("%q is not setting=value", word)
		}
		if seen[name] {
			return plan.Change{}, fmt.Errorf("%s is said twice", name)
		}
		seen[name] = true
		if take, ok := other[name]; ok {
			if err := take(value); err != nil {
				return plan.Change{}, err
			}
			continue
		}
		i := slices.IndexFunc(planSettings, func(s setting) bool { return s.name == name })
		if i < 0 {
			return plan.Change{}, fmt.Errorf("there is no setting %q", name)
		}
		// Checked by itself, so that what is wrong is said with the word that is.
		var one plan.Change
		err := planSettings[i].read(&one, value)
		if err == nil {
			err = one.Check()
		}
		if err != nil {
			return plan.Change{}, fmt.Errorf("%q: %w", word, err)
		}
		if err := planSettings[i].read(&all, value); err != nil {
			return plan.Change{}, fmt.Errorf("%q: %w", word, err)
		}
	}
	return all, nil
}
