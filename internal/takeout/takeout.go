// Package takeout makes one file of everything an organization has, for its owners
// (planning/designs/phase-3-payments.md, §3).
package takeout

import (
	"context"
	"io"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// Write writes everything of an organization into w, as a zip of files that a spreadsheet
// opens: all as it was at the moment of the call, whatever is written meanwhile. main has its
// name and its people, and own is its database. After an error, that of ctx or of w too, what
// is in w is no file.
func Write(ctx context.Context, w io.Writer, main *service.Main, id string, own *store.Store) error {
	panic("todo")
}
