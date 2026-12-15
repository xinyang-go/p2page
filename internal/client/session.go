package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"p2page/internal/protocol"
)

const (
	maxHTTPStreams = 1024
	maxWSStreams   = 128
)

type session struct {
	agent  *Agent
	sid    string
	ctx    context.Context
	cancel context.CancelFunc

	signalCh chan json.RawMessage

	upstreamBase     string
	upstreamParsed   *url.URL
	publicOrigin     string
	upstreamOrigin   string
	upstreamWSOrigin string
	appName          string
	iceServers       []protocol.IceServer

	closeOnce sync.Once

	streamsMu sync.Mutex
	streams   map[uint32]*httpStream
	wsStreams map[uint32]*wsStream

	stateMu   sync.Mutex
	pc        *webrtc.PeerConnection
	dc        *webrtc.DataChannel
	sender    *dcSender
	pcState   webrtc.PeerConnectionState
	failTimer *time.Timer

	pendingCandidates []webrtc.ICECandidateInit
}

func (s *session) run() {
	defer func() {
		s.shutdown()
		s.agent.removeSession(s.sid, s)
		s.agent.log.Info("P2P session finished", "sid", s.sid)
	}()
	for {
		select {
		case <-s.ctx.Done():
			return
		case raw := <-s.signalCh:
			s.handleSignal(raw)
		}
	}
}

func (s *session) shutdown() {
	s.closeOnce.Do(func() {
		s.cancel()
		s.stateMu.Lock()
		if s.failTimer != nil {
			s.failTimer.Stop()
			s.failTimer = nil
		}
		pc := s.pc
		sender := s.sender
		s.stateMu.Unlock()
		if sender != nil {
			sender.Close()
		}
		if pc != nil {
			_ = pc.Close()
		}
		s.streamsMu.Lock()
		streams := make([]*httpStream, 0, len(s.streams))
		for _, st := range s.streams {
			streams = append(streams, st)
		}
		wsList := make([]*wsStream, 0, len(s.wsStreams))
		for _, ws := range s.wsStreams {
			wsList = append(wsList, ws)
		}
		s.streams = make(map[uint32]*httpStream)
		s.wsStreams = make(map[uint32]*wsStream)
		s.streamsMu.Unlock()
		for _, st := range streams {
			st.shutdown()
		}
		for _, ws := range wsList {
			ws.forceClose()
		}
	})
}

