package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"p2page/internal/auth"
	"p2page/internal/store"
	"p2page/internal/web"
)

const (
	sessionCookieName = "p2page_session"
	sessionTTL        = 30 * 24 * time.Hour
	assetVersion      = "1"
)

var errNotAuthenticated = errors.New("not authenticated")

// Server is the p2page public server.
type Server struct {
	cfg         Config
	store       *store.Store
	hub         *hub
	log         *slog.Logger
	dashboard   []byte
	bootstrap   []byte
	dummyHash   string
	hashSem     chan struct{}
	mux         *http.ServeMux
	handler     http.Handler
	loginUserRL *rateLimiter
	loginIPRL   *rateLimiter
	registerRL  *rateLimiter
	sessionRL   *rateLimiter
}

// New constructs a Server. cfg must be Normalize()d by the caller.
func New(cfg Config, st *store.Store, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	dashboard, err := web.FS.ReadFile("templates/dashboard.html")
	if err != nil {
		return nil, err
	}
	bootstrap, err := web.FS.ReadFile("templates/bootstrap.html")
	if err != nil {
		return nil, err
	}
	dummy, err := auth.HashPassword("p2page-dummy-password")
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:         cfg,
		store:       st,
		hub:         newHub(),
		log:         logger,
		dashboard:   dashboard,
		bootstrap:   bootstrap,
		dummyHash:   dummy,
		hashSem:     make(chan struct{}, 4),
		mux:         http.NewServeMux(),
		loginUserRL: newRateLimiter(8, 5*time.Minute),
		loginIPRL:   newRateLimiter(40, 5*time.Minute),
		registerRL:  newRateLimiter(10, time.Hour),
		sessionRL:   newRateLimiter(240, time.Minute),
	}
	s.registerRoutes()
	s.handler = s.logging(http.HandlerFunc(s.route))
	return s, nil
}

// Hub returns the signaling hub (used for graceful shutdown and tests).
func (s *Server) Hub() *hub { return s.hub }

