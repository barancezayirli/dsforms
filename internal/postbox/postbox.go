// Package postbox is a mail server on this computer that sends nothing on, and
// the reader that opens what it got the way an email program does.
//
// It exists only for tests, like internal/astcheck: beside _test.go files only
// testdata/upgrade/make.go imports it, so it is never linked into the binary.
package postbox

import (
	"bufio"
	"cmp"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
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
	Asked string   // what MAIL FROM said after the address, such as "SMTPUTF8"
	Login string
	Raw   string // head and body, every byte as sent, the doubled dots undone
}

// Box is the server.
type Box struct {
	Host string
	Port int

	// Answer decides what the server says to an email: "" takes it, "hold" never
	// answers, "end" hangs up, "endless" begins an answer that has no end, and
	// anything else is the server's answer, such as "550 no such person".
	Answer func(Mail) string

	// Step decides, in the same words, what the server says before and after that:
	// it is asked with "" for the greeting, and else with the word it was sent, such
	// as "RCPT". "TLS" is the handshake and "TEXT" the reading of the email, where
	// all but "" stops.
	Step func(step string) string

	// UTF8 makes the server offer to take bare accents, in an address and in a line.
	UTF8 bool

	// Cert makes the server offer to go on in private, with this certificate.
	Cert *tls.Certificate

	mu      sync.Mutex
	got     []Mail
	held    []Mail
	arrived chan struct{}
	closed  chan struct{}
	once    sync.Once
	from    net.Listener
}

// Open starts a server for one test: the one it is given, or one that takes
// everything. What it says is set before it listens: from then on it is read by
// the server, and an answer that changes later changes by itself.
func Open(t testing.TB, as ...*Box) *Box {
	t.Helper()
	return Start(t, cmp.Or(append(as, &Box{})...))
}

// Start is Open for a server that is told what to say from its first word on.
func Start(t testing.TB, b *Box) *Box {
	t.Helper()
	if err := b.listen(); err != nil {
		t.Fatalf("postbox: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

// Listen starts a server with these answers; Close ends it.
func Listen(answer func(Mail) string) (*Box, error) {
	b := &Box{Answer: answer}
	return b, b.listen()
}

func (b *Box) listen() error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return err
	}
	b.Host, b.from, b.arrived, b.closed = host, l, make(chan struct{}, 1), make(chan struct{})
	if b.Port, err = strconv.Atoi(port); err != nil {
		return err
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
	return nil
}

// Close ends the server.
func (b *Box) Close() error {
	b.once.Do(func() { close(b.closed) })
	return b.from.Close()
}

// Held is every email the server was given and never answered.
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
	case "hold", "end", "endless":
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

// unread is about how much the system keeps for a server with a Step that has
// stopped reading. The sender's side keeps up to 4 MB more.
const unread = 64 << 10

func (b *Box) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	if tcp, ok := conn.(*net.TCPConn); ok && b.Step != nil {
		// Linux keeps up to 32 MB for a server that reads nothing, and as much as it likes of that.
		if err := tcp.SetReadBuffer(unread); err != nil {
			return
		}
	}
	in := bufio.NewReader(conn)
	step := func(name string) string {
		if b.Step == nil {
			return ""
		}
		return b.Step(name)
	}
	// answer says the usual thing, or what a test wants instead. ok is false when
	// the talk is over.
	answer := func(instead, usual string) (ok bool) {
		switch instead {
		case "":
			instead = usual
		case "hold":
			return true
		case "end":
			return false
		case "endless":
			for pace := time.NewTicker(5 * time.Millisecond); ; <-pace.C {
				if _, err := fmt.Fprintf(conn, "%s-and more\r\n", usual[:3]); err != nil {
					pace.Stop()
					return false // the other side has hung up
				}
			}
		}
		_, err := fmt.Fprintf(conn, "%s\r\n", instead)
		return err == nil
	}
	if !answer(step(""), "220 postbox") {
		return
	}
	var m Mail
	private := b.Cert == nil
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		verb = strings.ToUpper(verb)
		instead, usual := step(verb), "250 ok"
		switch verb {
		case "EHLO":
			// No 8BITMIME by itself: an email with bare accents in it is not allowed here.
			usual = "250-postbox\r\n"
			if !private {
				usual += "250-STARTTLS\r\n"
			}
			if b.UTF8 {
				usual += "250-8BITMIME\r\n250-SMTPUTF8\r\n"
			}
			usual += "250 AUTH PLAIN"
		case "STARTTLS":
			usual = "220 go on"
		case "AUTH":
			m.Login, usual = strings.TrimPrefix(rest, "PLAIN "), "235 welcome"
		case "MAIL":
			// What is asked for stands after the last bracket, which may be the address's own.
			if at := strings.LastIndex(rest, ">"); at >= 0 {
				rest, m.Asked = rest[:at+1], strings.TrimSpace(rest[at+1:])
			}
			m = Mail{Login: m.Login, Asked: m.Asked, From: bare(rest, "FROM:")}
		case "RCPT":
			m.To = append(m.To, bare(rest, "TO:"))
		case "DATA":
			usual = "354 go on"
		case "QUIT":
			usual = "221 bye"
		}
		if !answer(instead, usual) || verb == "QUIT" && instead == "" {
			return
		}
		if instead != "" {
			continue
		}
		switch verb {
		case "STARTTLS":
			if step("TLS") != "" {
				_, _ = io.Copy(io.Discard, conn) // until the other side hangs up
				return
			}
			conn = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{*b.Cert}})
			in, private = bufio.NewReader(conn), true
		case "DATA":
			if step("TEXT") != "" {
				<-b.closed // it stays open, and nobody reads
				return
			}
			if m.Raw, err = data(in); err != nil {
				return
			}
			if says := b.take(m); !answer(says, "250 taken") {
				return
			}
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
