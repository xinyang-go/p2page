// Package client implements p2page-client, the intranet agent that connects
// outbound to the public server for signaling and serves upstream applications
// directly over WebRTC data channels.
package client

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"

	"p2page/internal/protocol"
)

// Config configures the client agent.
type Config struct {
	ServerURL                  string
	Token                      string
	Version                    string
	ServerInsecureSkipVerify   bool
	UpstreamInsecureSkipVerify bool
}

// Agent manages the signaling connection and all active WebRTC sessions.
type Agent struct {
	cfg           Config
	log           *slog.Logger
	wsURL         string
	wsHeader      http.Header
	httpClient    *http.Client
	httpTransport *http.Transport
	upstreamTLS   *tls.Config
	serverTLS     *tls.Config
	proxyFromEnv  func(*http.Request) (*url.URL, error)

	mu       sync.Mutex
	sessions map[string]*session
	runCtx   context.Context

	sigMu sync.Mutex
	sig   *signalConn
}

type signalConn struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

func (sc *signalConn) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	sc.writeMu.Lock()
	defer sc.writeMu.Unlock()
	_ = sc.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return sc.conn.WriteMessage(websocket.TextMessage, b)
}

func (sc *signalConn) ping() error {
	sc.writeMu.Lock()
	defer sc.writeMu.Unlock()
	return sc.conn.WriteControl(websocket.PingMessage, []byte("p2page"), time.Now().Add(5*time.Second))
}

// New constructs an Agent. Call Run to connect and serve.
func New(cfg Config, logger *slog.Logger) (*Agent, error) {
	cfg.ServerURL = strings.TrimSpace(cfg.ServerURL)
	cfg.Token = strings.TrimSpace(cfg.Token)
	if cfg.ServerURL == "" {
		return nil, errors.New("缺少服务器地址")
	}
	if cfg.Token == "" {
		return nil, errors.New("缺少接入 Token")
	}
	if !strings.Contains(cfg.ServerURL, "://") {
		cfg.ServerURL = "https://" + cfg.ServerURL
	}
	u, err := url.Parse(cfg.ServerURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("服务器地址格式不正确: %q", cfg.ServerURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("服务器地址必须以 http:// 或 https:// 开头")
	}
	wsScheme := "wss"
	if scheme == "http" {
		wsScheme = "ws"
	}
	basePath := strings.TrimRight(u.EscapedPath(), "/")
	if strings.HasSuffix(basePath, "/api/signal/client") {
		basePath = strings.TrimSuffix(basePath, "/api/signal/client")
	}
	wsURL := wsScheme + "://" + u.Host + basePath + "/api/signal/client"
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if logger == nil {
		logger = slog.Default()
	}
	upstreamTLS := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.UpstreamInsecureSkipVerify} //nolint:gosec
	serverTLS := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.ServerInsecureSkipVerify}     //nolint:gosec
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           256,
		MaxIdleConnsPerHost:    128,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ExpectContinueTimeout:  1 * time.Second,
		ResponseHeaderTimeout:  30 * time.Second,
		DisableCompression:     true,
		TLSClientConfig:        upstreamTLS,
		MaxResponseHeaderBytes: 512 << 10,
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.Token)
	header.Set("User-Agent", "p2page-client/"+cfg.Version)
	return &Agent{
		cfg:           cfg,
		log:           logger,
		wsURL:         wsURL,
		wsHeader:      header,
		httpClient:    client,
		httpTransport: transport,
		upstreamTLS:   upstreamTLS,
		serverTLS:     serverTLS,
		proxyFromEnv:  http.ProxyFromEnvironment,
		sessions:      make(map[string]*session),
	}, nil
}

func (a *Agent) setSignal(sc *signalConn) {
	a.sigMu.Lock()
	a.sig = sc
	a.sigMu.Unlock()
}

func (a *Agent) clearSignal(sc *signalConn) {
	a.sigMu.Lock()
	if a.sig == sc {
		a.sig = nil
	}
	a.sigMu.Unlock()
}

