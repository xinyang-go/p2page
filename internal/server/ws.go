package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"p2page/internal/auth"
	"p2page/internal/store"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// handleAppCreateSession authorises a browser bootstrap page and creates a
// one-time signaling ticket. No application data traverses this endpoint.
func (s *Server) handleAppCreateSession(w http.ResponseWriter, r *http.Request, app *store.App, owner *store.User) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	if !s.allowLimited(w, s.sessionRL, "app-session:"+clientIP(r), "连接请求过于频繁，请稍后再试") {
		return
	}
	// Private apps require a valid dashboard session at ticket creation time.
	if !app.IsPublic {
		if _, _, err := s.sessionFromRequest(r); err != nil {
			if errors.Is(err, errNotAuthenticated) {
				apiJSON(w, http.StatusUnauthorized, map[string]any{
					"error":     "请先登录后再访问该私有应用",
					"code":      "login_required",
					"login_url": s.cfg.LoginURL(s.publicOrigin(r) + "/"),
				})
				return
			}
			s.log.Error("private session auth failed", "error", err)
			apiError(w, http.StatusInternalServerError, "服务器内部错误")
			return
		}
	}
	client, err := s.store.GetClient(r.Context(), app.ClientID)
	if err != nil || !client.Enabled {
		apiJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "内网客户端不可用，请稍后再试",
			"code":  "client_offline",
		})
		return
	}
	ice := s.effectiveAppICE(r.Context(), app)
	info := SessionInfo{
		AppID:          app.ID,
		UserID:         owner.ID,
		ClientID:       app.ClientID,
		AppDisplayName: app.DisplayName,
		Appname:        app.Appname,
		Username:       owner.Username,
		UpstreamURL:    app.UpstreamURL,
		PublicOrigin:   s.publicOrigin(r),
		ICEServers:     ice,
	}
	sid, ticket, resume, err := s.hub.createSession(info)
	if errors.Is(err, errClientOffline) {
		apiJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "内网客户端当前离线，请确认客户端已启动并连接到服务器",
			"code":  "client_offline",
		})
		return
	}
	if err != nil {
		s.log.Error("create signaling session failed", "error", err)
		apiError(w, http.StatusInternalServerError, "创建连接会话失败")
		return
	}
	upstreamOrigin, upstreamWSOrigin := "", ""
	if pu, err := url.Parse(app.UpstreamURL); err == nil && pu.Host != "" {
		upstreamOrigin = pu.Scheme + "://" + pu.Host
		wsScheme := "ws"
		if pu.Scheme == "https" {
			wsScheme = "wss"
		}
		upstreamWSOrigin = wsScheme + "://" + pu.Host
	}
	apiJSON(w, http.StatusOK, map[string]any{
		"sid":                sid,
		"ticket":             ticket,
		"resume_token":       resume,
		"ws_url":             "/_p2page/ws",
		"ice_servers":        ice,
		"public_origin":      s.publicOrigin(r),
		"upstream_origin":    upstreamOrigin,
		"upstream_ws_origin": upstreamWSOrigin,
		"app": map[string]any{
			"display_name": app.DisplayName,
			"appname":      app.Appname,
			"username":     owner.Username,
		},
	})
}

func (s *Server) checkWSOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return sameHostPort(u.Host, r.Host) && strings.EqualFold(u.Scheme, s.requestScheme(r))
}

func (s *Server) handleAppWS(w http.ResponseWriter, r *http.Request, app *store.App, owner *store.User) {
	if !s.checkWSOrigin(r) {
		apiError(w, http.StatusForbidden, "拒绝跨站连接")
		return
	}
	q := r.URL.Query()
	ticket := q.Get("ticket")
	sid := q.Get("sid")
	resume := q.Get("resume")
	if ticket == "" && (sid == "" || resume == "") {
		apiError(w, http.StatusBadRequest, "缺少会话凭证")
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	peer := newWSPeer(conn)
	var sess *browserSession
	if ticket != "" {
		sess, _ = s.hub.attachBrowserTicket(ticket, peer)
	} else {
		sess, _ = s.hub.attachBrowserResume(sid, resume, peer)
	}
	if sess == nil {
		failPeer(peer, 4003, "连接会话已过期或无效，请重新连接")
		return
	}
	defer func() {
		s.hub.detachBrowser(sess, peer)
		peer.Close()
	}()
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		var env struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case "offer", "ice", "restart":
			s.hub.relayBrowserSignal(sess, peer, data)
		case "hangup":
			s.hub.browserHangup(sess, peer)
			return
		}
	}
}

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// handleClientWS authenticates a p2page-client via its random token and
// keeps a persistent signaling connection open.
func (s *Server) handleClientWS(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token == "" {
		apiError(w, http.StatusUnauthorized, "缺少客户端 Token")
		return
	}
	client, err := s.store.GetClientByTokenHash(r.Context(), auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) || (err == nil && (!client.Enabled || !strings.HasPrefix(token, "p2p_"))) {
		apiError(w, http.StatusUnauthorized, "客户端 Token 无效")
		return
	}
	if err != nil {
		s.log.Error("client auth failed", "error", err)
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	owner, err := s.store.GetUserByID(r.Context(), client.UserID)
	if err != nil || owner.Disabled {
		apiError(w, http.StatusUnauthorized, "客户端所属账号不可用")
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	peer := newWSPeer(conn)
	cc := s.hub.registerClient(client.ID, client.UserID, peer, clientIP(r))
	now := time.Now().Unix()
	if err := s.store.TouchClientSeen(r.Context(), client.ID, now, clientIP(r)); err != nil {
		s.log.Warn("update client last seen failed", "error", err)
	}
	s.log.Info("client connected", "client_id", client.ID, "user_id", client.UserID, "ip", clientIP(r))
	defer func() {
		s.hub.unregisterClient(client.ID, cc)
		peer.Close()
		_ = s.store.TouchClientSeen(r.Context(), client.ID, time.Now().Unix(), clientIP(r))
		s.log.Info("client disconnected", "client_id", client.ID, "user_id", client.UserID)
	}()
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		var env struct {
			Type string          `json:"type"`
			SID  string          `json:"sid"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		if env.Type == "signal" && env.SID != "" && len(env.Data) > 0 {
			s.hub.relayClientSignal(client.ID, env.SID, env.Data)
		}
	}
}
