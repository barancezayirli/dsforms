//go:build !linux

package main

import "net"

// keepLittle gives the buffer a fixed size, which is all there is to say here.
func keepLittle(c *net.TCPConn) error { return c.SetWriteBuffer(sendBuffer) }
