package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/auth/fakeidp"
	"github.com/subpathdev/shopping/internal/config"
)

const mcpAudience = "https://mcp.example/shopping/mcp"

// lab is the whole service with the login, next to a fake identity provider.
type lab struct {
	t   *testing.T
	app *app
	web *httptest.Server
	idp *fakeidp.Server
	ids *httptest.Server
}

func newLab(t *testing.T, extra map[string]string) *lab {
	t.Helper()
	l := &lab{t: t}
	l.idp = fakeidp.New("shopping", "s3cret",
		fakeidp.User{Sub: "sub-jan", Name: "Jan", Groups: []string{"shopping", "other"}},
		fakeidp.User{Sub: "sub-jessi", Name: "Jessi", Groups: []string{"shopping"}},
		fakeidp.User{Sub: "sub-eve", Name: "Eve", Groups: []string{"other"}},
	)
	l.ids = httptest.NewServer(l.idp.Handler())
	t.Cleanup(l.ids.Close)
	l.idp.Issuer = l.ids.URL
	// The web server's address is the public URL, so it starts first.
	var handler http.Handler
	l.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(l.web.Close)
	env := map[string]string{
		"AUTH_MODE": "oidc", "DATA_DIR": filepath.Join(t.TempDir(), "data"), "OIDC_ISSUER": l.ids.URL, "OIDC_CLIENT_ID": "shopping",
		"OIDC_CLIENT_SECRET": "s3cret", "PUBLIC_URL": l.web.URL, "MCP_AUDIENCE": mcpAudience,
	}
	for k, v := range extra {
		env[k] = strings.ReplaceAll(v, "{PUBLIC}", l.web.URL)
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	l.app, err = newApp(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.app.db.Close() })
	handler = l.app.api
	return l
}

// browser is a client with cookies, the way a person's phone is.
type browser struct {
	l *lab
	c *http.Client
}

