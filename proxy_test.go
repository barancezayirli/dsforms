package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A proxy on the same computer reaches the app at 127.0.0.1. There the MCP
// endpoint answers 403 to any other host name, in 1.1.0 and 1.3.0 too: it keeps a
// web page from reaching an agent's endpoint through the reader's own browser.
// So the proxy has to send the app's own address for /mcp.

// hostSent is the host name a proxy's settings send with a request for /mcp from
// outside, for the words our pages use. public is the name the visitor asked for.
func hostSent(settings, public string) (string, error) {
	settings = regexp.MustCompile(`(?m)#.*$`).ReplaceAllString(settings, "")
	if strings.Contains(settings, "proxy_pass") {
		return hostFromNginx(settings, public)
	}
	return hostFromCaddy(settings, public)
}

var (
	nginxLocation = regexp.MustCompile(`location\s+(=\s*|\^~\s*)?(/\S*)\s*\{([^{}]*)\}`)
	nginxPass     = regexp.MustCompile(`proxy_pass\s+https?://([^\s;/]+)[^;]*;`)
	nginxHost     = regexp.MustCompile(`proxy_set_header\s+Host\s+"?([^\s;"]+)"?\s*;`)
	nginxHeader   = regexp.MustCompile(`proxy_set_header\s`)
)

// nginxFor is what nginx's settings say for the requests of a path: the inside of
// the location that takes it, "" when none does.
func nginxFor(settings, path string) string {
	var body, best string
	for _, m := range nginxLocation.FindAllStringSubmatch(settings, -1) {
		exact := strings.HasPrefix(m[1], "=")
		if exact && m[2] == path {
			return m[3]
		} else if !exact && strings.HasPrefix(path, m[2]) && len(m[2]) > len(best) {
			body, best = m[3], m[2]
		}
	}
	return body
}

func hostFromNginx(settings, public string) (string, error) {
	body := nginxFor(settings, "/mcp")
	pass := nginxPass.FindStringSubmatch(body)
	if pass == nil {
		return "", fmt.Errorf("no location passes /mcp on")
	}
	if !nginxHeader.MatchString(body) { // only then the server's own count
		body = nginxLocation.ReplaceAllString(settings, "")
	}
	host := "$proxy_host"
	if m := nginxHost.FindStringSubmatch(body); m != nil {
		host = m[1]
	}
	switch host {
	case "$host", "$http_host", "$server_name":
		return public, nil
	case "$proxy_host":
		return pass[1], nil
	}
	if strings.Contains(host, "$") {
		return "", fmt.Errorf("this test does not know nginx's %s", host)
	}
	return host, nil
}

var (
	caddyProxy = regexp.MustCompile(`(?:handle\s+(\S+)\s*\{\s*)?reverse_proxy\s+(?:([/*@]\S*)\s+)?([^\s{}]+)(?:[ \t]*\{([^{}]*)\})?`)
	caddyHost  = regexp.MustCompile(`header_up\s+Host\s+(\S+)`)
)

func hostFromCaddy(settings, public string) (string, error) {
	settings = strings.NewReplacer("{upstream_hostport}", "UPSTREAM", "{http.reverse_proxy.upstream.hostport}", "UPSTREAM",
		"{host}", public, "{http.request.host}", public).Replace(settings)
	host, best := "", -1
	for _, m := range caddyProxy.FindAllStringSubmatch(settings, -1) {
		where := m[1] + m[2]
		if strings.HasPrefix(where, "@") {
			return "", fmt.Errorf("this test does not know Caddy's %s", where)
		}
		prefix, open := strings.CutSuffix(where, "*")
		if where != "" && where != "/mcp" && !(open && strings.HasPrefix("/mcp", prefix)) || len(where) <= best {
			continue
		}
		host, best = public, len(where)
		if set := caddyHost.FindStringSubmatch(m[4]); set != nil {
			host = strings.ReplaceAll(set[1], "UPSTREAM", m[3])
		}
	}
	if best < 0 {
		return "", fmt.Errorf("nothing passes /mcp on")
	}
	return host, nil
}

// sentAs is a proxy that sends every request to addr, with one host name.
type sentAs struct{ addr, host string }

func (p sentAs) RoundTrip(req *http.Request) (*http.Response, error) {
	sent := req.Clone(req.Context())
	sent.URL.Scheme, sent.URL.Host, sent.Host = "http", p.addr, p.host
	return http.DefaultTransport.RoundTrip(sent)
}

