package handler

import "net/http"

// What a browser is told of the script of another website that sends to a form or a
// waitlist: it may post, and read the answer. Never with cookies.

// AnySite lets the script of any website read the answer. It stands before everything that
// may answer a post to a form or a waitlist, also with a refusal.
func AnySite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowAnySite(w)
		next.ServeHTTP(w, r)
	})
}

func allowAnySite(w http.ResponseWriter) { w.Header().Set("Access-Control-Allow-Origin", "*") }

// mayPost answers a browser that asks, before a script sends JSON, whether it may post, and
// says whether it was asked that. The answer is the same for every address of the kind,
// whether there is a form or not.
func mayPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodOptions || r.Header.Get("Access-Control-Request-Method") != http.MethodPost {
		return false
	}
	allowAnySite(w)
	w.Header().Set("Access-Control-Allow-Methods", http.MethodPost)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.WriteHeader(http.StatusNoContent)
	return true
}
