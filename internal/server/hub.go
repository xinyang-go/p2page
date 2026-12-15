package server

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"p2page/internal/auth"
	"p2page/internal/protocol"
)

var errClientOffline = errors.New("client offline")

const (
	pendingSessionTTL = 60 * time.Second
	detachedTTL       = 30 * time.Second
)

// wsPeer wraps a websocket with a buffered writer goroutine and periodic
// keepalive pings. Both browser signaling and client signaling use it.
type wsPeer struct {
	conn      *websocket.Conn
	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

func newWSPeer(conn *websocket.Conn) *wsPeer {
	p := &wsPeer{
		conn: conn,
		send: make(chan []byte, 256),
		done: make(chan struct{}),
	}
	conn.SetReadLimit(256 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(75 * time.Second))
	})
	go p.writeLoop()
	return p
}

func (p *wsPeer) writeLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	defer p.Close()
	for {
		select {
		case msg := <-p.send:
			_ = p.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := p.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			if err := p.conn.WriteControl(websocket.PingMessage, []byte("p2page"), time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case <-p.done:
			return
		}
	}
}

func (p *wsPeer) sendJSON(v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	return p.sendRaw(b)
}

func (p *wsPeer) sendRaw(b []byte) bool {
	cp := append([]byte(nil), b...)
	select {
	case p.send <- cp:
		return true
	case <-p.done:
		return false
	default:
		// A peer that cannot keep up with tiny signaling messages is broken;
		// closing it is safer than blocking all hub operations.
		p.Close()
		return false
	}
}

func (p *wsPeer) Close() {
	p.closeOnce.Do(func() {
		close(p.done)
		_ = p.conn.Close()
	})
}

func (p *wsPeer) closeWithCode(code int, reason string) {
	_ = p.conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(code, reason), time.Now().Add(2*time.Second))
	p.Close()
}

// failPeer sends an error JSON object and closes the peer shortly afterwards
// so the queued error frame gets a chance to flush.
func failPeer(p *wsPeer, code int, message string) {
	p.sendJSON(map[string]any{"type": "error", "message": message})
	time.AfterFunc(150*time.Millisecond, func() {
		p.closeWithCode(code, message)
	})
}

// SessionInfo is the immutable snapshot needed to serve one app session.
type SessionInfo struct {
	AppID          int64
	UserID         int64
	ClientID       int64
	AppDisplayName string
	Appname        string
	Username       string
	UpstreamURL    string
	PublicOrigin   string
	ICEServers     []protocol.IceServer
}

type clientConn struct {
	clientID    int64
	userID      int64
	peer        *wsPeer
	connectedAt time.Time
	remoteAddr  string
}

type browserSession struct {
	sid        string
	info       SessionInfo
	ticketHash string
	resumeHash string
	browser    *wsPeer
	timer      *time.Timer
	timerGen   int
	closed     bool
}

// ClientPresence describes an online client connection.
type ClientPresence struct {
	ConnectedAt time.Time
	RemoteAddr  string
}

type hub struct {
	mu       sync.Mutex
	clients  map[int64]*clientConn
	sessions map[string]*browserSession
	tickets  map[string]*browserSession
}

func newHub() *hub {
	return &hub{
		clients:  make(map[int64]*clientConn),
		sessions: make(map[string]*browserSession),
		tickets:  make(map[string]*browserSession),
	}
}

func (h *hub) registerClient(clientID, userID int64, peer *wsPeer, remoteAddr string) *clientConn {
	cc := &clientConn{
		clientID:    clientID,
		userID:      userID,
		peer:        peer,
		connectedAt: time.Now(),
		remoteAddr:  remoteAddr,
	}
	h.mu.Lock()
	old := h.clients[clientID]
	h.clients[clientID] = cc
	h.mu.Unlock()
	if old != nil {
		old.peer.closeWithCode(4000, "replaced by a newer connection using the same token")
	}
	return cc
}

func (h *hub) unregisterClient(clientID int64, cc *clientConn) {
	h.mu.Lock()
	if h.clients[clientID] != cc {
		h.mu.Unlock()
		return
	}
	delete(h.clients, clientID)
	var notify []*wsPeer
	for _, sess := range h.sessions {
		if sess.info.ClientID == clientID && sess.browser != nil && !sess.closed {
			notify = append(notify, sess.browser)
		}
	}
	h.mu.Unlock()
	for _, p := range notify {
		p.sendJSON(map[string]any{"type": "client_offline", "message": "内网客户端已离线"})
	}
}

func (h *hub) removeClient(clientID int64, reason string) *clientConn {
	h.mu.Lock()
	cc := h.clients[clientID]
	if cc != nil {
		delete(h.clients, clientID)
	}
	h.mu.Unlock()
	if cc != nil {
		cc.peer.closeWithCode(4001, reason)
	}
	return cc
}

