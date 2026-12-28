package cli

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
)

// haltsOften, when it is set, makes this test binary a program that does nothing but halt itself.
const haltsOften = "CLI_TEST_HALTS_OFTEN"

// haltsAllTheTime goes on for another length each time, so that some of its halts come at the very
// moment of the test's.
func haltsAllTheTime() error {
	for n := range 3000 {
		for began := time.Now(); time.Since(began) < time.Duration(n%300)*time.Microsecond; {
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGSTOP); err != nil {
			return err
		}
	}
	return nil
}

// TestACommandThatHaltsItselfComesToItsEnd, also where a test halts it at the same moment: a backup
// stood still so for as long as the test waited, and nothing was wrong with it (T29 of phase 3).
func TestACommandThatHaltsItselfComesToItsEnd(t *testing.T) { // ORG-AC31
	t.Parallel()
	for n := range 4 { // it is a matter of chance, which one alone may miss
		t.Run(fmt.Sprint("number ", n+1), func(t *testing.T) {
			t.Parallel()
			p := beginsWith(t, []string{haltsOften + "=1"})
			p.halts([]string{t.TempDir()}, func() bool { return true })
			if out, errOut, code := p.said(); code != 0 {
				t.Errorf("it ended with %d, %q and %q", code, out, errOut)
			}
		})
	}
}
