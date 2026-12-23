package handler

import "github.com/barancezayirli/formward/internal/store"

// Limits is what an organization may do now. Every handler that lets something in, gives it
// back or has it made asks here, at each request, and so does an agent's tool
// (mcpserver.Limits). Whoever makes the program says which it is: a handler without one is
// broken, and never without limits.
type Limits interface {
	// Allowance is what holds for a message or a sign-up that comes in now, or is given back.
	// Where that can't be read it is the zero one: it takes nothing in and loses nothing.
	Allowance() store.Allowance
}

// NoLimits is an install's: nothing waits, nothing is hidden, and all that is asked for is made.
type NoLimits struct{}

// Allowance has no limit.
func (NoLimits) Allowance() store.Allowance { panic("todo") }