func (h *hub) getPresence(clientID int64) (ClientPresence, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cc := h.clients[clientID]
	if cc == nil {
		return ClientPresence{}, false
	}
	return ClientPresence{ConnectedAt: cc.connectedAt, RemoteAddr: cc.remoteAddr}, true
}

func (h *hub) clientOnline(clientID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clients[clientID] != nil
}

func (h *hub) createSession(info SessionInfo) (sid, ticket, resume string, err error) {
	h.mu.Lock()
	online := h.clients[info.ClientID] != nil
	h.mu.Unlock()
	if !online {
		return "", "", "", errClientOffline
	}
	sid, err = auth.RandomToken(18)
	if err != nil {
		return "", "", "", err
	}
	ticket, err = auth.RandomToken(32)
	if err != nil {
		return "", "", "", err
	}
	resume, err = auth.RandomToken(32)
	if err != nil {
		return "", "", "", err
	}
	sess := &browserSession{
		sid:        sid,
		info:       info,
		ticketHash: auth.HashToken(ticket),
		resumeHash: auth.HashToken(resume),
	}
	sess.timerGen = 1
	gen := sess.timerGen
	sess.timer = time.AfterFunc(pendingSessionTTL, func() { h.expireSession(sess, gen) })

	h.mu.Lock()
	if h.clients[info.ClientID] == nil {
		h.mu.Unlock()
		sess.timer.Stop()
		return "", "", "", errClientOffline
	}
	h.sessions[sid] = sess
	h.tickets[sess.ticketHash] = sess
	h.mu.Unlock()
	return sid, ticket, resume, nil
}

func sessionStartMessage(sess *browserSession) map[string]any {
	return map[string]any{
		"type": "session_start",
		"sid":  sess.sid,
		"app": map[string]any{
			"display_name": sess.info.AppDisplayName,
			"appname":      sess.info.Appname,
			"username":     sess.info.Username,
			"upstream_url": sess.info.UpstreamURL,
		},
		"public_origin": sess.info.PublicOrigin,
		"ice_servers":   protocol.CloneICEServers(sess.info.ICEServers),
	}
}

func (h *hub) attachBrowserTicket(ticket string, peer *wsPeer) (*browserSession, bool) {
	th := auth.HashToken(ticket)
	h.mu.Lock()
	sess := h.tickets[th]
	if sess == nil || sess.closed {
		h.mu.Unlock()
		return nil, false
	}
	delete(h.tickets, th)
	cc := h.clients[sess.info.ClientID]
	if cc == nil {
		h.finishLocked(sess)
		h.mu.Unlock()
		return nil, false
	}
	sess.browser = peer
	if sess.timer != nil {
		sess.timer.Stop()
		sess.timer = nil
	}
	sess.timerGen++
	h.mu.Unlock()
	if !cc.peer.sendJSON(sessionStartMessage(sess)) {
		failPeer(peer, 4002, "内网客户端连接已中断")
		h.terminateSession(sess, "客户端连接中断")
		return nil, false
	}
	return sess, true
}

func (h *hub) attachBrowserResume(sid, resume string, peer *wsPeer) (*browserSession, bool) {
	rh := auth.HashToken(resume)
	h.mu.Lock()
	sess := h.sessions[sid]
	if sess == nil || sess.closed || !hmac.Equal([]byte(sess.resumeHash), []byte(rh)) {
		h.mu.Unlock()
		return nil, false
	}
	old := sess.browser
	sess.browser = peer
	if sess.timer != nil {
		sess.timer.Stop()
		sess.timer = nil
	}
	sess.timerGen++
	delete(h.tickets, sess.ticketHash)
	h.mu.Unlock()
	if old != nil && old != peer {
		old.closeWithCode(4001, "resumed in another connection")
	}
	return sess, true
}

func (h *hub) detachBrowser(sess *browserSession, peer *wsPeer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if sess.closed || sess.browser != peer {
		return
	}
	sess.browser = nil
	sess.timerGen++
	gen := sess.timerGen
	sess.timer = time.AfterFunc(detachedTTL, func() { h.expireSession(sess, gen) })
}

// finishLocked marks a session closed and removes it from all indexes. The
// caller must hold h.mu and is responsible for closing the returned peers and
// messaging the client after unlocking.
func (h *hub) finishLocked(sess *browserSession) (browser *wsPeer, clientPeer *wsPeer) {
	if sess.closed {
		return nil, nil
	}
	sess.closed = true
	if sess.timer != nil {
		sess.timer.Stop()
		sess.timer = nil
	}
	delete(h.sessions, sess.sid)
	delete(h.tickets, sess.ticketHash)
	browser = sess.browser
	sess.browser = nil
	if cc := h.clients[sess.info.ClientID]; cc != nil {
		clientPeer = cc.peer
	}
	return browser, clientPeer
}

