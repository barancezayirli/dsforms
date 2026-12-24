package underway_test

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/underway"
)

// waiting is how much is under way now, of every kind.
func waiting(w *underway.Work) map[string]int {
	now, cancel := context.WithCancel(context.Background())
	cancel()
	return w.Wait(now)
}

// TestOneWriteWaitsForAnyNumberOfKeys, and writes the newest value of each.
func TestOneWriteWaitsForAnyNumberOfKeys(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	var work underway.Work
	var all underway.Gathered[string, int]
	turn, wrote := make(chan struct{}), make(chan map[string]int, 500)
	write := func(take func() map[string]int) {
		<-turn
		wrote <- take()
	}
	want := map[string]int{}
	for value := 1; value <= 4; value++ {
		for n := range 100 {
			key := fmt.Sprint("organization ", n)
			all.Later(&work, "count", key, value, write)
			want[key] = value
		}
	}
	if left := waiting(&work); !maps.Equal(left, map[string]int{"count": 1}) {
		t.Errorf("ORG-AC30 after 400 values of 100 keys these are under way: %v, want one write", left)
	}
	close(turn)
	done(t, &work)
	if got := <-wrote; !maps.Equal(got, want) || len(wrote) != 0 {
		t.Errorf("ORG-AC30 written are %v and %d writes more, want the newest of each key, once", got, len(wrote))
	}
}

// TestWhatComesAfterTheTurnGoesWithTheNextWrite: the write that has its turn has what it took,
// and one more has all that comes meanwhile.
func TestWhatComesAfterTheTurnGoesWithTheNextWrite(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	var work underway.Work
	var all underway.Gathered[string, int]
	took, goOn, wrote := make(chan struct{}), make(chan struct{}), make(chan map[string]int, 100)
	all.Later(&work, "count", "a", 1, func(take func() map[string]int) {
		got := take()
		close(took)
		<-goOn
		wrote <- got
	})
	<-took
	next := func(take func() map[string]int) {
		<-goOn
		wrote <- take()
	}
	for value := 2; value <= 9; value++ {
		all.Later(&work, "count", "a", value, next)
		all.Later(&work, "count", "b", value, next)
	}
	if n := waiting(&work)["count"]; n > 2 {
		t.Errorf("ORG-AC30 while one is written %d are under way, want one more", n)
	}
	close(goOn)
	done(t, &work)
	if len(wrote) != 2 {
		t.Fatalf("ORG-AC30 there were %d writes, want two", len(wrote))
	}
	first, second := <-wrote, <-wrote
	if len(first) != 1 {
		first, second = second, first
	}
	if !maps.Equal(first, map[string]int{"a": 1}) || !maps.Equal(second, map[string]int{"a": 9, "b": 9}) {
		t.Errorf("E4 written are %v and %v, want what there was at each turn", first, second)
	}
}

// TestAWriteOfManyThatFailsKeepsNoLaterOne: it got no turn, or broke before or after it asked.
func TestAWriteOfManyThatFailsKeepsNoLaterOne(t *testing.T) { // ORG-AC30, E15
	t.Parallel()
	for what, fails := range map[string]func(take func() map[string]int){
		"it gives up":           func(func() map[string]int) {},
		"it breaks":             func(func() map[string]int) { panic("broken") },
		"it breaks as it wrote": func(take func() map[string]int) { take(); panic("broken") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var work underway.Work
			var all underway.Gathered[string, int]
			all.Later(&work, "count", "a", 1, fails)
			done(t, &work)
			for value := 2; value <= 3; value++ { // each after the one before it
				wrote := make(chan map[string]int, 10)
				all.Later(&work, "count", "b", value, func(take func() map[string]int) { wrote <- take() })
				done(t, &work)
				if len(wrote) != 1 {
					t.Fatalf("E15 the next had %d writes, want one", len(wrote))
				}
				// What was not written may come along, and then as it was.
				got := <-wrote
				if a, came := got["a"]; got["b"] != value || came && a != 1 {
					t.Errorf("E15 the next wrote %v, want b as %d", got, value)
				}
			}
		})
	}
}

// TestAStopWaitsForWhatIsGathered: also for what comes after the stop has begun, as the last
// request that is answered may bring it.
func TestAStopWaitsForWhatIsGathered(t *testing.T) { // E13
	t.Parallel()
	var work underway.Work
	var all underway.Gathered[string, int]
	turn := make(chan struct{})
	var mu sync.Mutex
	wrote := map[string]int{}
	write := func(take func() map[string]int) {
		<-turn
		mu.Lock()
		defer mu.Unlock()
		maps.Copy(wrote, take())
	}
	all.Later(&work, "count", "a", 1, write)
	work.Stop()
	all.Later(&work, "count", "b", 2, write)
	if left := waiting(&work); left["count"] == 0 {
		t.Errorf("E13 a stop would end now, with nothing written: %v", left)
	}
	close(turn)
	done(t, &work)
	if want := map[string]int{"a": 1, "b": 2}; !maps.Equal(wrote, want) {
		t.Errorf("E13 after the stop %v is written, want %v", wrote, want)
	}
}

// TestNoValueIsLostAndNoneGoesBack: many come at once, each key's in order, and each write
// takes them at a moment of its own.
func TestNoValueIsLostAndNoneGoesBack(t *testing.T) { // ORG-AC30, ORG-R12
	t.Parallel()
	const keys, values = 20, 200
	var work underway.Work
	var all underway.Gathered[int, int]
	var turn sync.Mutex // one writes at a time, as a database has it
	newest := map[int]int{}
	write := func(take func() map[int]int) {
		turn.Lock()
		defer turn.Unlock()
		for key, value := range take() {
			if value < newest[key] {
				t.Errorf("ORG-R12 of key %d %d is written after %d", key, value, newest[key])
			}
			newest[key] = value
		}
	}
	var come sync.WaitGroup
	for key := range keys {
		come.Go(func() {
			for value := 1; value <= values; value++ {
				all.Later(&work, "count", key, value, write)
			}
		})
	}
	come.Wait()
	done(t, &work)
	for key := range keys {
		if newest[key] != values {
			t.Errorf("ORG-R12 of key %d %d is written last, want %d", key, newest[key], values)
		}
	}
}
