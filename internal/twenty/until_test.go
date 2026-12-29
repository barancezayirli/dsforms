package twenty_test

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty"
)

// TestUntilIsReadFromTheKeyWhereItSaysSo: what stands in a key was written by whoever.
func TestUntilIsReadFromTheKeyWhereItSaysSo(t *testing.T) { // ACT-AC15
	t.Parallel()
	saying := func(claims string) string {
		return "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".zz"
	}
	for key, want := range map[string]time.Time{
		saying(`{"sub":"zz","exp":1893456000}`):   time.Unix(1893456000, 0).UTC(),
		" " + saying(`{"exp":1893456000}`) + "\n": time.Unix(1893456000, 0).UTC(),
		saying(`{}`): {}, saying(`null`): {}, saying(`{"exp":"zz"}`): {}, saying(`{"exp":-1}`): {},
		saying(`{"exp":1e99}`): {}, saying(`{"exp":1e12}`): {}, saying(`zz`): {},
		"": {}, "zz-short": {}, "a.b": {}, "a.!!!.c": {},
	} {
		if got := twenty.Until(key); !got.Equal(want) {
			t.Errorf("until of %q is %v, want %v", key, got, want)
		}
	}
}
