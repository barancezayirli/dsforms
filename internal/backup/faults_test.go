package backup

import (
	"errors"
	"fmt"
	"testing"

	_ "modernc.org/sqlite"
)

// machineFault decides a claim, so what it does with an answer it does not
// recognise is the whole of it.
func TestMachineFaultClaimsNothingItDoesNotKnow(t *testing.T) {
	t.Parallel()

	coded := func(code int) error {
		return fmt.Errorf("wrapped: %w", &codedError{code: code})
	}

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"busy is the machine", coded(5), true},
		{"another that is in the way is the machine", coded(15), true},
		{"disk full is the machine", coded(13), true},
		{"io error is the machine", coded(10), true},
		{"a file that can't be opened is the machine", coded(14), true},
		{"a file that may not be written is the machine", coded(8), true},
		{"a table that is locked is the machine", coded(6), true},
		{"no memory is the machine", coded(7), true},
		// The extended codes SQLite actually returns, not the bare primaries.
		{"an extended io error is still the machine", coded(10 | 12<<8), true},
		{"an extended full is still the machine", coded(13 | 2<<8), true},
		{"a constraint is the file", coded(19), false},
		{"corruption is the file", coded(11), false},
		{"not a database is the file", coded(26), false},
		{"a code nobody listed is the file", coded(99), false},
		{"an error with no code at all is the file", errors.New("something"), false},
		{"and nil claims nothing", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := machineFault(tc.err); got != tc.want {
				t.Errorf("machineFault(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// codedError carries a SQLite result code the way the driver's own error does.
type codedError struct{ code int }

func (e *codedError) Error() string { return fmt.Sprintf("sqlite error (%d)", e.code) }

func (e *codedError) Code() int { return e.code }
