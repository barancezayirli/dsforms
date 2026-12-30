package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The note that a step of a message is due is taken away by whoever ends the last of them, so
// that no round opens an organization that has nothing waiting (T32 of phase 4).

func TestNoRoundOpensWhoseStepsAreDone(t *testing.T) { // ORG-AC30, E12, ACT-AC12
	t.Parallel()
	const many = 50
	f := newFolder(t, many)
	r := f.starts(setup{})
	for n := range many {
		r.arrives(n, fmt.Sprint("zz-word ", n))
	}
	r.settled()
	f.is("ACT-AC12 notes of steps that are due", f.notes(), "0")
	opened := r.opened()
	f.later(night.Add(2 * time.Minute))
	r.dues()
	r.dues()
	f.is("ORG-AC30 opened after two rounds", r.opened(), opened)
}

// arrives is a message to organization n by its page, with the limits that the service gives its
// pages.
func (r *running) arrives(n int, words string) {
	r.t.Helper()
	r.meetsWith(n, fmt.Sprint("/f/f", n), url.Values{"message": {words}}, r.asServed)
}

func (r *running) asServed(o *orgs.Org) handler.Limits { return r.Limits(o) }

// notes is how many organizations are noted to have a step to do.
func (f *folder) notes() string {
	f.t.Helper()
	return f.list(-1, "SELECT count(*) FROM steps_due")
}

// waysIn is every place of the program that has steps of a message wait, by the function that
// asks the store for it, and how a message comes to organization 0 there: a held one is h1, and
// two wait for room.
var waysIn = map[string][]wayIn{
	"internal/handler SubmitHandler.Handle": {{"it arrives", func(r *running) { r.arrives(0, "zz-word") }}},
	"internal/handler QuarantineHandler.release": {{"Not spam", func(r *running) {
		r.meetsWith(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}, r.asServed)
	}}},
	"internal/hosted Background.letIn": {
		{"the night lets it in", func(r *running) { r.Round(context.Background()) }},
		{"a bigger plan lets it in", func(r *running) { r.LookAtChanges(context.Background()) }},
	},
	// It asks alone, and lets nobody in (TestAskingWhetherSomebodyHasRoomLetsNobodyIn). Of whom it says so
	// letIn does, as above, once their notes are written (TestTheRoundNotesTheStepsOfManyAtOnce).
	"internal/hosted Background.toLetIn":         {},
	"internal/handler AdminHandler.again":        {}, // which lets nothing in: TestTryAgainIsNotedWheneverTheProgramIsKilled
	"internal/handler AdminHandler.TryAllAgain":  {}, // which lets nothing in: TestTryingAllAgainIsNotedWheneverTheProgramIsKilled
	"internal/handler AdminHandler.FreebieAgain": {}, // which lets nothing in: TestSendingAFreebieAgainIsNotedWheneverTheProgramIsKilled
	"internal/mcpserver Server.tag":              {}, // which lets nothing in: TestATagOfAnAgentIsNotedBeforeItIsKept, beside main.go
	// It has only the steps for its tag wait, which the others have none of: TestATagFromThePageIsNotedWheneverTheProgramIsKilled.
	"internal/handler AdminHandler.TagSubmission": {},
}

type wayIn struct {
	name string
	do   func(r *running)
}

