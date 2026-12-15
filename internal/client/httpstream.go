package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"p2page/internal/protocol"
)

type reqEvent struct {
	data []byte
	end  bool
}

type httpStream struct {
	sess   *session
	id     uint32
	meta   protocol.OpenRequest
	ctx    context.Context
	cancel context.CancelFunc

	closeOnce sync.Once
	closed    atomic.Bool
	reqCh     chan reqEvent

	pipeMu sync.Mutex
	pipeW  *io.PipeWriter

	respMu     sync.Mutex
	respCond   *sync.Cond
	respCredit int64
}

func newHTTPStream(sess *session, id uint32, meta protocol.OpenRequest, ctx context.Context, cancel context.CancelFunc) *httpStream {
	st := &httpStream{
		sess:   sess,
		id:     id,
		meta:   meta,
		ctx:    ctx,
		cancel: cancel,
		reqCh:  make(chan reqEvent, 128),
	}
	st.respCond = sync.NewCond(&st.respMu)
	return st
}

func (st *httpStream) shutdown() {
	st.closeOnce.Do(func() {
		st.closed.Store(true)
		st.cancel()
		st.respMu.Lock()
		st.respCond.Broadcast()
		st.respMu.Unlock()
		st.pipeMu.Lock()
		pw := st.pipeW
		st.pipeMu.Unlock()
		if pw != nil {
			_ = pw.CloseWithError(errStreamClosed)
		}
		st.sess.removeHTTPStream(st.id, st)
	})
}

func (st *httpStream) cancelFromPeer() {
	st.shutdown()
}

func (st *httpStream) enqueueReqData(data []byte) {
	if st.closed.Load() {
		return
	}
	select {
	case st.reqCh <- reqEvent{data: data}:
	default:
		st.sess.log().Warn("request body queue overflow", "sid", st.sess.sid, "id", st.id)
		st.shutdown()
	}
}

func (st *httpStream) enqueueReqEnd() {
	if st.closed.Load() {
		return
	}
	select {
	case st.reqCh <- reqEvent{end: true}:
	default:
		st.shutdown()
	}
}

func (st *httpStream) addRespCredit(n int64) {
	st.respMu.Lock()
	if !st.closed.Load() {
		st.respCredit += n
		st.respCond.Broadcast()
	}
	st.respMu.Unlock()
}

func (st *httpStream) waitRespCredit(n int64) bool {
	st.respMu.Lock()
	defer st.respMu.Unlock()
	for st.respCredit < n && !st.closed.Load() {
		st.respCond.Wait()
	}
	if st.closed.Load() {
		return false
	}
	st.respCredit -= n
	return true
}

func (st *httpStream) setPipeWriter(pw *io.PipeWriter) {
	st.pipeMu.Lock()
	st.pipeW = pw
	st.pipeMu.Unlock()
}

func (st *httpStream) pumpRequestBody(pw *io.PipeWriter) {
	for {
		select {
		case <-st.ctx.Done():
			return
		case ev := <-st.reqCh:
			if ev.end {
				_ = pw.Close()
				return
			}
			if _, err := pw.Write(ev.data); err != nil {
				st.shutdown()
				return
			}
			if st.closed.Load() {
				return
			}
			st.sess.sendWindow(protocol.TypeReqWindow, st.id, uint32(len(ev.data)))
		}
	}
}

type requestBodyPlan struct {
	reader        io.Reader
	contentLength int64
}

