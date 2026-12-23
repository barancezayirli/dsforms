package dbconn

import (
	"fmt"
	"strings"
)

// Alter adds the columns to tables that are there, and then the indexes over them. A
// column that is there already is left as it is.
func Alter(db ExecQuerier, alters, indexes []string) error {
	for _, q := range alters {
		_, err := db.Exec(q)
		if err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("alter migration: %w", err)
		}
	}

	for _, q := range indexes {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("index migration: %w", err)
		}
	}
	return nil
}
