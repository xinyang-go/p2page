package client

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"p2page/internal/protocol"
)

type wsOutKind int

const (
	wsOutText wsOutKind = iota
	wsOutBinary
	wsOutClose
)

type wsOutMsg struct {
	kind   wsOutKind
	data   []byte
	code   uint16
	reason string
}

type wsStream struct {
	sess *session
	id   uint32
	conn *websocket.Conn

	writeCh chan wsOutMsg
	done    chan struct{}
	closed  atomic.Bool
	once    sync.Once

	rxType  byte
	rxMore  bool
	rxBuf   []byte
	rxBytes int
}

func normalizeCloseCode(code uint16) uint16 {
	if code < 1000 || code >= 5000 || code == 1004 || code == 1005 || code == 1006 || code == 1015 {
		return 1000
	}
	return code
}

func (s *session) sendWSClose(id uint32, code uint16, reason string) {
	code = normalizeCloseCode(code)
	if len(reason) > 123 {
		reason = reason[:123]
	}
	_ = s.sendFrame(protocol.EncodeWSClose(id, code, reason))
}

func (s *session) sendWSError(id uint32, message string) {
	_ = s.sendFrame(protocol.EncodeFrame(protocol.TypeWSError, id, []byte(message)))
}

func (s *session) handleWSOpen(id uint32, payload []byte) {
	if id == 0 {
		return
	}
	var req protocol.WSOpenRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendWSError(id, "无效的 WebSocket 请求")
		return
	}
	if !strings.HasPrefix(req.Path, "/") || len(req.Path) > 16384 || strings.ContainsAny(req.Path, "\r\n\x00#") {
		s.sendWSError(id, "无效的 WebSocket 地址")
		return
	}
	if len(req.Protocols) > 16 || len(req.Headers) > 128 {
		s.sendWSError(id, "WebSocket 握手参数过多")
		return
	}
	go s.runWSOpen(id, &req)
}

func (s *session) runWSOpen(id uint32, req *protocol.WSOpenRequest) {
	basePath := strings.TrimRight(s.upstreamParsed.EscapedPath(), "/")
	if basePath == "/" {
		basePath = ""
	}
	target := s.upstreamWSOrigin + basePath + req.Path
	if _, err := url.Parse(target); err != nil {
		s.sendWSError(id, "无法构造上游 WebSocket 地址")
		return
	}
	headers := http.Header{}
	for _, pair := range req.Headers {
		name := strings.ToLower(strings.TrimSpace(pair[0]))
		value := pair[1]
		if name == "" || !validHeaderName(name) || strings.ContainsAny(value, "\r\n") {
			continue
		}
		switch name {
		case "host", "origin", "cookie", "connection", "upgrade", "sec-websocket-key", "sec-websocket-version",
			"sec-websocket-extensions", "sec-websocket-protocol", "content-length", "transfer-encoding", "accept-encoding":
			continue
		}
		headers.Add(http.CanonicalHeaderKey(name), value)
	}
	if req.PublicOrigin != "" {
		headers.Set("Origin", s.upstreamOrigin)
	}
	cookieFound := false
	for _, pair := range req.Headers {
		if strings.EqualFold(pair[0], "cookie") && pair[1] != "" {
			if cookieFound {
				headers.Add("Cookie", pair[1])
			} else {
				headers.Set("Cookie", pair[1])
				cookieFound = true
			}
		}
	}
	protocols := make([]string, 0, len(req.Protocols))
	for _, p := range req.Protocols {
		if p == "" || len(p) > 64 || strings.ContainsAny(p, " \t\r\n,;\"") {
			continue
		}
		protocols = append(protocols, p)
	}
	dialer := websocket.Dialer{
		Proxy:            s.agent.proxyFromEnv,
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  s.agent.upstreamTLS,
		Subprotocols:     protocols,
	}
	conn, resp, err := dialer.DialContext(s.ctx, target, headers)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		s.log().Warn("upstream websocket dial failed", "sid", s.sid, "id", id, "url", target, "error", err)
		s.sendWSError(id, "无法连接上游 WebSocket")
		return
	}
	conn.SetReadLimit(32 << 20)

	s.streamsMu.Lock()
	if _, exists := s.wsStreams[id]; exists {
		s.streamsMu.Unlock()
		_ = conn.Close()
		s.sendWSError(id, "重复的 WebSocket ID")
		return
	}
	if len(s.wsStreams) >= maxWSStreams {
		s.streamsMu.Unlock()
		_ = conn.Close()
		s.sendWSError(id, "并发 WebSocket 数量过多")
		return
	}
	ws := &wsStream{
		sess:    s,
		id:      id,
		conn:    conn,
		writeCh: make(chan wsOutMsg, 256),
		done:    make(chan struct{}),
	}
	s.wsStreams[id] = ws
	s.streamsMu.Unlock()

	if err := s.sendJSONFrame(protocol.TypeWSOpened, id, protocol.WSOpened{Protocol: conn.Subprotocol()}); err != nil {
		ws.forceClose()
		return
	}
	go ws.writeLoop()
	ws.readLoop()
}

