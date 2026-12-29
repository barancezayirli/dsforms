package dbconn

import "time"

// FarAhead is how far ahead of a clock a time of a claim can rightly be. One that is farther
// ahead was written by a clock that has been set back since, and holds nothing.
const FarAhead = 7 * time.Hour

// Unclaimed is the SQL that says that nobody holds the claim whose end is in column: it is over,
// or so far ahead that no right clock named it. Its two marks are bound to Moment.
func Unclaimed(column string) string {
	return "(" + column + " < ? OR " + column + " > ?)"
}

// Moment is now and the farthest time that a right clock names, as the statements take them.
func Moment(now time.Time) (at, far string) {
	return Timestamp(now), Timestamp(now.Add(FarAhead))
}
