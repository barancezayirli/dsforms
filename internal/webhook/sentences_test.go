package webhook_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/webhook"
)

// answers is a network where every request ends in one way.
type answers func(*http.Request) (*http.Response, error)

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) { return a(r) }

// TestEachFailureHasItsSentence, word for word as an install has read them since before the
// guard had a package of its own, and nothing else of what the network said.
func TestEachFailureHasItsSentence(t *testing.T) { // ORG-AC28, ORG-AC29, ACT-AC49
	t.Parallel()
	ends := func(err error) answers {
		return func(*http.Request) (*http.Response, error) { return nil, err }
	}
	status := func(code int, to string) answers {
		return func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {to}}, Body: http.NoBody, Request: r}, nil
		}
	}
	from, to := &net.TCPAddr{IP: net.IPv4(10, 1, 2, 3), Port: 40000}, &net.TCPAddr{IP: net.IPv4(93, 184, 215, 14), Port: 80}
	op := func(does string, why error) error {
		return &net.OpError{Op: does, Net: "tcp", Source: from, Addr: to, Err: why}
	}
	for what, tt := range map[string]struct {
		network answers
		want    string
	}{
		"inside":                      {ends(reach.ErrRefused), "the address is not a public one"},
		"our own can't be read":       {ends(reach.ErrUnread), "this computer's own addresses could not be read"},
		"no answer in time":           {ends(context.DeadlineExceeded), "it did not answer in time"},
		"no connection in time":       {ends(op("dial", os.ErrDeadlineExceeded)), "it did not answer in time"},
		"a resolver that is silent":   {ends(&net.DNSError{Err: "i/o timeout", Name: "zz.example", Server: "10.0.0.53:53", IsTimeout: true}), "it did not answer in time"},
		"refused":                     {ends(op("dial", os.NewSyscallError("connect", syscall.ECONNREFUSED))), "connection refused"},
		"no such name":                {ends(&net.DNSError{Err: "no such host", Name: "zz.example", Server: "10.0.0.53:53", IsNotFound: true}), "the server's name was not found"},
		"a resolver in trouble":       {ends(&net.DNSError{Err: "server misbehaving", Name: "zz.example", Server: "10.0.0.53:53"}), "the server's name was not found"},
		"a certificate":               {ends(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), "its certificate is not trusted"},
		"a connection that is cut":    {ends(op("read", os.NewSyscallError("read", syscall.ECONNRESET))), "the address could not be reached"},
		"no way there":                {ends(op("dial", os.NewSyscallError("connect", syscall.EHOSTUNREACH))), "the address could not be reached"},
		"anything else":               {ends(errors.New("zz lookup zz.example on 10.0.0.53:53")), "the address could not be reached"},
		"sent on in circles":          {status(http.StatusTemporaryRedirect, "http://hook.example/again"), "it was passed on to another address too many times"},
		"moved":                       {status(http.StatusMovedPermanently, "http://hook.example/new"), "the address has moved; put the new one here"},
		"another answer than a taken": {status(http.StatusNotFound, ""), "status 404"},
	} {
		for _, format := range []string{"generic", "slack", "discord"} {
			sender := &webhook.Sender{Client: &http.Client{Transport: tt.network}}
			if err := sender.Send(message("http://hook.example/zz", format)); err == nil || err.Error() != "send webhook: "+tt.want {
				t.Errorf("ORG-AC29 %s, %s: it says %v, want %q", what, format, err, "send webhook: "+tt.want)
			}
		}
	}
}
