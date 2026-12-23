package dbconn

import (
	"fmt"
	"testing"
	"time"
)

// Writers of one program wait in a queue of ours. Who gives up there never asked
// SQLite, so the error has no code of it.
func TestBusyIsATurnInTheQueueThatDidNotCome(t *testing.T) { // T14-M1
	t.Parallel()
	var line turns
	if err := line.join(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	err := line.join(t.Context(), time.Millisecond)
	if err == nil {
		t.Fatal("two are first in the queue, so this tests nothing")
	}
	for _, err := range []error{err, fmt.Errorf("create submission: begin: %w", err)} {
		if !Busy(err) {
			t.Errorf("T14-M1 %v is not busy", err)
		}
	}
}
