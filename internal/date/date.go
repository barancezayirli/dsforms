// Package date is the one place that says how a day is written in a sentence. A day is in UTC.
package date

import "time"

const layout = "January 2"

// Day is a day as a sentence has it, "January 2", in UTC.
func Day(t time.Time) string { return t.UTC().Format(layout) }

// WithTime is Day with the time, "January 2, 15:04", for what is over within days.
func WithTime(t time.Time) string { return t.UTC().Format(layout + ", 15:04") }

// WithZone is WithTime that says it is in UTC, for a time at which the reader is to do something.
func WithZone(t time.Time) string { return WithTime(t) + " UTC" }

// WithYear is Day with its year, "January 2, 2006".
func WithYear(t time.Time) string { return t.UTC().Format(layout + ", 2006") }