// TestEveryWayInIsHere: whoever has steps wait has to note them, or nobody opens the
// organization for them after a stop. A new way in is one more row of waysIn.
func TestEveryWayInIsHere(t *testing.T) { // T32, ACT-AC14, E58
	t.Parallel()
	const root = "../.."
	has := regexp.MustCompile(`INSERT INTO runs\b|UPDATE runs SET state = 'waits'`)
	asks := map[string]bool{} // the methods of the store
	for name, does := range astcheck.Within(t, filepath.Join(root, "internal/store")) {
		if on, method, is := strings.Cut(name, "."); is && on == "Store" && ast.IsExported(method) && slices.ContainsFunc(does.Texts, has.MatchString) {
			asks[method] = true
		}
	}
	for _, method := range []string{"TakeSubmission", "ReleaseHeld", "ReleaseWaiting", "AgainRun", "Tag"} {
		if !asks[method] {
			t.Errorf("%s is not seen to have a step wait, so this no longer sees how that is done: %v", method, asks)
		}
	}
	found := map[string]bool{}
	for _, dir := range astcheck.Folders(t, root) {
		in, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		if in == "internal/store" || in == "internal/astcheck" { // the Tag of a switch is in the second
			continue
		}
		_, files := astcheck.Package(t, dir)
		for _, file := range files {
			for _, d := range file.Decls {
				fn, is := d.(*ast.FuncDecl)
				if !is || fn.Body == nil {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if asksIn(n, asks) {
						found[in+" "+astcheck.FuncName(fn)] = true
					}
					return true
				})
			}
		}
	}
	// A copy that somebody hands in is brought up to date, and what waits in one is ended as it is
	// put back (ACT-R4).
	delete(found, "internal/backup ready")
	for name := range found {
		if waysIn[name] == nil {
			t.Errorf("%s has steps of a message wait, and no row of waysIn says that it notes them", name)
		}
	}
	for name := range waysIn {
		if !found[name] {
			t.Errorf("%s has no steps wait any more", name)
		}
	}
}

// asksIn says whether a piece of code calls one of these methods, or takes it off a store to have it
// called. The Tag of what somebody sent is a word, and no method.
func asksIn(n ast.Node, asks map[string]bool) bool {
	if call, is := n.(*ast.CallExpr); is {
		sel, is := call.Fun.(*ast.SelectorExpr)
		return is && asks[sel.Sel.Name]
	}
	sel, is := n.(*ast.SelectorExpr)
	if !is || !asks[sel.Sel.Name] {
		return false
	}
	of := ""
	switch x := sel.X.(type) {
	case *ast.Ident:
		of = x.Name
	case *ast.SelectorExpr:
		of = x.Sel.Name
	}
	return sel.Sel.Name != "Tag" || strings.EqualFold(of, "store")
}

// waitsInEachWay is organization 0 with what each of waysIn lets in.
func waitsInEachWay(t *testing.T) *folder {
	t.Helper()
	f := newFolder(t, 1)
	f.sql(0, "UPDATE waitlists SET confirm_subject = ''")
	f.holds(0, night.Add(-day), store.Allow(night.Add(-day), 9, 9, theirDays), "h1")
	f.comes(0, 0, night.Add(-day), "m1", "m2")
	f.allows(0, 9)
	return f
}

// inbox is the messages of organization 0 that were let in.
func (f *folder) inbox() []string {
	f.t.Helper()
	all := f.list(0, "SELECT id FROM submissions WHERE is_held = 0 ORDER BY id")
	if all == "" {
		return nil
	}
	return strings.Split(all, ", ")
}

// TestWhatWaitsIsNotedWheneverTheProgramIsKilled: for each way in, at each of its steps. After the
// start the organization is opened by its note alone: there is no night, nobody opens it, and
// nothing of its plan changed. Once all is done it is opened no more.
func TestWhatWaitsIsNotedWheneverTheProgramIsKilled(t *testing.T) { // ACT-AC14, ACT-AC12, ORG-AC30, E5, E58
	t.Parallel()
	for _, ways := range waysIn {
		for _, way := range ways {
			t.Run(way.name, func(t *testing.T) {
				t.Parallel()
				killedAtEach(t, waitsInEachWay(t), way.do, func(t *testing.T, f *left) {
					if waits := f.list(0, "SELECT count(*) FROM runs WHERE state = 'waits'"); waits != "0" && f.notes() != "1" {
						t.Errorf("E58 %s steps wait, and nobody is noted to have one", waits)
					}
					f.later(night.Add(store.ClaimedFor + time.Minute))
					r := f.starts(setup{})
					r.SendMail(context.Background())
					r.settled()
					f.onceEach(both(0, f.inbox()...)...)
					f.is("ACT-AC14 steps that wait 11 minutes later", f.list(0, "SELECT count(*) FROM runs WHERE state = 'waits'"), "0")
					f.is("ORG-AC30 notes once all is done", f.notes(), "0")
				})
			})
		}
	}
}

// TestWhatAStopLeftGoesRightAfterTheStart, for each way in: the mail server and the chat take
// their time for the first, and the program is asked to stop. What is under way is finished.
func TestWhatAStopLeftGoesRightAfterTheStart(t *testing.T) { // ACT-AC14, E5, E58
	t.Parallel()
	for _, ways := range waysIn {
		for _, way := range ways {
			t.Run(way.name, func(t *testing.T) {
				t.Parallel()
				f := waitsInEachWay(t)
				at, goOn := make(chan struct{}, 9), make(chan struct{})
				goesOn := sync.OnceFunc(func() { close(goOn) })
				t.Cleanup(goesOn)
				f.answers(func(string) error { at <- struct{}{}; <-goOn; return nil })
				r := f.starts(setup{})
				over := begins(func() { way.do(r) })
				support.Within(t, support.Hangs, at, "the first notice")
				r.work.Stop()
				goesOn()
				support.Within(t, support.Hangs, over, "the end of what lets it in")
				r.stops()
				f.answers(nil)
				f.later(night.Add(2 * time.Minute))
				r = f.starts(setup{})
				r.SendMail(context.Background())
				r.settled()
				if in := f.inbox(); len(in) == 0 {
					t.Error("nothing was let in, so this tests nothing")
				} else {
					f.hasTold("ACT-AC14 right after the start", both(0, in...)...)
				}
			})
		}
	}
}

// TestANoteIsThereAsLongAsAnythingWaitsOrComes: two messages are noted, stored or refused, and
// done with, and a step of another message ends in between, in every order there is.
func TestANoteIsThereAsLongAsAnythingWaitsOrComes(t *testing.T) { // ACT-AC14, ORG-AC30, E12, E58
	t.Parallel()
	const notes, stores, over, ends = 0, 1, 2, 3 // each message has the first three, in this order
	type move struct{ message, does int }
	var orders [][]move
	var next func(so []move, at [2]int, ended bool)
	next = func(so []move, at [2]int, ended bool) {
		if len(so) == 7 {
			orders = append(orders, slices.Clone(so))
			return
		}
		for m, does := range at {
			if does < ends {
				after := at
				if m == 0 {
					after[0]++
				} else {
					after[1]++
				}
				next(append(so, move{m, does}), after, ended)
			}
		}
		if !ended {
			next(append(so, move{0, ends}), at, true)
		}
	}
	next(nil, [2]int{}, false)
	if len(orders) != 140 { // 7 places for the end, and 20 ways to mix the two
		t.Fatalf("there are %d orders, want 140", len(orders))
	}
	for name, refuses := range map[string][]bool{"both are stored": {false, false}, "one is refused": {false, true}, "both are refused": {true, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.allows(0, 9999)
			r := f.starts(setup{})
			r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
				limits := r.Limits(o)
				for n, order := range orders {
					var said []string
					finish := make([]func(), 2)
					coming, stored := 0, 0
					for _, m := range order {
						switch m.does {
						case notes:
							finish[m.message] = limits.Coming(f.now().Add(time.Minute))
							coming++
							said = append(said, fmt.Sprint(m.message, " is noted"))
						case stores:
							if refuses[m.message] {
								continue
							}
							if _, err := o.Store.TakeSubmission(message(0, fmt.Sprint("m", n, "-", m.message), f.now()), store.Allow(f.now(), 9999, 9, theirDays)); err != nil {
								return err
							}
							stored++
							said = append(said, fmt.Sprint(m.message, " is stored"))
						case over:
							finish[m.message]()
							coming--
							said = append(said, fmt.Sprint(m.message, " is over"))
						case ends:
							limits.Ran()
							said = append(said, "a step of another ends")
						}
						r.settled()
						want := "0"
						if coming+stored > 0 {
							want = "1"
						}
						if is := f.notes(); is != want {
							t.Errorf("ACT-AC14 after %q there are %s notes, want %s", said, is, want)
							break
						}
					}
					if err := errors.Join(wasTold(o.Store, fmt.Sprint("m", n, "-0")), wasTold(o.Store, fmt.Sprint("m", n, "-1"))); err != nil {
						return err
					}
					limits.Ran()
					r.settled()
					f.is("ORG-AC30 notes once all is done", f.notes(), "0")
				}
				return nil
			}))
		})
	}
}

// TestANoteStaysForAMessageThatIsNotYetWritten: a round finds nothing waiting, and the message
// that made the note is still on its way.
func TestANoteStaysForAMessageThatIsNotYetWritten(t *testing.T) { // ACT-AC14
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	letGo := dbfail.HoldTurn(t, f.file(0))
	written := make(chan struct{})
	go func() { defer close(written); r.arrives(0, "zz-word") }()
	support.Comes(t, "the message to be noted", func() (any, bool) { is := f.notes(); return is, is == "1" })
	f.later(night.Add(2 * time.Minute))
	r.SendMail(t.Context())
	over, cancel := context.WithCancel(t.Context())
	cancel()
	support.Comes(t, "the round to end", func() (any, bool) { left := r.work.Wait(over); return left, len(left) == 0 })
	f.is("ACT-AC14 notes while the message is on its way", f.notes(), "1")
	letGo()
	<-written
	r.settled()
	f.is("ACT-AC14 notes once it is stored and told of", f.notes(), "0")
}

// TestANoteWrittenAfterItsMessageIsDoneIsTakenAway: another has the turn to write to the main
// database for longer than a message waits for its note.
func TestANoteWrittenAfterItsMessageIsDoneIsTakenAway(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	defer letGo()
	// The steps of a message write to the main database themselves, so the message here is
	// one that is refused: noted, and over before the note is written.
	r.must(r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
		r.Limits(o).Coming(night.Add(time.Minute))()
		return nil
	}))
	letGo()
	r.settled()
	f.is("ORG-AC30 notes once the note is written", f.notes(), "0")
}

// TestANoteWrittenWhileTheLastLookReadsIsTakenAway: the write of the note ends after the message is
// over and before the look that follows it has read. That look is worth nothing then, and there is
// no other: the note would stay, and a round would open the organization for nothing.
func TestANoteWrittenWhileTheLastLookReadsIsTakenAway(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	r.must(r.orgs.Use(t.Context(), r.ids[0], func(o *orgs.Org) error {
		own, err := store.OpenWorkThere(f.file(0)) // whose one connection holds the look up
		f.must(err)
		own.DB().SetMaxOpenConns(1)
		letGo := dbfail.HoldTurn(t, f.file(-1))
		defer letGo()
		over := r.Limits(&orgs.Org{ID: o.ID, Store: own, Work: o.Work}).Coming(night.Add(time.Minute))
		conn, err := own.DB().Conn(t.Context())
		f.must(err)
		ended := begins(over)
		support.Comes(t, "the look to be about to read", func() (any, bool) { n := own.DB().Stats().WaitCount; return n, n == 1 })
		letGo()
		support.Comes(t, "the note to be written", func() (any, bool) { is := f.notes(); return is, is == "1" })
		alone, cancel := context.WithCancel(t.Context())
		cancel()
		support.Comes(t, "the write of the note to be over", func() (any, bool) { left := r.work.Wait(alone); return left, len(left) == 0 })
		f.must(conn.Close())
		support.Within(t, support.Hangs, ended, "the end of the look")
		r.settled()
		f.is("ORG-AC30 notes once nothing waits and nothing comes", f.notes(), "0")
		return own.Close()
	}))
}