func (ws *wsStream) finish() {
	ws.once.Do(func() {
		ws.closed.Store(true)
		close(ws.done)
		if ws.conn != nil {
			_ = ws.conn.Close()
		}
		ws.sess.removeWSStream(ws.id, ws)
	})
}

func (ws *wsStream) forceClose() {
	ws.finish()
}

func (ws *wsStream) enqueueToUpstream(opcode int, data []byte) {
	if ws.closed.Load() {
		return
	}
	kind := wsOutText
	if opcode == 2 {
		kind = wsOutBinary
	}
	select {
	case ws.writeCh <- wsOutMsg{kind: kind, data: data}:
	default:
		ws.sess.log().Warn("websocket upstream queue overflow", "sid", ws.sess.sid, "id", ws.id)
		ws.forceClose()
	}
}

func (ws *wsStream) closeFromBrowser(code uint16, reason string) {
	if ws.closed.Load() {
		return
	}
	select {
	case ws.writeCh <- wsOutMsg{kind: wsOutClose, code: code, reason: reason}:
	default:
		ws.forceClose()
	}
}

func (ws *wsStream) writeLoop() {
	for {
		select {
		case <-ws.done:
			return
		case msg := <-ws.writeCh:
			_ = ws.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
			switch msg.kind {
			case wsOutText:
				if err := ws.conn.WriteMessage(websocket.TextMessage, msg.data); err != nil {
					ws.finish()
					return
				}
			case wsOutBinary:
				if err := ws.conn.WriteMessage(websocket.BinaryMessage, msg.data); err != nil {
					ws.finish()
					return
				}
			case wsOutClose:
				code := normalizeCloseCode(msg.code)
				reason := msg.reason
				if len(reason) > 123 {
					reason = reason[:123]
				}
				_ = ws.conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(int(code), reason), time.Now().Add(5*time.Second))
				if !ws.closed.Swap(true) {
					ws.sess.sendWSClose(ws.id, code, reason)
				}
				ws.finish()
				return
			}
		}
	}
}

const maxWSMessageSize = 32 * 1024 * 1024

// receiveFromBrowser reassembles fragmented WebSocket messages sent by the
// browser and queues complete messages for the upstream connection.
func (ws *wsStream) receiveFromBrowser(typ byte, payload []byte) {
	if ws.closed.Load() || len(payload) < 1 {
		return
	}
	if ws.rxMore && ws.rxType != 0 && ws.rxType != typ {
		ws.forceClose()
		return
	}
	more := payload[0]&protocol.WSFlagMore != 0
	data := payload[1:]
	if ws.rxBytes+len(data) > maxWSMessageSize {
		ws.forceClose()
		return
	}
	ws.rxType = typ
	ws.rxBuf = append(ws.rxBuf, data...)
	ws.rxBytes += len(data)
	ws.rxMore = more
	if more {
		return
	}
	opcode := 1
	if typ == protocol.TypeWSDataBin {
		opcode = 2
	}
	message := ws.rxBuf
	ws.rxBuf = nil
	ws.rxBytes = 0
	ws.rxMore = false
	ws.rxType = 0
	ws.enqueueToUpstream(opcode, message)
}

// sendMessageToBrowser fragments an upstream WebSocket message into frames
// that fit comfortably inside the SCTP data channel message size limit.
func (ws *wsStream) sendMessageToBrowser(typ byte, data []byte) bool {
	if len(data) == 0 {
		return ws.sess.sendFrame(protocol.EncodeFrame(typ, ws.id, []byte{0})) == nil
	}
	for offset := 0; offset < len(data); offset += protocol.WSChunkSize {
		end := offset + protocol.WSChunkSize
		if end > len(data) {
			end = len(data)
		}
		more := byte(0)
		if end < len(data) {
			more = protocol.WSFlagMore
		}
		payload := make([]byte, 1+end-offset)
		payload[0] = more
		copy(payload[1:], data[offset:end])
		if err := ws.sess.sendFrame(protocol.EncodeFrame(typ, ws.id, payload)); err != nil {
			return false
		}
	}
	return true
}

func (ws *wsStream) readLoop() {
	for {
		msgType, data, err := ws.conn.ReadMessage()
		if err != nil {
			if !ws.closed.Load() {
				code := uint16(1006)
				reason := "connection lost"
				var ce *websocket.CloseError
				if errors.As(err, &ce) {
					if ce.Code > 0 && ce.Code < 65536 {
						code = uint16(ce.Code)
					}
					reason = ce.Text
					if code == 1005 {
						code = 1000
					}
				} else if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					code = 1006
				}
				ws.sess.sendWSClose(ws.id, code, reason)
			}
			ws.finish()
			return
		}
		if ws.closed.Load() {
			ws.finish()
			return
		}
		var typ byte
		switch msgType {
		case websocket.TextMessage:
			typ = protocol.TypeWSDataText
		case websocket.BinaryMessage:
			typ = protocol.TypeWSDataBin
		default:
			continue
		}
		if !ws.sendMessageToBrowser(typ, data) {
			ws.finish()
			return
		}
	}
}
