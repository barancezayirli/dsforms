package service

import (
	"encoding/json"
	"fmt"

	"github.com/barancezayirli/formward/internal/plan"
)

// readExtras reads what extrasNow gives. A number that nobody can have set is an error.
func readExtras(kept string) ([]plan.Extra, error) {
	var each [][4]int
	if err := json.Unmarshal([]byte(kept), &each); err != nil {
		return nil, fmt.Errorf("its extras as they are kept: %w", err)
	}
	extras := make([]plan.Extra, len(each))
	for i, n := range each {
		extras[i] = plan.Extra{Forms: n[0], Users: n[1], Messages: n[2], Emails: n[3]}
		if err := extras[i].Check(); err != nil {
			return nil, fmt.Errorf("its extras as they are kept: %w", err)
		}
	}
	return extras, nil
}
