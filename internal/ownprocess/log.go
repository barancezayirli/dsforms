package ownprocess

import (
	"bytes"
	"log"
	"sync"
	"testing"
)

// The program's log is one for the whole process: a test that reads it is not run
// beside others.

// Said is what was logged. It may be read while something still writes to it.
type Said struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *Said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *Said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// Reset forgets what was said until now.
func (s *Said) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text.Reset()
}

// LogOf is what the program's log says from now on, until the test ends.
func LogOf(t testing.TB) *Said {
	said := &Said{}
	before := log.Writer()
	log.SetOutput(said)
	t.Cleanup(func() { log.SetOutput(before) })
	return said
}

// Logged is what the program's log says while do runs.
func Logged(do func()) string {
	said := &Said{}
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(said)
	do()
	return said.String()
}
