package handler

// The page on which the owner of an install turns its usage data on and off (internal/weekly).
// The hosted service has no such page.

import (
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/weekly"
)

// UsageDataStore is the data that keeps how the usage data stands.
type UsageDataStore interface {
	UsageData() (weekly.State, error)
	SendUsageData(on bool) error
}

// UsageDataHandler is the page /admin/settings/usage.
type UsageDataHandler struct {
	Base
	Store UsageDataStore
}

type usageDataData struct {
	PageData
	Organization, Data bool // of the tabs of settings, which on an install have neither
	On                 bool
	Sent               string // the last report that left, byte for byte, "" for none
	SentOn             string // the day of that
	Says               string // what is to be said of the last one, or before the first
	Pressed            bool   // the switch was pressed just now, and has the keyboard again
}

// Page shows how it stands.
func (h *UsageDataHandler) Page(w http.ResponseWriter, r *http.Request) {
	is, err := h.Store.UsageData()
	if err != nil {
		h.Broke(w, err)
		return
	}
	d := usageDataData{PageData: h.Shell(w, r, "Settings", "settings"), On: is.On, Sent: is.Sent, Says: saysOfLast(is), Pressed: pressed(r)}
	if is.Sent != "" {
		d.SentOn = date.Day(is.SentAt)
		if is.SentAt.UTC().Year() != time.Now().UTC().Year() {
			d.SentOn = date.WithYear(is.SentAt)
		}
	}
	h.send(w, "usage_data.html", "base", http.StatusOK, d)
}

// saysOfLast is what is said of the last report, or before the first.
func saysOfLast(is weekly.State) string {
	const again = " It is tried again within a day."
	switch is.Last {
	case weekly.Arrived:
		return ""
	case weekly.Unknown:
		return "We don’t know whether the last one arrived." + again
	case weekly.NotGone:
		if is.Sent != "" { // which is an earlier one, and is shown
			return "The one after it couldn’t be sent." + again
		}
		return "The last one couldn’t be sent." + again
	}
	return "Nothing has been sent yet. The first one goes out within an hour."
}

// Save turns it to what the press says it shall be, and never turns it round.
func (h *UsageDataHandler) Save(w http.ResponseWriter, r *http.Request) {
	send := r.PostFormValue("send")
	if send != "on" && send != "off" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := h.Store.SendUsageData(send == "on"); err != nil {
		h.Broke(w, err)
		return
	}
	if who, ok := auth.UserFromContext(r.Context()); ok {
		word := "off"
		if send == "on" {
			word = "on"
		}
		log.Printf("usage data: turned %s by the account %s", word, who.ID)
	}
	backToSwitch(w, r, h.Root+"/admin/settings/usage")
}
