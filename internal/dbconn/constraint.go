package dbconn

import "errors"

// Constraint says that a rule of the database that was written to refused the write: of what
// SQLite answers, that alone lies with the tables and not with whoever reads or writes them.
func Constraint(err error) bool {
	var coded interface{ Code() int }
	return errors.As(err, &coded) && coded.Code()&0xff == 19 // SQLITE_CONSTRAINT
}
