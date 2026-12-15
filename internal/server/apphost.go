package server

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"p2page/internal/store"
	"p2page/internal/web"
)

func (s *Server) serveAppEmbeds(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	var file, contentType string
	extra := map[string]string{}
	switch r.URL.Path {
	case "/_p2page/sw.js":
		file, contentType = "sw.js", "application/javascript; charset=utf-8"
		extra["Service-Worker-Allowed"] = "/"
		extra["Cache-Control"] = "no-cache, no-store, must-revalidate"
	case "/_p2page/runtime.js":
		file, contentType = "runtime.js", "application/javascript; charset=utf-8"
		extra["Cache-Control"] = "no-cache"
	case "/_p2page/bootstrap.js":
		file, contentType = "bootstrap.js", "application/javascript; charset=utf-8"
		extra["Cache-Control"] = "no-cache"
	case "/_p2page/bootstrap.css":
		file, contentType = "bootstrap.css", "text/css; charset=utf-8"
		extra["Cache-Control"] = "no-cache"
	case "/_p2page/favicon.svg":
		file, contentType = "favicon.svg", "image/svg+xml"
		extra["Cache-Control"] = "public, max-age=3600"
	default:
		return false
	}
	data, err := web.FS.ReadFile("assets/bootstrap/" + file)
	if err != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	for k, v := range extra {
		w.Header().Set(k, v)
	}
	_, _ = w.Write(data)
	return true
}

func (s *Server) lookupApp(w http.ResponseWriter, r *http.Request, appname, username string) (*store.App, *store.User, bool) {
	app, owner, err := s.store.GetAppByHost(r.Context(), appname, username)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (owner == nil || owner.Disabled)) {
		s.serveSimpleError(w, http.StatusNotFound, "应用不存在", "该应用尚未创建，或已被删除。")
		return nil, nil, false
	}
	if err != nil {
		s.log.Error("lookup app by host failed", "error", err)
		s.serveSimpleError(w, http.StatusInternalServerError, "服务器内部错误", "请稍后再试。")
		return nil, nil, false
	}
	return app, owner, true
}

const legacyWorkerCleanupJS = `/* P2Page legacy service worker cleanup */
self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    try {
      const keys = await caches.keys();
      await Promise.all(keys.map((key) => caches.delete(key)));
    } catch (_) {}
    try { await self.registration.unregister(); } catch (_) {}
    try {
      const clients = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      for (const client of clients) {
        try { client.navigate(client.url); } catch (_) {}
      }
    } catch (_) {}
  })());
});
`

const legacyCleanupHTML = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>P2Page 正在更新</title><style>body{font-family:system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;background:#f8fafd;color:#1b1f27}main{text-align:center;padding:24px}</style></head><body><main><h2>P2Page 正在清理旧版本缓存…</h2><p>即将自动跳转到新版页面。</p></main><script>
(async () => {
  try {
    if (navigator.serviceWorker) {
      const regs = await navigator.serviceWorker.getRegistrations();
      await Promise.all(regs.filter((reg) => {
        const script = (reg.active || reg.waiting || reg.installing || {}).scriptURL || '';
        return !script.includes('/_p2page/sw.js');
      }).map((reg) => reg.unregister().catch(() => {})));
    }
  } catch (_) {}
  try { const keys = await caches.keys(); await Promise.all(keys.map((key) => caches.delete(key))); } catch (_) {}
  location.replace('/');
})();
</script></body></html>`

const disabledUpstreamSWJS = `throw new Error('Upstream application service workers are disabled inside P2Page');`

// serveLegacyAppPath helps browsers that still have an old P2Page bootstrap or
// service worker cached from a previous server version gracefully migrate to
// the new implementation. Old workers are replaced by a self-unregistering
// worker, and old shell URLs redirect back to the new bootstrap.
func (s *Server) serveLegacyAppPath(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	path := r.URL.Path
	if strings.HasSuffix(path, "/worker.js") {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Service-Worker-Allowed", "/")
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Clear-Site-Data", `"cache"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, legacyWorkerCleanupJS)
		return
	}
	if strings.HasSuffix(path, ".js") {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, `/* P2Page legacy asset retired */`)
		return
	}
	s.setHTMLSecurityHeaders(w, "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Clear-Site-Data", `"cache"`)
	_, _ = io.WriteString(w, legacyCleanupHTML)
}

func (s *Server) serveAppHost(w http.ResponseWriter, r *http.Request, appname, username string) {
	if strings.HasPrefix(r.URL.Path, "/__p2page/") || strings.HasPrefix(r.URL.Path, "/_p2/") {
		s.serveLegacyAppPath(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/_p2page/") {
		if s.serveAppEmbeds(w, r) {
			return
		}
		app, owner, ok := s.lookupApp(w, r, appname, username)
		if !ok {
			return
		}
		switch r.URL.Path {
		case "/_p2page/api/session":
			if r.Method != http.MethodPost {
				apiError(w, http.StatusMethodNotAllowed, "请求方法不允许")
				return
			}
			s.handleAppCreateSession(w, r, app, owner)
		case "/_p2page/ws":
			if r.Method != http.MethodGet {
				apiError(w, http.StatusMethodNotAllowed, "请求方法不允许")
				return
			}
			s.handleAppWS(w, r, app, owner)
		default:
			apiError(w, http.StatusNotFound, "资源不存在")
		}
		return
	}

	app, _, ok := s.lookupApp(w, r, appname, username)
	if !ok {
		return
	}
	// Service Worker script fetches bypass the page's Service Worker. Upstream
	// apps (e.g. Jellyfin) that try to register their own SW under this origin
	// must not take control from P2Page, and must not receive HTML.
	if r.Header.Get("Sec-Fetch-Dest") == "serviceworker" {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, disabledUpstreamSWJS)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.serveSimpleError(w, http.StatusMethodNotAllowed, "不支持的请求方式", "请通过浏览器打开应用页面进行访问。")
		return
	}
	if !app.IsPublic {
		_, _, err := s.sessionFromRequest(r)
		if err != nil {
			if errors.Is(err, errNotAuthenticated) {
				next := s.publicOrigin(r) + r.URL.RequestURI()
				http.Redirect(w, r, s.cfg.LoginURL(next), http.StatusFound)
				return
			}
			s.log.Error("private app auth check failed", "error", err)
			s.serveSimpleError(w, http.StatusInternalServerError, "服务器内部错误", "请稍后再试。")
			return
		}
	}
	// Only top-level document navigations should receive the bootstrap HTML.
	// Other subresource requests bypassing the Service Worker get a 404 so
	// scripts/styles never accidentally receive HTML with status 200.
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "iframe" && dest != "frame" && dest != "empty" {
		http.NotFound(w, r)
		return
	}
	s.serveBootstrapHTML(w, r)
}
