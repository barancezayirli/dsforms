package usage

// How events reach OpenPanel: once, one after another. An event that may have arrived is never sent
// again, since it would count twice (E16). The facts of OpenPanel here were tried with 2.3.0:
// planning/research/phase-6-openpanel.md.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	// mostWaiting is how many events wait at most.
	mostWaiting = 256
	// each is how long one event has, from the first byte to the last of the answer.
	each = 2 * time.Second
	// mostOfAnAnswer is how much of an answer is read.
	mostOfAnAnswer = 4 << 10
	// sayAgain is how soon the log is told again of events that were dropped, while more wait.
	sayAgain = time.Minute
)

// event is one, with what goes into its heads.
type event struct {
	name, number     string
	browser, address string
	page, from, plan string
}

// queue is what waits to be sent.
type queue struct {
	client *http.Client

	held    sync.Mutex
	waiting []event
	sending bool // somebody is at it
	dropped int  // that the log wasn't told of
	said    time.Time
	last    time.Time // of a stop: when the last of what still waits may begin
}

func newQueue() queue {
	return queue{client: &http.Client{
		Timeout: each,
		// Where it leads elsewhere, the secret and the event don't go there.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// add puts an event in line, and holds up nobody.
func (c *Counter) add(e event) {
	c.held.Lock()
	defer c.held.Unlock()
	switch {
	case c.o.Work.Stopped():
		c.dropped++
		c.say()
	case len(c.waiting) >= mostWaiting:
		c.dropped++
	default:
		c.waiting = append(c.waiting, e)
		if !c.sending {
			c.sending = true
			c.o.Work.Go("usage event", c.drain)
		}
	}
}

// say tells the log how many were dropped. The caller holds held.
func (c *Counter) say() {
	if c.dropped == 0 {
		return
	}
	were := "events were"
	if c.dropped == 1 {
		were = "event was"
	}
	log.Printf("usage: %d %s dropped", c.dropped, were)
	c.dropped, c.said = 0, c.o.Now()
}

// next takes the event whose turn it is. A stop lets what waits go out only while each arrives,
// and begins none later than the time of one event after it; failed says that the last did not.
func (c *Counter) next(failed bool) (e event, ok bool) {
	c.held.Lock()
	defer c.held.Unlock()
	stopped := c.o.Work.Stopped()
	if stopped && c.last.IsZero() {
		c.last = time.Now().Add(each)
	}
	if stopped && (failed || time.Now().After(c.last)) {
		c.dropped += len(c.waiting)
		c.waiting = nil
	}
	if len(c.waiting) == 0 {
		c.sending = false
		c.say()
		return event{}, false
	}
	if c.o.Now().Sub(c.said) >= sayAgain {
		c.say()
	}
	e, c.waiting = c.waiting[0], c.waiting[1:]
	return e, true
}

func (c *Counter) drain() {
	failed := false
	for e, ok := c.next(failed); ok; e, ok = c.next(failed) {
		failed = true // until it is known to have arrived
		c.o.Work.Do("usage event", func() {
			if err := c.post(e); err != nil {
				log.Printf("usage: an event was not counted: %v", nameless(err))
				return
			}
			failed = false
		})
	}
}

// nameless is why an event was not sent, without the address of OpenPanel: no setting stands
// in a log.
func nameless(err error) error {
	var asked *url.Error
	var dialled *net.OpError
	var named *net.DNSError
	var certified *tls.CertificateVerificationError
	switch {
	case errors.As(err, &named):
		return errors.New("the name of OpenPanel could not be looked up")
	case errors.As(err, &certified):
		return errors.New("the certificate of OpenPanel was not accepted")
	case errors.As(err, &dialled):
		return fmt.Errorf("%s: %w", dialled.Op, dialled.Err)
	case errors.As(err, &asked):
		return asked.Err
	}
	return err
}

// post sends one event. Its error names nobody and says nothing of what OpenPanel wrote.
func (c *Counter) post(e event) error {
	properties := map[string]string{"__deviceId": e.number}
	for key, value := range map[string]string{"__path": e.page, "__referrer": e.from, "plan": e.plan} {
		if value != "" {
			properties[key] = value
		}
	}
	body, err := json.Marshal(map[string]any{"type": "track", "payload": map[string]any{"name": e.name, "properties": properties}})
	if err != nil {
		return err
	}
	ctx, done := context.WithTimeout(context.Background(), each)
	defer done()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.o.Address+"/api/track", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("openpanel-client-id", c.o.ID)
	req.Header.Set("openpanel-client-secret", c.o.Secret)
	req.Header.Set("User-Agent", e.browser)
	if e.address != "" {
		req.Header.Set("openpanel-client-ip", e.address)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }() // what was to be read is read
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenPanel answered %d", res.StatusCode)
	}
	answer, err := io.ReadAll(io.LimitReader(res.Body, mostOfAnAnswer))
	if err != nil {
		return fmt.Errorf("the answer of OpenPanel broke off: %w", err)
	}
	// It says 200 in plain text too, for what it leaves out.
	var took struct {
		Number string `json:"deviceId"`
	}
	if json.Unmarshal(answer, &took) != nil {
		return errors.New("OpenPanel answered 200, but not as it does to what it takes")
	}
	if took.Number != e.number {
		return errors.New("OpenPanel did not use the visitor's number")
	}
	return nil
}