// TestALookThatReadBeforeAMessageTakesNoNoteOfIt: while one message is noted, stored or refused,
// and over, a step of another ends and looks whether anything waits. What it read can be older
// than what it finds when it comes to the note. Every order there is of the three and of the
// look's beginning, reading and end; each is forced by the one connection that the look has.
func TestALookThatReadBeforeAMessageTakesNoNoteOfIt(t *testing.T) { // ACT-AC14, ORG-AC30, E12, E58
	t.Parallel()
	message3, look3 := []string{"noted", "stored", "over"}, []string{"the look begins", "it reads", "it ends"}
	var orders [][]string
	var next func(so, message, look []string)
	next = func(so, message, look []string) {
		if len(message)+len(look) == 0 {
			orders = append(orders, slices.Clone(so))
			return
		}
		if len(message) > 0 {
			next(append(slices.Clone(so), message[0]), message[1:], look)
		}
		if len(look) > 0 {
			next(append(slices.Clone(so), look[0]), message, look[1:])
		}
	}
	next(nil, message3, look3)
	if len(orders) != 20 {
		t.Fatalf("there are %d orders, want 20", len(orders))
	}
	for name, refused := range map[string]bool{"it is stored": false, "it is refused": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.allows(0, 9999)
			r := f.starts(setup{})
			r.must(r.orgs.Use(t.Context(), r.ids[0], func(o *orgs.Org) error {
				limits := r.Limits(o)
				for n, order := range orders {
					own, err := store.OpenWorkThere(f.file(0))
					f.must(err)
					own.DB().SetMaxOpenConns(1)
					conn, err := own.DB().Conn(t.Context())
					f.must(err)
					look := r.Limits(&orgs.Org{ID: o.ID, Store: own, Work: o.Work})
					var over func()
					var ended <-chan struct{}
					id := fmt.Sprint("m", n)
					for _, does := range order {
						switch does {
						case "noted":
							over = limits.Coming(f.now().Add(time.Minute))
						case "stored":
							if !refused {
								_, err := o.Store.TakeSubmission(message(0, id, f.now()), store.Allow(f.now(), 9999, 9, theirDays))
								f.must(err)
							}
						case "over":
							over()
						case "the look begins":
							ended = begins(look.Ran)
							support.Comes(t, "the look to be about to read", func() (any, bool) { n := own.DB().Stats().WaitCount; return n, n == 1 })
						case "it reads": // what a connection has read once it goes on reading, until its end
							_, err := conn.ExecContext(t.Context(), "BEGIN")
							f.must(err)
							var waits int
							f.must(conn.QueryRowContext(t.Context(), "SELECT count(*) FROM runs WHERE state = 'waits'").Scan(&waits))
						case "it ends":
							f.must(conn.Close()) // the look has it now
							support.Within(t, support.Hangs, ended, "the end of the look")
						}
					}
					r.settled()
					want := "1"
					if refused {
						want = "0"
					}
					if is := f.notes(); is != want {
						t.Errorf("ACT-AC14 after %q there are %s notes, want %s", order, is, want)
					}
					f.must(errors.Join(own.Close(), wasTold(o.Store, id)))
					limits.Ran()
					r.settled()
					f.is("ORG-AC30 notes once all is done", f.notes(), "0")
				}
				return nil
			}))
		})
	}
}

// TestANightWritesNoNoteWhereNothingCanBeLetIn: a write to the main database is one that every
// visitor waits behind. Messages and sign-ups wait in a full month; one organization has room, and
// is noted as ever.
func TestANightWritesNoNoteWhereNothingCanBeLetIn(t *testing.T) { // ORG-AC30, ACT-AC14, ACT-R2, E58
	t.Parallel()
	const full, more, room = 0, 1, 2 // more has the limit of the month used, and full has none
	for name, does := range map[string]func(r *running){
		"a night":             func(r *running) { r.Round(context.Background()) },
		"a plan that changed": func(r *running) { r.LookAtChanges(context.Background()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 3)
			f.comes(full, 0, night.Add(-day), "m1", "s1")
			f.comes(more, 1, night.Add(-day), "m1", "m2", "s1")
			f.comes(room, 0, night.Add(-day), "m1")
			f.allows(full, 0)
			f.allows(more, 1)
			f.allows(room, 5)
			r := f.starts(setup{}) // which makes tables anew, and a trigger would go with one
			f.sql(-1, "CREATE TABLE zz (organization, does)")
			for _, table := range []string{"steps_due", "mail_due"} {
				for does, row := range map[string]string{"INSERT": "NEW", "UPDATE": "NEW", "DELETE": "OLD"} {
					f.sql(-1, fmt.Sprintf("CREATE TRIGGER zz_%s_%s AFTER %[2]s ON %[1]s BEGIN INSERT INTO zz VALUES (%[3]s.organization_id, '%[2]s'); END", table, does, row))
				}
			}
			does(r)
			r.settled()
			writes := func(n int) string { return f.list(-1, "SELECT does FROM zz WHERE organization = ?", f.ids[n]) }
			f.is("ORG-AC30 in a month with no room there waits", f.where(full), "m1 waits, s1 waits")
			f.is("ORG-AC30 in a month that is used up there is", f.where(more), "m1 in, m2 waits, s1 waits")
			f.is("ORG-AC30 its notes are written", writes(full), "")
			f.is("ORG-AC30 the notes of the other are written", writes(more), "")
			f.is("ORG-AC20 with room there is", f.where(room), "m1 in")
			if got := writes(room); !strings.HasPrefix(got, "INSERT") {
				t.Errorf("E58 with room these writes were made of its note: %q, want it noted", got)
			}
			f.hasTold("ORG-AC20 of what was let in", both(room, "m1")...)
		})
	}
}