// prepareRequestBody feeds the upstream request body. When the browser cannot
// tell us a Content-Length, small bodies (login forms, JSON API calls, etc.)
// are buffered and replayed with an exact Content-Length because some embedded
// HTTP servers (notably uhttpd/LuCI) reject chunked request bodies. Larger
// bodies switch to chunked streaming once they exceed the initial window.
func (st *httpStream) prepareRequestBody(planCh chan<- requestBodyPlan) {
	deliver := func(plan requestBodyPlan) bool {
		select {
		case planCh <- plan:
			return true
		case <-st.ctx.Done():
			return false
		}
	}
	if st.meta.ContentLength >= 0 {
		pr, pw := io.Pipe()
		st.setPipeWriter(pw)
		if !deliver(requestBodyPlan{reader: pr, contentLength: st.meta.ContentLength}) {
			_ = pw.CloseWithError(errStreamClosed)
			return
		}
		st.pumpRequestBody(pw)
		return
	}

	limit := int(protocol.DefaultRequestWindow)
	buf := make([]byte, 0, 4096)
	for {
		select {
		case <-st.ctx.Done():
			return
		case ev := <-st.reqCh:
			if ev.end {
				if len(buf) == 0 {
					deliver(requestBodyPlan{reader: http.NoBody, contentLength: 0})
				} else {
					deliver(requestBodyPlan{reader: bytes.NewReader(buf), contentLength: int64(len(buf))})
				}
				return
			}
			buf = append(buf, ev.data...)
			if len(buf) < limit {
				continue
			}
			// Larger than the initial window: switch to chunked streaming.
			pr, pw := io.Pipe()
			st.setPipeWriter(pw)
			if !deliver(requestBodyPlan{reader: pr, contentLength: -1}) {
				_ = pw.CloseWithError(errStreamClosed)
				return
			}
			if _, err := pw.Write(buf); err != nil {
				st.shutdown()
				return
			}
			if st.closed.Load() {
				return
			}
			// The browser spent its initial window on the buffered bytes.
			st.sess.sendWindow(protocol.TypeReqWindow, st.id, uint32(len(buf)))
			st.pumpRequestBody(pw)
			return
		}
	}
}

func (st *httpStream) run() {
	defer st.shutdown()
	bodyCh := make(chan requestBodyPlan, 1)
	if st.meta.HasBody {
		go st.prepareRequestBody(bodyCh)
		// Allow the browser to start uploading the request body immediately.
		st.sess.sendWindow(protocol.TypeReqWindow, st.id, protocol.DefaultRequestWindow)
	} else {
		bodyCh <- requestBodyPlan{}
	}
	var plan requestBodyPlan
	select {
	case plan = <-bodyCh:
	case <-st.ctx.Done():
		return
	}

	req, err := st.buildRequest(plan.reader, plan.contentLength)
	if err != nil {
		st.sess.abortResponse(st.id, "无法构造上游请求")
		st.sess.log().Warn("build upstream request failed", "sid", st.sess.sid, "error", err)
		return
	}
	resp, err := st.sess.agent.httpClient.Do(req)
	if err != nil {
		if st.closed.Load() || st.ctx.Err() != nil {
			return
		}
		st.sess.log().Warn("upstream request failed", "sid", st.sess.sid, "method", st.meta.Method, "url", req.URL.String(), "error", err)
		st.sess.abortResponse(st.id, "无法连接上游应用")
		return
	}
	defer resp.Body.Close()

	head := protocol.ResponseHead{
		Status:     resp.StatusCode,
		StatusText: responseStatusText(resp),
		Headers:    st.responseHeaders(resp),
	}
	if err := st.sess.sendJSONFrame(protocol.TypeRespHead, st.id, head); err != nil {
		return
	}
	if st.meta.Method == http.MethodHead || resp.StatusCode == http.StatusNoContent ||
		resp.StatusCode == http.StatusResetContent || resp.StatusCode == http.StatusNotModified || resp.Body == nil {
		_ = st.sess.sendFrame(protocol.EncodeFrame(protocol.TypeRespEnd, st.id, nil))
		return
	}
	buf := make([]byte, protocol.ChunkSize)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if st.closed.Load() {
				return
			}
			if !st.waitRespCredit(int64(n)) {
				return
			}
			if err := st.sess.sendFrame(protocol.EncodeFrame(protocol.TypeRespData, st.id, buf[:n])); err != nil {
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				_ = st.sess.sendFrame(protocol.EncodeFrame(protocol.TypeRespEnd, st.id, nil))
				return
			}
			if st.closed.Load() || st.ctx.Err() != nil {
				return
			}
			st.sess.log().Warn("upstream response read failed", "sid", st.sess.sid, "error", readErr)
			st.sess.abortResponse(st.id, "读取上游响应失败")
			return
		}
	}
}