func (s *session) handleSignal(raw json.RawMessage) {
	var env struct {
		Type      string          `json:"type"`
		SDP       json.RawMessage `json:"sdp"`
		Candidate json.RawMessage `json:"candidate"`
		Message   string          `json:"message"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		s.agent.log.Warn("invalid signal message", "sid", s.sid, "error", err)
		return
	}
	switch env.Type {
	case "offer":
		var sd webrtc.SessionDescription
		if err := json.Unmarshal(env.SDP, &sd); err != nil {
			s.agent.log.Warn("invalid offer SDP", "sid", s.sid, "error", err)
			return
		}
		s.handleOffer(sd)
	case "ice":
		var cand *webrtc.ICECandidateInit
		if err := json.Unmarshal(env.Candidate, &cand); err != nil {
			s.agent.log.Warn("invalid remote ICE candidate", "sid", s.sid, "error", err)
			return
		}
		if cand == nil || cand.Candidate == "" {
			return
		}
		s.handleRemoteCandidate(cand)
	case "error":
		s.agent.log.Warn("browser reported signaling error", "sid", s.sid, "message", env.Message)
	default:
		s.agent.log.Debug("ignoring signal message", "sid", s.sid, "type", env.Type)
	}
}

func (s *session) getPC() *webrtc.PeerConnection {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.pc
}

func (s *session) ensurePeerConnection() (*webrtc.PeerConnection, error) {
	if pc := s.getPC(); pc != nil {
		return pc, nil
	}
	cfg := s.agent.webrtcConfiguration(s.iceServers)
	pc, err := webrtc.NewPeerConnection(cfg)
	if err != nil {
		return nil, err
	}
	pc.OnICECandidate(func(cand *webrtc.ICECandidate) {
		if cand == nil {
			return
		}
		init := cand.ToJSON()
		if err := s.agent.sendSignal(s.sid, map[string]any{"type": "ice", "candidate": init}); err != nil {
			s.agent.log.Debug("send ICE candidate failed", "sid", s.sid, "error", err)
		}
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "p2page" {
			_ = dc.Close()
			return
		}
		s.attachDataChannel(pc, dc)
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		s.onConnectionStateChange(pc, state)
	})
	s.stateMu.Lock()
	if s.pc != nil {
		existing := s.pc
		s.stateMu.Unlock()
		_ = pc.Close()
		return existing, nil
	}
	s.pc = pc
	s.stateMu.Unlock()
	return pc, nil
}

func (s *session) handleOffer(sd webrtc.SessionDescription) {
	if sd.Type != webrtc.SDPTypeOffer {
		s.agent.log.Warn("unexpected SDP type in offer", "sid", s.sid, "type", sd.Type.String())
		return
	}
	pc, err := s.ensurePeerConnection()
	if err != nil {
		s.agent.log.Error("create peer connection failed", "sid", s.sid, "error", err)
		_ = s.agent.sendSignal(s.sid, map[string]any{"type": "error", "message": "无法创建 WebRTC 连接"})
		return
	}
	if err := pc.SetRemoteDescription(sd); err != nil {
		s.agent.log.Warn("set remote description failed", "sid", s.sid, "error", err)
		_ = s.agent.sendSignal(s.sid, map[string]any{"type": "error", "message": "处理 WebRTC Offer 失败"})
		return
	}
	if len(s.pendingCandidates) > 0 {
		pending := s.pendingCandidates
		s.pendingCandidates = nil
		for i := range pending {
			if err := pc.AddICECandidate(pending[i]); err != nil {
				s.agent.log.Debug("add queued ICE candidate failed", "sid", s.sid, "error", err)
			}
		}
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		s.agent.log.Warn("create answer failed", "sid", s.sid, "error", err)
		_ = s.agent.sendSignal(s.sid, map[string]any{"type": "error", "message": "创建 WebRTC Answer 失败"})
		return
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		s.agent.log.Warn("set local description failed", "sid", s.sid, "error", err)
		_ = s.agent.sendSignal(s.sid, map[string]any{"type": "error", "message": "设置 WebRTC Answer 失败"})
		return
	}
	if err := s.agent.sendSignal(s.sid, map[string]any{"type": "answer", "sdp": pc.LocalDescription()}); err != nil {
		s.agent.log.Warn("send answer failed", "sid", s.sid, "error", err)
	}
}

func (s *session) handleRemoteCandidate(cand *webrtc.ICECandidateInit) {
	pc := s.getPC()
	if pc == nil || pc.RemoteDescription() == nil {
		s.pendingCandidates = append(s.pendingCandidates, *cand)
		return
	}
	if err := pc.AddICECandidate(*cand); err != nil {
		s.agent.log.Debug("add ICE candidate failed", "sid", s.sid, "error", err)
	}
}

func (s *session) attachDataChannel(pc *webrtc.PeerConnection, dc *webrtc.DataChannel) {
	s.stateMu.Lock()
	if s.pc != pc {
		s.stateMu.Unlock()
		_ = dc.Close()
		return
	}
	if s.dc != nil && s.dc != dc {
		s.stateMu.Unlock()
		_ = dc.Close()
		return
	}
	sender := newDCSender(dc)
	s.dc = dc
	s.sender = sender
	s.stateMu.Unlock()

	dc.OnOpen(func() {
		s.agent.log.Info("data channel open", "sid", s.sid)
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		s.handleFrame(msg.Data)
	})
	dc.OnClose(func() {
		s.agent.log.Info("data channel closed", "sid", s.sid)
		go s.shutdown()
	})
	dc.OnError(func(err error) {
		if s.ctx.Err() != nil {
			return
		}
		s.agent.log.Warn("data channel error", "sid", s.sid, "error", err)
	})
}

func (s *session) onConnectionStateChange(pc *webrtc.PeerConnection, state webrtc.PeerConnectionState) {
	s.agent.log.Info("peer connection state", "sid", s.sid, "state", state.String())
	s.stateMu.Lock()
	if s.pc != pc {
		s.stateMu.Unlock()
		return
	}
	s.pcState = state
	if s.failTimer != nil {
		s.failTimer.Stop()
		s.failTimer = nil
	}
	switch state {
	case webrtc.PeerConnectionStateFailed:
		s.failTimer = time.AfterFunc(90*time.Second, func() {
			s.stateMu.Lock()
			st := s.pcState
			s.stateMu.Unlock()
			if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateDisconnected {
				s.agent.log.Warn("peer connection stayed failed; closing session", "sid", s.sid)
				s.shutdown()
			}
		})
	case webrtc.PeerConnectionStateDisconnected:
		s.failTimer = time.AfterFunc(60*time.Second, func() {
			s.stateMu.Lock()
			st := s.pcState
			s.stateMu.Unlock()
			if st == webrtc.PeerConnectionStateDisconnected || st == webrtc.PeerConnectionStateFailed {
				s.agent.log.Warn("peer connection stayed disconnected; closing session", "sid", s.sid)
				s.shutdown()
			}
		})
	case webrtc.PeerConnectionStateClosed:
		go s.shutdown()
	}
	s.stateMu.Unlock()
}

func (s *session) sendFrame(frame []byte) error {
	s.stateMu.Lock()
	sender := s.sender
	s.stateMu.Unlock()
	if sender == nil {
		return io.ErrClosedPipe
	}
	return sender.Send(frame)
}

func (s *session) sendJSONFrame(typ byte, id uint32, v any) error {
	frame, err := protocol.EncodeJSONFrame(typ, id, v)
	if err != nil {
		return err
	}
	return s.sendFrame(frame)
}

func (s *session) sendWindow(typ byte, id uint32, bytes uint32) {
	if bytes == 0 {
		return
	}
	if err := s.sendFrame(protocol.EncodeWindowFrame(typ, id, bytes)); err != nil {
		s.agent.log.Debug("send window failed", "sid", s.sid, "id", id, "error", err)
	}
}

func (s *session) abortResponse(id uint32, message string) {
	frame := protocol.EncodeFrame(protocol.TypeRespAbort, id, []byte(message))
	_ = s.sendFrame(frame)
}

// ---- Data channel frame dispatch ----

func (s *session) handleFrame(data []byte) {
	typ, id, payload, err := protocol.DecodeFrame(data)
	if err != nil {
		return
	}
	switch typ {
	case protocol.TypeOpen:
		s.handleOpen(id, payload)
	case protocol.TypeReqData:
		st := s.getHTTPStream(id)
		if st == nil {
			return
		}
		cp := append([]byte(nil), payload...)
		st.enqueueReqData(cp)
	case protocol.TypeReqEnd:
		if st := s.getHTTPStream(id); st != nil {
			st.enqueueReqEnd()
		}
	case protocol.TypeReqAbort, protocol.TypeCancel:
		if st := s.getHTTPStream(id); st != nil {
			st.cancelFromPeer()
			return
		}
		if ws := s.getWSStream(id); ws != nil {
			ws.forceClose()
		}
	case protocol.TypeRespWindow:
		st := s.getHTTPStream(id)
		if st == nil {
			return
		}
		credit, err := protocol.DecodeWindowPayload(payload)
		if err != nil || credit == 0 {
			return
		}
		st.addRespCredit(int64(credit))
	case protocol.TypeWSOpen:
		s.handleWSOpen(id, payload)
	case protocol.TypeWSDataText, protocol.TypeWSDataBin:
		if ws := s.getWSStream(id); ws != nil {
			ws.receiveFromBrowser(typ, payload)
		}
	case protocol.TypeWSClose:
		ws := s.getWSStream(id)
		if ws == nil {
			return
		}
		code, reason, err := protocol.DecodeWSClose(payload)
		if err != nil {
			ws.forceClose()
			return
		}
		ws.closeFromBrowser(code, reason)
	case protocol.TypePing:
		_ = s.sendFrame(protocol.EncodeFrame(protocol.TypePong, id, nil))
	case protocol.TypePong:
		// no-op
	default:
		s.agent.log.Debug("ignoring unknown frame type", "sid", s.sid, "type", typ)
	}
}

func (s *session) getHTTPStream(id uint32) *httpStream {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	return s.streams[id]
}

func (s *session) getWSStream(id uint32) *wsStream {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	return s.wsStreams[id]
}

func (s *session) removeHTTPStream(id uint32, st *httpStream) {
	s.streamsMu.Lock()
	if s.streams[id] == st {
		delete(s.streams, id)
	}
	s.streamsMu.Unlock()
}

func (s *session) removeWSStream(id uint32, ws *wsStream) {
	s.streamsMu.Lock()
	if s.wsStreams[id] == ws {
		delete(s.wsStreams, id)
	}
	s.streamsMu.Unlock()
}

func (s *session) handleOpen(id uint32, payload []byte) {
	if id == 0 {
		return
	}
	var meta protocol.OpenRequest
	if err := json.Unmarshal(payload, &meta); err != nil {
		s.abortResponse(id, "无效的请求元数据")
		return
	}
	if meta.Method == "" || len(meta.Method) > 16 || strings.ContainsAny(meta.Method, " \t\r\n") {
		s.abortResponse(id, "无效的请求方法")
		return
	}
	if meta.Method == "CONNECT" {
		s.abortResponse(id, "不支持 CONNECT 方法")
		return
	}
	if !strings.HasPrefix(meta.URL, "/") || len(meta.URL) > 16384 || strings.ContainsAny(meta.URL, "\r\n\x00") {
		s.abortResponse(id, "无效的请求地址")
		return
	}
	if len(meta.Headers) > 256 {
		s.abortResponse(id, "请求头数量过多")
		return
	}
	if meta.ContentLength < -1 {
		meta.ContentLength = -1
	}
	s.streamsMu.Lock()
	if _, exists := s.streams[id]; exists {
		s.streamsMu.Unlock()
		s.abortResponse(id, "重复的请求 ID")
		return
	}
	if len(s.streams) >= maxHTTPStreams {
		s.streamsMu.Unlock()
		s.abortResponse(id, "并发请求数量过多")
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	st := newHTTPStream(s, id, meta, ctx, cancel)
	s.streams[id] = st
	s.streamsMu.Unlock()
	go st.run()
}

// ---- Data channel sender with buffered-amount backpressure ----

type dcSender struct {
	mu       sync.Mutex
	cond     *sync.Cond
	dc       *webrtc.DataChannel
	closed   bool
	highMark uint64
}

func newDCSender(dc *webrtc.DataChannel) *dcSender {
	s := &dcSender{dc: dc, highMark: 1024 * 1024}
	s.cond = sync.NewCond(&s.mu)
	dc.SetBufferedAmountLowThreshold(256 * 1024)
	dc.OnBufferedAmountLow(func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	return s
}

func (s *dcSender) Send(frame []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.closed && s.dc.BufferedAmount() > s.highMark {
		s.cond.Wait()
	}
	if s.closed {
		return io.ErrClosedPipe
	}
	if err := s.dc.Send(frame); err != nil {
		s.closed = true
		s.cond.Broadcast()
		return err
	}
	return nil
}

func (s *dcSender) Close() {
	s.mu.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *session) log() *slog.Logger { return s.agent.log }

var errStreamClosed = errors.New("stream closed")