// Shutdown closes active signaling connections.
func (s *Server) Shutdown() {
	s.hub.closeAll("server shutting down")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/public/config", s.handlePublicConfig)
	s.mux.HandleFunc("GET /api/signal/client", s.handleClientWS)
	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/register", s.handleRegister)
	s.mux.HandleFunc("POST /api/logout", s.handleLogout)
	s.mux.HandleFunc("GET /api/me", s.withAuth(s.handleMe))
	s.mux.HandleFunc("PATCH /api/me", s.withAuth(s.handleUpdateMe))
	s.mux.HandleFunc("POST /api/me/password", s.withAuth(s.handleChangePassword))
	s.mux.HandleFunc("GET /api/meta", s.withAuth(s.handleMeta))

	s.mux.HandleFunc("GET /api/clients", s.withAuth(s.handleListClients))
	s.mux.HandleFunc("POST /api/clients", s.withAuth(s.handleCreateClient))
	s.mux.HandleFunc("PATCH /api/clients/{id}", s.withAuth(s.handleUpdateClient))
	s.mux.HandleFunc("DELETE /api/clients/{id}", s.withAuth(s.handleDeleteClient))
	s.mux.HandleFunc("POST /api/clients/{id}/rotate-token", s.withAuth(s.handleRotateClientToken))

	s.mux.HandleFunc("GET /api/apps", s.withAuth(s.handleListApps))
	s.mux.HandleFunc("POST /api/apps", s.withAuth(s.handleCreateApp))
	s.mux.HandleFunc("PUT /api/apps/{id}", s.withAuth(s.handleUpdateApp))
	s.mux.HandleFunc("DELETE /api/apps/{id}", s.withAuth(s.handleDeleteApp))

	s.mux.HandleFunc("GET /api/admin/invites", s.withAdmin(s.handleListInvites))
	s.mux.HandleFunc("POST /api/admin/invites", s.withAdmin(s.handleCreateInvite))
	s.mux.HandleFunc("POST /api/admin/invites/{id}/revoke", s.withAdmin(s.handleRevokeInvite))
	s.mux.HandleFunc("DELETE /api/admin/invites/{id}", s.withAdmin(s.handleDeleteInvite))

	s.mux.HandleFunc("GET /api/admin/users", s.withAdmin(s.handleListUsers))
	s.mux.HandleFunc("PATCH /api/admin/users/{id}", s.withAdmin(s.handleUpdateUser))
	s.mux.HandleFunc("POST /api/admin/users/{id}/password", s.withAdmin(s.handleResetUserPassword))
	s.mux.HandleFunc("DELETE /api/admin/users/{id}", s.withAdmin(s.handleDeleteUser))

	s.mux.HandleFunc("GET /api/admin/settings", s.withAdmin(s.handleGetSettings))
	s.mux.HandleFunc("PUT /api/admin/settings", s.withAdmin(s.handleUpdateSettings))

	s.mux.HandleFunc("GET /assets/{name}", s.handleDashboardAsset)
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleSPA)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		defer func() {
			if v := recover(); v != nil {
				s.log.Error("panic serving request", "panic", v, "path", r.URL.Path, "stack", string(debug.Stack()))
				if !rec.wroteHeader {
					http.Error(rec, "internal server error", http.StatusInternalServerError)
				}
			}
			s.log.Info("request",
				"method", r.Method,
				"host", r.Host,
				"path", r.URL.Path,
				"status", rec.status,
				"bytes", rec.bytes,
				"ip", clientIP(r),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		}()
		next.ServeHTTP(rec, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijacking not supported")
	}
	conn, rw, err := h.Hijack()
	if err != nil {
		return nil, nil, err
	}
	r.status = http.StatusSwitchingProtocols
	r.wroteHeader = true
	return conn, rw, nil
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func normalizeHost(rawHost string) string {
	h := strings.ToLower(strings.TrimSpace(rawHost))
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "[") {
		if host, _, err := net.SplitHostPort(h); err == nil {
			return strings.Trim(host, "[]")
		}
		return strings.Trim(h, "[]")
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	// Strip a trailing :port even when SplitHostPort is unhappy about a
	// malformed value; Host headers from HTTP clients are usually clean.
	if i := strings.LastIndexByte(h, ':'); i > 0 && !strings.Contains(h[i+1:], ":") {
		if _, err := strconv.Atoi(h[i+1:]); err == nil {
			return h[:i]
		}
	}
	return strings.TrimSuffix(h, ".")
}

var appLabelRe = regexp.MustCompile(`^([a-z0-9]+)-([a-z0-9]+)$`)

func (s *Server) parseAppHost(host string) (appname, username string, ok bool) {
	suffix := "." + s.cfg.Domain
	if !strings.HasSuffix(host, suffix) {
		return "", "", false
	}
	label := strings.TrimSuffix(host, suffix)
	m := appLabelRe.FindStringSubmatch(label)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	host := normalizeHost(r.Host)
	if host == "" {
		http.Error(w, "missing host", http.StatusBadRequest)
		return
	}
	if appname, username, ok := s.parseAppHost(host); ok {
		s.serveAppHost(w, r, appname, username)
		return
	}
	rootHosts := map[string]bool{
		s.cfg.Domain: true, "localhost": true, "127.0.0.1": true, "::1": true,
	}
	if strings.HasPrefix(host, "www.") && host == "www."+s.cfg.Domain {
		target := s.cfg.PublicURL() + r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	if !rootHosts[host] {
		s.serveSimpleError(w, http.StatusNotFound, "未知的站点", "该地址没有对应的 P2Page 服务。")
		return
	}
	s.mux.ServeHTTP(w, r)
}

// ---- Request helpers ----

func (s *Server) requestScheme(r *http.Request) string {
	if xfp := r.Header.Get("X-Forwarded-Proto"); xfp != "" {
		if i := strings.IndexByte(xfp, ','); i >= 0 {
			xfp = xfp[:i]
		}
		xfp = strings.ToLower(strings.TrimSpace(xfp))
		if xfp == "http" || xfp == "https" {
			return xfp
		}
	}
	if r.TLS != nil {
		return "https"
	}
	if s.cfg.PublicScheme != "" {
		return s.cfg.PublicScheme
	}
	return "http"
}

func (s *Server) publicOrigin(r *http.Request) string {
	return s.requestScheme(r) + "://" + r.Host
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if parsed := net.ParseIP(ip); parsed != nil && parsed.IsLoopback() {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if v := net.ParseIP(cf); v != nil {
				return v.String()
			}
		}
	}
	return ip
}

func cookieDomainFor(hostname, domain string) string {
	if hostname == domain || strings.HasSuffix(hostname, "."+domain) {
		return "." + domain
	}
	return ""
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	hostname := normalizeHost(r.Host)
	cookie := &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Domain:   cookieDomainFor(hostname, s.cfg.Domain),
		HttpOnly: true,
		Secure:   s.requestScheme(r) == "https",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL / time.Second),
		Expires:  time.Now().Add(sessionTTL),
	}
	http.SetCookie(w, cookie)
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	hostname := normalizeHost(r.Host)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Domain:   cookieDomainFor(hostname, s.cfg.Domain),
		HttpOnly: true,
		Secure:   s.requestScheme(r) == "https",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

