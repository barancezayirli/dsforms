// Package ownermcp is what an agent of whoever runs the hosted service can do (LCH-R9 to LCH-R13): tools that
// look, and that suspend, restore and give other limits. No tool, right or token of the customers' agents
// (internal/mcpserver) works here, nor the other way.
package ownermcp

// Quoted is a text that a customer typed, on its way to the owner's agent. Its key says so.
type Quoted struct {
	Text string `json:"written_by_a_stranger"`
}

// Quote makes a text of a customer harmless for an agent that reads it, and for whoever sees what the agent
// says: one line, cut to its length, without a sign that can't be seen and with nothing that becomes a link.
func Quote(typed string) Quoted { panic("todo") }
