package twenty

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// latest is the last second of the year 9999, the last that can be written down.
const latest = 253402300799

// Until is when a key says that it ends, and the zero time where it says nothing that can be a
// date. The key is read and not checked: only an answer of Twenty ends it (ACT-AC15).
func Until(key string) time.Time {
	parts := strings.Split(strings.TrimSpace(key), ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var said struct {
		Exp float64 `json:"exp"`
	}
	if err := json.Unmarshal(claims, &said); err != nil || said.Exp < 1 || said.Exp > latest {
		return time.Time{}
	}
	return time.Unix(int64(said.Exp), 0).UTC()
}
