package store

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// There is one turn to write to a data file, and whoever only reads waits for nobody's.

// changesData is a statement that changes what is stored.
var changesData = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE|REPLACE|CREATE|DROP|ALTER)\b`)

// takesItToHold are what takes the turn before it changes anything, each with why.
var takesItToHold = map[string]string{
	"../service Main.BeginPutBack": "nobody writes until the copy is put back, which others of its methods do",
	". Store.write":                "it is the turn",
	"../service Main.write":        "it is the turn",
}

// TestWhatOnlyReadsTakesNoTurnToWrite is asked of the code of both databases, so that a new one
// is asked too.
func TestWhatOnlyReadsTakesNoTurnToWrite(t *testing.T) { // T32, ORG-AC30
	t.Parallel()
	writers := 0
	for _, dir := range []string{".", "../service"} {
		for name, does := range astcheck.Within(t, dir) {
			if !does.Calls["write"] && !does.Calls["Write"] && !does.Calls["Begin"] {
				continue
			}
			writers++
			if takesItToHold[dir+" "+name] == "" && !slices.ContainsFunc(does.Texts, changesData.MatchString) {
				t.Errorf("%s in %s takes the turn to write and changes nothing: it waits for every write of another", name, dir)
			}
		}
	}
	if writers < 50 {
		t.Fatalf("only %d take the turn to write, so this no longer sees how that is done", writers)
	}
}

func TestWhomFormsTellIsReadWhileAnotherWrites(t *testing.T) { // ORG-AC14, ORG-AC30
	t.Parallel()
	b, path := inFile(t)
	b.has("f1", mailTo)
	letGo := dbfail.HoldTurn(t, path)
	defer letGo()
	var all []Form
	var err error
	over := make(chan struct{})
	go func() { defer close(over); all, err = b.FormsTellingAny([]string{"ada@example.com"}) }()
	support.Within(t, support.Hangs, over, "the forms that write to one address")
	if err != nil || len(all) != 1 || all[0].ID != "f1" {
		t.Errorf("while another has the turn to write there are %+v, %v; want the one form", all, err)
	}
}

// TestAClockThatIsSetBackBringsNoTryForward: as a computer does by a second or by minutes. The
// longest wait between two tries is six hours. A time that no right clock named holds up nothing.
func TestAClockThatIsSetBackBringsNoTryForward(t *testing.T) { // ACT-AC12, E4
	t.Parallel()
	const longest = 6 * time.Hour
	for by, due := range map[time.Duration]bool{
		0: false, time.Second: false, time.Minute: false, 30 * time.Minute: false,
		-longest: true, 24*time.Hour - longest: true,
	} {
		t.Run(by.String(), func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.has("f1", mailTo)
			b.comes("m1", 9)
			run := b.claims("m1", StepEmail)
			b.must(b.RunFailed(run.ID, "", "It did not answer", b.now, b.now.Add(longest)))
			b.now = b.now.Add(-by)
			want := map[bool]string{true: "m1 email"}[due]
			b.want("ACT-AC12 due with the clock set back by "+by.String(), b.due(), want)
			if is := b.runOf("m1", StepEmail).Due(b.now); is != due {
				t.Errorf("ACT-AC12 with the clock set back by %v it says of itself that it is due: %v", by, is)
			}
			_, _, mine, err := b.ClaimRun(run.ID, b.now)
			b.must(err)
			b.want("ACT-AC12 to be had with the clock set back by "+by.String(), mine, due)
		})
	}
}
