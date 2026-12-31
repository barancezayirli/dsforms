package handler

// The page on which the owner of an install turns its usage data on and off (internal/weekly).
// The hosted service has no such page.

import (
	"net/http"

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
}

// Page shows how it stands.
func (h *UsageDataHandler) Page(w http.ResponseWriter, r *http.Request) {
	is, err := h.Store.UsageData()
	if err != nil {
		h.Broke(w, err)
		return
	}
	d := usageDataData{PageData: h.Shell(w, r, "Settings", "settings"), On: is.On, Sent: is.Sent}
	if is.Sent != "" {
		d.SentOn = date.Day(is.SentAt)
	}
	h.send(w, "usage_data.html", "base", http.StatusOK, d)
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
	http.Redirect(w, r, h.Root+"/admin/settings/usage", http.StatusSeeOther)
}