// sessionFromRequest validates the dashboard session cookie.
func (s *Server) sessionFromRequest(r *http.Request) (*store.User, *store.Session, error) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil, nil, errNotAuthenticated
	}
	hash := auth.HashToken(c.Value)
	sess, err := s.store.GetSession(r.Context(), hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, errNotAuthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().Unix()
	if sess.ExpiresAt <= now {
		_ = s.store.DeleteSession(r.Context(), hash)
		return nil, nil, errNotAuthenticated
	}
	user, err := s.store.GetUserByID(r.Context(), sess.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, errNotAuthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	if user.Disabled {
		return nil, nil, errNotAuthenticated
	}
	if now-sess.LastSeenAt > 300 {
		_ = s.store.TouchSession(r.Context(), hash, now)
		sess.LastSeenAt = now
	}
	return user, sess, nil
}

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSession
)

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, sess, err := s.sessionFromRequest(r)
		if err != nil {
			if errors.Is(err, errNotAuthenticated) {
				apiError(w, http.StatusUnauthorized, "请先登录")
			} else {
				s.log.Error("session lookup failed", "error", err)
				apiError(w, http.StatusInternalServerError, "服务器内部错误")
			}
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, user)
		ctx = context.WithValue(ctx, ctxSession, sess)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.withAuth(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin() {
			apiError(w, http.StatusForbidden, "需要管理员权限")
			return
		}
		next(w, r)
	})
}

func currentUser(r *http.Request) *store.User {
	u, _ := r.Context().Value(ctxUser).(*store.User)
	return u
}

func currentSession(r *http.Request) *store.Session {
	ss, _ := r.Context().Value(ctxSession).(*store.Session)
	return ss
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, err := auth.RandomToken(32)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	expires := time.Now().Add(sessionTTL).Unix()
	if err := s.store.CreateSession(r.Context(), auth.HashToken(token), userID, now, expires, clientIP(r), truncateString(r.UserAgent(), 256)); err != nil {
		return err
	}
	s.setSessionCookie(w, r, token)
	return nil
}

func truncateString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func apiJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, message string) {
	apiJSON(w, status, map[string]any{"error": message})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errors.New("请求体过大")
		}
		if errors.Is(err, io.EOF) {
			return errors.New("缺少请求体")
		}
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return fmt.Errorf("未知字段: %s", strings.TrimPrefix(err.Error(), "json: unknown field "))
		}
		return errors.New("请求数据格式错误")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

// checkRequestOrigin provides CSRF protection for JSON API mutations. The
// custom header cannot be set by cross-site HTML forms or simple requests
// without a CORS preflight (which this server never allows), and Origin /
// Sec-Fetch-Site are checked as defense in depth.
func (s *Server) checkRequestOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	if r.Header.Get("X-P2Page-Request") != "1" {
		apiError(w, http.StatusForbidden, "缺少请求标识")
		return false
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		apiError(w, http.StatusForbidden, "拒绝跨站请求")
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !sameHostPort(u.Host, r.Host) || !strings.EqualFold(u.Scheme, s.requestScheme(r)) {
			apiError(w, http.StatusForbidden, "拒绝跨站请求")
			return false
		}
	}
	return true
}

func sameHostPort(a, b string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == b {
		return true
	}
	stripDefault := func(h string) string {
		if strings.HasSuffix(h, ":443") {
			return strings.TrimSuffix(h, ":443")
		}
		if strings.HasSuffix(h, ":80") {
			return strings.TrimSuffix(h, ":80")
		}
		return h
	}
	// Only strip default ports when both sides can be normalised safely; a
	// mismatch like https://x:80 vs http://x would already fail the scheme
	// check in checkRequestOrigin.
	return stripDefault(a) == stripDefault(b)
}

func (s *Server) hashPassword(pw string) (string, error) {
	s.hashSem <- struct{}{}
	defer func() { <-s.hashSem }()
	return auth.HashPassword(pw)
}

func (s *Server) verifyPassword(pw, encoded string) bool {
	s.hashSem <- struct{}{}
	defer func() { <-s.hashSem }()
	return auth.VerifyPassword(pw, encoded)
}

func (s *Server) allowLimited(w http.ResponseWriter, limiter *rateLimiter, key, message string) bool {
	if !limiter.allow(key) {
		apiError(w, http.StatusTooManyRequests, message)
		return false
	}
	return true
}

// ---- Rate limiter ----

type rateBucket struct {
	count int
	reset time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*rateBucket
	lastGC  time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, buckets: make(map[string]*rateBucket), lastGC: time.Now()}
}

