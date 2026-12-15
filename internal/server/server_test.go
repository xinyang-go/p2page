package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"p2page/internal/store"
)

type testEnv struct {
	t   *testing.T
	cfg Config
	st  *store.Store
	srv *Server
	ts  *httptest.Server
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	cfg := Config{
		Domain:           "yuzi.win",
		PublicScheme:     "http",
		DataDir:          t.TempDir(),
		AdminUsername:    "admin",
		AdminPassword:    "AdminPass123!",
		AdminDisplayName: "Administrator",
		Version:          "test",
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "p2page.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := EnsureInitialAdmin(context.Background(), cfg, st); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := New(cfg, st, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		srv.Shutdown()
		ts.Close()
		st.Close()
	})
	return &testEnv{t: t, cfg: cfg, st: st, srv: srv, ts: ts}
}

var noRedirectClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}

func (e *testEnv) request(method, host, path string, body any, headers map[string]string) *http.Response {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			rdr = strings.NewReader(v)
		default:
			b, _ := json.Marshal(v)
			rdr = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := noRedirectClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func apiHeaders(cookie string) map[string]string {
	h := map[string]string{"X-P2Page-Request": "1", "Content-Type": "application/json"}
	if cookie != "" {
		h["Cookie"] = cookie
	}
	return h
}

func decodeBody(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode response %q: %v", string(b), err)
	}
	return out
}

func (e *testEnv) login(username, password string) string {
	e.t.Helper()
	resp := e.request(http.MethodPost, "yuzi.win", "/api/login", map[string]string{"username": username, "password": password}, apiHeaders(""))
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		e.t.Fatalf("login failed: %d %s", resp.StatusCode, string(b))
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			return c.Name + "=" + c.Value
		}
	}
	e.t.Fatal("login did not set session cookie")
	return ""
}

func (e *testEnv) createClient(cookie, name string) (int64, string) {
	e.t.Helper()
	resp := e.request(http.MethodPost, "yuzi.win", "/api/clients", map[string]any{"name": name}, apiHeaders(cookie))
	data := decodeBody(e.t, resp)
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("create client: %d %+v", resp.StatusCode, data)
	}
	client := data["client"].(map[string]any)
	return int64(client["id"].(float64)), data["token"].(string)
}

func (e *testEnv) createApp(cookie, appname string, clientID int64, public bool) int64 {
	e.t.Helper()
	resp := e.request(http.MethodPost, "yuzi.win", "/api/apps", map[string]any{
		"appname": appname, "display_name": "Test App", "client_id": clientID,
		"upstream_url": "http://127.0.0.1:18099", "is_public": public, "ice_servers": []any{},
	}, apiHeaders(cookie))
	data := decodeBody(e.t, resp)
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("create app: %d %+v", resp.StatusCode, data)
	}
	return int64(data["app"].(map[string]any)["id"].(float64))
}

