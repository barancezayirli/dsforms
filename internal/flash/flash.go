package flash

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
)

const CookieName = "formward_flash"

// OldCookieName is what the cookie was called before the new name. It is never
// shown: it is known so that signing in or out can remove it.
const OldCookieName = "dsforms_flash"

// Set writes a signed flash cookie.
func Set(w http.ResponseWriter, secretKey, msgType, message string) {
	payload := base64.URLEncoding.EncodeToString([]byte(msgType + ":" + message))
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))

	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    payload + "." + sig,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// Get reads and clears the flash cookie. Returns empty strings if missing/tampered.
func Get(r *http.Request, w http.ResponseWriter, secretKey string) (string, string) {
	msgType, message, ok := read(r, secretKey)
	if ok {
		clear(w)
	}
	return msgType, message
}

// Take reads and clears the flash cookie only when its message is of the given
// type. Any other stays, for the page that it is meant for.
func Take(r *http.Request, w http.ResponseWriter, secretKey, msgType string) bool {
	kind, _, ok := read(r, secretKey)
	if !ok || kind != msgType {
		return false
	}
	clear(w)
	return true
}

func clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
}

// read is the message of a flash cookie that carries this program's signature.
func read(r *http.Request, secretKey string) (msgType, message string, ok bool) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return "", "", false
	}

	// Split value into payload.signature
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	payload, sig := parts[0], parts[1]

	// Verify HMAC
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(payload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return "", "", false
	}

	// Decode payload
	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return "", "", false
	}

	// Split on first ":" for msgType:message
	idx := strings.Index(string(decoded), ":")
	if idx < 0 {
		return "", "", false
	}

	return string(decoded[:idx]), string(decoded[idx+1:]), true
}
