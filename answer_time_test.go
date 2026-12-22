package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// F7, S2: every piece of an answer has 2 minutes. The server is the real one, with its
// real times, on a clock that only goes on when everybody waits: a busy computer
// changes nothing here. That the built program has this server is tested by
// TestAnAnswerThatNobodyReadsIsEnded.

// pipes is a listener for connections that keep nothing: what is written waits until
// it is read.
type pipes struct {
	come  chan net.Conn
	ended chan struct{}
}

func (p pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.come:
		return c, nil
	case <-p.ended:
		return nil, net.ErrClosed
	}
}
func (p pipes) Close() error { close(p.ended); return nil }
func (pipes) Addr() net.Addr { return &net.TCPAddr{} }

const answerSize = 1 << 20

// answers are the ways in which the program writes one of a megabyte.
func answers(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	file := filepath.Join(t.TempDir(), "backup")
	if err := os.WriteFile(file, make([]byte, answerSize), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]http.HandlerFunc{
		"a file": func(w http.ResponseWriter, _ *http.Request) {
			f, err := os.Open(file)
			if err != nil {
				panic(err)
			}
			defer f.Close()
			_, _ = io.Copy(w, f) // the reader says what came
		},
		"line by line": func(w http.ResponseWriter, _ *http.Request) {
			for range answerSize / 64 {
				if _, err := io.WriteString(w, strings.Repeat("x", 63)+"\n"); err != nil {
					return
				}
			}
		},
		"at once": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, answerSize)) },
		"after an hour": func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(time.Hour)
			_, _ = w.Write(make([]byte, answerSize))
		},
	}
}

// asksFor gives the server one request and returns the answer's connection. ended gets
// the time at which the program was done with the request.
func asksFor(t *testing.T, answer http.HandlerFunc) (conn net.Conn, ended <-chan time.Time) {
	t.Helper()
	done := make(chan time.Time, 1)
	srv := newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { done <- time.Now() }()
		answer(w, r)
	}))
	l := pipes{make(chan net.Conn), make(chan struct{})}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(paced{l, howLong(pieceWithin)}) }()
	mine, its := net.Pipe()
	l.come <- its
	t.Cleanup(func() {
		mine.Close()
		srv.Close()
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	if _, err := io.WriteString(mine, "GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return mine, done
}

// perSecond reads a kilobyte and waits a second, which is slower than any line.
type perSecond struct{ io.Reader }

func (s perSecond) Read(p []byte) (int, error) {
	time.Sleep(time.Second)
	return s.Reader.Read(p[:min(len(p), 1<<10)])
}

// TestWhoeverGoesOnReadingGetsAllOfAnAnswer: it takes them more than 8 times as long
// as a piece may take.
func TestWhoeverGoesOnReadingGetsAllOfAnAnswer(t *testing.T) { // F7, S2
	t.Parallel()
	for how, answer := range answers(t) {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				conn, _ := asksFor(t, answer)
				resp, err := http.ReadResponse(bufio.NewReader(perSecond{conn}), nil)
				if err != nil {
					t.Fatalf("F7 a slow reader is not answered: %v", err)
				}
				n, err := io.Copy(io.Discard, resp.Body)
				if took := time.Since(began); err != nil || n != answerSize || took < 16*time.Minute {
					t.Errorf("F7 a slow reader has %d of %d bytes after %s, %v; want all, and more than 16 minutes", n, answerSize, took, err)
				}
			})
		})
	}
}

// TestWhoStopsReadingIsNotWaitedFor: they read nothing at all, or stop after a while.
func TestWhoStopsReadingIsNotWaitedFor(t *testing.T) { // F7, S2
	t.Parallel()
	for how, answer := range answers(t) {
		for _, first := range []int64{0, 1, answerSize / 2} {
			t.Run(fmt.Sprintf("%s, %d bytes read", how, first), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					conn, ended := asksFor(t, answer)
					if _, err := io.CopyN(io.Discard, conn, first); err != nil {
						t.Fatal(err)
					}
					began := time.Now()
					limit := 2 * time.Minute
					if how == "after an hour" && first == 0 {
						limit += time.Hour
					}
					select {
					case at := <-ended:
						if waited := at.Sub(began); waited > limit {
							t.Errorf("F7 the program goes on for %s after the last byte was read, want at most %s", waited, limit)
						}
					case <-time.After(24 * time.Hour):
						t.Error("F7 a day after the last byte was read the program still waits")
					}
					if n, err := io.Copy(io.Discard, conn); err != nil || first+n >= answerSize {
						t.Errorf("F7 %d bytes more came, %v; want that the connection was ended before all of it", n, err)
					}
				})
			})
		}
	}
}

// TestLittleIsKeptForWhoReads: what the system keeps of an answer counts as taken, so
// it must be little: whoever takes 4 KB per second is seen to read within 2 minutes.
// A Mac lets a write that waits go on when a third of what it keeps is free, so three
// times 480 KB are allowed there. Linux is told how much may wait to be sent, 128 KB;
// the rest is on its way, which here is no more than this reader's system takes. By
// itself it keeps megabytes. (Linux has one more test, of its tuning.)
func TestLittleIsKeptForWhoReads(t *testing.T) { // F7, S2 and U2
	t.Parallel()
	most := int64(3 * 120 * 4 << 10)
	if runtime.GOOS == "linux" {
		most = 512 << 10
	}
	for range 5 {
		kept, ok := keptUnread(t)
		if !ok {
			continue // this computer read nothing for a second: that ended it too early
		}
		if kept > most {
			t.Errorf("F7 %d bytes are kept for somebody who stopped reading, want at most %d", kept, most)
		}
		return
	}
	t.Error("F7 five times a reader was cut off")
}

// keptUnread is how much more the program could write than was read, once somebody
// has read a lot and stops. It is not ok when they were cut off before.
func keptUnread(t *testing.T) (kept int64, ok bool) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conn := dial(t, "http://"+l.Addr().String())
	if err := conn.(*net.TCPConn).SetReadBuffer(64 << 10); err != nil {
		t.Fatal(err)
	}
	its, err := paced{l, time.Second}.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer its.Close()
	written := make(chan int64, 1)
	go func() {
		n, _ := io.Copy(its, endless{}) // until its time is up
		written <- n
	}()
	const read = 16 << 20 // by then the system keeps as much as it ever does
	if err := conn.SetReadDeadline(time.Now().Add(longest)); err != nil {
		t.Fatal(err)
	}
	if n, _ := io.CopyN(io.Discard, conn, read); n < read {
		return 0, false
	}
	select {
	case n := <-written:
		return n - read, true
	case <-time.After(longest):
		t.Fatal("F7 nobody reads, and the program still writes")
		return 0, false
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }
