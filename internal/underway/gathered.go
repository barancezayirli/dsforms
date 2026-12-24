package underway

// Gathered has the newest value of each key written in the background, all of them by one write
// after another: whatever comes while a write waits for its turn goes with it, so one waits at
// most, however many keys there are. Its zero value is ready.
type Gathered[K comparable, V any] struct{}

// Later keeps value for key and has write done in work, where it is counted under kind. write
// asks take once it has its turn, and take gives the newest value of every key there is by then.
// What comes after that goes with the next write, which one that breaks or gets no turn keeps
// from nothing.
func (g *Gathered[K, V]) Later(work *Work, kind string, key K, value V, write func(take func() map[K]V)) {
	panic("todo")
}
