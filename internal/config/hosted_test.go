package config

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// The settings of the hosted service. What is expected comes from the spec (ORG-AC29,
// ORG-D9) and the epic's T5. None of these tests is parallel: they set the environment.

// needed is every setting the service doesn't start without, beside its folder.
func needed() map[string]string {
	return map[string]string{
		"SECRET_KEY": "test-secret-key-32-chars-long!!", "BASE_URL": "https://forms.example",
		"SMTP_HOST": "smtp.example.com", "SMTP_FROM": "Formward <noreply@forms.example>",
		"TERMS_URL": "https://example.com/terms", "PRIVACY_URL": "https://example.com/privacy",
		"TERMS_VERSION": "2027-04", "OWN_ADDRESSES": "203.0.113.7", "CONTACT_EMAIL": "hello@forms.example",
	}
}

// hostedWith loads the settings of a service, with these changed; "" is not set. It gives
// what a refusal says.
func hostedWith(t *testing.T, change map[string]string) (cfg Config, dir, refused string) {
	t.Helper()
	dir = t.TempDir()
	all := needed()
	all["HOSTED_DIR"], all["DB_PATH"], all["DIGEST_TO"] = dir, "", ""
	maps.Copy(all, change)
	for name, value := range all {
		t.Setenv(name, value)
	}
	defer func() {
		if r := recover(); r != nil {
			refused = fmt.Sprint(r)
		}
	}()
	return Load(), dir, ""
}

func TestTheHostedServiceHasItsSettings(t *testing.T) { // ORG-AC29, ORG-D9
	// What an install would refuse to choose between is none of the service's business.
	dataFolder(t, oldFile, newFile)
	cfg, dir, refused := hostedWith(t, nil)
	if refused != "" {
		t.Fatalf("ORG-AC29 with all that is needed it does not start: %s", refused)
	}
	if cfg.Hosted.Dir != dir || cfg.Hosted.TermsURL != "https://example.com/terms" || cfg.Hosted.PrivacyURL != "https://example.com/privacy" || cfg.Hosted.Terms != "2027-04" {
		t.Errorf("ORG-D9 it has %+v, want what was set", cfg.Hosted)
	}
	if cfg.DBPath != "" {
		t.Errorf("ORG-AC29 the service would open the data file %q of an install", cfg.DBPath)
	}
	if cfg.SMTPHost == "" || cfg.SecretKey == "" || cfg.RateBurst != 5 {
		t.Errorf("ORG-AC29 the settings an install has too are not read: %+v", cfg)
	}
}

func TestWithoutAFolderItIsAnInstall(t *testing.T) { // ORG-AC29
	dataFolder(t)
	for name, value := range needed() {
		t.Setenv(name, value)
	}
	t.Setenv("HOSTED_DIR", "")
	t.Setenv("DIGEST_TO", "me@example.com")
	t.Setenv("DB_PATH", "mine.db")
	t.Setenv("OWN_ADDRESSES", "nonsense")
	cfg := Load()
	if cfg.Hosted.Dir != "" || cfg.Hosted.TermsURL != "" || cfg.Hosted.PrivacyURL != "" || cfg.Hosted.Terms != "" || cfg.Hosted.Own != nil || cfg.Hosted.Contact != "" {
		t.Errorf("ORG-AC29 an install has %+v of the service", cfg.Hosted)
	}
	if cfg.DBPath != "mine.db" || cfg.DigestTo != "me@example.com" {
		t.Errorf("ORG-AC29 an install has the data file %q and the digest to %q, want its own", cfg.DBPath, cfg.DigestTo)
	}
}

// TestEverythingThatIsMissingIsNamedInOneGo, and nothing that is there.
func TestEverythingThatIsMissingIsNamedInOneGo(t *testing.T) { // ORG-AC29, ORG-D9
	names := slices.Sorted(maps.Keys(needed()))
	cases := [][]string{names, {"TERMS_URL", "PRIVACY_URL"}, {"SMTP_HOST", "OWN_ADDRESSES"}}
	for _, one := range names {
		cases = append(cases, []string{one})
	}
	for _, missing := range cases {
		t.Run(strings.Join(missing, " "), func(t *testing.T) {
			change := map[string]string{}
			for _, one := range missing {
				change[one] = ""
			}
			_, _, refused := hostedWith(t, change)
			if refused == "" {
				t.Fatalf("ORG-AC29 without %q it starts", missing)
			}
			for _, one := range names {
				if named := strings.Contains(refused, one); named != slices.Contains(missing, one) {
					t.Errorf("ORG-AC29 without %q it names %s: %v. It says %q", missing, one, named, refused)
				}
			}
		})
	}
}

// TestADataFileOfAnInstallIsNoneOfTheService: whoever sets both meant one of them.
func TestADataFileOfAnInstallIsNoneOfTheService(t *testing.T) { // ORG-AC29
	_, _, refused := hostedWith(t, map[string]string{"DB_PATH": "data/mine.db", "TERMS_URL": ""})
	for _, name := range []string{"HOSTED_DIR", "DB_PATH", "TERMS_URL"} {
		if !strings.Contains(refused, name) {
			t.Errorf("ORG-AC29 with both, and without the terms, it does not name %s: %q", name, refused)
		}
	}
}

