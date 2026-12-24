package handler

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// What became of a "Not spam" that found no room for all. The notice of it carries numbers
// alone, and whichever page of the organization is opened next makes the box of them
// (Base.Shell), so that no page shows them as they are.

// tellWaiting leaves the numbers for the next page: of them releasedBox makes the box.
func (b *Base) tellWaiting(w http.ResponseWriter, out store.Released, sends, failed int) {
	b.tell(w, waitingNotice, fmt.Sprintf("%d %d %d %d %d %d", len(out.In), out.Took, out.Waiting, sends, failed, out.Until.Unix()))
}

// releasedBox is the box of what tellWaiting left, and whether all that it says could be read.
// An install has no plan, and no such box.
func (b *Base) releasedBox(r *http.Request, told string) (box map[string]any, whole bool) {
	if isNil(b.Plan) {
		return nil, true
	}
	var released Released
	var sends, failed int
	var until int64
	if _, err := fmt.Sscan(told, &released.In, &released.Took, &released.Waiting, &sends, &failed, &until); err != nil {
		log.Printf("released: %v", err)
		return nil, false
	}
	released.Until = time.Unix(until, 0).UTC()
	room, err := b.Plan.Room(plan.Messages)
	if whole = !logged("released: the plan", err); whole {
		released.Of, released.Used, released.Known = room.Of, room.Used, true
	}
	a, err := b.asking(r)
	whole = !logged("released: whom to ask", err) && whole
	box = a.Released(released)
	// What else happened is told in the same box, after what it says.
	said := ""
	switch {
	case sends > 0 && released.In == 1:
		said = "Its notification is on its way."
	case sends > 0:
		said = "Notifications that were held back are on their way."
	}
	if failed > 0 {
		box["Kind"] = "error"
		said = strings.TrimSpace(said + " " + plural(failed, "submission") + " could not be restored.")
	}
	if said != "" {
		text, _ := box["Text"].(string)
		if words, ok := box["Words"].([]Piece); ok { // the sentence that asks comes last
			box["Words"] = append(words, Piece{Text: " " + said})
		} else {
			box["Text"] = text + " " + said
		}
	}
	return box, whole
}
