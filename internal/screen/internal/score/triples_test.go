package score

import "testing"

// The table is read by position: one of another size was made for another
// layout, and reading it would panic on a submission.
func TestTheTableOfTriplesHasEveryEntry(t *testing.T) { // GRD-R23
	t.Parallel()
	if len(triples) != TripleBytes {
		t.Fatalf("triples.bin is %d bytes, want %d", len(triples), TripleBytes)
	}
}