// signedUp is organization 0 with three sign-ups that wait, and room for them.
func signedUp(t *testing.T) *folder {
	t.Helper()
	f := newFolder(t, 1)
	f.comes(0, 0, night.Add(-day), "s1", "s2", "s3")
	f.allows(0, 9)
	return f
}

// welcomesAll has the program do what it does after a start, long after whoever was at a
// confirmation: no night, no page, and no plan that changed.
func (f *folder) welcomesAll() {
	f.t.Helper()
	f.later(night.Add(store.SendingFor + time.Minute))
	f.sql(-1, "DELETE FROM to_look_at")
	r := f.starts(setup{})
	r.SendMail(context.Background())
	r.settled()
}

// TestASignUpThatTheNightLetInIsWelcomedAfterAKill, at each of its steps: by a note alone.
func TestASignUpThatTheNightLetInIsWelcomedAfterAKill(t *testing.T) { // ORG-AC20, ACT-AC14, E58
	t.Parallel()
	killedAtEach(t, signedUp(t), func(r *running) { r.Round(context.Background()) }, func(t *testing.T, f *left) {
		in := f.list(0, "SELECT id FROM waitlist_entries WHERE waits_until = '' ORDER BY id")
		f.welcomesAll()
		if in == "" {
			f.onceEach()
			return
		}
		f.onceEach(welcomed(strings.Split(in, ", ")...)...)
	})
}

// TestASignUpThatTheNightLetInIsWelcomedAfterAStop: the round is noted as done by then, so the
// next one is a day away.
func TestASignUpThatTheNightLetInIsWelcomedAfterAStop(t *testing.T) { // ORG-AC20, ACT-AC14, E58
	t.Parallel()
	f := signedUp(t)
	at, goOn := make(chan struct{}, 9), make(chan struct{})
	goesOn := sync.OnceFunc(func() { close(goOn) })
	t.Cleanup(goesOn)
	f.answers(func(string) error { at <- struct{}{}; <-goOn; return nil })
	r := f.starts(setup{})
	over := begins(func() { r.Round(context.Background()) })
	support.Within(t, support.Hangs, at, "the first confirmation")
	support.Comes(t, "the round to be noted", func() (any, bool) { last, err := r.base.LastRound(); return last, err == nil && last.Equal(night) })
	r.work.Stop()
	goesOn()
	support.Within(t, support.Hangs, over, "the end of the round")
	r.stops()
	f.answers(nil)
	if got := len(f.all()); got == 3 {
		t.Fatal("all were welcomed before the stop, so this tests nothing")
	}
	f.welcomesAll()
	f.hasTold("ORG-AC20 after the start", welcomed("s1", "s2", "s3")...)
}

// TestAConfirmationThatFailedIsLeftToTheNight: it keeps no note, or its organization would be opened for it
// every minute of the day, and nothing be sent.
func TestAConfirmationThatFailedIsLeftToTheNight(t *testing.T) { // ORG-AC20, ORG-AC30, ACT-AC14, E58
	t.Parallel()
	f := signedUp(t)
	refuses := true
	var tried atomic.Int64
	f.answers(func(string) error {
		tried.Add(1)
		if refuses {
			return errors.New("the mail server is away")
		}
		return nil
	})
	r := f.starts(setup{})
	r.Round(context.Background())
	r.settled()
	f.is("ORG-AC20 the night let in", f.where(0), "s1 in, s2 in, s3 in")
	f.is("ORG-AC20 confirmations that were tried", fmt.Sprint(tried.Load()), "3")
	f.is("ORG-AC30 notes once each has failed", f.notes(), "0")
	f.later(night.Add(store.SendingFor + time.Minute))
	r.SendMail(context.Background())
	r.settled()
	f.is("ORG-AC20 by day there were tried", fmt.Sprint(tried.Load()), "3")
	refuses = false
	f.later(night.Add(day))
	r.Round(context.Background())
	r.settled()
	f.is("ORG-AC20 the next night there were tried", fmt.Sprint(tried.Load()), "6")
	f.is("ORG-AC30 notes after that", f.notes(), "0")
}