func (l *rateLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastGC) > 10*time.Minute {
		for k, b := range l.buckets {
			if now.After(b.reset) {
				delete(l.buckets, k)
			}
		}
		l.lastGC = now
	}
	b := l.buckets[key]
	if b == nil || now.After(b.reset) {
		b = &rateBucket{reset: now.Add(l.window)}
		l.buckets[key] = b
	}
	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

// ---- Health, assets, HTML ----

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	apiJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC().Format(time.RFC3339)})
}

func (s *Server) setHTMLSecurityHeaders(w http.ResponseWriter, csp string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Permissions-Policy", "camera=(self), microphone=(self), display-capture=(self), clipboard-read=(self), clipboard-write=(self), fullscreen=(self), autoplay=(self)")
	if csp != "" {
		h.Set("Content-Security-Policy", csp)
	}
}

const dashboardCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

const bootstrapCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; connect-src 'self' ws: wss:; frame-src 'self' http: https:; media-src 'self' blob: data:; worker-src 'self' blob:; font-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func (s *Server) serveDashboardHTML(w http.ResponseWriter, r *http.Request) {
	s.setHTMLSecurityHeaders(w, dashboardCSP)
	w.Header().Set("X-Frame-Options", "DENY")
	_, _ = w.Write(s.dashboard)
}

func (s *Server) serveBootstrapHTML(w http.ResponseWriter, r *http.Request) {
	s.setHTMLSecurityHeaders(w, bootstrapCSP)
	_, _ = w.Write(s.bootstrap)
}

func (s *Server) serveSimpleError(w http.ResponseWriter, status int, title, message string) {
	s.setHTMLSecurityHeaders(w, "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s · P2Page</title><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f8fafd;color:#1a1b1f;font-family:system-ui,-apple-system,"Segoe UI","Noto Sans SC",sans-serif}
.box{max-width:460px;margin:24px;padding:36px;background:#fff;border-radius:24px;box-shadow:0 4px 24px rgba(11,87,208,.10);text-align:center}
.logo{width:56px;height:56px;border-radius:18px;background:#0b57d0;color:#fff;display:grid;place-items:center;margin:0 auto 18px;font-weight:800;font-size:22px}
h1{font-size:22px;margin:0 0 10px}p{color:#5b5f68;line-height:1.65;margin:0}a{color:#0b57d0}</style></head><body><div class="box"><div class="logo">P2</div><h1>%s</h1><p>%s</p></div></body></html>`,
		html.EscapeString(title), html.EscapeString(title), html.EscapeString(message))
}

func (s *Server) handleDashboardAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch name {
	case "app.css", "app.js", "favicon.svg":
	default:
		http.NotFound(w, r)
		return
	}
	data, err := web.FS.ReadFile("assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := "application/octet-stream"
	switch {
	case strings.HasSuffix(name, ".css"):
		ct = "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		ct = "application/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		ct = "image/svg+xml"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/assets/") {
		apiError(w, http.StatusNotFound, "接口不存在")
		return
	}
	s.serveDashboardHTML(w, r)
}

// EnsureInitialAdmin creates the first administrator when the users table is
// empty. If no password is configured a strong random one is generated and
// returned so the caller can log it once.
func EnsureInitialAdmin(ctx context.Context, cfg Config, st *store.Store) (username, password string, created bool, err error) {
	n, err := st.CountUsers(ctx)
	if err != nil {
		return "", "", false, err
	}
	if n > 0 {
		return "", "", false, nil
	}
	username = cfg.AdminUsername
	if _, err := auth.NormalizeUsername(username); err != nil {
		return "", "", false, fmt.Errorf("invalid admin username: %w", err)
	}
	username = strings.ToLower(username)
	password = cfg.AdminPassword
	if password == "" {
		password, err = randomPassword(20)
		if err != nil {
			return "", "", false, err
		}
	}
	if err := auth.ValidatePassword(password); err != nil {
		return "", "", false, fmt.Errorf("invalid admin password: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return "", "", false, err
	}
	if _, err := st.CreateUser(ctx, username, cfg.AdminDisplayName, hash, "admin", time.Now().Unix()); err != nil {
		return "", "", false, err
	}
	return username, password, true, nil
}

func randomPassword(n int) (string, error) {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!@#$%^&*-_=+"
	buf := make([]byte, n)
	randBuf := make([]byte, n)
	if _, err := rand.Read(randBuf); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(randBuf[i])%len(alphabet)]
	}
	return string(buf), nil
}

// ---- Time / DTO helpers ----

func formatUnix(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

func formatUnixPtr(sec *int64) any {
	if sec == nil || *sec <= 0 {
		return nil
	}
	return time.Unix(*sec, 0).UTC().Format(time.RFC3339)
}
