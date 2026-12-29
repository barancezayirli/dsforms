package mail

// The talk with the mail server. It is Go's smtp.SendMail, with a time limit on
// each step, and telling an email that was refused from one that may have arrived.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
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

const notConfirmed = store.ReasonUnconfirmed

// unconfirmed is an email that was handed over whole and never answered. It may
// have arrived, so it is not sent again.
type unconfirmed struct{ cause error }

func (u unconfirmed) Error() string { return fmt.Sprintf("%s (%v)", notConfirmed, u.cause) }
func (u unconfirmed) Unwrap() error { return u.cause }

// Unconfirmed is the reason as a person reads it. Who sends asks for this method
// to know that the email may have arrived.
func (u unconfirmed) Unconfirmed() string { return notConfirmed }

// errLogin is a login that the server said no to.
var errLogin = errors.New("the mail server refused the login")

// beforeAddress is what went wrong before the server was told whom an email is for. A no from
// that part of the talk is about us, such as a password that was changed, and never about the
// address: who reads it for steps.Result asks for BeforeTheAddress.
type beforeAddress struct{ cause error }

func (b beforeAddress) Error() string { return b.cause.Error() }
func (b beforeAddress) Unwrap() error { return b.cause }

// BeforeTheAddress is what the owner is told of it, or "" for the usual words.
func (b beforeAddress) BeforeTheAddress() string {
	if errors.Is(b.cause, errLogin) {
		return steps.SaidLoginRefused
	}
	return ""
}

// bounded stops reading a server that says more than any has reason to.
type bounded struct {
	net.Conn
	left int
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errors.New("the mail server said too much")
	}
	n, err := b.Conn.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

// logIn logs in, and says in plain words why it could not.
func logIn(c *smtp.Client, auth smtp.Auth) error {
	if ok, _ := c.Extension("AUTH"); !ok {
		return errors.New("the mail server takes no login")
	}
	err := c.Auth(auth)
	var answer *textproto.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &answer):
		return fmt.Errorf("%w: %w", errLogin, err)
	// smtp.PlainAuth has no value of its own for this.
	case err.Error() == "unencrypted connection":
		return fmt.Errorf("the line to the mail server is not encrypted, so the login is not sent: %w", err)
	}
	return fmt.Errorf("the login did not finish: %w", err)
}

// deliver hands one email to the server. A limit is for a whole step, however
// much the server says in it.
//
// Until ends the talk. The error is then context.Canceled, and says as any other
// whether the email may have arrived.
func (m *Mailer) deliver(from, to string, msg []byte) (err error) {
	limits := m.limits()
	until := m.Until
	if until == nil {
		until = context.Background()
	}
	told := false // the server was told whom it is for
	defer func() {
		if err != nil && !told {
			err = beforeAddress{err}
		}
		if err != nil && until.Err() != nil {
			err = fmt.Errorf("%w: %w", until.Err(), err)
		}
	}()
	dialer := net.Dialer{Timeout: limits.Step}
	conn, err := dialer.DialContext(until, "tcp", net.JoinHostPort(m.Host, strconv.Itoa(m.Port)))
	if err != nil {
		return fmt.Errorf("reach the mail server: %w", err)
	}
	defer conn.Close()
	// Closing ends whatever the talk waits for.
	defer context.AfterFunc(until, func() { _ = conn.Close() })()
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

	var c *smtp.Client
	if err := step("greeting", func() error {
		c, err = smtp.NewClient(&bounded{Conn: conn, left: mostRead}, m.Host)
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
	// Without credentials there is no login (e.g. Mailpit for development). With
	// them, the server is told nothing of an email before it took the login.
	if m.User != "" && m.Pass != "" {
		if err := within(limits.Step); err != nil {
			return fmt.Errorf("log in: %w", err)
		}
		if err := logIn(c, smtp.PlainAuth("", m.User, m.Pass, m.Host)); err != nil {
			return err
		}
	}
	if err := step("MAIL", func() error { return c.Mail(from) }); err != nil {
		return err
	}
	told = true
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
		switch {
		case !errors.As(err, &refused):
			return unconfirmed{cause: err}
		// net/smtp takes only 250 for a yes, and every 2xx is one.
		case refused.Code < 200 || refused.Code > 299:
			return fmt.Errorf("the mail server refused the email: %w", err)
		}
	}
	// It is sent, however the talk ends.
	_ = step("quit", c.Quit)
	return nil
}