func TestHTTPAPIsAndHostRouting(t *testing.T) {
	e := newTestEnv(t)

	// Health and root shell.
	resp := e.request(http.MethodGet, "yuzi.win", "/healthz", nil, nil)
	if resp.StatusCode != 200 || decodeBody(t, resp)["status"] != "ok" {
		t.Fatal("health check failed")
	}
	resp = e.request(http.MethodGet, "yuzi.win", "/", nil, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "P2Page 控制台") {
		t.Fatalf("root shell: %d", resp.StatusCode)
	}
	resp = e.request(http.MethodGet, "unknown.example.com", "/", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown host status = %d", resp.StatusCode)
	}
	resp = e.request(http.MethodGet, "www.yuzi.win", "/apps?x=1", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != "http://yuzi.win/apps?x=1" {
		t.Fatalf("www redirect: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// CSRF protection: custom header and origin required.
	resp = e.request(http.MethodPost, "yuzi.win", "/api/login", map[string]string{"username": "admin", "password": "AdminPass123!"}, map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing request marker should be 403, got %d", resp.StatusCode)
	}
	badOrigin := apiHeaders("")
	badOrigin["Origin"] = "https://evil.example"
	resp = e.request(http.MethodPost, "yuzi.win", "/api/login", map[string]string{"username": "admin", "password": "AdminPass123!"}, badOrigin)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross origin should be 403, got %d", resp.StatusCode)
	}
	// Wrong password.
	resp = e.request(http.MethodPost, "yuzi.win", "/api/login", map[string]string{"username": "admin", "password": "wrong-password"}, apiHeaders(""))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", resp.StatusCode)
	}
	resp.Body.Close()

	cookie := e.login("admin", "AdminPass123!")
	resp = e.request(http.MethodGet, "yuzi.win", "/api/me", nil, apiHeaders(cookie))
	me := decodeBody(t, resp)
	if me["user"].(map[string]any)["username"] != "admin" {
		t.Fatalf("unexpected me: %+v", me)
	}

	clientID, token := e.createClient(cookie, "NAS")
	if !strings.HasPrefix(token, "p2p_") {
		t.Fatalf("bad token: %q", token)
	}
	// Invalid upstream URL and missing visibility.
	for _, payload := range []map[string]any{
		{"appname": "bad url", "display_name": "x", "client_id": clientID, "upstream_url": "http://127.0.0.1:18099", "is_public": true},
		{"appname": "badurl", "display_name": "x", "client_id": clientID, "upstream_url": "ftp://127.0.0.1", "is_public": true},
		{"appname": "badurl2", "display_name": "x", "client_id": clientID, "upstream_url": "http://127.0.0.1:18099?x=1", "is_public": true},
		{"appname": "badurl3", "display_name": "x", "client_id": clientID, "upstream_url": "http://127.0.0.1:18099", "is_public": true, "ice_servers": []map[string]any{{"urls": []string{"turn:turn.example.com:3478"}}}},
	} {
		resp = e.request(http.MethodPost, "yuzi.win", "/api/apps", payload, apiHeaders(cookie))
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid app accepted: %+v status=%d", payload, resp.StatusCode)
		}
	}
	appID := e.createApp(cookie, "testapp", clientID, true)
	privateID := e.createApp(cookie, "privapp", clientID, false)

	// App host routing.
	resp = e.request(http.MethodGet, "testapp-admin.yuzi.win", "/some/path?q=1", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "/_p2page/bootstrap.js") {
		t.Fatalf("public app bootstrap: %d", resp.StatusCode)
	}
	resp = e.request(http.MethodGet, "missing-admin.yuzi.win", "/", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("missing app status = %d", resp.StatusCode)
	}
	resp = e.request(http.MethodGet, "privapp-admin.yuzi.win", "/secret?x=1", nil, nil)
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "http://yuzi.win/login?next=") || !strings.Contains(loc, "privapp-admin.yuzi.win") {
		t.Fatalf("private app redirect: %d %q", resp.StatusCode, loc)
	}
	// Logged-in users can open private app bootstrap.
	resp = e.request(http.MethodGet, "privapp-admin.yuzi.win", "/secret", nil, map[string]string{"Cookie": cookie})
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("private app with login status = %d", resp.StatusCode)
	}

	// Session creation requires the worker to be online.
	sessionBody := map[string]string{}
	sessionHeaders := map[string]string{"X-P2Page-Request": "1", "Origin": "http://privapp-admin.yuzi.win", "Cookie": cookie}
	resp = e.request(http.MethodPost, "privapp-admin.yuzi.win", "/_p2page/api/session", sessionBody, sessionHeaders)
	data := decodeBody(t, resp)
	if resp.StatusCode != http.StatusServiceUnavailable || data["code"] != "client_offline" {
		t.Fatalf("offline session: %d %+v", resp.StatusCode, data)
	}
	sessionHeadersNoCookie := map[string]string{"X-P2Page-Request": "1", "Origin": "http://privapp-admin.yuzi.win"}
	resp = e.request(http.MethodPost, "privapp-admin.yuzi.win", "/_p2page/api/session", sessionBody, sessionHeadersNoCookie)
	data = decodeBody(t, resp)
	if resp.StatusCode != http.StatusUnauthorized || data["code"] != "login_required" || data["login_url"] == "" {
		t.Fatalf("private session without login: %d %+v", resp.StatusCode, data)
	}

	// Client websocket authentication.
	wsBase := "ws" + strings.TrimPrefix(e.ts.URL, "http")
	_, badResp, badErr := websocket.DefaultDialer.Dial(wsBase+"/api/signal/client", http.Header{"Authorization": {"Bearer p2p_invalid"}})
	if badErr == nil || badResp == nil || badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token should be rejected: %v %+v", badErr, badResp)
	}
	clientWS, _, err := websocket.DefaultDialer.Dial(wsBase+"/api/signal/client", http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		t.Fatal(err)
	}
	defer clientWS.Close()
	// Wait for hub registration.
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp = e.request(http.MethodGet, "yuzi.win", "/api/clients", nil, apiHeaders(cookie))
		list := decodeBody(t, resp)
		clients := list["clients"].([]any)
		if len(clients) == 1 && clients[0].(map[string]any)["online"] == true {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("client did not become online")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Create a browser signaling ticket for the public app.
	resp = e.request(http.MethodPost, "testapp-admin.yuzi.win", "/_p2page/api/session", map[string]string{}, map[string]string{"X-P2Page-Request": "1", "Origin": "http://testapp-admin.yuzi.win"})
	data = decodeBody(t, resp)
	if resp.StatusCode != 200 {
		t.Fatalf("create session: %d %+v", resp.StatusCode, data)
	}
	ticket := data["ticket"].(string)
	resume := data["resume_token"].(string)
	sid := data["sid"].(string)
	if ticket == "" || resume == "" || sid == "" || data["upstream_origin"] != "http://127.0.0.1:18099" {
		t.Fatalf("unexpected session data: %+v", data)
	}

	dialBrowser := func(path, origin string) (*websocket.Conn, *http.Response, error) {
		d := websocket.Dialer{
			HandshakeTimeout: 3 * time.Second,
			NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				var nd net.Dialer
				return nd.DialContext(ctx, "tcp", e.ts.Listener.Addr().String())
			},
		}
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		return d.Dial("ws://testapp-admin.yuzi.win"+path, h)
	}
	if _, r, err := dialBrowser("/_p2page/ws?ticket="+ticket, "http://evil.example"); err == nil || r == nil || r.StatusCode != http.StatusForbidden {
		t.Fatalf("bad WS origin should be rejected: %v %+v", err, r)
	}
	browserWS, _, err := dialBrowser("/_p2page/ws?ticket="+ticket, "http://testapp-admin.yuzi.win")
	if err != nil {
		t.Fatal(err)
	}
	defer browserWS.Close()

	// Client receives session_start.
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, startMsg, err := clientWS.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var start map[string]any
	_ = json.Unmarshal(startMsg, &start)
	if start["type"] != "session_start" || start["sid"] != sid {
		t.Fatalf("unexpected session_start: %s", startMsg)
	}
	appInfo := start["app"].(map[string]any)
	if appInfo["upstream_url"] != "http://127.0.0.1:18099" || appInfo["display_name"] != "Test App" {
		t.Fatalf("unexpected app info: %+v", appInfo)
	}
	if ice, ok := start["ice_servers"].([]any); !ok || len(ice) == 0 {
		t.Fatalf("default ICE servers missing: %+v", start["ice_servers"])
	}

	// Reusing the one-time ticket must be rejected (error frame then close).
	if conn, _, err := dialBrowser("/_p2page/ws?ticket="+ticket, "http://testapp-admin.yuzi.win"); err == nil {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, msg, readErr := conn.ReadMessage()
		conn.Close()
		if readErr != nil || !strings.Contains(string(msg), `"type":"error"`) {
			t.Fatalf("ticket reuse should be rejected, got msg=%q err=%v", msg, readErr)
		}
	}

	// Relay browser offer -> client, client answer -> browser, ICE both ways.
	if err := browserWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"offer","sdp":{"type":"offer","sdp":"v=0 test"}}`)); err != nil {
		t.Fatal(err)
	}
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, sigMsg, err := clientWS.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var sig map[string]any
	_ = json.Unmarshal(sigMsg, &sig)
	if sig["type"] != "signal" || sig["sid"] != sid || sig["data"].(map[string]any)["type"] != "offer" {
		t.Fatalf("unexpected relayed signal: %s", sigMsg)
	}
	_ = clientWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"signal","sid":"`+sid+`","data":{"type":"answer","sdp":{"type":"answer","sdp":"v=0 answer"}}}`))
	_ = browserWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, ansMsg, err := browserWS.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ansMsg), `"type":"answer"`) {
		t.Fatalf("unexpected answer: %s", ansMsg)
	}
	_ = browserWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"ice","candidate":{"candidate":"candidate:1 1 udp 1 127.0.0.1 1234 typ host","sdpMid":"0","sdpMLineIndex":0}}`))
	_, sigMsg, _ = clientWS.ReadMessage()
	if !strings.Contains(string(sigMsg), `"type":"ice"`) {
		t.Fatalf("ICE not relayed: %s", sigMsg)
	}

	// Hangup terminates the session on both sides.
	_ = browserWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"hangup"}`))
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, endMsg, err := clientWS.ReadMessage()
	if err != nil || !strings.Contains(string(endMsg), `"type":"session_end"`) {
		t.Fatalf("expected session_end, got %s err=%v", endMsg, err)
	}

	// Resume works for a still-pending session if browser WS drops.
	resp = e.request(http.MethodPost, "testapp-admin.yuzi.win", "/_p2page/api/session", map[string]string{}, map[string]string{"X-P2Page-Request": "1", "Origin": "http://testapp-admin.yuzi.win"})
	data = decodeBody(t, resp)
	ticket2 := data["ticket"].(string)
	resume2 := data["resume_token"].(string)
	sid2 := data["sid"].(string)
	bws2, _, err := dialBrowser("/_p2page/ws?ticket="+ticket2, "http://testapp-admin.yuzi.win")
	if err != nil {
		t.Fatal(err)
	}
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, _ = clientWS.ReadMessage() // session_start
	_ = bws2.Close()
	time.Sleep(100 * time.Millisecond)
	bws3, _, err := dialBrowser("/_p2page/ws?sid="+sid2+"&resume="+resume2, "http://testapp-admin.yuzi.win")
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	defer bws3.Close()
	_ = browserWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"hangup"}`)) // clean first session
	// Use resumed connection to signal.
	_ = bws3.WriteMessage(websocket.TextMessage, []byte(`{"type":"offer","sdp":{"type":"offer","sdp":"v=0 resumed"}}`))
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	found := false
	for i := 0; i < 3; i++ {
		_, m, err := clientWS.ReadMessage()
		if err != nil {
			break
		}
		if strings.Contains(string(m), `"v=0 resumed"`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("resumed signaling websocket did not relay offer")
	}

	// Disabling the client kicks its websocket and blocks new sessions.
	resp = e.request(http.MethodPatch, "yuzi.win", "/api/clients/"+jsonNumber(clientID), map[string]any{"enabled": false}, apiHeaders(cookie))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("disable client status = %d", resp.StatusCode)
	}
	_ = clientWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := clientWS.ReadMessage(); err == nil {
		// Drain any final session_end frames until the close error.
		for i := 0; i < 5; i++ {
			if _, _, err = clientWS.ReadMessage(); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatal("disabled client websocket was not closed")
		}
	}
	// Delete app then client (while disabled).
	for _, id := range []int64{appID, privateID} {
		resp = e.request(http.MethodDelete, "yuzi.win", "/api/apps/"+jsonNumber(id), nil, apiHeaders(cookie))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("delete app %d status = %d", id, resp.StatusCode)
		}
	}
	resp = e.request(http.MethodDelete, "yuzi.win", "/api/clients/"+jsonNumber(clientID), nil, apiHeaders(cookie))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("delete client status = %d", resp.StatusCode)
	}
}

func TestLegacyAssetsAndUpstreamServiceWorkerScripts(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login("admin", "AdminPass123!")
	clientID, _ := e.createClient(cookie, "Legacy")
	e.createApp(cookie, "legacyapp", clientID, true)

	// Old cached service workers request /__p2page/worker.js and /_p2/worker.js;
	// they must receive a valid, self-unregistering JS worker instead of HTML.
	for _, path := range []string{"/__p2page/worker.js", "/_p2/worker.js"} {
		resp := e.request(http.MethodGet, "legacyapp-admin.yuzi.win", path, nil, nil)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
			t.Fatalf("%s: status=%d ct=%q", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if resp.Header.Get("Service-Worker-Allowed") != "/" || !strings.Contains(string(b), "self.registration.unregister()") {
			t.Fatalf("%s: unexpected worker body/headers: %q %q", path, resp.Header.Get("Service-Worker-Allowed"), string(b))
		}
	}
	// Legacy shell URLs return a cleanup page that redirects to the new bootstrap.
	for _, path := range []string{"/__p2page/shell", "/_p2/shell"} {
		resp := e.request(http.MethodGet, "legacyapp-admin.yuzi.win", path, nil, nil)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), "location.replace('/')") {
			t.Fatalf("%s: legacy cleanup page missing: %d %q", path, resp.StatusCode, string(b))
		}
	}
	// A request from an upstream app trying to register its own service worker
	// bypasses our SW and must never receive bootstrap HTML.
	resp := e.request(http.MethodGet, "legacyapp-admin.yuzi.win", "/web/serviceworker.js", nil, map[string]string{"Sec-Fetch-Dest": "serviceworker"})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") || strings.Contains(string(b), "<!doctype html>") {
		t.Fatalf("upstream SW script response: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), string(b))
	}
	// Other non-document subresource fetches bypassing SW should not get HTML 200.
	resp = e.request(http.MethodGet, "legacyapp-admin.yuzi.win", "/some/asset.js", nil, map[string]string{"Sec-Fetch-Dest": "script"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("non-document subresource status = %d", resp.StatusCode)
	}
	// Normal document navigation still receives the bootstrap shell.
	resp = e.request(http.MethodGet, "legacyapp-admin.yuzi.win", "/some/route", nil, map[string]string{"Sec-Fetch-Dest": "document"})
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "/_p2page/bootstrap.js") {
		t.Fatalf("bootstrap document response: %d", resp.StatusCode)
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestAdminInvitesAndUsers(t *testing.T) {
	e := newTestEnv(t)
	adminCookie := e.login("admin", "AdminPass123!")

	// Create invite.
	resp := e.request(http.MethodPost, "yuzi.win", "/api/admin/invites", map[string]any{"note": "for bob", "max_uses": 1, "expires_in_hours": 24}, apiHeaders(adminCookie))
	data := decodeBody(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invite: %d %+v", resp.StatusCode, data)
	}
	inv := data["invite"].(map[string]any)
	code := inv["code"].(string)

	// Register bob with invite (public endpoint, no session).
	resp = e.request(http.MethodPost, "yuzi.win", "/api/register", map[string]any{"invite_code": code, "username": "bob", "display_name": "Bob", "password": "BobPass123!"}, apiHeaders(""))
	data = decodeBody(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register bob: %d %+v", resp.StatusCode, data)
	}
	// Invite exhausted.
	resp = e.request(http.MethodPost, "yuzi.win", "/api/register", map[string]any{"invite_code": code, "username": "carol", "display_name": "Carol", "password": "CarolPass123!"}, apiHeaders(""))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("exhausted invite status = %d", resp.StatusCode)
	}
	// Bob cannot access admin endpoints.
	bobCookie := e.login("bob", "BobPass123!")
	resp = e.request(http.MethodGet, "yuzi.win", "/api/admin/users", nil, apiHeaders(bobCookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin users status = %d", resp.StatusCode)
	}

	// List users, find bob.
	resp = e.request(http.MethodGet, "yuzi.win", "/api/admin/users", nil, apiHeaders(adminCookie))
	data = decodeBody(t, resp)
	users := data["users"].([]any)
	var bobID int64
	for _, raw := range users {
		u := raw.(map[string]any)
		if u["username"] == "bob" {
			bobID = int64(u["id"].(float64))
		}
	}
	if bobID == 0 {
		t.Fatalf("bob missing from users: %+v", users)
	}
	// Self-protection: cannot disable/demote/delete current admin.
	resp = e.request(http.MethodPatch, "yuzi.win", "/api/admin/users/1", map[string]any{"disabled": true}, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("self-disable status = %d", resp.StatusCode)
	}
	resp = e.request(http.MethodDelete, "yuzi.win", "/api/admin/users/1", nil, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("self-delete status = %d", resp.StatusCode)
	}
	// Disable bob -> his session is invalidated.
	resp = e.request(http.MethodPatch, "yuzi.win", "/api/admin/users/"+jsonNumber(bobID), map[string]any{"disabled": true}, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("disable bob status = %d", resp.StatusCode)
	}
	resp = e.request(http.MethodGet, "yuzi.win", "/api/me", nil, apiHeaders(bobCookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("disabled bob session status = %d", resp.StatusCode)
	}
	// Re-enable, reset password, login with new password, then delete.
	resp = e.request(http.MethodPatch, "yuzi.win", "/api/admin/users/"+jsonNumber(bobID), map[string]any{"disabled": false}, apiHeaders(adminCookie))
	resp.Body.Close()
	resp = e.request(http.MethodPost, "yuzi.win", "/api/admin/users/"+jsonNumber(bobID)+"/password", map[string]any{"new_password": "NewBobPass123!"}, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("reset password status = %d", resp.StatusCode)
	}
	_ = e.login("bob", "NewBobPass123!")
	resp = e.request(http.MethodDelete, "yuzi.win", "/api/admin/users/"+jsonNumber(bobID), nil, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("delete bob status = %d", resp.StatusCode)
	}

	// Global ICE settings validation & effective fallback.
	resp = e.request(http.MethodPut, "yuzi.win", "/api/admin/settings", map[string]any{"ice_servers": []map[string]any{{"urls": []string{"turn:turn.example.com:3478"}}}}, apiHeaders(adminCookie))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid settings status = %d", resp.StatusCode)
	}
	resp = e.request(http.MethodPut, "yuzi.win", "/api/admin/settings", map[string]any{"ice_servers": []map[string]any{{"urls": []string{"stun:stun.example.com:3478"}}}}, apiHeaders(adminCookie))
	data = decodeBody(t, resp)
	if resp.StatusCode != 200 || data["is_custom"] != true {
		t.Fatalf("save settings: %d %+v", resp.StatusCode, data)
	}
	resp = e.request(http.MethodGet, "yuzi.win", "/api/meta", nil, apiHeaders(adminCookie))
	data = decodeBody(t, resp)
	ice := data["default_ice_servers"].([]any)
	if len(ice) != 1 || ice[0].(map[string]any)["urls"].([]any)[0] != "stun:stun.example.com:3478" {
		t.Fatalf("meta default ice: %+v", data)
	}
}