// TestTryAgainIsNotedWheneverTheProgramIsKilled, at each step of the press and of the try. After the
// start its organization is opened by the note alone, as in TestWhatWaitsIsNotedWheneverTheProgramIsKilled.
func TestTryAgainIsNotedWheneverTheProgramIsKilled(t *testing.T) { // ACT-AC13, ACT-AC14, E5, E58
	t.Parallel()
	f := newFolder(t, 1)
	f.comes(0, 9, night.Add(-day), "m1")
	pressedAgain(t, f, "email", func(run string) string { return "/admin/forms/f0/submissions/m1/runs/" + run + "/again" }, byEmail(0, "m1"))
}

// TestSendingAFreebieAgainIsNotedWheneverTheProgramIsKilled is the same for "Send again" of "Who got it".
func TestSendingAFreebieAgainIsNotedWheneverTheProgramIsKilled(t *testing.T) { // ACT-AC38, ACT-AC14, E5, E58
	t.Parallel()
	f := newFolder(t, 1)
	f.fills(0, func(s *store.Store) error {
		return s.SaveFreebie(store.Freebie{FormID: "f0", Link: "https://boxworks.example/guide", Name: "The guide", Subject: "Your guide", Text: "Here it is."}, nil)
	})
	f.comes(0, 9, night.Add(-day), "m1")
	pressedAgain(t, f, "freebie", func(string) string { return "/admin/forms/f0/freebie/recipients/m1/again" }, []string{"email zz-visitor@example.org Your guide"})
}

// pressedAgain has the one step of this kind of organization 0 be given up, and pressed once more by a
// program that is killed at each of its steps. at is where the press goes, and once is what that one try
// tells.
func pressedAgain(t *testing.T, f *folder, kind string, at func(run string) string, once []string) {
	t.Helper()
	f.allows(0, 9)
	ofIt := " FROM runs WHERE kind = '" + kind + "'"
	f.sql(0, "UPDATE runs SET state = 'failed', why = 'tries', tries = 5, said = 'It was not taken', ended_at = '2026-12-21 04:20:00' WHERE kind = '"+kind+"'")
	run := f.list(0, "SELECT id"+ofIt)
	var pressed, notBegun atomic.Int64
	t.Cleanup(func() {
		if pressed.Load() == 0 || notBegun.Load() == 0 {
			t.Errorf("it was killed %d times after the press was kept, and %d times before the try was begun, so this tests little", pressed.Load(), notBegun.Load())
		}
	})
	killedAtEach(t, f, func(r *running) {
		r.meetsWith(0, at(run), nil, r.asServed)
	}, func(t *testing.T, f *left) {
		was := f.list(0, "SELECT state || CASE claimed_until WHEN '' THEN '' ELSE ', begun' END"+ofIt)
		if strings.HasPrefix(was, "waits") {
			pressed.Add(1)
			if f.notes() != "1" {
				t.Errorf("E58 the step that was pressed waits, and nobody is noted to have one")
			}
		}
		before := len(f.asTold())
		f.later(night.Add(store.ClaimedFor + time.Minute))
		r := f.starts(setup{})
		r.SendMail(context.Background())
		r.settled()
		is, told := f.list(0, "SELECT state"+ofIt), f.asTold()
		switch was {
		case "failed": // the press was not kept: it has its button still
			if is != "failed" || len(told) != before {
				t.Errorf("ACT-AC13 of a press that was not kept the step is %s, and these were told: %v", is, told)
			}
		case "waits":
			notBegun.Add(1)
			if is != "done" || !slices.Equal(told, once) {
				t.Errorf("E5 killed before the try was begun the step is %s and these were told: %v; want that one try", is, told)
			}
		default: // whether that one try arrived nobody may know, and no other is made by itself
			if is == "waits" || len(told) > 1 {
				t.Errorf("E5 killed as it was %s the step is %s and these were told: %v; want one try at most", was, is, told)
			}
		}
		f.is("ORG-AC30 notes once all is done", f.notes(), "0")
	})
}
