package main

import (
	"go/ast"
	"reflect"
	"testing"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// TestAnInstallAndTheServiceDoEveryKindOfAStep: one function says who does each kind, and both make
// their runners with it, giving it all that it takes. A kind that needs something new is a field of
// handler.Doing, and this fails until both give it.
func TestAnInstallAndTheServiceDoEveryKindOfAStep(t *testing.T) { // T37, ACT-R11
	t.Parallel()
	does := handler.NewStepRunner(whomItTells{}, itsChat{},
		handler.Doing{Waitlists: handler.WaitlistDoer{Store: new(store.Store)}}, nil, handler.NoLimits{}, new(underway.Work), false).Do
	for _, kind := range theKinds {
		if kind.kind != store.StepPage && does[string(kind.kind)] == nil {
			t.Errorf("nobody does a step of the kind %s", kind.kind)
		}
	}
	files := everyFile(t)
	for _, path := range []string{"routes.go", "internal/hosted/background.go"} {
		given := map[string]bool{} // "Doing.Waitlists": the field of a literal of that type
		ast.Inspect(files[path], func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if of, ok := lit.Type.(*ast.SelectorExpr); ok {
					for _, e := range lit.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							given[of.Sel.Name+"."+kv.Key.(*ast.Ident).Name] = true
						}
					}
				}
			}
			return true
		})
		taken := []reflect.Type{reflect.TypeFor[handler.Doing]()}
		for i := 0; i < len(taken); i++ {
			for _, field := range reflect.VisibleFields(taken[i]) {
				if !given[taken[i].Name()+"."+field.Name] {
					t.Errorf("%s makes its runner without %s of handler.%s", path, field.Name, taken[i].Name())
				}
				if field.Type.Kind() == reflect.Struct {
					taken = append(taken, field.Type) // a doer: all that it takes too
				}
			}
		}
	}
}
