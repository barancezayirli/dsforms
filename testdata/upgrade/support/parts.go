package support

import (
	"sync/atomic"
	"testing"
)

// WhenAllRan has a test look, once its parts are done, at what they came to together, such as
// how much was tried. Each part says that it ran. Where one was run alone (-run) there is
// nothing to add up, and where one has failed the sum says nothing new.
func WhenAllRan(t testing.TB, parts int, look func()) (ran func()) {
	var n atomic.Int32
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		if n := int(n.Load()); n < parts {
			t.Logf("ran %d of %d parts, so what they come to together was not looked at", n, parts)
			return
		}
		look()
	})
	return func() { n.Add(1) }
}
