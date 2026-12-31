package reach

import "net/http"

// Stay is the CheckRedirect of a client that follows no redirect: what it sends, and its key, are for the
// address that it was given alone. The answer that leads elsewhere is handed back as it is.
func Stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
