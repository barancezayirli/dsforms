// Package date is the one place that says how a day is written in a sentence. A day is in UTC.
package date

import "time"

const layout = "January 2"

// Day is a day as a sentence has it, "January 2", in UTC.
func Day(t time.Time) string { return t.UTC().Format(layout) }

// WithYear is Day with its year, "January 2, 2006".
func WithYear(t time.Time) string { return t.UTC().Format(layout + ", 2006") }
