package hosted

import (
	"go/ast"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/flash"
)

// Which address a browser keeps as the question of an app (T9 and T11 of phase 2). The ways on
// which it is kept, and what it leads to, are in hosted_onward_test.go of the root package.

const aQuestion = "/oauth/authorize?client_id=zz&redirect_uri=http%3A%2F%2F127.0.0.1%3A9%2Fcallback&state=a%26b%3Dc"

// asksThenNames is a browser of somebody in no organization that was asked at an address, and
// names one then. It gives where that leads, and "home" for the organization.
func (o *team) asksThenNames(email, at string, meanwhile func()) string {
	o.t.Helper()
	o.as(o.account(email))
	for _, c := range o.sends("203.0.113.1", "GET", "/first?next="+url.QueryEscape(at), nil).Result().Cookies() {
		if n := len(c.Name) + len(c.Value); n > 4096 {
			o.t.Errorf("the browser is sent a cookie of %d letters, which it can't keep", n)
		}
	}
	o.then("/first?next="+url.QueryEscape(at), nil, 200, "Name your organization")
	if meanwhile != nil {
		meanwhile()
	}
	w := o.sends("203.0.113.1", "POST", "/first", url.Values{"name": {"Harbour"}})
	to := w.Header().Get("Location")
	if w.Code != 303 {
		o.t.Errorf("naming one is answered %d", w.Code)
	}
	if strings.HasPrefix(to, "/o/") && strings.HasSuffix(to, "/admin") {
		return "home"
	}
	return to
}

func TestOnlyTheAddressOfAQuestionIsKept(t *testing.T) { // ORG-AC15, ORG-AC34
	t.Parallel()
	long := aQuestion + "&x=" + strings.Repeat("a", 2000)
	for what, tc := range map[string]struct{ at, leads string }{
		"a question":                      {aQuestion, aQuestion},
		"a long one":                      {long, long},
		"no address":                      {"", "home"},
		"one of a page":                   {"/admin/organization?client_id=zz", "home"},
		"one of an organization":          {"/o/zz/oauth/authorize?client_id=zz", "home"},
		"one that begins as it does":      {"/oauth/authorizer?client_id=zz", "home"},
		"one below it":                    {"/oauth/authorize/more?client_id=zz", "home"},
		"another one of apps":             {"/oauth/token?client_id=zz", "home"},
		"with nothing asked":              {"/oauth/authorize", "home"},
		"another site":                    {"https://evil.example" + aQuestion, "home"},
		"another site without a scheme":   {"//evil.example" + aQuestion, "home"},
		"another site by a backslash":     {`/\evil.example` + aQuestion, "home"},
		"a page by way of the question":   {"/oauth/authorize/../../admin?client_id=zz", "home"},
		"with a line break":               {aQuestion + "\r\nSet-Cookie: zz=1", "home"},
		"with a zero byte":                {aQuestion + "\x00", "home"},
		"behind a blank":                  {" " + aQuestion, "home"},
		"in capitals":                     {strings.ToUpper(aQuestion), "home"},
		"one that no cookie has room for": {aQuestion + "&x=" + strings.Repeat("a", 5000), "home"},
		"one that is just over it":        {aQuestion + "&x=" + strings.Repeat("a", 3000), "home"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			if got := o.asksThenNames("jon@people.example", tc.at, nil); got != tc.leads {
				t.Errorf("ORG-AC15 asked at %.120q, he is led to %.120q, want %.120q", tc.at, got, tc.leads)
			}
		})
	}
}

// TestAQuestionOfNobodysMakingIsNotLedTo: what a cookie holds that this program did not write
// for it, or whose time is over.
func TestAQuestionOfNobodysMakingIsNotLedTo(t *testing.T) { // ORG-AC15, ORG-AC34, C2
	t.Parallel()
	for what, change := range map[string]func(o *team){
		"altered":               func(o *team) { o.jar[questionCookie] = "x" + o.jar[questionCookie] },
		"as it is written":      func(o *team) { o.jar[questionCookie] = aQuestion },
		"sealed without a name": func(o *team) { o.jar[questionCookie] = flash.Seal(o.a.SecretKey, aQuestion) },
		"sealed for another cookie": func(o *team) {
			w := httptest.NewRecorder()
			o.a.cookie(w, doneCookie, time.Hour, aQuestion)
			o.jar[questionCookie] = w.Result().Cookies()[0].Value
		},
		"sealed with another key": func(o *team) {
			w, other := httptest.NewRecorder(), New(Options{SecretKey: strings.Repeat("z", 32), Now: o.now})
			other.cookie(w, questionCookie, time.Hour, aQuestion)
			o.jar[questionCookie] = w.Result().Cookies()[0].Value
		},
		"with a field more": func(o *team) {
			w := httptest.NewRecorder()
			o.a.cookie(w, questionCookie, time.Hour, aQuestion, "more")
			o.jar[questionCookie] = w.Result().Cookies()[0].Value
		},
		"of two days ago": func(o *team) { o.clock.Add(int64(48 * time.Hour)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			if got := o.asksThenNames("jon@people.example", aQuestion, func() { change(o) }); got != "home" {
				t.Errorf("ORG-AC15 %s, it leads to %.120q", what, got)
			}
		})
	}
}

// TestWhatTheCookieOfAQuestionKeepsLastsAsLong: the page about privacy says one number for the question of an app and for
// the plan that was chosen, so both are kept by its constant and not by another that happens to be as long today.
func TestWhatTheCookieOfAQuestionKeepsLastsAsLong(t *testing.T) { // LCH-R3
	t.Parallel()
	_, files := astcheck.Package(t, ".")
	kept := 0
	for path, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, is := n.(*ast.CallExpr)
			if !is || len(call.Args) < 3 {
				return true
			}
			if name, is := call.Args[1].(*ast.Ident); !is || name.Name != "questionCookie" {
				return true
			}
			if of, is := call.Fun.(*ast.SelectorExpr); !is || of.Sel.Name != "cookie" {
				return true
			}
			kept++
			if life, is := call.Args[2].(*ast.Ident); !is || life.Name != "questionFor" {
				t.Errorf("LCH-R3 %s keeps the cookie of a question by something else than questionFor", path)
			}
			return true
		})
	}
	if kept < 2 {
		t.Errorf("%d places keep that cookie, want that of a question and that of a plan: this looks past them", kept)
	}
}
