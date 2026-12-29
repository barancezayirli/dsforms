package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// The service with a Twenty that it can reach: over https alone, with a certificate that the tests
// of this package trust, and no other one.

const twentyOverHTTPS = "https://crm.example.com"

var certOfTwenty = func() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	about := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "zz-made-up"}, DNSNames: []string{"crm.example.com", "slack.example.com", "discord.example.com", "webhook.example.com", "hooks.example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(20, 0, 0), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, about, about, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}()

// Whoever calls out has a copy of the usual transport (reach.Client), so what that trusts they trust.
func init() {
	trusted := x509.NewCertPool()
	trusted.AddCert(certOfTwenty.Leaf)
	http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: trusted}
}

// twentyForTheService is a Twenty that is reached as the service reaches it.
func twentyForTheService(t *testing.T) *twentytest.Twenty {
	t.Helper()
	tw := twentytest.New(t)
	tw.Net.ServeWith(certOfTwenty, "93.184.215.14:443", func(w http.ResponseWriter, r *http.Request) { tw.Handler().ServeHTTP(w, r) })
	return tw
}

// withTwenty is the service, and a Twenty in the only network that it can reach. Its plan has it.
func withTwenty(t *testing.T, more ...func(*hostedDeps)) (*hosted, *twentytest.Twenty) {
	t.Helper()
	tw := twentyForTheService(t)
	h := theService(t, func(d *hostedDeps) {
		withContact(d)
		d.guard = tw.Guard()
		for _, change := range more {
			change(d)
		}
	})
	h.plansTwenty(true)
	return h, tw
}

// plansTwenty is whether the plan of both organizations has Twenty from now on.
func (h *hosted) plansTwenty(twenty bool) {
	h.t.Helper()
	h.allows(plan.Change{Twenty: &twenty})
}

// twentyOf is the driver of the pages of Twenty for somebody in one organization, whose data stays open
// while do runs. It has a form of its own, called "Quote request".
func (h *hosted) twentyOf(id, form string, who access.User, tw *twentytest.Twenty, do func(c *crm)) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if value(h.t, s.DB(), "SELECT count(*) FROM forms WHERE id = ?", form) == "0" {
			h.addsForm(id, store.Form{ID: form, Name: "Quote request"})
		}
		do(&crm{Twenty: tw, t: h.t, address: twentyOverHTTPS, followed: &followed{t: h.t, s: s, r: h, v: h.as(who, id)}})
	})
}
