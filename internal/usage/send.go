package usage

// How events reach OpenPanel: once, one after another. An event that may have arrived is never sent
// again, since it would count twice (E16). The facts of OpenPanel here were tried with 2.3.0:
// planning/research/phase-6-openpanel.md.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
)

const (
	// mostWaiting is how many events wait at most.
	mostWaiting = 256
	// mostReports is how many of those may be reports of installs (Counter.Install).
	mostReports = 48
	// each is how long one event has, from the first byte to the last of the answer.
	each = 2 * time.Second
	// mostOfAnAnswer is how much of an answer is read.
	mostOfAnAnswer = 4 << 10
	// sayAgain is how soon the log is told again of events that were dropped, while more wait, or lost.
	sayAgain = time.Minute
)

// event is one, with what goes into its heads.
type event struct {
	name, number     string
	browser, address string
	page, from, plan string
	more             map[string]string // of a report of an install
}

// queue is what waits to be sent.
type queue struct {
	client *http.Client

	held    sync.Mutex
	waiting []event
	sending bool // somebody is at it
	dropped int  // that the log wasn't told of
	said    time.Time
	lost    int    // that were sent and not counted, and the log wasn't told of
	reason  string // of the last of them
	told    time.Time
	last    time.Time // of a stop: when the last of what still waits may begin
}

func newQueue() queue {
	return queue{client: &http.Client{
		Timeout: each,
		// Where it leads elsewhere, the secret and the event don't go there.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// add puts an event in line, and holds up nobody. taken is false where it is not: the queue is full, or
// for the report of an install its share of it, or the program is stopping. A report that is refused is not
// counted as dropped, since whoever sent it sends it again.
func (c *Counter) add(e event) (taken bool) {
	c.held.Lock()
	defer c.held.Unlock()
	report := e.name == InstallReport
	full := len(c.waiting) >= mostWaiting || report && c.reports() >= mostReports
	switch stopped := c.o.Work.Stopped(); {
	case report && (stopped || full):
		return false
	case stopped:
		c.dropped++
		c.say()
		return false
	case full:
		c.dropped++
		return false
	}
	c.waiting = append(c.waiting, e)
	if !c.sending {
		c.sending = true
		c.o.Work.Go("usage event", c.drain)
	}
	return true
}

// reports is how many reports of installs wait. The caller holds held.
func (c *Counter) reports() (n int) {
	for _, one := range c.waiting {
		if one.name == InstallReport {
			n++
		}
	}
	return n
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

// sayLost tells the log how many were sent and not counted. The caller holds held.
func (c *Counter) sayLost() {
	switch c.lost {
	case 0:
		return
	case 1:
		log.Printf("usage: an event was not counted: %s", c.reason)
	default:
		log.Printf("usage: %d events were not counted, the last: %s", c.lost, c.reason)
	}
	c.lost, c.told = 0, c.o.Now()
}

// lose keeps that an event was not counted: the first goes into the log at once, those after it once a
// minute, so that a day without OpenPanel doesn't fill it.
func (c *Counter) lose(err error) {
	c.held.Lock()
	defer c.held.Unlock()
	c.lost, c.reason = c.lost+1, err.Error()
	if c.o.Now().Sub(c.told) >= sayAgain {
		c.sayLost()
	}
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
		if stopped || c.o.Now().Sub(c.told) >= sayAgain {
			c.sayLost()
		}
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
				c.lose(err)
				return
			}
			failed = false
		})
	}
}

// post sends one event. Its error is words of ours alone: it names no setting, nobody, and nothing
// that was answered. The errors of net and net/http repeat all of that, so reach.Reason words them.
func (c *Counter) post(e event) error {
	properties := map[string]string{}
	for _, all := range []map[string]string{{"__deviceId": e.number, "__path": e.page, "__referrer": e.from, "plan": e.plan}, e.more} {
		for key, value := range all {
			if value != "" {
				properties[key] = value
			}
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
		return errors.New(reach.Reason(err))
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
		return errors.New(reach.Reason(err))
	}
	defer func() { _ = res.Body.Close() }() // what was to be read is read
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("OpenPanel answered %d", res.StatusCode)
	}
	answer, err := io.ReadAll(io.LimitReader(res.Body, mostOfAnAnswer))
	if err != nil {
		return errors.New("the answer of OpenPanel broke off")
	}
	// It says 200 in plain text too, for what it leaves out.
	var took struct {
		Number string `json:"deviceId"`
	}
	if json.Unmarshal(answer, &took) != nil {
		return errors.New("OpenPanel answered 200, but not as it does to what it takes")
	}
	// Of an event without a number it may say what it likes.
	if e.number != "" && took.Number != e.number {
		return errors.New("OpenPanel did not use the visitor's number")
	}
	return nil
}
