package webhook

import (
	"net"
	"slices"
	"testing"
)

// TestAGuardAsksThisComputerForItsAddresses where nothing else is given to it. Every
// computer has the one that is read here; which public ones it has nobody knows.
func TestAGuardAsksThisComputerForItsAddresses(t *testing.T) { // ORG-AC28, L1
	t.Parallel()
	all, err := Guard{}.withSystem().Here()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(net.IPv4(127, 0, 0, 1))
	}) {
		t.Errorf("ORG-AC28 the addresses of this computer are %v, want 127.0.0.1 among them", all)
	}
}
