package dbconn

import (
	"testing"
	"time"
)

// TestATimeThatIsNoneIsTheZeroTime, whatever type the driver gives it in.
func TestATimeThatIsNoneIsTheZeroTime(t *testing.T) { // T15-AC2
	t.Parallel()
	at := time.Date(2026, 9, 19, 0, 54, 48, 0, time.UTC)
	for _, c := range []struct {
		stored any
		want   time.Time
	}{
		{at.In(time.FixedZone("", 3*3600)), at}, {"2026-09-19 00:54:48", at}, {[]byte("2026-09-19 00:54:48"), at},
		{"", time.Time{}}, {"tomorrow", time.Time{}}, {[]byte("tomorrow"), time.Time{}}, {nil, time.Time{}}, {int64(1), time.Time{}},
	} {
		if got := TimeValue(c.stored); got != c.want {
			t.Errorf("T15-AC2 %T %v is %v, want %v", c.stored, c.stored, got, c.want)
		}
	}
}

// TestATimeIsWrittenAsSQLiteWritesIt: a column holds what Go wrote beside what SQLite did,
// and they are compared as text.
func TestATimeIsWrittenAsSQLiteWritesIt(t *testing.T) { // AGENTS.md section 5
	t.Parallel()
	at := time.Date(2026, 9, 19, 1, 54, 48, 999, time.FixedZone("", 3*3600)) // the day before, in UTC
	const want = "2026-09-18 22:54:48"
	if got := Timestamp(at); got != want {
		t.Errorf("it is written as %q, want %q", got, want)
	}
	db, _ := opened(t, aFile(t))
	var own string
	if err := db.QueryRow("SELECT datetime(?, 'unixepoch')", at.Unix()).Scan(&own); err != nil || own != want {
		t.Errorf("SQLite writes it as %q, %v; want %q", own, err, want)
	}
	if got := TimeValue(want); !got.Equal(at.Truncate(time.Second)) {
		t.Errorf("read again it is %s, want %s", got, at)
	}
}
