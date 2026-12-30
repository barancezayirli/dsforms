// Package date is the one place that says how a day is written in a sentence. A day is in UTC.
package date

import "time"

const layout = "January 2"

// Day is a day as a sentence has it, "January 2", in UTC.
func Day(t time.Time) string { return t.UTC().Format(layout) }

// Full is Day with its year.
func Full(t time.Time) string { return t.UTC().Format(layout + ", 2006") }
