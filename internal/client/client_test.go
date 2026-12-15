package client

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"p2page/internal/protocol"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestBuildRequestRewritesAndSanitizes(t *testing.T) {
	sess := &session{
		agent:          &Agent{log: testLogger()},
		sid:            "sid",
		upstreamBase:   "http://127.0.0.1:18099/base",
		upstreamOrigin: "http://127.0.0.1:18099",
		publicOrigin:   "https://app-user.example.test",
	}
	st := &httpStream{
		sess: sess,
		id:   1,
		ctx:  context.Background(),
		meta: protocol.OpenRequest{
			Method: "POST",
			URL:    "/path?x=1&y=a%20b",
			Headers: []protocol.HeaderPair{
				{"referer", "https://app-user.example.test/page?q=1"},
				{"origin", "https://app-user.example.test"},
				{"cookie", "a=1; b=2"},
				{"connection", "keep-alive"},
				{"content-length", "5"},
				{"accept-encoding", "gzip, br"},
				{"x-custom", "Value"},
				{"bad\nname", "ignored"},
				{"x-evil", "a\r\nb"},
			},
			HasBody:       true,
			ContentLength: 5,
			PublicOrigin:  "https://app-user.example.test",
		},
	}
	req, err := st.buildRequest(strings.NewReader("hello"), 5)
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.Scheme != "http" || req.URL.Host != "127.0.0.1:18099" || req.URL.Path != "/base/path" || req.URL.RawQuery != "x=1&y=a%20b" {
		t.Fatalf("unexpected target URL: %s", req.URL.String())
	}
	if req.Host != "127.0.0.1:18099" || req.Header.Get("Host") != "" {
		t.Fatalf("Host should come from target URL, got req.Host=%q header=%q", req.Host, req.Header.Get("Host"))
	}
	if req.ContentLength != 5 {
		t.Fatalf("content length = %d", req.ContentLength)
	}
	if got := req.Header.Get("Referer"); got != "http://127.0.0.1:18099/page?q=1" {
		t.Fatalf("referer not rewritten: %q", got)
	}
	if got := req.Header.Get("Origin"); got != "http://127.0.0.1:18099" {
		t.Fatalf("origin not rewritten: %q", got)
	}
	if got := req.Header.Get("Cookie"); got != "a=1; b=2" {
		t.Fatalf("cookie = %q", got)
	}
	if got := req.Header.Get("Accept-Encoding"); got != "identity" {
		t.Fatalf("accept-encoding = %q", got)
	}
	if got := req.Header.Get("Connection"); got != "" {
		t.Fatalf("hop-by-hop header leaked: %q", got)
	}
	if got := req.Header.Get("X-Forwarded-Host"); got != "app-user.example.test" {
		t.Fatalf("x-forwarded-host = %q", got)
	}
	if got := req.Header.Get("X-Forwarded-Proto"); got != "https" {
		t.Fatalf("x-forwarded-proto = %q", got)
	}
	if got := req.Header.Get("X-Custom"); got != "Value" {
		t.Fatalf("custom header = %q", got)
	}
}

func TestResponseHeadersRewriteAndPreserveCookies(t *testing.T) {
	sess := &session{agent: &Agent{log: testLogger()}, upstreamOrigin: "http://127.0.0.1:18099", publicOrigin: "https://app-user.example.test"}
	st := &httpStream{sess: sess, meta: protocol.OpenRequest{PublicOrigin: "https://app-user.example.test"}}
	resp := &http.Response{
		StatusCode:    200,
		ContentLength: 5,
		Header: http.Header{
			"Content-Type":      {"text/plain"},
			"Set-Cookie":        {"a=1; Path=/", "b=2; Path=/; HttpOnly"},
			"Location":          {"http://127.0.0.1:18099/login?next=1"},
			"Connection":        {"close"},
			"Transfer-Encoding": {"chunked"},
		},
	}
	headers := st.responseHeaders(resp)
	seen := map[string][]string{}
	for _, h := range headers {
		seen[h[0]] = append(seen[h[0]], h[1])
	}
	if got := seen["location"]; len(got) != 1 || got[0] != "https://app-user.example.test/login?next=1" {
		t.Fatalf("location = %v", got)
	}
	if got := seen["set-cookie"]; len(got) != 2 || got[0] != "a=1; Path=/" || got[1] != "b=2; Path=/; HttpOnly" {
		t.Fatalf("set-cookie = %v", got)
	}
	if _, ok := seen["connection"]; ok {
		t.Fatalf("connection header leaked: %v", seen)
	}
	if _, ok := seen["transfer-encoding"]; ok {
		t.Fatalf("transfer-encoding leaked: %v", seen)
	}
	if got := seen["content-length"]; len(got) != 1 || got[0] != "5" {
		t.Fatalf("content-length = %v", got)
	}
}