// TestTheTermsHaveAVersion: it is kept with each account, and blanks say nothing.
func TestTheTermsHaveAVersion(t *testing.T) { // ORG-D9, ORG-AC2
	for _, value := range []string{" ", "\t\u00a0"} {
		if _, _, refused := hostedWith(t, map[string]string{"TERMS_VERSION": value}); !strings.Contains(refused, "TERMS_VERSION") {
			t.Errorf("ORG-D9 TERMS_VERSION=%q is not refused by name: %q", value, refused)
		}
	}
}

func TestAnAddressOfTheTermsIsOneABrowserOpens(t *testing.T) { // ORG-D9
	for _, name := range []string{"TERMS_URL", "PRIVACY_URL"} {
		for _, value := range []string{"javascript:alert(1)", "/terms", "example.com/terms", "https://", "ftp://example.com/terms", "https://exa mple.com/"} {
			if _, _, refused := hostedWith(t, map[string]string{name: value}); !strings.Contains(refused, name) {
				t.Errorf("ORG-D9 %s=%q is not refused by name: %q", name, value, refused)
			}
		}
	}
}

func TestTheContactAddressIsOne(t *testing.T) { // ORG-D6
	for _, value := range []string{"nobody", "one@forms.example two@forms.example", "@forms.example", "hello@"} {
		if _, _, refused := hostedWith(t, map[string]string{"CONTACT_EMAIL": value}); !strings.Contains(refused, "CONTACT_EMAIL") {
			t.Errorf("ORG-D6 CONTACT_EMAIL=%q is not refused by name: %q", value, refused)
		}
	}
	cfg, _, refused := hostedWith(t, map[string]string{"CONTACT_EMAIL": " Formward <hello@forms.example> "})
	if refused != "" || cfg.Hosted.Contact != "hello@forms.example" {
		t.Errorf("ORG-D6 the address is %q, %q", cfg.Hosted.Contact, refused)
	}
}

// TestTheServicesOwnAddresses: one that was left out without a word would leave a way in.
func TestTheServicesOwnAddresses(t *testing.T) { // ORG-AC28
	in := func(own []netip.Prefix, address string) bool {
		return slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(netip.MustParseAddr(address)) })
	}
	for value, want := range map[string]struct{ in, out string }{
		"203.0.113.7":                     {"203.0.113.7", "203.0.113.8"},
		"198.51.100.0/24, 203.0.113.7":    {"198.51.100.200 203.0.113.7", "198.51.101.1 203.0.113.6"},
		"198.51.100.0/24 203.0.113.7,":    {"198.51.100.200 203.0.113.7", "198.51.101.1"},
		"198.51.100.77/24":                {"198.51.100.1 198.51.100.255", "198.51.101.1"},
		"2001:db8::/32":                   {"2001:db8:1::5", "2001:db9::1"},
		"::ffff:203.0.113.7":              {"203.0.113.7", "203.0.113.8"},
		"::ffff:198.51.100.0/120":         {"198.51.100.9", "198.51.101.9"},
		"203.0.113.7,\n 2001:db8::1/128 ": {"203.0.113.7 2001:db8::1", "2001:db8::2"},
	} {
		cfg, _, refused := hostedWith(t, map[string]string{"OWN_ADDRESSES": value})
		if refused != "" {
			t.Errorf("ORG-AC28 OWN_ADDRESSES=%q is refused: %s", value, refused)
			continue
		}
		for _, one := range strings.Fields(want.in) {
			if !in(cfg.Hosted.Own, one) {
				t.Errorf("ORG-AC28 OWN_ADDRESSES=%q does not hold %s: %v", value, one, cfg.Hosted.Own)
			}
		}
		for _, one := range strings.Fields(want.out) {
			if in(cfg.Hosted.Own, one) {
				t.Errorf("ORG-AC28 OWN_ADDRESSES=%q holds %s: %v", value, one, cfg.Hosted.Own)
			}
		}
	}
	for _, value := range []string{"nonsense", "203.0.113.7, nonsense", "forms.example", "203.0.113.0/33", "203.0.113", "203.0.113.7:80",
		"fe80::1%eth0", "10.0.0.1-10.0.0.9", " , ", "\t", "::ffff:198.51.100.0/90"} {
		if _, _, refused := hostedWith(t, map[string]string{"OWN_ADDRESSES": value}); !strings.Contains(refused, "OWN_ADDRESSES") {
			t.Errorf("ORG-AC28 OWN_ADDRESSES=%q is not refused by name: %q", value, refused)
		}
	}
}

// TestNoOrganizationsDigestGoesToOneAddress: DIGEST_TO is an install's owner, who may read
// all of it. Nobody on the service may.
func TestNoOrganizationsDigestGoesToOneAddress(t *testing.T) { // ORG-AC9
	cfg, _, refused := hostedWith(t, map[string]string{"DIGEST_TO": "one@example.com"})
	if refused != "" || cfg.Hosted.Dir == "" {
		t.Fatalf("ORG-AC29 it does not start as the service: %q", refused)
	}
	if cfg.DigestTo != "" {
		t.Errorf("ORG-AC9 what every organization holds is sent to %q", cfg.DigestTo)
	}
}