// TestTheProxySettingsOfTheGuidesReachMCP is GRD-R9: whoever copies the proxy's
// settings from any of our pages has an MCP endpoint that answers, with the app
// in a container or not.
func TestTheProxySettingsOfTheGuidesReachMCP(t *testing.T) {
	t.Parallel()
	const public = "forms.example.com"
	p := newProgram(t, forAnyFolder(t))
	p.last = []string{"BASE_URL=https://" + public, "MCP_ENABLED=true"}
	out, err := p.run(nil, "token", "create", "admin", "agent", "read").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	token := tokenIn(t, string(out))
	addr := strings.TrimPrefix(p.start(t), "http://")
	answers := func(host string) int {
		client := &http.Client{Transport: sentAs{addr, host}}
		status, _, err := support.Ask(client.Do, "https://"+public, token, "list_forms", nil)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	if status := answers(public); status != http.StatusForbidden {
		t.Errorf("with the public name /mcp answers %d and no longer 403, so the pages need not speak of it", status)
	}

	settings := 0
	for _, page := range docPages {
		for _, m := range fence.FindAllStringSubmatch(contentOf(t, page), -1) {
			if !strings.Contains(m[2], "proxy_pass") && !strings.Contains(m[2], "reverse_proxy") {
				continue
			}
			settings++
			host, err := hostSent(m[2], public)
			if err != nil {
				t.Errorf("GRD-R9 %s: %v:\n%s", page, err, m[2])
			} else if status := answers(host); status != http.StatusOK {
				t.Errorf("GRD-R9 %s: a proxy on the same computer sends the host name %q for /mcp, and is answered %d:\n%s", page, host, status, m[2])
			}
		}
	}
	if settings < 2 {
		t.Errorf("found the settings of %d proxies, and docs/deployment.md has two", settings)
	}
	matches(t, contentOf(t, "docs/upgrading.md"), "GRD-R9", "which host name a proxy on the same computer sends for /mcp",
		`/mcp\b`, `(?i)\bproxy\b`, `(?i)\bhost\b`, `\b(?:localhost|127\.0\.0\.1):8080\b`)
}

func TestTheHostNameAProxySends(t *testing.T) {
	t.Parallel()
	const pass = " proxy_pass http://127.0.0.1:8080; "
	for settings, want := range map[string]string{
		"location / {" + pass + "}":                                                                                          "127.0.0.1:8080",
		"location / {" + pass + "proxy_set_header Host $host; }":                                                             "PUBLIC",
		"location / {" + pass + "proxy_set_header Host $host; } location /mcp {" + pass + "}":                                "127.0.0.1:8080",
		"location = /mcp {" + pass + "proxy_set_header Host $proxy_host; } location / {" + pass + "}":                        "127.0.0.1:8080",
		"location /mcp {" + pass + "proxy_set_header Host localhost:8080; }":                                                 "localhost:8080",
		"proxy_set_header Host $host; location /mcp {" + pass + "}":                                                          "PUBLIC",
		"proxy_set_header Host $host; location /mcp {" + pass + "proxy_set_header X-A b; }":                                  "127.0.0.1:8080",
		"location /mcpx {" + pass + "} location / {" + pass + "proxy_set_header Host $http_host; }":                          "PUBLIC",
		"a.example {\n reverse_proxy localhost:8080\n}":                                                                      "PUBLIC",
		"a.example {\n reverse_proxy localhost:8080 {\n header_up Host {upstream_hostport}\n }\n}":                           "localhost:8080",
		"a.example {\n reverse_proxy /mcp localhost:8080 {\n header_up Host localhost\n }\n reverse_proxy localhost:8080\n}": "localhost",
		"a.example {\n reverse_proxy /other localhost:8080 {\n header_up Host localhost\n }\n reverse_proxy x:1\n}":          "PUBLIC",
		"a.example {\n handle /mcp* {\n reverse_proxy h:1 {\n header_up Host {upstream_hostport}\n }\n }\n}":                 "h:1",
	} {
		if got, err := hostSent(settings, "PUBLIC"); err != nil || got != want {
			t.Errorf("%q sends %q (%v), want %q", settings, got, err, want)
		}
	}
	for _, settings := range []string{"location /x {" + pass + "}", "location /mcp {" + pass + "proxy_set_header Host $my; }", "a {\n reverse_proxy @mcp x:1\n}", ""} {
		if got, err := hostSent(settings, "PUBLIC"); err == nil {
			t.Errorf("%q sends %q, and this does not know", settings, got)
		}
	}
}