func (l *lab) browser(user string) *browser {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if user != "" {
		res, err := c.Get(l.ids.URL + "/switch?user=" + user)
		if err != nil {
			l.t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	return &browser{l: l, c: c}
}

func (b *browser) do(method, path, body string, headers map[string]string) (int, string) {
	b.l.t.Helper()
	req, err := http.NewRequest(method, b.l.web.URL+path, strings.NewReader(body))
	if err != nil {
		b.l.t.Fatal(err)
	}
	if body != "" || method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.l.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

// signIn runs the login the way a browser does and returns where it ended.
func (b *browser) signIn(returnTo string) (int, string) {
	b.l.t.Helper()
	return b.do("GET", "/auth/login?return_to="+url.QueryEscape(returnTo), "", nil)
}

func jsonField(t *testing.T, body, field string) any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return m[field]
}

func TestLoginOnlyForTheAccessGroup(t *testing.T) {
	l := newLab(t, nil)
	jan := l.browser("sub-jan")
	if code, body := jan.do("GET", "/api/v1/list", "", nil); code != 401 {
		t.Fatalf("without a session: %d %s", code, body)
	}
	if code, _ := jan.signIn("/"); code != 200 {
		t.Fatalf("sign in: %d", code)
	}
	code, body := jan.do("GET", "/api/v1/me", "", nil)
	if code != 200 || jsonField(t, body, "member") != true || jsonField(t, body, "role") != "owner" || jsonField(t, body, "name") != "Jan" {
		t.Fatalf("the first account owns the household: %d %s", code, body)
	}
	if code, body := jan.do("GET", "/api/v1/list", "", nil); code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}

	// An account outside the group does not get in, and gets no session.
	eve := l.browser("sub-eve")
	code, body = eve.signIn("/")
	if code != 403 || !strings.Contains(body, "not in the group shopping") {
		t.Errorf("outside the group: %d %s", code, body)
	}
	if code, _ := eve.do("GET", "/api/v1/me", "", nil); code != 401 {
		t.Errorf("eve has a session: %d", code)
	}
}

func TestLoginRefusesForeignAndStaleCallbacks(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser("sub-jan")
	// A callback without a login that started in this browser.
	if code, _ := b.do("GET", "/auth/callback?code=x&state=y", "", nil); code != 400 {
		t.Errorf("callback without a start: %d", code)
	}
	// A return address on another site is ignored.
	if code, body := b.signIn("//evil.example/x"); code != 200 || strings.Contains(body, "evil") {
		t.Errorf("open redirect: %d", code)
	}
	for _, bad := range []string{"https://evil.example", "//evil.example", "/\\evil.example"} {
		b2 := l.browser("sub-jan")
		res, err := b2.c.Get(l.web.URL + "/auth/login?return_to=" + url.QueryEscape(bad))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.Request.URL.Host != strings.TrimPrefix(l.web.URL, "http://") {
			t.Errorf("%s ended at %s", bad, res.Request.URL)
		}
	}
	// A state from one browser does not work in another.
	b3 := l.browser("sub-jan")
	noRedirect := &http.Client{Jar: b3.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.Get(l.web.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	authURL, _ := url.Parse(res.Header.Get("Location"))
	if authURL.Query().Get("code_challenge_method") != "S256" || authURL.Query().Get("state") == "" || authURL.Query().Get("nonce") == "" {
		t.Errorf("no PKCE, state or nonce: %s", authURL)
	}
	other := l.browser("sub-jan")
	if code, _ := other.do("GET", "/auth/callback?code=x&state="+authURL.Query().Get("state"), "", nil); code != 400 {
		t.Errorf("a state from another browser: %d", code)
	}
}

func TestInviteFlowBetweenTwoAccounts(t *testing.T) {
	l := newLab(t, nil)
	jan, jessi := l.browser("sub-jan"), l.browser("sub-jessi")
	jan.signIn("/")
	jessi.signIn("/")

	// Jessi is in the group but no member: she sees who she is, nothing else.
	code, body := jessi.do("GET", "/api/v1/me", "", nil)
	if code != 200 || jsonField(t, body, "member") != false {
		t.Fatalf("me before: %d %s", code, body)
	}
	if code, body := jessi.do("GET", "/api/v1/list", "", nil); code != 403 || !strings.Contains(body, "invite link") {
		t.Errorf("list without a household: %d %s", code, body)
	}
	if code, body := jessi.do("POST", "/api/v1/invites", `{"kind":"join"}`, nil); code != 403 {
		t.Errorf("invite without a household: %d %s", code, body)
	}

	// Jan invites her; the code works once.
	code, body = jan.do("POST", "/api/v1/invites", `{"kind":"join"}`, nil)
	if code != 200 {
		t.Fatalf("invite: %d %s", code, body)
	}
	invite := jsonField(t, body, "code").(string)
	if code, _ := jessi.do("POST", "/api/v1/invites/redeem", `{"code":"`+strings.Repeat("a", 43)+`"}`, nil); code != 400 {
		t.Errorf("a wrong code: %d", code)
	}
	if code, body := jessi.do("POST", "/api/v1/invites/redeem", `{"code":"`+invite+`"}`, nil); code != 200 || jsonField(t, body, "role") != "member" {
		t.Fatalf("redeem: %d %s", code, body)
	}
	if code, _ := jessi.do("POST", "/api/v1/invites/redeem", `{"code":"`+invite+`"}`, nil); code != 400 && code != 409 {
		t.Errorf("redeem twice: %d", code)
	}

	// One shared list, with who did what.
	jan.do("POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk"},{"name":"gift","private":true}]}]}`, nil)
	jessi.do("POST", "/api/v1/sync", `{"operations":[{"id":"op-000002","type":"add","items":[{"name":"bread"}]},{"id":"op-000003","type":"check","names":["milk"]}]}`, nil)
	_, listed := jessi.do("GET", "/api/v1/list?include_bought=true", "", nil)
	if !strings.Contains(listed, `"bread"`) || !strings.Contains(listed, `"added_by":"Jessi"`) || !strings.Contains(listed, `"bought_by":"Jessi"`) || strings.Contains(listed, "gift") {
		t.Errorf("jessi sees: %s", listed)
	}
	if _, listed := jan.do("GET", "/api/v1/list", "", nil); !strings.Contains(listed, "gift") || !strings.Contains(listed, `"private":true`) {
		t.Errorf("jan sees: %s", listed)
	}
	_, members := jan.do("GET", "/api/v1/members", "", nil)
	if strings.Count(members, `"name"`) != 2 {
		t.Errorf("members %s", members)
	}

	// A language per member.
	if code, body := jessi.do("PATCH", "/api/v1/me", `{"language":"en"}`, nil); code != 200 || jsonField(t, body, "language") != "en" {
		t.Errorf("language: %d %s", code, body)
	}
	if _, cats := jessi.do("GET", "/api/v1/categories", "", nil); !strings.Contains(cats, "supermarket") {
		t.Errorf("her categories are not in her language: %s", cats)
	}
	if _, cats := jan.do("GET", "/api/v1/categories", "", nil); !strings.Contains(cats, "Supermarkt") {
		t.Errorf("his categories changed: %s", cats)
	}

	// Writes from another site are refused even with a valid session.
	if code, _ := jan.do("POST", "/api/v1/sync", `{"operations":[{"id":"op-000009","type":"add","items":[{"name":"x"}]}]}`, map[string]string{"Origin": "https://evil.example"}); code != 403 {
		t.Errorf("cross-origin write: %d", code)
	}
	if code, _ := jan.do("POST", "/api/v1/sync", `{}`, map[string]string{"Content-Type": "text/plain"}); code != 415 {
		t.Errorf("text/plain write: %d", code)
	}

	// Sign-out ends the session.
	if code, _ := jessi.do("POST", "/auth/logout", "", nil); code != 204 {
		t.Errorf("logout: %d", code)
	}
	if code, _ := jessi.do("GET", "/api/v1/me", "", nil); code != 401 {
		t.Errorf("after logout: %d", code)
	}
}

// bearer adds an access token to every request.
type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func mcpClient(t *testing.T, l *lab, token string) (*mcp.ClientSession, error) {
	t.Helper()
	srv := httptest.NewServer(l.app.mcp)
	t.Cleanup(srv.Close)
	return mcp.NewClient(&mcp.Implementation{Name: "claude", Version: "1"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{token}}}, nil)
}

func TestMCPIdentityFromTheToken(t *testing.T) {
	l := newLab(t, nil)
	jan, jessi := l.browser("sub-jan"), l.browser("sub-jessi")
	jan.signIn("/")
	jessi.signIn("/")

	call := func(cs *mcp.ClientSession, tool string, args map[string]any) (map[string]any, string) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			return nil, res.Content[0].(*mcp.TextContent).Text
		}
		return res.StructuredContent.(map[string]any), ""
	}
	cs, err := mcpClient(t, l, l.idp.AccessToken("sub-jan", mcpAudience))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	if out, e := call(cs, "add_items", map[string]any{"items": []map[string]any{{"name": "milk"}}}); e != "" || out["changed"] != true {
		t.Fatalf("add as a member: %v %q", out, e)
	}
	// The same list as in the web app, and the item says who added it.
	if _, listed := jan.do("GET", "/api/v1/list", "", nil); !strings.Contains(listed, `"added_by":"Jan"`) {
		t.Errorf("web list: %s", listed)
	}

	// A token for an account that is no member: the tools say what to do.
	cs2, err := mcpClient(t, l, l.idp.AccessToken("sub-jessi", mcpAudience))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs2.Close() }()
	if _, e := call(cs2, "list_items", nil); !strings.Contains(e, "invite link") {
		t.Errorf("no member: %q", e)
	}

	// No token, another audience, a token of nobody who ever signed in.
	if _, err := mcpClient(t, l, ""); err == nil {
		t.Error("a call without a token was accepted")
	}
	if _, err := mcpClient(t, l, l.idp.AccessToken("sub-jan", "https://mcp.example/notes/mcp")); err == nil {
		t.Error("a token for another endpoint was accepted")
	}
	cs3, err := mcpClient(t, l, l.idp.AccessToken("sub-nobody", mcpAudience))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs3.Close() }()
	if _, e := call(cs3, "list_items", nil); !strings.Contains(e, "invite link") {
		t.Errorf("unknown subject: %q", e)
	}
}

func TestMCPHeaderAndSubjectModes(t *testing.T) {
	l := newLab(t, map[string]string{"MCP_IDENTITY": "header", "MCP_SUBJECT_HEADER": "X-Sub"})
	l.browser("sub-jan").signIn("/")
	srv := httptest.NewServer(l.app.mcp)
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Errorf("no header: %d", res.StatusCode)
	}

	l2 := newLab(t, map[string]string{"MCP_IDENTITY": "subject", "MCP_SUBJECT": "sub-jan"})
	l2.browser("sub-jan").signIn("/")
	cs, err := mcpClient(t, l2, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_items"}); err != nil || res.IsError {
		t.Errorf("subject mode: %v %v", res, err)
	}
}

func TestConfigNeedsTheLoginSettings(t *testing.T) {
	for _, env := range []map[string]string{
		{"AUTH_MODE": "oidc"},
		{"AUTH_MODE": "oidc", "OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "x", "PUBLIC_URL": "https://a.example"},                      // jwt needs MCP_AUDIENCE
		{"AUTH_MODE": "oidc", "OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "x", "PUBLIC_URL": "https://a.example", "MCP_IDENTITY": "x"}, // unknown mode
	} {
		if _, err := config.Load(func(k string) string { return env[k] }); err == nil {
			t.Errorf("accepted %v", env)
		}
	}
}

// Two members work on one list while offline and replay their queues, some of
// them twice (a lost response): the list is the same, and private items stay private.
func TestTwoWritersReplayQueues(t *testing.T) {
	l := newLab(t, nil)
	jan, jessi := l.browser("sub-jan"), l.browser("sub-jessi")
	jan.signIn("/")
	jessi.signIn("/")
	_, inv := jan.do("POST", "/api/v1/invites", `{"kind":"join"}`, nil)
	jessi.do("POST", "/api/v1/invites/redeem", `{"code":"`+jsonField(t, inv, "code").(string)+`"}`, nil)

	jan.do("POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"1"}]}]}`, nil)
	jessi.do("POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk"}]}]}`, nil) // an id of her own queue

	// Offline queues: both change the milk, Jessi also ticks bread that Jan removes meanwhile.
	janQueue := `{"operations":[
	  {"id":"op-000010","type":"add","items":[{"name":"milk","quantity":"2"},{"name":"gift for Jessi","private":true}]},
	  {"id":"op-000011","type":"add","items":[{"name":"bread"}]}]}`
	jessiQueue := `{"operations":[
	  {"id":"op-000020","type":"add","items":[{"name":"milk","quantity":"3"},{"name":"surprise","private":true}]},
	  {"id":"op-000021","type":"check","names":["bread"]}]}`
	janRemove := `{"operations":[{"id":"op-000012","type":"remove","names":["bread"]}]}`

	jan.do("POST", "/api/v1/sync", janQueue, nil)
	jan.do("POST", "/api/v1/sync", janRemove, nil)
	_, first := jessi.do("POST", "/api/v1/sync", jessiQueue, nil) // her tick of bread meets a removed item
	if !strings.Contains(first, "not_found") && !strings.Contains(first, "rejected") && strings.Contains(first, `"bread"`) && strings.Contains(first, "bought_by") {
		t.Errorf("a tick on a removed item must not resurrect it: %s", first)
	}

	snapshot := func(b *browser) string {
		_, body := b.do("GET", "/api/v1/list?include_bought=true", "", nil)
		return body
	}
	beforeJan, beforeJessi := snapshot(jan), snapshot(jessi)
	// The responses were lost: both replay everything.
	jan.do("POST", "/api/v1/sync", janQueue, nil)
	jan.do("POST", "/api/v1/sync", janRemove, nil)
	jessi.do("POST", "/api/v1/sync", jessiQueue, nil)
	if got := snapshot(jan); got != beforeJan {
		t.Errorf("jan's list changed by a replay:\n%s\n%s", beforeJan, got)
	}
	if got := snapshot(jessi); got != beforeJessi {
		t.Errorf("jessi's list changed by a replay:\n%s\n%s", beforeJessi, got)
	}
	// Later wins for the quantity, one milk only.
	if strings.Count(beforeJan, `"name":"milk"`) != 1 || !strings.Contains(beforeJan, `"quantity":"3"`) {
		t.Errorf("milk: %s", beforeJan)
	}
	// Private items never cross over, in either direction.
	if strings.Contains(beforeJessi, "gift for Jessi") || strings.Contains(beforeJan, "surprise") {
		t.Errorf("a private item leaked:\njan %s\njessi %s", beforeJan, beforeJessi)
	}
	if !strings.Contains(beforeJan, "gift for Jessi") || !strings.Contains(beforeJessi, "surprise") {
		t.Errorf("a member lost its own private item:\njan %s\njessi %s", beforeJan, beforeJessi)
	}
	// The removed bread did not come back.
	if strings.Contains(beforeJan, "bread") {
		t.Errorf("bread is back: %s", beforeJan)
	}
}

// loginRedirect asks /auth/login without following the redirect and returns
// the address it sends the browser to.
func (b *browser) loginRedirect() *url.URL {
	b.l.t.Helper()
	c := &http.Client{Jar: b.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(b.l.web.URL + "/auth/login?return_to=%2F")
	if err != nil {
		b.l.t.Fatal(err)
	}
	_ = res.Body.Close()
	loc, err := res.Location()
	if err != nil {
		b.l.t.Fatalf("no redirect: %d %v", res.StatusCode, err)
	}
	return loc
}

func TestSignOutEndsTheSessionAndTheNextLoginAsksAgain(t *testing.T) {
	l := newLab(t, nil)
	jan := l.browser("jan")

	// A first visit uses single sign-on: no prompt.
	if q := jan.loginRedirect().Query(); q.Get("prompt") != "" || q.Get("max_age") != "" {
		t.Errorf("first login: %v", q)
	}
	if code, _ := jan.signIn("/"); code != 200 {
		t.Fatalf("sign in: %d", code)
	}
	if code, _ := jan.do("GET", "/api/v1/me", "", nil); code != 200 {
		t.Fatalf("me: %d", code)
	}

	// The web app signs out with a POST that has no body and no content type;
	// that must work (it once got 415 and left the session alive).
	if code, _ := jan.do("POST", "/auth/logout", "", map[string]string{"Content-Type": ""}); code != 204 {
		t.Fatalf("logout without a body: %d", code)
	}
	if code, _ := jan.do("GET", "/api/v1/me", "", nil); code != 401 {
		t.Errorf("after logout: %d", code)
	}
	// ...but never across sites.
	if code, _ := jan.do("POST", "/auth/logout", "", map[string]string{"Origin": "https://evil.example", "Content-Type": ""}); code != 403 {
		t.Errorf("cross-site logout: %d", code)
	}

	// The next login must ask for the passkey or password again.
	q := jan.loginRedirect().Query()
	if q.Get("prompt") != "login" || q.Get("max_age") != "0" {
		t.Errorf("login after sign-out: %v", q)
	}
	// Once signed in again, single sign-on is back to normal.
	if code, _ := jan.signIn("/"); code != 200 {
		t.Fatalf("sign in again: %d", code)
	}
	if q := jan.loginRedirect().Query(); q.Get("prompt") != "" || q.Get("max_age") != "" {
		t.Errorf("login after signing in again: %v", q)
	}
}

func TestSignOutAtTheProvider(t *testing.T) {
	logout := func(b *browser) (int, string) {
		return b.do("POST", "/auth/logout", "", map[string]string{"Content-Type": ""})
	}

	t.Run("configured and advertised: the browser is sent to the provider", func(t *testing.T) {
		l := newLab(t, map[string]string{"OIDC_POST_LOGOUT_REDIRECT_URL": "{PUBLIC}/"})
		l.idp.EndSession = true
		jan := l.browser("jan")
		if code, _ := jan.signIn("/"); code != 200 {
			t.Fatalf("sign in: %d", code)
		}
		code, body := logout(jan)
		if code != 200 {
			t.Fatalf("logout: %d %s", code, body)
		}
		next, _ := jsonField(t, body, "redirect").(string)
		u, err := url.Parse(next)
		if err != nil || u.Host != strings.TrimPrefix(l.ids.URL, "http://") || u.Path != "/end-session" {
			t.Fatalf("redirect: %q", next)
		}
		q := u.Query()
		if q.Get("client_id") != "shopping" || q.Get("post_logout_redirect_uri") != l.web.URL+"/" || strings.Count(q.Get("id_token_hint"), ".") != 2 {
			t.Errorf("end-session query: %v", q)
		}
		// Our session is gone before the provider is even asked.
		if code, _ := jan.do("GET", "/api/v1/me", "", nil); code != 401 {
			t.Errorf("after logout: %d", code)
		}
		// Following it ends the session at the provider and comes back to the app.
		res, err := jan.c.Get(next)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.Request.URL.String() != l.web.URL+"/" {
			t.Errorf("came back to %s", res.Request.URL)
		}
		if got := l.idp.EndSessionRequests(); len(got) != 1 {
			t.Errorf("end-session requests: %v", got)
		}
		// And no automatic login: the app still answers 401.
		if code, _ := jan.do("GET", "/api/v1/me", "", nil); code != 401 {
			t.Errorf("after coming back: %d", code)
		}
	})

	t.Run("configured but the provider has no end_session_endpoint: fall back to prompt=login", func(t *testing.T) {
		l := newLab(t, map[string]string{"OIDC_POST_LOGOUT_REDIRECT_URL": "{PUBLIC}/"})
		jan := l.browser("jan")
		_, _ = jan.signIn("/")
		if code, _ := logout(jan); code != 204 {
			t.Fatalf("logout: %d", code)
		}
		if q := jan.loginRedirect().Query(); q.Get("prompt") != "login" {
			t.Errorf("login after sign-out: %v", q)
		}
	})

	t.Run("advertised but not configured: sign out here only", func(t *testing.T) {
		l := newLab(t, nil)
		l.idp.EndSession = true
		jan := l.browser("jan")
		_, _ = jan.signIn("/")
		if code, _ := logout(jan); code != 204 {
			t.Fatalf("logout: %d", code)
		}
		if len(l.idp.EndSessionRequests()) != 0 {
			t.Error("the provider was asked without being configured")
		}
	})
}
