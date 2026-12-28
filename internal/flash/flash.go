package flash

import (
	"cmp"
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

// Set writes a signed flash cookie. root is what stands before /admin in the
// pages the notice is for, empty on a self-hosted install: the browser sends the
// cookie to those pages alone, so each organization has its own.
func Set(w http.ResponseWriter, secretKey, root, msgType, message string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    Seal(secretKey, msgType+":"+message),
		Path:     path(root),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// Get reads and clears the flash cookie. Returns empty strings if missing/tampered.
func Get(r *http.Request, w http.ResponseWriter, secretKey, root string) (string, string) {
	msgType, message, ok := read(r, secretKey)
	if ok {
		clear(w, root)
	}
	return msgType, message
}

// Peek reads the flash cookie and leaves it, for whoever only looks at a page.
func Peek(r *http.Request, secretKey string) (string, string) {
	msgType, message, _ := read(r, secretKey)
	return msgType, message
}

// Take reads and clears the flash cookie only when its message is of the given
// type. Any other stays, for the page that it is meant for.
func Take(r *http.Request, w http.ResponseWriter, secretKey, root, msgType string) bool {
	kind, _, ok := read(r, secretKey)
	if !ok || kind != msgType {
		return false
	}
	clear(w, root)
	return true
}

// path is where the browser sends the cookie of the organization at root.
func path(root string) string { return cmp.Or(root, "/") }

func clear(w http.ResponseWriter, root string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     path(root),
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

	text, ok := Unseal(secretKey, c.Value)
	if !ok {
		return "", "", false
	}

	// Split on first ":" for msgType:message
	idx := strings.Index(text, ":")
	if idx < 0 {
		return "", "", false
	}

	return text[:idx], text[idx+1:], true
}

// Seal is a text as a cookie carries it, with this program's signature: whoever holds it can
// read it, and can't change it. What a cookie is for belongs in the text, so that one can't
// stand for another.
func Seal(secretKey, text string) string {
	payload := base64.URLEncoding.EncodeToString([]byte(text))
	return payload + "." + sign(secretKey, payload)
}

// Unseal is the text of what Seal made with this key.
func Unseal(secretKey, sealed string) (string, bool) {
	payload, sig, found := strings.Cut(sealed, ".")
	if !found || !hmac.Equal([]byte(sig), []byte(sign(secretKey, payload))) {
		return "", false
	}
	text, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return "", false
	}
	return string(text), true
}

// Mark is what text is under this key, from which the text can't be read: who holds a mark
// learns only, by being asked again, whether it is still the same. It seals nothing, as what
// is sealed has no byte of this prefix.
func Mark(secretKey, text string) string { return sign(secretKey, "mark\x00"+text) }

func sign(secretKey, payload string) string {
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}
