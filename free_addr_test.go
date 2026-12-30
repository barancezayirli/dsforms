package main

import (
	"net"
	"strconv"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The ports of FreeAddr are below those that a system hands out by itself: Linux from
// 32768 on, macOS from 49152 on.
const firstFreePort, lastFreePort = 20000, 31999

func freePort(t *testing.T) int {
	t.Helper()
	addr, err := support.FreeAddr()
	if err != nil {
		t.Fatal(err)
	}
	host, text, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("FreeAddr gave %q, %v", addr, err)
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestFreeAddrGivesEachCallerAPortOfItsOwn(t *testing.T) { // F7
	t.Parallel()
	var mu sync.Mutex
	var callers sync.WaitGroup
	given := map[int]int{}
	for range 10 {
		callers.Add(1)
		go func() {
			defer callers.Done()
			for range 20 {
				addr, err := support.FreeAddr()
				if err != nil {
					t.Error(err)
					return
				}
				_, text, _ := net.SplitHostPort(addr)
				port, _ := strconv.Atoi(text)
				mu.Lock()
				given[port]++
				mu.Unlock()
			}
		}()
	}
	callers.Wait()
	if len(given) != 200 {
		t.Errorf("200 calls gave %d different ports", len(given))
	}
	outside := 0
	for port := range given {
		if port < firstFreePort || port > lastFreePort {
			outside++
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Errorf("port %d can't be listened on: %v", port, err)
			continue
		}
		defer l.Close() // all are held at once
	}
	if outside > 0 {
		t.Errorf("%d of the ports are outside %d to %d", outside, firstFreePort, lastFreePort)
	}
}

func TestFreeAddrSkipsAPortThatIsListenedOn(t *testing.T) { // F7
	// It is not parallel: the ports that come next are those after this one.
	before := freePort(t)
	taken := map[int]bool{}
	for i := 1; i <= 5; i++ {
		port := firstFreePort + (before-firstFreePort+i)%(lastFreePort-firstFreePort+1)
		// One that something else has is taken all the same.
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			defer l.Close()
		}
		taken[port] = true
	}
	if got := freePort(t); taken[got] {
		t.Errorf("FreeAddr gave port %d, which is listened on", got)
	}
}