func TestRewriteOriginOnlySameOrigin(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:18099":         "https://app-user.example.test",
		"http://127.0.0.1:18099/a/b?x=1": "https://app-user.example.test/a/b?x=1",
		"https://external.example/a":     "https://external.example/a",
		"/relative/path":                 "/relative/path",
		"http://127.0.0.1:180990/x":      "http://127.0.0.1:180990/x",
	}
	for in, want := range cases {
		if got := rewriteOrigin(in, "http://127.0.0.1:18099", "https://app-user.example.test"); got != want {
			t.Fatalf("rewriteOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWSReceiveReassembly(t *testing.T) {
	ws := &wsStream{
		sess:    &session{agent: &Agent{log: testLogger()}},
		id:      1,
		writeCh: make(chan wsOutMsg, 4),
		done:    make(chan struct{}),
	}
	ws.receiveFromBrowser(protocol.TypeWSDataText, append([]byte{protocol.WSFlagMore}, []byte("hel")...))
	if len(ws.writeCh) != 0 {
		t.Fatal("partial frame should not be delivered")
	}
	ws.receiveFromBrowser(protocol.TypeWSDataText, append([]byte{0}, []byte("lo")...))
	select {
	case msg := <-ws.writeCh:
		if msg.kind != wsOutText || string(msg.data) != "hello" {
			t.Fatalf("unexpected reassembled message: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("message was not delivered")
	}
	// Empty messages are legal.
	ws.receiveFromBrowser(protocol.TypeWSDataBin, []byte{0})
	msg := <-ws.writeCh
	if msg.kind != wsOutBinary || len(msg.data) != 0 {
		t.Fatalf("unexpected empty binary message: %+v", msg)
	}
	// Switching frame type mid-message closes the stream instead of mixing messages.
	ws.receiveFromBrowser(protocol.TypeWSDataText, append([]byte{protocol.WSFlagMore}, 'a'))
	ws.receiveFromBrowser(protocol.TypeWSDataBin, append([]byte{0}, 'b'))
	if !ws.closed.Load() {
		t.Fatal("type mismatch should close websocket")
	}
}

func TestUnknownLengthSmallBodyBufferedWithContentLength(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := newHTTPStream(&session{agent: &Agent{log: testLogger()}}, 7, protocol.OpenRequest{
		Method:        "POST",
		URL:           "/cgi-bin/luci/",
		HasBody:       true,
		ContentLength: -1,
	}, ctx, cancel)
	planCh := make(chan requestBodyPlan, 1)
	go st.prepareRequestBody(planCh)
	st.enqueueReqData([]byte("luci_username=root&"))
	st.enqueueReqData([]byte("luci_password=secret"))
	st.enqueueReqEnd()
	plan := <-planCh
	if plan.contentLength != int64(len("luci_username=root&luci_password=secret")) {
		t.Fatalf("contentLength = %d", plan.contentLength)
	}
	got, err := io.ReadAll(plan.reader)
	if err != nil || string(got) != "luci_username=root&luci_password=secret" {
		t.Fatalf("body = %q err=%v", got, err)
	}
}
