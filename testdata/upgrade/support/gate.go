package support

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Gate holds up everything that comes to one step, so that a test knows how many get there
// at the same moment. Shut is a new one; once Rush has opened it nobody is held up again.
type Gate struct {
	came atomic.Int32
	open chan struct{}
}

// Shut is a gate that holds up whoever comes.
func Shut() *Gate { return &Gate{open: make(chan struct{})} }

// Pass is what the step begins with.
func (g *Gate) Pass() {
	g.came.Add(1)
	<-g.open
}

// Rush does n things at once, waits until each has come to the step or is over without, and
// then lets all go on. It gives how many came to the step while it was shut.
func (g *Gate) Rush(n int, do func(n int)) (came int, err error) {
	var over atomic.Int32
	var all sync.WaitGroup
	for i := range n {
		all.Go(func() {
			do(i)
			over.Add(1)
		})
	}
	err = Until(fmt.Sprintf("%d at once to come to the step, or to end", n), func() (bool, string, error) {
		held, ended := int(g.came.Load()), int(over.Load())
		return held+ended == n, fmt.Sprintf("%d came to it, %d ended", held, ended), nil
	})
	came = int(g.came.Load())
	close(g.open)
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Minute):
		return came, fmt.Errorf("a minute after the step was free, only %d of %d ended", over.Load(), n)
	}
	return came, err
}