// Run connects to the server and reconnects forever with exponential backoff
// until ctx is cancelled. Existing P2P sessions are kept across brief
// signaling outages.
func (a *Agent) Run(ctx context.Context) error {
	a.mu.Lock()
	a.runCtx = ctx
	a.mu.Unlock()
	defer func() {
		a.closeAllSessions("client shutting down")
		a.httpTransport.CloseIdleConnections()
	}()
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		start := time.Now()
		err := a.connectAndServe(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			a.log.Warn("signaling connection ended", "error", err)
		} else {
			a.log.Warn("signaling connection closed")
		}
		if time.Since(start) > 20*time.Second {
			backoff = time.Second
		}
		delay := backoff/2 + time.Duration(rand.Int63n(int64(backoff/2)+1))
		if delay < 500*time.Millisecond {
			delay = 500 * time.Millisecond
		}
		a.log.Info("reconnecting to server", "in", delay.Round(time.Millisecond).String())
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

type serverEnvelope struct {
	Type         string               `json:"type"`
	SID          string               `json:"sid"`
	Data         json.RawMessage      `json:"data"`
	PublicOrigin string               `json:"public_origin"`
	ICEServers   []protocol.IceServer `json:"ice_servers"`
	App          struct {
		DisplayName string `json:"display_name"`
		Appname     string `json:"appname"`
		Username    string `json:"username"`
		UpstreamURL string `json:"upstream_url"`
	} `json:"app"`
	Message string `json:"message"`
}

func (a *Agent) connectAndServe(ctx context.Context) error {
	dialer := websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  a.serverTLS,
	}
	conn, resp, err := dialer.DialContext(ctx, a.wsURL, a.wsHeader)
	if err != nil {
		if resp != nil {
			body := ""
			if resp.Body != nil {
				buf := make([]byte, 512)
				n, _ := resp.Body.Read(buf)
				body = strings.TrimSpace(string(buf[:n]))
				resp.Body.Close()
			}
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return fmt.Errorf("服务器拒绝接入 (%d): 请检查接入 Token 是否正确或客户端是否已启用", resp.StatusCode)
			}
			if body != "" {
				return fmt.Errorf("连接服务器失败 (%d): %s", resp.StatusCode, body)
			}
			return fmt.Errorf("连接服务器失败 (%d)", resp.StatusCode)
		}
		return fmt.Errorf("连接服务器失败: %w", err)
	}
	sc := &signalConn{conn: conn}
	a.setSignal(sc)
	_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		return conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(10*time.Second))
	})
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		return nil
	})
	a.log.Info("connected to p2page server", "server", a.cfg.ServerURL)

	stopPing := make(chan struct{})
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := sc.ping(); err != nil {
					_ = conn.Close()
					return
				}
			case <-stopPing:
				return
			}
		}
	}()
	defer func() {
		close(stopPing)
		a.clearSignal(sc)
		_ = conn.Close()
	}()

	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
		if msgType != websocket.TextMessage {
			continue
		}
		var env serverEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			a.log.Warn("invalid signaling message", "error", err)
			continue
		}
		switch env.Type {
		case "session_start":
			a.log.Info("received session_start", "sid", env.SID, "app", env.App.DisplayName, "upstream", env.App.UpstreamURL)
			if err := a.startSession(ctx, &env); err != nil {
				a.log.Warn("cannot start session", "sid", env.SID, "error", err)
				_ = a.sendSignal(env.SID, map[string]any{"type": "error", "message": "客户端无法初始化会话"})
			}
		case "signal":
			if env.SID != "" && len(env.Data) > 0 {
				a.deliverSignal(env.SID, env.Data)
			}
		case "session_end":
			a.log.Info("session ended by server", "sid", env.SID)
			a.closeSession(env.SID)
		default:
			// ignore unknown/heartbeat messages for forward compatibility
		}
	}
}

func (a *Agent) sendSignal(sid string, data any) error {
	a.sigMu.Lock()
	sc := a.sig
	a.sigMu.Unlock()
	if sc == nil {
		return errors.New("signaling connection not available")
	}
	return sc.sendJSON(map[string]any{"type": "signal", "sid": sid, "data": data})
}

func (a *Agent) startSession(ctx context.Context, env *serverEnvelope) error {
	if env.SID == "" || env.App.UpstreamURL == "" {
		return errors.New("missing session fields")
	}
	up, err := url.Parse(env.App.UpstreamURL)
	if err != nil || up.Host == "" {
		return errors.New("invalid upstream url")
	}
	a.mu.Lock()
	if _, exists := a.sessions[env.SID]; exists {
		a.mu.Unlock()
		return nil
	}
	sessCtx, cancel := context.WithCancel(ctx)
	s := &session{
		agent:            a,
		sid:              env.SID,
		ctx:              sessCtx,
		cancel:           cancel,
		signalCh:         make(chan json.RawMessage, 128),
		upstreamBase:     strings.TrimRight(env.App.UpstreamURL, "/"),
		upstreamParsed:   up,
		publicOrigin:     strings.TrimRight(env.PublicOrigin, "/"),
		upstreamOrigin:   up.Scheme + "://" + up.Host,
		upstreamWSOrigin: map[string]string{"http": "ws", "https": "wss"}[up.Scheme] + "://" + up.Host,
		appName:          env.App.DisplayName,
		iceServers:       protocol.CloneICEServers(env.ICEServers),
		streams:          make(map[uint32]*httpStream),
		wsStreams:        make(map[uint32]*wsStream),
	}
	a.sessions[env.SID] = s
	a.mu.Unlock()
	a.log.Info("P2P session started", "sid", env.SID, "app", env.App.DisplayName, "upstream", env.App.UpstreamURL)
	go s.run()
	return nil
}

func (a *Agent) deliverSignal(sid string, data json.RawMessage) {
	a.mu.Lock()
	s := a.sessions[sid]
	a.mu.Unlock()
	if s == nil {
		return
	}
	cp := append(json.RawMessage(nil), data...)
	select {
	case s.signalCh <- cp:
	default:
		a.log.Warn("session signal queue full, dropping message", "sid", sid)
	}
}

func (a *Agent) closeSession(sid string) {
	a.mu.Lock()
	s := a.sessions[sid]
	a.mu.Unlock()
	if s != nil {
		s.shutdown()
	}
}

func (a *Agent) removeSession(sid string, s *session) {
	a.mu.Lock()
	if a.sessions[sid] == s {
		delete(a.sessions, sid)
	}
	a.mu.Unlock()
}

func (a *Agent) closeAllSessions(reason string) {
	a.mu.Lock()
	list := make([]*session, 0, len(a.sessions))
	for _, s := range a.sessions {
		list = append(list, s)
	}
	a.sessions = make(map[string]*session)
	a.mu.Unlock()
	for _, s := range list {
		a.log.Info("closing session", "sid", s.sid, "reason", reason)
		s.shutdown()
	}
}

func (a *Agent) webrtcConfiguration(ice []protocol.IceServer) webrtc.Configuration {
	cfg := webrtc.Configuration{}
	for _, s := range ice {
		srv := webrtc.ICEServer{URLs: append([]string(nil), s.URLs...)}
		if s.Username != "" {
			srv.Username = s.Username
			srv.Credential = s.Credential
		}
		cfg.ICEServers = append(cfg.ICEServers, srv)
	}
	return cfg
}
