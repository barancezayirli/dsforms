// Package underway knows what the program does in the background, so that a stop
// can wait until it is done.
package underway

import (
	"context"
	"time"
)

// Work is what was begun and is not done. Its zero value is ready to use.
type Work struct{}

// Go does something in the background. A panic in it costs only itself. kind is
// what the log calls it when the program ends before it is done, such as "email".
// It works during a stop too: a request that is answered then has emails to send.
func (w *Work) Go(kind string, do func()) { panic("todo") }

// Every does something again and again, with this long in between, until a stop
// begins. Only a round that has begun is under way.
func (w *Work) Every(kind string, interval time.Duration, do func()) { panic("todo") }

// Stopping is closed when a stop begins.
func (w *Work) Stopping() <-chan struct{} { panic("todo") }

// Stop begins a stop. Again is the same as once.
func (w *Work) Stop() { panic("todo") }

// Wait returns when nothing is under way or ctx ends, and how much of each kind is
// not done.
func (w *Work) Wait(ctx context.Context) (left map[string]int) { panic("todo") }
