package store

import "github.com/barancezayirli/formward/internal/sqlfile"

// Files lists what is added to a database's name for each of the files that are beside it, and
// the database itself among them.
func Files() []string { return sqlfile.Files() }
