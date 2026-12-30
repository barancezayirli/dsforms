package astcheck

import (
	"go/types"
	"maps"
	"slices"
	"testing"
)

// Filled is what can have something of the values of from, those of but aside: the fields of our types, by
// "store.Step.Target", and the functions that are given it, by "handler.tell". The values are fields as
// well, or what a function gives back. What a function of but is given is not followed into it, and what it
// gives back is another text. An error is followed neither: it says what went wrong in the words of whoever
// found it, a server among them. A name that the program has no more fails.
func (p *Program) Filled(t *testing.T, from, but []string) map[string]bool {
	t.Helper()
	fields, functions := map[types.Object]string{}, map[int]string{}
	for _, one := range p.made {
		of := one.(*types.Pointer).Elem().(*types.Named)
		if is, ok := of.Underlying().(*types.Struct); ok {
			for field := range is.Fields() {
				if p.oursToo(field) && fields[field] == "" {
					fields[field] = of.Obj().Pkg().Name() + "." + of.Obj().Name() + "." + field.Name()
				}
			}
		}
	}
	for k, n := range p.ids {
		if fn, ok := k.of.(*types.Func); ok && p.ours(fn) {
			functions[n] = fn.Pkg().Name() + "." + fn.Name()
		}
	}
	// named is what a value is called, and whether it is what a function gives back.
	named := func(k key) (name string, back bool) {
		switch of := k.of.(type) {
		case *types.Var:
			return fields[of], false
		case int:
			return functions[of], k.what == 'r'
		}
		return "", false
	}
	missing := map[string]bool{}
	for _, name := range slices.Concat(from, but) {
		missing[name] = true
	}
	var start, stop []int
	for k, n := range p.ids {
		name, back := named(k)
		if _, field := k.of.(*types.Var); slices.Contains(from, name) && (field || back) {
			start = append(start, n)
			delete(missing, name)
		}
		if slices.Contains(but, name) {
			stop = append(stop, n)
			delete(missing, name)
		}
	}
	for name := range maps.Keys(missing) {
		t.Errorf("astcheck: the program has no %s", name)
	}
	thrown := types.Universe.Lookup("error").Type()
	words := func(t types.Type) bool { return Text(t) && (t == nil || !types.Identical(t, thrown)) }
	all, got := map[string]bool{}, p.Flow(words, stop...).from(start)
	for k, n := range p.ids {
		if name, back := named(k); name != "" && !back {
			if _, has := got[n]; has {
				all[name] = true
			}
		}
	}
	return all
}
