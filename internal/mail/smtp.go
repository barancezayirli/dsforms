package mail

// The talk with the mail server. It is Go's smtp.SendMail, with a time limit on
// each step, and telling an email that was refused from one that may have arrived.

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"
)

const (
	stepLimit    = 30 * time.Second
	confirmLimit = 5 * time.Minute
	// mostRead is more than any server says in one talk.
	mostRead = 1 << 20
)

// limits are the ones that count for m.
func (m *Mailer) limits() Limits {
	l := m.Limits
	if l.Step == 0 {
		l.Step = stepLimit
	}
	if l.Confirm == 0 {
		l.Confirm = confirmLimit
	}
	return l
}

const notConfirmed = "The mail server did not confirm this email, so it may have arrived."

// unconfirmed is an email that was handed over whole and never answered. It may
// have arrived, so it is not sent again.
type unconfirmed struct{ cause error }

func (u unconfirmed) Error() string { return fmt.Sprintf("%s (%v)", notConfirmed, u.cause) }
func (u unconfirmed) Unwrap() error { return u.cause }

// Unconfirmed is the reason as a person reads it. Who sends asks for this method
// to know that the email may have arrived.
func (u unconfirmed) Unconfirmed() string { return notConfirmed }

// bounded stops reading a server that says more than any has reason to.
type bounded struct {
	net.Conn
	left int
	// helo says that the server only knew the oldest greeting, which has no
	// logins. smtp.Client doesn't tell.
	helo bool
}

func (b *bounded) Write(p []byte) (int, error) {
	b.helo = b.helo || bytes.HasPrefix(p, []byte("HELO "))
	return b.Conn.Write(p)
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errors.New("the mail server said too much")
	}
	n, err := b.Conn.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

// deliver hands one email to the server. A limit is for a whole step, however
// much the server says in it.
func (m *Mailer) deliver(from, to string, msg []byte) error {
	limits := m.limits()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(m.Host, strconv.Itoa(m.Port)), limits.Step)
	if err != nil {
		return fmt.Errorf("reach the mail server: %w", err)
	}
	defer conn.Close()
	within := func(d time.Duration) error { return conn.SetDeadline(time.Now().Add(d)) }
	step := func(name string, do func() error) error {
		if err := within(limits.Step); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := do(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}

	talk := &bounded{Conn: conn, left: mostRead}
	var c *smtp.Client
	if err := step("greeting", func() error {
		c, err = smtp.NewClient(talk, m.Host)
		return err
	}); err != nil {
		return err
	}
	if err := step("hello", func() error { return c.Hello("localhost") }); err != nil {
		return err
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := step("start TLS", func() error { return c.StartTLS(&tls.Config{ServerName: m.Host}) }); err != nil {
			return err
		}
	}
	// No login without credentials (e.g. Mailpit for development), nor with a
	// server that only knows HELO, as in smtp.SendMail.
	if m.User != "" && m.Pass != "" && !talk.helo {
		if err := step("log in", func() error {
			if ok, _ := c.Extension("AUTH"); !ok {
				return errors.New("smtp: server doesn't support AUTH")
			}
			return c.Auth(smtp.PlainAuth("", m.User, m.Pass, m.Host))
		}); err != nil {
			return err
		}
	}
	if err := step("MAIL", func() error { return c.Mail(from) }); err != nil {
		return err
	}
	if err := step("RCPT", func() error { return c.Rcpt(to) }); err != nil {
		return err
	}
	var text io.WriteCloser
	if err := step("data", func() error { text, err = c.Data(); return err }); err != nil {
		return err
	}
	if err := step("text", func() error {
		if _, err := text.Write(msg); err != nil {
			return err
		}
		return c.Text.W.Flush()
	}); err != nil {
		return err
	}
	// Only the closing dot is left. From here on the server may have the email.
	if err := within(limits.Confirm); err != nil {
		return fmt.Errorf("end of text: %w", err)
	}
	if err := text.Close(); err != nil {
		var refused *textproto.Error
		if errors.As(err, &refused) {
			return fmt.Errorf("the mail server refused the email: %w", err)
		}
		return unconfirmed{cause: err}
	}
	// It is sent, however the talk ends.
	_ = step("quit", c.Quit)
	return nil
}
