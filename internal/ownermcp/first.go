package ownermcp

// What an agent is told where an account can't be asked for before an organization.

import (
	"encoding/json"
	"fmt"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// goesFirst names what stands in the way, each name as words of a stranger, as in every answer.
func goesFirst(only *service.OnlyOwnerError) error {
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
	return refusal("there is no question: they are the only owner of " + sqlfile.List(named) + ". " +
		"Ask to delete each of those organizations first, or somebody else becomes an owner of it.")
}
