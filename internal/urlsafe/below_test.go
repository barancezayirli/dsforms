package urlsafe

import "testing"

func TestBelowTakesTheRootOfAnOrganizationAway(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/o/acme/admin/forms/f1/freebie": "/admin/forms/f1/freebie",
		"/admin/forms/f1/freebie":        "/admin/forms/f1/freebie",
		"/o/acme":                        "/o/acme",
		"/o//admin":                      "/o//admin",
		"/o/a.b/admin":                   "/o/a.b/admin",
	} {
		if got := Below(path); got != want {
			t.Errorf("Below(%q) = %q, want %q", path, got, want)
		}
	}
}
