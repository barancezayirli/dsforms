package twenty

import (
	"strconv"
	"strings"
)

// Oldest is the oldest version of Twenty that is supported.
const Oldest = "1.17"

// TooOld says of the version that Twenty names whether it is older than Oldest, and gives it in
// digits and dots. A version that can't be read is not called old.
func TooOld(version string) (named string, old bool) {
	named, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(version), "v"), "-")
	major, rest, _ := strings.Cut(named, ".")
	minor, patch, _ := strings.Cut(rest, ".")
	one, err := strconv.Atoi(major)
	two, err2 := strconv.Atoi(minor)
	if err != nil || err2 != nil || strings.Trim(patch, "0123456789.") != "" {
		return "", false
	}
	return named, one < 1 || one == 1 && two < 17
}
