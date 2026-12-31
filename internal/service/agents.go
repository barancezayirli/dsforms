package service

// The agents that run the service: whose they are, and that they end.

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// agentNames are the names that the statements about apps and tokens are given where they are about the
// agents that run the service. An agent of these is of no organization, and no column of theirs says so.
var agentNames = strings.NewReplacer("api_tokens", "owner_tokens", "oauth_", "owner_", "organization_id", "for_none",
	"_organization ON", "_for_none ON")

// mostAgentConnections is how many the agents' pool has at a time.
const mostAgentConnections = 4

// ServiceOwner is the account that may let agents run the service: the one of the email that the setting
// names, once it is confirmed. found is false where there is none.
func (m *Main) ServiceOwner(email string) (u access.User, found bool, err error) {
	if email == "" {
		return access.User{}, false, nil
	}
	u, err = m.GetUserByUsername(email)
	if errors.Is(err, ErrNotFound) {
		return access.User{}, false, nil
	}
	if err != nil {
		return access.User{}, false, fmt.Errorf("the owner of the service: %w", err)
	}
	waits, err := m.Waits(u.ID)
	if err != nil {
		return access.User{}, false, fmt.Errorf("the owner of the service: %w", err)
	}
	if waits {
		return access.User{}, false, nil
	}
	return u, true, nil
}

// EndAgentsBut ends what was given to agents by anybody but this account, "" for by anybody. A start calls
// it, so that what was given under another setting never counts again.
func (m *Main) EndAgentsBut(userID string) error {
	err := m.write(func(tx *sql.Tx) error {
		for _, from := range []string{"owner_tokens", "owner_auth_codes", "owner_grants"} {
			if _, err := tx.Exec("DELETE FROM "+from+" WHERE user_id <> ?", userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return failed("end the agents of before", err)
	}
	return nil
}

// LogUse writes into the log one use that an agent made of a tool, or tried to: which person, which of their
// agents, what it did, about which organization or account ("" for none) and how it ended. No name, address
// or reason goes in.
func (m *Main) LogUse(by By, did, about, end string) error {
	if _, err := logLine(m.db, m.now(), by, did, about, end); err != nil {
		return fmt.Errorf("write a use into the log: %w", err)
	}
	return nil
}

// logLine writes a line of the service's log, as all that say who did something do.
func logLine(to dbconn.ExecQuerier, at time.Time, by By, did, about, end string) (sql.Result, error) {
	return to.Exec("INSERT INTO service_log (at, person, agent, did, about, ended) VALUES (?, ?, ?, ?, ?, ?)",
		dbconn.Timestamp(at), by.Person, by.Agent, did, about, end)
}

// AccountThere says whether an id is that of an account.
func (m *Main) AccountThere(id string) (is bool, err error) {
	if err := m.db.QueryRow(there[AskAccount], id).Scan(&is); err != nil {
		return false, fmt.Errorf("whether there is an account: %w", err)
	}
	return is, nil
}

// OrganizationThere says whether an id is that of an organization, also of one that is being deleted.
func (m *Main) OrganizationThere(id string) (there bool, err error) {
	if err := m.db.QueryRow("SELECT EXISTS (SELECT 1 FROM organizations WHERE id = ?)", id).Scan(&there); err != nil {
		return false, fmt.Errorf("whether there is an organization: %w", err)
	}
	return there, nil
}
