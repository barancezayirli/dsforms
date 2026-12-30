package config

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The three settings of OpenPanel (T69 of phase 6; LCH-R6, E14, E16): all of them or none. What is expected comes from E16
// ("not set: nothing is sent") and from what holds for Stripe's two: a half is a mistake that would go unseen, since nobody
// notices that nothing is counted. The values are made up, and no refusal says a part of the id or the secret.

const (
	panelAt     = "https://stats.example"
	panelID     = "zz_" + "Kq7vWx9kLm3N"
	panelSecret = "zz_" + "Hj2dGb8yUc4s"
)

func ofPanel(address, id, secret string) map[string]string {
	return map[string]string{"OPENPANEL_URL": address, "OPENPANEL_CLIENT_ID": id, "OPENPANEL_CLIENT_SECRET": secret}
}

func TestTheServiceTellsAnOpenPanelWithItsThreeSettings(t *testing.T) { // LCH-R6, E14
	for address, want := range map[string]string{
		panelAt: panelAt, panelAt + "/": panelAt, "HTTPS://stats.example": panelAt, "https://stats.example:8443": "https://stats.example:8443",
		"http://127.0.0.1:3000": "http://127.0.0.1:3000", "http://localhost:3000/": "http://localhost:3000",
	} {
		var cfg Config
		var refused string
		said := ownprocess.Logged(func() { cfg, _, refused = hostedWith(t, ofPanel(address, panelID, panelSecret)) })
		if h := cfg.Hosted; refused != "" || h.OpenPanelURL != want || h.OpenPanelID != panelID || h.OpenPanelSecret != panelSecret {
			t.Errorf("E14 with %s it tells %q, has the id %v and the secret %v, and says %q; want %q", address, h.OpenPanelURL, h.OpenPanelID == panelID, h.OpenPanelSecret == panelSecret, refused, want)
		}
		noneOf(t, said, panelID, panelSecret)
	}
	cfg, _, refused := hostedWith(t, ofPanel("", "", ""))
	if h := cfg.Hosted; refused != "" || h.Dir == "" || h.OpenPanelURL+h.OpenPanelID+h.OpenPanelSecret != "" {
		t.Errorf("E16 without any of them it is %+v, %q, want it to start and to tell nobody", h, refused)
	}
}

func TestHalfOrWrongSettingsOfOpenPanelDoNotStart(t *testing.T) { // LCH-R6, LCH-R7, E16
	for _, one := range []struct {
		name, address, id, secret string
		names                     string // the settings that are named
	}{
		{"only the address", panelAt, "", "", "OPENPANEL_CLIENT_ID OPENPANEL_CLIENT_SECRET"},
		{"no address", "", panelID, panelSecret, "OPENPANEL_URL"},
		{"no secret", panelAt, panelID, "", "OPENPANEL_CLIENT_SECRET"},
		{"no id", panelAt, "", panelSecret, "OPENPANEL_CLIENT_ID"},
		{"a blank for a secret", panelAt, panelID, " ", "OPENPANEL_CLIENT_SECRET"},
		{"a new line after the secret", panelAt, panelID, panelSecret + "\n", "OPENPANEL_CLIENT_SECRET"},
		{"a blank in the id", panelAt, panelID + " x", panelSecret, "OPENPANEL_CLIENT_ID"},
		{"a blank that isn't seen", panelAt, panelID, panelSecret + "\u00a0", "OPENPANEL_CLIENT_SECRET"},
		// The secret goes with every event, and what somebody visited.
		{"an address without https", "http://stats.example", panelID, panelSecret, "OPENPANEL_URL"},
		{"an address that begins like this computer's", "http://localhost.stats.example", panelID, panelSecret, "OPENPANEL_URL"},
		// Nothing but one address is open there, and it is ours to add.
		{"the address of the events", panelAt + "/api/track", panelID, panelSecret, "OPENPANEL_URL"},
		{"with a query", panelAt + "?x=1", panelID, panelSecret, "OPENPANEL_URL"},
		{"with a password", "https://ada:zz_Hj2dGb8yUc4s@stats.example", panelID, panelSecret, "OPENPANEL_URL"},
		{"no address at all", "stats.example", panelID, panelSecret, "OPENPANEL_URL"},
	} {
		t.Run(one.name, func(t *testing.T) {
			_, _, refused := hostedWith(t, ofPanel(one.address, one.id, one.secret))
			for _, name := range strings.Fields(one.names) {
				if !strings.Contains(refused, name) {
					t.Errorf("E16 it does not start and name %s, but says %q", name, refused)
				}
			}
			noneOf(t, refused, panelID, panelSecret)
		})
	}
}

// TestAnInstallHasNoSettingOfOpenPanel, also where somebody set them.
func TestAnInstallHasNoSettingOfOpenPanel(t *testing.T) { // LCH-R16, E16
	dataFolder(t)
	for name, value := range needed() {
		t.Setenv(name, value)
	}
	t.Setenv("HOSTED_DIR", "")
	for name, value := range ofPanel(panelAt, panelID, "") { // which would be refused on the service
		t.Setenv(name, value)
	}
	if h := Load().Hosted; h.OpenPanelURL+h.OpenPanelID+h.OpenPanelSecret != "" {
		t.Errorf("LCH-R16 an install has the settings %q, %q", h.OpenPanelURL, h.OpenPanelID)
	}
}
