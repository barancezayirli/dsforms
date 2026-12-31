package hosted_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// TestAnEmailOfADeletionThatAnotherSentIsNotSentAgain: a program reads whom to tell, and while its first email is with
// the mail server another program sends the next. The first then comes to that one, which it read before.
func TestAnEmailOfADeletionThatAnotherSentIsNotSentAgain(t *testing.T) { // LCH-R12, design E12
	t.Parallel()
	f := newFolder(t, 2)
	f.tells = true
	f.joins(0, "zz-ben", service.Owner)
	id := f.asksToDelete(service.AskOrganization, f.ids[0])
	first, second := f.starts(setup{}), f.starts(setup{})
	atTheServer, goOn := make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	f.answers(func(line string) error {
		if strings.Contains(line, "zz-ada@people.example") && held.CompareAndSwap(false, true) {
			close(atTheServer)
			<-goOn
		}
		return nil
	})
	f.must(first.DeleteAsked(context.Background(), id, readMark, f.theOwner()))
	<-atTheServer
	second.LookAtChanges(context.Background())
	second.settled()
	close(goOn)
	first.settled()
	f.is("LCH-R12 each owner is told once", strings.Join(f.ofDeletions(), ", "), "zz-ada, zz-ben")
	first.stops()
	second.stops()
}
