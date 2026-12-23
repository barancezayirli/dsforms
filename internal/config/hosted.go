package config

import "net/netip"

// Hosted is the settings of the hosted service. Its Dir is empty for an install.
type Hosted struct {
	Dir        string         // HOSTED_DIR, the folder with every database
	TermsURL   string         // TERMS_URL
	PrivacyURL string         // PRIVACY_URL
	Own        []netip.Prefix // OWN_ADDRESSES, the service's own network: no webhook goes there
}
