package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The two settings of Stripe (PAY-R15, design §3): both or none. The values are made up, and
// no refusal says a part of one: they hold no word that a refusal could say by itself.

const (
	madeUpKey    = "sk_" + "test_Qz7vWx9kLm3N"
	madeUpSecret = "whsec_" + "Hj2dGb8yUc4s"
)

func TestTheServiceCanBePaidWithBothSettingsOfStripe(t *testing.T) { // PAY-R15
	for name, key := range map[string]string{
		"test mode": madeUpKey, "live mode": "sk_" + "live_Qz7vWx9kLm3N",
		"a key with fewer rights": "rk_" + "live_Qz7vWx9kLm3N", "the same in test mode": "rk_" + "test_Qz7vWx9kLm3N",
	} {
		t.Run(name, func(t *testing.T) {
			var cfg Config
			var refused string
			said := ownprocess.Logged(func() {
				cfg, _, refused = hostedWith(t, map[string]string{"STRIPE_KEY": key, "STRIPE_WEBHOOK_SECRET": madeUpSecret})
			})
			if refused != "" || cfg.Hosted.StripeKey != key || cfg.Hosted.StripeWebhookSecret != madeUpSecret {
				t.Errorf("it has the key %v and the secret %v, and says %q", cfg.Hosted.StripeKey == key, cfg.Hosted.StripeWebhookSecret == madeUpSecret, refused)
			}
			noneOf(t, said, key, madeUpSecret)
		})
	}
	t.Run("neither", func(t *testing.T) {
		cfg, _, refused := hostedWith(t, map[string]string{"STRIPE_KEY": "", "STRIPE_WEBHOOK_SECRET": ""})
		if refused != "" || cfg.Hosted.Dir == "" || cfg.Hosted.StripeKey != "" || cfg.Hosted.StripeWebhookSecret != "" {
			t.Errorf("without payments it is %+v, %q, want it to start", cfg.Hosted, refused)
		}
	})
	t.Run("an install has neither", func(t *testing.T) {
		dataFolder(t)
		for name, value := range needed() {
			t.Setenv(name, value)
		}
		t.Setenv("HOSTED_DIR", "")
		t.Setenv("STRIPE_KEY", madeUpKey)
		t.Setenv("STRIPE_WEBHOOK_SECRET", "")
		if cfg := Load(); cfg.Hosted.StripeKey != "" || cfg.Hosted.StripeWebhookSecret != "" {
			t.Error("an install has a setting of Stripe")
		}
	})
}

// noneOf fails where a part of a value is said: four letters of what is its own.
func noneOf(t *testing.T, said string, values ...string) {
	t.Helper()
	for _, value := range values {
		own := value[strings.LastIndex(value, "_")+1:]
		for n := range max(len(own)-3, 0) {
			if part := own[n : n+4]; strings.Contains(said, part) {
				t.Errorf("a part of a value (%d letters in) is said in %d letters", n, len(said))
				return
			}
		}
	}
}

func TestHalfOrWrongSettingsOfStripeDoNotStart(t *testing.T) { // PAY-R15
	const both = "STRIPE_KEY STRIPE_WEBHOOK_SECRET"
	for _, one := range []struct {
		name, key, secret string
		names             string // the settings that are named
	}{
		{"only the key", madeUpKey, "", "STRIPE_WEBHOOK_SECRET"},
		{"only the secret", "", madeUpSecret, "STRIPE_KEY"},
		{"the two swapped", madeUpSecret, madeUpKey, both},
		{"the key twice", madeUpKey, madeUpKey, "STRIPE_WEBHOOK_SECRET"},
		{"the secret twice", madeUpSecret, madeUpSecret, "STRIPE_KEY"},
		{"the key that is for a browser", "pk_" + "test_Qz7vWx9kLm3N", madeUpSecret, "STRIPE_KEY"},
		{"a word that is no key", "Qz7vWx9kLm3N", madeUpSecret, "STRIPE_KEY"},
		{"nothing after the beginning", "sk_" + "test_", "whsec_", both},
		{"a blank in the key", "sk_" + "test_Qz7vWx 9kLm3N", madeUpSecret, "STRIPE_KEY"},
		{"a blank before the key", " " + madeUpKey, madeUpSecret, "STRIPE_KEY"},
		{"a new line after the key", madeUpKey + "\n", madeUpSecret, "STRIPE_KEY"},
		{"a tab in the secret", madeUpKey, "whsec_" + "Hj2dGb\t8yUc4s", "STRIPE_WEBHOOK_SECRET"},
		{"a blank that isn't seen", madeUpKey, madeUpSecret + "\u00a0", "STRIPE_WEBHOOK_SECRET"},
		{"a blank alone, and no secret", " ", "", both},
		{"in quotes", `"` + madeUpKey + `"`, `"` + madeUpSecret + `"`, both},
	} {
		t.Run(one.name, func(t *testing.T) {
			var refused string
			said := ownprocess.Logged(func() {
				_, _, refused = hostedWith(t, map[string]string{"STRIPE_KEY": one.key, "STRIPE_WEBHOOK_SECRET": one.secret})
			})
			if refused == "" {
				t.Fatal("it starts")
			}
			for _, name := range strings.Fields(both) {
				if named := strings.Contains(refused, name+" "); named != strings.Contains(" "+one.names+" ", " "+name+" ") {
					t.Errorf("%s is named: %v, in %q", name, named, hidden(refused, one.key, one.secret))
				}
			}
			noneOf(t, refused+said, one.key, one.secret)
		})
	}
	// Beside others that are missing, all of them are named in one go.
	_, _, refused := hostedWith(t, map[string]string{"STRIPE_KEY": madeUpKey, "STRIPE_WEBHOOK_SECRET": "", "SERVICE_NAME": ""})
	for _, name := range []string{"STRIPE_WEBHOOK_SECRET", "SERVICE_NAME"} {
		if !strings.Contains(refused, name) {
			t.Errorf("%s is not named in %q", name, hidden(refused, madeUpKey))
		}
	}
}

// hidden is a text without these values.
func hidden(text string, values ...string) string {
	for n, value := range values {
		if value != "" {
			text = strings.ReplaceAll(text, value, fmt.Sprintf("<value %d>", n+1))
		}
	}
	return text
}

// TestACommandReadsStripesTwoAsTheServiceDoes: both, neither, or why not.
func TestACommandReadsStripesTwoAsTheServiceDoes(t *testing.T) { // T20
	for name, tc := range map[string]struct {
		key, secret string
		set         bool
		says        string
	}{
		"both":      {madeUpKey, madeUpSecret, true, ""},
		"neither":   {"", "", false, ""},
		"one alone": {madeUpKey, "", false, "STRIPE_WEBHOOK_SECRET"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("STRIPE_KEY", tc.key)
			t.Setenv("STRIPE_WEBHOOK_SECRET", tc.secret)
			key, secret, err := Stripe()
			if tc.says == "" && err != nil || tc.says != "" && (err == nil || !strings.Contains(err.Error(), tc.says)) {
				t.Fatalf("it says %v, want %q", err, tc.says)
			}
			if (key == tc.key && secret == tc.secret && key != "") != tc.set || !tc.set && key+secret != "" {
				t.Errorf("it gives a key %v and a secret %v", key != "", secret != "")
			}
			if err != nil {
				noneOf(t, err.Error(), madeUpKey)
			}
		})
	}
}
