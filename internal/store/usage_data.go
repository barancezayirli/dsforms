package store

import (
	"time"

	"github.com/barancezayirli/formward/internal/weekly"
)

// The usage data that an install sends once a week (internal/weekly), among the settings. A name that isn't there is off,
// or never was. An organization of the hosted service has none of it.
const (
	usageData   = "usage_data"         // "on", from the press that turned it on
	usageSent   = "usage_data_sent"    // the last report that was taken, byte for byte
	usageSentAt = "usage_data_sent_at" // when that was, as dbconn.Timestamp has it
	usageTried  = "usage_data_tried"   // when the last one went on its way
	usageFailed = "usage_data_failed"  // "yes" where that one was not taken
)

var _ weekly.Data = (*Store)(nil)

// UsageData is how it stands.
func (s *Store) UsageData() (weekly.State, error) { panic("todo") }

// SendUsageData turns it on or off. What is on already stays as it is, with what was sent. Turned on, it begins anew.
func (s *Store) SendUsageData(on bool) error { panic("todo") }

// TakeWeekly is weekly.Data's: of all programs on this data one has the turn.
func (s *Store) TakeWeekly(now time.Time) (mine bool, err error) { panic("todo") }

// InUse is weekly.Data's.
func (s *Store) InUse() (weekly.Report, error) { panic("todo") }

// KeepWeekly is weekly.Data's.
func (s *Store) KeepWeekly(body string, at time.Time) error { panic("todo") }

// FailWeekly is weekly.Data's.
func (s *Store) FailWeekly() error { panic("todo") }
