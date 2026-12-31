package config

import (
	"strings"
	"testing"
)

// TestSettingsThatComeTogetherAreRefusedInTheseWords: Stripe's two and OpenPanel's three, each refusal as it stands. Whoever runs
// the service reads them once, on the day it doesn't start.
func TestSettingsThatComeTogetherAreRefusedInTheseWords(t *testing.T) { // PAY-R15, LCH-R6, E16
	stripes := func(key, secret string) map[string]string {
		return map[string]string{"STRIPE_KEY": key, "STRIPE_WEBHOOK_SECRET": secret}
	}
	const (
		oneOfTwo   = " is not set, and the other of Stripe's two is: set both or neither"
		oneOfThree = " is not set, and another of OpenPanel's three is: set all of them or none"
		aBlank     = " has a blank or a new line in it"
		noKey      = "STRIPE_KEY is not Stripe's secret or restricted key: it starts with sk_test_ or sk_live_ or rk_test_ or rk_live_ and goes on"
		noSecret   = "STRIPE_WEBHOOK_SECRET is not the secret Stripe signs its news with: it starts with whsec_ and goes on"
		noAddress  = "OPENPANEL_URL has to be https:// and a host, with nothing after it and no name or password in it: only localhost, 127.0.0.1 and [::1] are reached with http://"
	)
	for what, one := range map[string]struct {
		set  map[string]string
		says []string
	}{
		"Stripe's key alone":              {stripes(madeUpKey, ""), []string{"STRIPE_WEBHOOK_SECRET" + oneOfTwo}},
		"Stripe's secret alone":           {stripes("", madeUpSecret), []string{"STRIPE_KEY" + oneOfTwo}},
		"Stripe's two with blanks":        {stripes(madeUpKey+" ", "\t"+madeUpSecret), []string{"STRIPE_KEY" + aBlank, "STRIPE_WEBHOOK_SECRET" + aBlank}},
		"Stripe's two swapped":            {stripes(madeUpSecret, madeUpKey), []string{noKey, noSecret}},
		"OpenPanel's address alone":       {ofPanel(panelAt, "", ""), []string{"OPENPANEL_CLIENT_ID" + oneOfThree, "OPENPANEL_CLIENT_SECRET" + oneOfThree}},
		"OpenPanel's id alone":            {ofPanel("", panelID, ""), []string{"OPENPANEL_URL" + oneOfThree, "OPENPANEL_CLIENT_SECRET" + oneOfThree}},
		"OpenPanel's three with blanks":   {ofPanel(panelAt, panelID+"\n", " "+panelSecret), []string{"OPENPANEL_CLIENT_ID" + aBlank, "OPENPANEL_CLIENT_SECRET" + aBlank}},
		"an address of OpenPanel in http": {ofPanel("http://stats.example", panelID, panelSecret), []string{noAddress}},
	} {
		t.Run(what, func(t *testing.T) {
			_, _, refused := hostedWith(t, one.set)
			for _, want := range one.says {
				if strings.Count(refused, want) != 1 {
					t.Errorf("it says %q, want once %q", hidden(refused, madeUpKey, madeUpSecret, panelID, panelSecret), want)
				}
			}
			if n := strings.Count(refused, "STRIPE_") + strings.Count(refused, "OPENPANEL_"); n != len(one.says) {
				t.Errorf("%d settings are named, want %d: %q", n, len(one.says), hidden(refused, madeUpKey, madeUpSecret, panelID, panelSecret))
			}
			noneOf(t, refused, madeUpKey, madeUpSecret, panelID, panelSecret)
		})
	}
}