func (st *httpStream) buildRequest(body io.Reader, contentLength int64) (*http.Request, error) {
	target := st.sess.upstreamBase + st.meta.URL
	req, err := http.NewRequestWithContext(st.ctx, st.meta.Method, target, body)
	if err != nil {
		return nil, err
	}
	if st.meta.HasBody {
		if contentLength >= 0 {
			req.ContentLength = contentLength
		} else {
			req.ContentLength = -1
		}
	} else {
		req.ContentLength = 0
	}
	publicOrigin := strings.TrimRight(st.meta.PublicOrigin, "/")
	if publicOrigin == "" {
		publicOrigin = st.sess.publicOrigin
	}
	upstreamOrigin := st.sess.upstreamOrigin
	for _, pair := range st.meta.Headers {
		name := strings.ToLower(strings.TrimSpace(pair[0]))
		value := pair[1]
		if name == "" || !validHeaderName(name) || strings.ContainsAny(value, "\r\n") {
			continue
		}
		switch name {
		case "connection", "keep-alive", "proxy-connection", "proxy-authenticate", "proxy-authorization",
			"te", "trailer", "transfer-encoding", "upgrade", "host", "content-length",
			"accept-encoding", "expect":
			continue
		}
		if name == "origin" && publicOrigin != "" && strings.EqualFold(strings.TrimRight(value, "/"), publicOrigin) {
			value = upstreamOrigin
		}
		if name == "referer" && publicOrigin != "" && strings.HasPrefix(value, publicOrigin) {
			value = upstreamOrigin + strings.TrimPrefix(value, publicOrigin)
		}
		req.Header.Add(http.CanonicalHeaderKey(name), value)
	}
	req.Header.Set("Accept-Encoding", "identity")
	if pu, err := url.Parse(publicOrigin); err == nil && pu.Host != "" {
		if req.Header.Get("X-Forwarded-Host") == "" {
			req.Header.Set("X-Forwarded-Host", pu.Host)
		}
		if req.Header.Get("X-Forwarded-Proto") == "" {
			req.Header.Set("X-Forwarded-Proto", pu.Scheme)
		}
	}
	return req, nil
}

func (st *httpStream) responseHeaders(resp *http.Response) []protocol.HeaderPair {
	out := make([]protocol.HeaderPair, 0, len(resp.Header)+2)
	hasContentLength := false
	upstreamOrigin := st.sess.upstreamOrigin
	publicOrigin := st.meta.PublicOrigin
	if publicOrigin == "" {
		publicOrigin = st.sess.publicOrigin
	}
	publicOrigin = strings.TrimRight(publicOrigin, "/")
	for key, values := range resp.Header {
		lk := strings.ToLower(key)
		switch lk {
		case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade":
			continue
		case "content-length":
			hasContentLength = true
		}
		for _, v := range values {
			if lk == "location" && publicOrigin != "" {
				v = rewriteOrigin(v, upstreamOrigin, publicOrigin)
			}
			out = append(out, protocol.HeaderPair{lk, v})
		}
	}
	if !hasContentLength && resp.ContentLength >= 0 {
		out = append(out, protocol.HeaderPair{"content-length", strconv.FormatInt(resp.ContentLength, 10)})
	}
	return out
}

func rewriteOrigin(value, from, to string) string {
	if from == "" || to == "" {
		return value
	}
	if value == from {
		return to
	}
	if strings.HasPrefix(value, from+"/") {
		return to + strings.TrimPrefix(value, from)
	}
	if strings.HasPrefix(value, from+"?") {
		return to + strings.TrimPrefix(value, from)
	}
	return value
}

func responseStatusText(resp *http.Response) string {
	prefix := strconv.Itoa(resp.StatusCode)
	if strings.HasPrefix(resp.Status, prefix+" ") {
		return strings.TrimPrefix(resp.Status, prefix+" ")
	}
	if t := http.StatusText(resp.StatusCode); t != "" {
		return t
	}
	return resp.Status
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			continue
		}
		return false
	}
	return true
}
