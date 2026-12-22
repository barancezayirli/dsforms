package main

import "net/http"

// How long things may take, as time.ParseDuration reads it. They are text, and not
// constants, only so that a test can link the program with times of its own (-X).
// No setting changes them.
var (
	stopWithin    = "8s"  // to finish what is under way; Docker waits 10
	headersWithin = "10s" // for the headers of a request
	idleWithin    = "2m"  // for a connection without a request
	postWithin    = "5m"  // for the body of every post but the upload of a backup and /mcp
)

// newServer is the server for these routes, with how long a connection may take.
func newServer(routes http.Handler) *http.Server { panic("todo") }
