// Command upstream is a feature-rich local HTTP/WebSocket app used by the
// browser E2E test harness. It is not part of the production binaries.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }, Subprotocols: []string{"chat", "superchat"}}

func main() {
	addr := flag.String("addr", "127.0.0.1:18099", "listen address")
	flag.Parse()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		log.Printf("%s %s", r.Method, r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><title>Upstream Test App</title><link rel="icon" href="/pixel.svg" type="image/svg+xml"><link rel="stylesheet" href="/style.css"></head><body>
<h1 id="title">Upstream Test App</h1>
<div id="doc-cookie"></div>
<div id="window-context" hidden></div>
<div id="fetch-result">loading...</div>
<ul><li><a id="link-page2" href="/page2">Go page2</a></li><li><a id="link-abs" href="`+r.Host+`/page2">abs link</a></li></ul>
<img id="logo" src="/pixel.svg" width="16" height="16">
<script src="/app.js"></script></body></html>`)
	})
	mux.HandleFunc("/page2", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<x><html><head><meta charset="utf-8"><title>Page Two</title></head><body><h1 id="title">Page Two</h1><div id="doc-cookie"></div><button id="spa-btn">SPA</button><script>document.getElementById('doc-cookie').textContent='DOC:'+document.cookie;document.getElementById('spa-btn').onclick=()=>{history.pushState({},'', '/spa/route?x=1');document.title='SPA Route';};</script></body></html>`)
	})
	mux.HandleFunc("/spa/route", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<html><head><title>SPA Route</title></head><body><h1 id="title">SPA Route</h1></body></html>`)
	})
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		io.WriteString(w, `body{font-family:sans-serif;background:#f0f7ff;color:#123;padding:24px}h1{color:#0b57d0}`)
	})
	mux.HandleFunc("/pixel.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#0b57d0"/></svg>`)
	})
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		io.WriteString(w, `
document.getElementById('doc-cookie').textContent = 'DOC:' + document.cookie;
{
  const ctx = { parentIsSelf: window.parent === window, frameElementIsNull: window.frameElement === null };
  window.__windowContext = ctx;
  const el = document.getElementById('window-context');
  if (el) el.textContent = JSON.stringify(ctx);
}
fetch('/api/hello?from=appjs').then(r=>r.json()).then(j=>{ document.getElementById('fetch-result').textContent = JSON.stringify(j); window.__hello = j; }).catch(e=>{ document.getElementById('fetch-result').textContent = 'ERR:'+e; });
window.testWS = function(path, protocol) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(path, protocol);
    ws.binaryType = 'arraybuffer';
    const msgs = [];
    ws.onopen = () => { window.__ws = ws; window.__wsMsgs = msgs; resolve({ok:true, protocol: ws.protocol, url: ws.url}); };
    ws.onmessage = (ev) => { msgs.push(ev.data instanceof ArrayBuffer ? 'bin:'+Array.from(new Uint8Array(ev.data)).join(',') : String(ev.data)); window.__wsMsgs = msgs; };
    ws.onerror = () => { window.__wsError = true; };
    ws.onclose = (ev) => { window.__wsClosed = {code: ev.code, reason: ev.reason, wasClean: ev.wasClean}; };
  });
};
window.testSSE = function() {
  return new Promise((resolve) => {
    const events = [];
    window.__sseEvents = events;
    const es = new EventSource('/sse');
    es.onmessage = (ev) => { events.push(ev.data); if (events.length === 3) { es.close(); resolve(events.slice()); } };
    es.onerror = () => { resolve(events.slice()); };
    setTimeout(()=>resolve(events.slice()), 5000);
  });
};
`)
	})
	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "method": r.Method, "path": r.URL.RequestURI(),
			"cookie": r.Header.Get("Cookie"), "origin": r.Header.Get("Origin"),
			"referer": r.Header.Get("Referer"), "host": r.Host,
			"xfh": r.Header.Get("X-Forwarded-Host"), "xfp": r.Header.Get("X-Forwarded-Proto"),
			"acceptEncoding": r.Header.Get("Accept-Encoding"),
		})
	})
	mux.HandleFunc("/api/set-cookie", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		name := q.Get("name")
		if name == "" {
			name = "srv"
		}
		val := q.Get("value")
		if val == "" {
			val = "1"
		}
		cookie := fmt.Sprintf("%s=%s; Path=/", name, val)
		if q.Get("httpOnly") == "1" {
			cookie += "; HttpOnly"
		}
		if q.Get("delete") == "1" {
			cookie = fmt.Sprintf("%s=; Path=/; Max-Age=0", name)
		}
		w.Header().Add("Set-Cookie", cookie)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"set": name, "value": val})
	})
	mux.HandleFunc("/redirect-abs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/page2", http.StatusFound)
	})
	mux.HandleFunc("/redirect-rel", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page2", http.StatusFound)
	})
	mux.HandleFunc("/api/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sum := sha256.Sum256(body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"method": r.Method, "bytes": len(body), "sha256": hex.EncodeToString(sum[:]),
			"contentLength": r.ContentLength, "transferEncoding": r.TransferEncoding,
			"contentType": r.Header.Get("Content-Type"), "cookie": r.Header.Get("Cookie"),
			"origin": r.Header.Get("Origin"), "referer": r.Header.Get("Referer"),
			"query": r.URL.RawQuery,
		})
	})
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		for i := 0; i < 30; i++ {
			fmt.Fprintf(w, "data: msg-%d\n\n", i)
			if fl != nil {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(80 * time.Millisecond):
			}
		}
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		if size <= 0 || size > 64<<20 {
			size = 1024 * 1024
		}
		data := make([]byte, size)
		for i := range data {
			data[i] = byte((i*31 + 7) % 251)
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="test.bin"`)
		http.ServeContent(w, r, "test.bin", time.Unix(1700000000, 0), strings.NewReader(string(data)))
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteMessage(websocket.TextMessage, []byte("welcome|origin="+r.Header.Get("Origin")+"|cookie="+r.Header.Get("Cookie")+"|proto="+c.Subprotocol()))
		for {
			mt, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.TextMessage {
				c.WriteMessage(websocket.TextMessage, []byte("echo:"+string(data)))
			} else {
				out := append([]byte("bin:"), data...)
				c.WriteMessage(websocket.BinaryMessage, out)
			}
		}
	})
	log.Printf("upstream listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
