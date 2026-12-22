package main

import (
	"net"
	"syscall"
	"testing"
	"time"
)

// TestLinuxGoesOnTuningAConnection: with a buffer of a fixed size a reader far away
// gets no more than that per round trip. Linux makes the buffer as large as the way
// needs, unless a program sets a size; SO_BUF_LOCK says whether one did.
func TestLinuxGoesOnTuningAConnection(t *testing.T) { // F7, U2
	t.Parallel()
	const (
		soBufLock   = 72 // asm-generic/socket.h, since Linux 5.14
		sendsLocked = 1  // SOCK_SNDBUF_LOCK
	)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dial(t, "http://"+l.Addr().String())
	conn, err := paced{l, time.Minute}.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("x")); err != nil { // should it be set only then
		t.Fatal(err)
	}
	raw, err := conn.(*pacedConn).Conn.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var lock int
	var got error
	if err := raw.Control(func(fd uintptr) { lock, got = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, soBufLock) }); err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("this Linux doesn't say who sets the size: %v", got)
	}
	if lock&sendsLocked != 0 {
		t.Error("F7 the size of the send buffer is set by the program, so a far reader is slow")
	}
}
