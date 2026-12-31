package ownermcp

// What an agent is told where an account can't be asked for before an organization.

import (
	"encoding/json"
	"fmt"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// whatGoesFirst leaves it to the person what happens to an organization: they spoke of an account.
const whatGoesFirst = " Tell the person you work for: each of those needs another owner, or is deleted first. Ask for that only if they say so."

// goesFirst names what stands in the way, each name as words of a stranger, as in every answer. An agent that may
// not look hears how many there are, and nothing that it would have looked up by asking.
func goesFirst(only *service.OnlyOwnerError, looks bool) error {
	const none = "there is no question: they are the only owner of "
	if !looks {
		of := "1 organization"
		if n := len(only.First) + only.More; n > 1 {
			of = fmt.Sprintf("%d organizations", n)
		}
		return refusal(none + of + ". An agent that may also look can name them." + whatGoesFirst)
	}
	var named []string
	for _, o := range only.First {
		name, err := json.Marshal(Quote(o.Name))
		if err != nil {
			return err
		}
		named = append(named, fmt.Sprintf("%s (id %s)", name, o.ID))
	}
	if only.More > 0 {
		named = append(named, fmt.Sprintf("%d more", only.More))
	}
	return refusal(none + sqlfile.List(named) + "." + whatGoesFirst)
}
