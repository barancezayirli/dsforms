package webhook

import (
	"context"
	"net"
	"net/netip"
)

// Guard keeps a sender away from the network it runs in, where a stranger chooses the
// address it calls. An install has none: its webhook may lead into the home network.
type Guard struct {
	// Own are the service's own public addresses.
	Own []netip.Addr

	// Lookup asks for the addresses of a name, and Connect has the dialer connect to
	// one. Nil is the system's resolver, and (*net.Dialer).DialContext.
	Lookup  func(ctx context.Context, name string) ([]netip.Addr, error)
	Connect func(d *net.Dialer, ctx context.Context, network, address string) (net.Conn, error)
}

// NewGuardedSender creates a Sender that connects only to what g lets through. It gives
// one sentence for whatever went wrong, and writes to the log what it was.
func NewGuardedSender(g Guard) *Sender { panic("todo") }
