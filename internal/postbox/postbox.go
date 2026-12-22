// Package postbox is a mail server on this computer that sends nothing on, and
// the reader that opens what it got the way an email program does.
//
// It exists only for tests, like internal/astcheck: beside _test.go files only
// testdata/upgrade/make.go imports it, so it is never linked into the binary.
package postbox

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mail is one email as it came over the wire.
type Mail struct {
	From  string   // what MAIL FROM said, without its brackets
	To    []string // what each RCPT TO said, without its brackets
	Login string
	Raw   string // head and body, every byte as sent, the doubled dots undone
}

// Box is the server.
type Box struct {
	Host string
	Port int

	// Answer decides what the server says to an email: "" takes it, "hold" never
	// answers, and anything else is the server's answer, such as "550 no such
	// person".
	Answer func(Mail) string

	mu      sync.Mutex
	got     []Mail
	held    []Mail
	arrived chan struct{}
	from    net.Listener
}

// Open starts a server for one test.
func Open(t testing.TB) *Box {
	t.Helper()
	b, err := Listen(nil)
	if err != nil {
		t.Fatalf("postbox: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// Listen starts a server with these answers; Close ends it.
func Listen(answer func(Mail) string) (*Box, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return nil, err
	}
	b := &Box{Host: host, Answer: answer, from: l, arrived: make(chan struct{}, 1)}
	if b.Port, err = strconv.Atoi(port); err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return // closed
			}
			go b.serve(conn)
		}
	}()
	return b, nil
}

// Close ends the server.
func (b *Box) Close() error { return b.from.Close() }

// Held is every email the server has never answered.
func (b *Box) Held() []Mail {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.held)
}

// Got is every email that was taken, the oldest first.
func (b *Box) Got() []Mail {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.got)
}

// Wait returns the emails once there are n of them.
func (b *Box) Wait(t testing.TB, n int) []Mail {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		got := b.Got()
		if len(got) >= n {
			return got
		}
		select {
		case <-b.arrived:
		case <-deadline:
			t.Fatalf("postbox: waited for %d emails, last count %d", n, len(got))
		}
	}
}

// Only is the one email there is, opened. More than one, or none, fails.
func (b *Box) Only(t testing.TB) Email {
	t.Helper()
	got := b.Got()
	if len(got) != 1 {
		t.Fatalf("postbox: %d emails arrived, want 1", len(got))
	}
	return got[0].Open(t)
}

func (b *Box) take(m Mail) string {
	says := ""
	if b.Answer != nil {
		says = b.Answer(m)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch says {
	case "":
		b.got = append(b.got, m)
		says = "250 taken"
	case "hold":
		b.held = append(b.held, m)
	default:
		return says
	}
	select {
	case b.arrived <- struct{}{}:
	default:
	}
	return says
}

func (b *Box) serve(conn net.Conn) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	say := func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
	say("220 postbox")
	var m Mail
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			// No 8BITMIME: an email with bare accents in it is not allowed here.
			say("250-postbox\r\n250 AUTH PLAIN")
		case "AUTH":
			m.Login = strings.TrimPrefix(rest, "PLAIN ")
			say("235 welcome")
		case "MAIL":
			m = Mail{Login: m.Login, From: bare(rest, "FROM:")}
			say("250 ok")
		case "RCPT":
			m.To = append(m.To, bare(rest, "TO:"))
			say("250 ok")
		case "DATA":
			say("354 go on")
			if m.Raw, err = data(in); err != nil {
				return
			}
			if says := b.take(m); says != "hold" {
				say(says)
			}
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func bare(rest, word string) string {
	rest = strings.TrimSpace(strings.TrimPrefix(rest, word))
	return strings.TrimSuffix(strings.TrimPrefix(rest, "<"), ">")
}

// data reads up to the line with one dot, changing nothing else: textproto's
// reader would turn the line ends into its own.
func data(in *bufio.Reader) (string, error) {
	var raw strings.Builder
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return "", errors.Join(errors.New("postbox: the email stops in the middle"), err)
		}
		if line == ".\r\n" {
			return raw.String(), nil
		}
		raw.WriteString(strings.TrimPrefix(line, "."))
	}
}
