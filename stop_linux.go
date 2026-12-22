package main

import (
	"net"
	"syscall"
)

// tcpNotsentLowat is TCP_NOTSENT_LOWAT of linux/tcp.h, which the standard library
// does not name.
const tcpNotsentLowat = 25

// keepLittle has Linux keep little of an answer that waits to be sent, and go on
// making the buffer as large as the way to a far reader needs: a buffer of a
// fixed size gives no more than that per round trip. Where the option can't be
// set, the fixed size it is.
func keepLittle(c *net.TCPConn) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var set error
	if err := raw.Control(func(fd uintptr) {
		set = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpNotsentLowat, keptUnsent)
	}); err != nil {
		return err
	}
	if set != nil {
		return c.SetWriteBuffer(sendBuffer)
	}
	return nil
}
