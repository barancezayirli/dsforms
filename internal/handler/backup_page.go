package handler

import (
	"fmt"
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/store"
)

// ContentsCounter says how much is in the data file.
type ContentsCounter interface {
	Contents() (store.Contents, error)
}

// backupPageData holds the data passed to backups.html. A number that could not
// be read is unknown, never 0.
type backupPageData struct {
	PageData
	Forms, Messages, Waitlists figure
	// Unread is the menu's count of unread messages.
	Unread figure
}

// InIt says what a copy would have in it.
func (d backupPageData) InIt() string {
	one := func(n figure, singular, plural string) string {
		if n == unknownFigure {
			return n.String() + " " + plural
		}
		return counted(int(n), singular, plural)
	}
	return fmt.Sprintf("%s, %s, %s", one(d.Forms, "form", "forms"), one(d.Messages, "message", "messages"), one(d.Waitlists, "waitlist", "waitlists"))
}

// Page renders the backups management page.
func (h *BackupHandler) Page(w http.ResponseWriter, r *http.Request) {
	data := backupPageData{
		PageData: h.Shell(w, r, "Backups", "backups"),
		Forms:    unknownFigure, Messages: unknownFigure, Waitlists: unknownFigure,
		Unread: unknownFigure,
	}
	// The menu's counts are one of the things that can fail.
	if !data.Degraded {
		data.Unread = figure(data.Nav.Unread)
	}
	if h.Counts != nil {
		if c, err := h.Counts.Contents(); err != nil {
			log.Printf("backups: %v", err)
			data.Degraded = true
		} else {
			data.Forms, data.Messages, data.Waitlists = figure(c.Forms), figure(c.Messages), figure(c.Waitlists)
		}
	}
	h.Render(w, "backups.html", data)
}
