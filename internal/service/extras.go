package service

import (
	"encoding/json"
	"fmt"

	"github.com/barancezayirli/formward/internal/plan"
)

// hadExtras is every extra that organization o has at the moment that is bound to it, each as
// its four numbers, in one list: read in the same statement as the plan it adds to.
const hadExtras = "(SELECT json_group_array(json_array(x.forms, x.users, x.messages, x.emails))" +
	" FROM subscription_extras s JOIN extras x ON x.id = s.extra" +
	" WHERE s.organization_id = o.id AND (s.until IS NULL OR s.until > ?))"

// readExtras reads what hadExtras gives. A number that nobody can have set is an error.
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
