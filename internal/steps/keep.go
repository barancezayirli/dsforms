package steps

import "time"

// Claim is what writing down what came of something that is claimed is held to.
type Claim struct {
	Until  time.Time // when the claim ends
	Now    func() time.Time
	Halted func() bool     // says that no more is to be done; nil is never
	End    <-chan struct{} // ends the waiting; nil ends none
	Failed func(err error) // is told the first failure; nil is nobody
}

// Keep writes down what came of a claimed try, and tries again while the claim lasts, as
// another may have the turn to write for long: what says nothing is done again. Of what was
// done that would be twice, so done has it written however the write fails. Anything else is
// tried again only where it failed after a wait, as a write does that did not get its turn:
// what fails at once is not mended by asking. The waits grow. It says how the last write went.
func (c Claim) Keep(done bool, write func() error) error {
	began := time.Now()
	err := write()
	if err != nil && c.Failed != nil {
		c.Failed(err)
	}
	for wait := time.Second; err != nil && (done || time.Since(began) >= aTurn); wait = min(2*wait, longestWait) {
		if !c.Now().Add(wait).Before(c.Until) || c.Halted != nil && c.Halted() {
			return err
		}
		select {
		case <-time.After(wait):
		case <-c.End:
			return err
		}
		began = time.Now()
		err = write()
	}
	return err
}
