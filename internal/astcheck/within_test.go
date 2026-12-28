package astcheck

import (
	"go/ast"
	"slices"
	"testing"
)

func TestWhatAFunctionDoesIsAllThatItReaches(t *testing.T) {
	t.Parallel()
	all := within([]*ast.File{File(t, `package x
const adds = "INSERT " + into
const into = "INTO t"
type S struct{}
func (s *S) write(do func()) { do() }
func (s *S) Add() { s.write(func() { put(adds) }) }
func (s *S) Read() { s.write(func() { get() }) }
func get() string { return "SELECT 1" }
func put(q string) {}`), File(t, `package x
import "of/y"
func Far(s *S) { near(s) }
func near(s *S) { s.Add(); near(s) }
func byName() { go hand(get) }
func other() T { get := 1; return T{near: y.Far(get)} }
func hand(f func() string) {}`)})
	for name, want := range map[string]struct {
		texts []string
		calls string
	}{
		"S.Add":  {[]string{"INSERT ", "INTO t"}, "put"},
		"S.Read": {[]string{"SELECT 1"}, "write"},
		"Far":    {[]string{"INSERT ", "INTO t"}, "write"},
		"byName": {[]string{"SELECT 1"}, "hand"},
		"other":  {nil, "Far"},
	} {
		got, there := all[name]
		slices.Sort(got.Texts)
		if !there || !slices.Equal(got.Texts, want.texts) || !got.Calls[want.calls] {
			t.Errorf("%s has %q and calls %v, want %q and %q among them", name, got.Texts, got.Calls, want.texts, want.calls)
		}
	}
}