func (h *hub) expireSession(sess *browserSession, gen int) {
	h.mu.Lock()
	if sess.closed || sess.timerGen != gen || sess.browser != nil {
		h.mu.Unlock()
		return
	}
	browser, clientPeer := h.finishLocked(sess)
	h.mu.Unlock()
	if browser != nil {
		browser.closeWithCode(4000, "session expired")
	}
	if clientPeer != nil {
		clientPeer.sendJSON(map[string]any{"type": "session_end", "sid": sess.sid})
	}
}

func (h *hub) terminateSession(sess *browserSession, browserMsg string) {
	h.mu.Lock()
	if sess.closed {
		h.mu.Unlock()
		return
	}
	browser, clientPeer := h.finishLocked(sess)
	h.mu.Unlock()
	if browser != nil {
		if browserMsg != "" {
			failPeer(browser, 4000, browserMsg)
		} else {
			browser.closeWithCode(1000, "session ended")
		}
	}
	if clientPeer != nil {
		clientPeer.sendJSON(map[string]any{"type": "session_end", "sid": sess.sid})
	}
}

func (h *hub) browserHangup(sess *browserSession, peer *wsPeer) {
	h.mu.Lock()
	if sess.closed || sess.browser != peer {
		h.mu.Unlock()
		return
	}
	browser, clientPeer := h.finishLocked(sess)
	h.mu.Unlock()
	if browser != nil {
		browser.closeWithCode(1000, "hangup")
	}
	if clientPeer != nil {
		clientPeer.sendJSON(map[string]any{"type": "session_end", "sid": sess.sid})
	}
}

func (h *hub) relayBrowserSignal(sess *browserSession, peer *wsPeer, data []byte) {
	h.mu.Lock()
	if sess.closed || sess.browser != peer {
		h.mu.Unlock()
		return
	}
	cc := h.clients[sess.info.ClientID]
	h.mu.Unlock()
	if cc == nil {
		peer.sendJSON(map[string]any{"type": "error", "message": "内网客户端已离线", "code": "client_offline"})
		return
	}
	if !cc.peer.sendJSON(map[string]any{"type": "signal", "sid": sess.sid, "data": json.RawMessage(data)}) {
		peer.sendJSON(map[string]any{"type": "error", "message": "信令转发失败", "code": "signal_failed"})
	}
}

func (h *hub) relayClientSignal(clientID int64, sid string, data []byte) {
	h.mu.Lock()
	sess := h.sessions[sid]
	var browser *wsPeer
	if sess != nil && !sess.closed && sess.info.ClientID == clientID {
		browser = sess.browser
	}
	h.mu.Unlock()
	if browser != nil {
		browser.sendRaw(data)
	}
}

func (h *hub) terminateSessionsForClient(clientID int64, browserMsg string) {
	h.mu.Lock()
	var list []*browserSession
	for _, sess := range h.sessions {
		if sess.info.ClientID == clientID && !sess.closed {
			list = append(list, sess)
		}
	}
	h.mu.Unlock()
	for _, sess := range list {
		h.terminateSession(sess, browserMsg)
	}
}

func (h *hub) terminateSessionsForUser(userID int64, browserMsg string) {
	h.mu.Lock()
	var list []*browserSession
	for _, sess := range h.sessions {
		if sess.info.UserID == userID && !sess.closed {
			list = append(list, sess)
		}
	}
	h.mu.Unlock()
	for _, sess := range list {
		h.terminateSession(sess, browserMsg)
	}
}

func (h *hub) terminateSessionsForApp(appID int64, browserMsg string) {
	h.mu.Lock()
	var list []*browserSession
	for _, sess := range h.sessions {
		if sess.info.AppID == appID && !sess.closed {
			list = append(list, sess)
		}
	}
	h.mu.Unlock()
	for _, sess := range list {
		h.terminateSession(sess, browserMsg)
	}
}

func (h *hub) kickUserClients(userID int64, reason string) {
	h.mu.Lock()
	var ids []int64
	for id, cc := range h.clients {
		if cc.userID == userID {
			ids = append(ids, id)
		}
	}
	h.mu.Unlock()
	for _, id := range ids {
		h.removeClient(id, reason)
	}
}

func (h *hub) closeAll(reason string) {
	h.mu.Lock()
	var peers []*wsPeer
	for id, cc := range h.clients {
		peers = append(peers, cc.peer)
		delete(h.clients, id)
	}
	var sessions []*browserSession
	for _, sess := range h.sessions {
		sessions = append(sessions, sess)
	}
	h.mu.Unlock()
	for _, sess := range sessions {
		h.terminateSession(sess, reason)
	}
	for _, p := range peers {
		p.closeWithCode(1001, reason)
	}
}
