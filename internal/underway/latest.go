package underway

// Latest is Gathered with a write of its own for each key, for what is done of one key at a
// time. Its zero value is ready.
type Latest[V any] struct{ each waiting[string, struct{}, V] }

// Later keeps value for key and has write done in work, where it is counted under kind.
// At most one write of a key waits: it asks take for the newest value there is when its
// turn comes, so a value given meanwhile replaces the one before it.
func (l *Latest[V]) Later(work *Work, kind, key string, value V, write func(take func() V)) {
	l.each.later(work, kind, key, struct{}{}, value, func(take func() map[struct{}]V) {
		write(func() V { return take()[struct{}{}] })
	}, false)
}
