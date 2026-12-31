package main

import (
	"go/ast"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// startsWork are the calls with which the program opens an organization, starts work beside a request, or asks Stripe
// for what can charge, with how many things each is given at least: a WaitGroup's Go has one, and that of a router's
// Use too.
var startsWork = map[string]int{
	"Use": 3, "UseBehind": 3, "UseToStay": 3, "TryToStay": 3, "Each": 2, // of internal/orgs
	"Go": 2, "InTurn": 2, "Carry": 1, "At": 3, "Every": 3, "Whenever": 4, // of internal/underway
	"Checkout": 3, "Change": 5, "ChangeLater": 4, "PayAgain": 3, "PutBack": 4, "CardPage": 3, "GoOn": 2, // of hosted.Till
}

// placesIn are the places of a file that do, "Background.Round: Go".
func placesIn(f *ast.File) (all []string) {
	for _, d := range f.Decls {
		name := "a variable"
		if fn, ok := d.(*ast.FuncDecl); ok {
			name = astcheck.FuncName(fn)
		}
		ast.Inspect(d, func(n ast.Node) bool {
			if job := aNightJob(n); job != "" {
				all = append(all, name+": the night's "+job)
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if least, is := startsWork[sel.Sel.Name]; is && len(call.Args) >= least {
				all = append(all, name+": "+sel.Sel.Name)
			}
			return true
		})
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// aNightJob is the name of a hosted.Nightly that is written out: what has a Name and a Do.
func aNightJob(n ast.Node) (name string) {
	lit, ok := n.(*ast.CompositeLit)
	if !ok {
		return ""
	}
	does := false
	for _, one := range lit.Elts {
		field, ok := one.(*ast.KeyValueExpr)
		if !ok {
			return ""
		}
		key, _ := field.Key.(*ast.Ident)
		switch said, written := writtenOut(field.Value); {
		case key == nil:
			return ""
		case key.Name == "Name" && written:
			name = said
		case key.Name == "Do":
			does = true
		}
	}
	if !does {
		return ""
	}
	return name
}

// notOurs are the folders in which these are made, and those that no service runs.
var notOurs = []string{"internal/orgs/", "internal/underway/", "internal/stripepay/", "internal/ratelimit/", "internal/store/", "internal/dbfail/", "testdata/"}

// judgedPlaces is what each does for an organization that is suspended.
var judgedPlaces = map[string]string{
	". newDoor: the night's who left":                         "goes on: who left is taken off the forms",
	"internal/hosted NewBackground: the night's limits":       "waits: an email about a limit",
	". hosting.serve: Use":                                    "closed: what a visitor asks, and a page of the organization, but for the page to leave a waitlist and what the routes below say",
	". main: Whenever":                                        "goes on: a sender of an install, which nobody suspends",
	". newDoor: Use":                                          "closed: how a page of an organization is opened; the routes that go on are judged by name in hosted_suspended_test.go",
	". routes: Whenever":                                      "goes on: an install's own work, which nobody suspends",
	". sweepSignIns: Every":                                   "goes on: it cleans sign-ins that are over",
	". hosting.mountOwner: Every":                             "goes on: it removes what the agents of whoever runs the service can use no more",
	"internal/broadcaster Worker.Start: Whenever":             "waits: the emails to a waitlist",
	"internal/cli copyOrganizations: UseBehind":               "goes on: a copy for whoever runs the service",
	"internal/cli restoring.use: Use":                         "goes on: a copy is put back, and what is suspended stays so",
	"internal/handler Digest.Start: At":                       "goes on: of an install, which nobody suspends",
	"internal/handler WaitlistSubmitHandler.Handle: Go":       "closed: nobody signs up",
	"internal/hosted Accounts.TellOfAgent: Go":                "goes on: an email to whoever runs the service about their own account",
	"internal/hosted Accounts.confirm: Go":                    "goes on: an email to a person about their own account",
	"internal/hosted Accounts.forgot: Go":                     "goes on: an email to a person about their own account",
	"internal/hosted Accounts.mailTerms: Go":                  "goes on: an email to a person about their own account (TestWhoeverIsNewHasTheTermsInFull)",
	"internal/hosted Accounts.send: Go":                       "goes on: an email to a person about their own account",
	"internal/hosted Accounts.sendKept: Go":                   "goes on: an email to a person about their own account",
	"internal/hosted Background.AwaitPayment: Go":             "goes on: it reads how a page stands, which is ended, and asks for no money",
	"internal/hosted Background.Delete: Go":                   "goes on: what is being deleted is deleted",
	"internal/hosted Background.DeleteAsked: Go":              "goes on: what is being deleted is deleted",
	"internal/hosted Background.Left: Go":                     "goes on: who left is taken off the forms",
	"internal/hosted Background.Left: UseBehind":              "goes on: who left is taken off the forms",
	"internal/hosted Background.LookAtChanges: UseBehind":     "waits: whether anybody can be let in, since that tells them",
	"internal/hosted Background.Round: Each":                  "goes on: old messages are deleted as always. Letting in waits",
	"internal/hosted Background.Round: Go":                    "goes on: the look at Stripe beside the night, which has the pause looked at too. The notices of the night wait",
	"internal/hosted Background.Start: At":                    "goes on: the round of all",
	"internal/hosted Background.Start: Go":                    "goes on: the round of all, and deletions that were cut off",
	"internal/hosted Background.Start: Whenever":              "goes on: the looks of all, each judged by itself here",
	"internal/hosted Background.beginSteps: Go":               "waits: the steps of messages",
	"internal/hosted Background.chargeAgain: GoOn":            "goes on: only of one that is open again, to be charged from the next 1st",
	"internal/hosted Background.dropWaiting: UseBehind":       "goes on: what waited too long is deleted as always",
	"internal/hosted Background.endPage: Checkout":            "goes on: it asks with the key of a page that is there, to end it",
	"internal/hosted Background.endedByStop: Go":              "goes on: a stop of the program",
	"internal/hosted Background.finishDeletions: Go":          "goes on: what is being deleted is deleted",
	"internal/hosted Background.finishOne: ChangeLater":       "goes on: what was chosen for the 1st, which charges nothing while it is paused",
	"internal/hosted Background.hold: ChangeLater":            "goes on: what was chosen for the 1st, which charges nothing while it is paused",
	"internal/hosted Background.letInNow: Go":                 "waits: letting in, since that tells people",
	"internal/hosted Background.lookAtChange: UseBehind":      "waits: letting in, since that tells people",
	"internal/hosted Background.noted: UseBehind":             "waits: letting in, since that tells people",
	"internal/hosted Background.oneEmail: Go":                 "waits: an email about a limit, which only a message that is sent leads to",
	"internal/hosted Background.putBack: PutBack":             "waits: Stripe was never asked to have prices back under a pause. The money goes back all the same",
	"internal/hosted Background.putBackTurned: PutBack":       "waits: Stripe was never asked to have prices back under a pause. The money goes back all the same",
	"internal/hosted Background.slowBeside: Go":               "waits: the steps of messages that go to Twenty",
	"internal/hosted Background.slowSteps: UseToStay":         "waits: the steps of messages that go to Twenty",
	"internal/hosted Background.stepsToDo: Go":                "waits: the steps of messages",
	"internal/hosted Background.takeStepsNote: Go":            "goes on: a note that nothing waits any more",
	"internal/hosted Background.tellLook: Go":                 "waits: the notices of what was let in",
	"internal/hosted Background.tellRefused: Go":              "goes on: an email to whoever runs the service",
	"internal/hosted Background.tellMany: Go":                 "goes on: what the service tells everybody with an account, and owners (TestTheOwnersOfASuspendedOrganizationAreTold)",
	"internal/hosted Background.try: TryToStay":               "waits: the emails to a waitlist",
	"internal/hosted Background.tryAgain: PayAgain":           "waits: an open bill, and its days stand still",
	"internal/hosted Exports.Recover: Go":                     "goes on: files for owners that a stop cut off",
	"internal/hosted Exports.begin: Go":                       "goes on: Export everything",
	"internal/hosted Exports.write: UseBehind":                "goes on: Export everything",
	"internal/hosted Limits.StepsDue: Go":                     "goes on: a note of steps, which wait",
	"internal/hosted New: Every":                              "goes on: it forgets links that are over",
	"internal/hosted NewBackground: Go":                       "waits: the emails to a waitlist that were turned away",
	"internal/hosted Organization.buy: Change":                "closed: a page of the organization",
	"internal/hosted Organization.cardPage: CardPage":         "closed: a page of the organization",
	"internal/hosted Organization.try: PayAgain":              "closed: a page of the organization",
	"internal/hosted Organization.wayTo: Checkout":            "closed: a page of the organization",
	"internal/hosted deletionPress.ofOrganization: UseBehind": "goes on: it reads what goes with a deletion, for whoever runs the service",
	"internal/hosted planned.count: Go":                       "waits: an email about a limit, which only a message that is sent leads to",
	"internal/service Main.DatabaseMadeLater: Go":             "goes on: a note of a database that was made",
	"internal/service Main.NoticeAddresses: Each":             "goes on: a copy of which addresses said yes",
	"internal/service Main.FindOver: Each":                    "goes on: a look by whoever runs the service, which starts nothing",
	"internal/steps Runner.begin: Carry":                      "waits: a step that is with a server outside is done, and no other begins",
	"internal/steps Runner.together: Carry":                   "waits: a step that is with a server outside is done, and no other begins",
	"internal/steps Runner.together: Go":                      "waits: a step that is with a server outside is done, and no other begins",
	"internal/usage New: At":                                  "goes on: the secret of a day is thrown away",
	"internal/usage Counter.add: Go":                          "goes on: the count of what was done already",
	"internal/hosted Limits.Arrived: Go":                      "goes on: a note about a message that was let in",
	"internal/weekly Sender.Start: Whenever":                  "goes on: of an install, which nobody suspends",
}

// TestEveryPlaceThatStartsWorkIsJudged: a new one fails here until somebody says what it does for an organization
// that is suspended. That it does so is in suspended_work_test.go and suspended_money_test.go of internal/hosted.
func TestEveryPlaceThatStartsWorkIsJudged(t *testing.T) { // LCH-R14, design E6 to E8
	t.Parallel()
	astcheck.Detector{
		Name:  "a place that starts work for an organization",
		Match: func(f *ast.File) bool { return len(placesIn(f)) > 0 },
		Positive: map[string]string{
			"an organization that is used": inside(`o.Orgs.Use(ctx, id, func(o *orgs.Org) error { return nil })`),
			"one that is used behind":      inside(`return x.UseBehind(ctx, id, do)`),
			"all of them":                  inside(`err := b.o.Orgs.Each(ctx, do)`),
			"work beside a request":        inside(`b.o.Work.Go("", func() {})`),
			"work from time to time":       inside(`work.Whenever("", often, nil, do)`),
			"work that is handed on":       inside(`if ok { work.Carry(do) }`),
			"a job of the night":           inside(`all = append(all, Nightly{Name: "limits", Do: do})`),
			"a payment":                    inside(`got, err := b.o.Till.PayAgain(ctx, key, id)`),
			"work that a variable begins":  "package p\nvar x = work.Every(\"\", time.Hour, do)",
		},
		Negative: map[string]string{
			"a name and no job": inside(`all = append(all, Plan{Name: "limits", Forms: 3})`),
			"a router's Use":    inside(`r.Use(limit)`),
			"a group's Go":      inside(`all.Go(do)`),
			"rows":              inside(`rows.Each(do)`),
			"a look at Stripe":  inside(`till.Subscription(ctx, id)`),
		},
	}.Verify(t)
	found := map[string]bool{}
	for file, f := range everyFile(t) {
		if slices.ContainsFunc(notOurs, func(one string) bool { return strings.HasPrefix(file, one) }) {
			continue
		}
		for _, place := range placesIn(f) {
			found[path.Dir(file)+" "+place] = true
		}
	}
	for _, one := range slices.Sorted(maps.Keys(found)) {
		switch verdict, _, _ := strings.Cut(judgedPlaces[one], ": "); verdict {
		case "closed", "waits", "goes on":
		default:
			t.Errorf("LCH-R14 nobody said what %s does for a suspended organization: is it closed, does it wait, or does it go on?", one)
		}
	}
	for one := range judgedPlaces {
		if !found[one] {
			t.Errorf("LCH-R14 %s is judged, and starts nothing any more", one)
		}
	}
}

// TestNothingSuspendsByItself, as the rules of acceptable use say: a command does it and a tool of the owner's agent, each
// because somebody asked for it.
func TestNothingSuspendsByItself(t *testing.T) { // LCH-R3, LCH-R11
	t.Parallel()
	var got []string
	for file, f := range everyFile(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Suspend" {
				got = append(got, file)
			}
			return true
		})
	}
	slices.Sort(got)
	if want := []string{"internal/cli/hosted.go", "internal/ownermcp/stop.go"}; !slices.Equal(got, want) {
		t.Errorf("LCH-R3 an organization is suspended in %q, want %q alone", got, want)
	}
}
