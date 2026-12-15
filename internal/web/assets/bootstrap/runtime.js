/* P2Page runtime injected into proxied upstream documents.
 * Emulates document.cookie, tunnels same-origin WebSockets through the
 * parent bootstrap page's WebRTC data channel, and keeps the top-level URL in
 * sync with SPA navigations. All HTTP(S) traffic is intercepted by sw.js.
 */
(function () {
  'use strict';
  if (window.__P2PAGE_RUNTIME__) return;
  window.__P2PAGE_RUNTIME__ = true;

  const INIT = window.__P2PAGE_INIT__ || {};
  const COOKIE_NAME_RE = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
  // Capture the real embedding window before exposing top-level window
  // semantics to the proxied app below.
  const realParent = window.parent;
  const realTop = window.top;
  const isDirectTopChild = () => realParent !== window && realParent === realTop;

  // The app document normally runs inside the bootstrap page's full-screen
  // iframe. Many apps assume a top-level browsing context (for example
  // `window.parent.qBittorrent.ClientData`, `parent.getCoordinates()` or
  // frame-busting checks). Present that view to the app while keeping the
  // runtime's own references to the real parent/top.
  if (isDirectTopChild()) {
    try {
      Object.defineProperty(window, 'parent', {
        configurable: true,
        enumerable: true,
        get() { return window; },
        set(_v) {}
      });
    } catch (_) {
      try { window.parent = window; } catch (_) {}
    }
    try {
      Object.defineProperty(window, 'frameElement', {
        configurable: true,
        enumerable: true,
        value: null
      });
    } catch (_) {}
  }

  // -------------------------------------------------------------------------
  // Cookie emulation
  // -------------------------------------------------------------------------
  function nowSec() { return Math.floor(Date.now() / 1000); }

  function defaultCookiePath(pathname) {
    if (!pathname || pathname[0] !== '/') return '/';
    const idx = pathname.lastIndexOf('/');
    if (idx <= 0) return '/';
    return pathname.slice(0, idx);
  }

  function pathMatches(reqPath, cookiePath) {
    if (!cookiePath) return true;
    if (reqPath === cookiePath) return true;
    if (!reqPath.startsWith(cookiePath)) return false;
    if (cookiePath.endsWith('/')) return true;
    return reqPath[cookiePath.length] === '/';
  }

  let cookies = (Array.isArray(INIT.cookies) ? INIT.cookies : []).map((c) => ({
    name: String(c.name || ''),
    value: String(c.value == null ? '' : c.value),
    path: typeof c.path === 'string' && c.path.startsWith('/') ? c.path : '/',
    expires: Number(c.expires) || 0,
    secure: !!c.secure,
    httpOnly: false
  })).filter((c) => COOKIE_NAME_RE.test(c.name));

  function upsertLocalCookie(c) {
    const now = nowSec();
    const expired = c.expires > 0 && c.expires <= now;
    const idx = cookies.findIndex((x) => x.name === c.name && x.path === c.path);
    if (expired) {
      if (idx >= 0) cookies.splice(idx, 1);
      return;
    }
    if (idx >= 0) cookies[idx] = c;
    else cookies.push(c);
  }

  function getDocumentCookie() {
    const now = nowSec();
    const path = location.pathname || '/';
    const https = location.protocol === 'https:';
    return cookies
      .filter((c) => !c.httpOnly && (c.expires === 0 || c.expires > now) &&
        (!c.secure || https) && pathMatches(path, c.path || '/'))
      .sort((a, b) => (b.path || '/').length - (a.path || '/').length)
      .map((c) => `${c.name}=${c.value}`)
      .join('; ');
  }

  function parseDocumentCookie(input) {
    const parts = String(input).split(';');
    const nv = parts.shift();
    if (!nv) return null;
    const eq = nv.indexOf('=');
    if (eq <= 0) return null;
    const name = nv.slice(0, eq).trim();
    let value = nv.slice(eq + 1).trim();
    if (!COOKIE_NAME_RE.test(name)) return null;
    if (/[\x00-\x1F\x7F]/.test(value)) return null;
    let path = defaultCookiePath(location.pathname || '/');
    let expires = 0;
    let secure = false;
    let maxAge = null;
    let expiresSec = null;
    for (const raw of parts) {
      const p = raw.trim();
      if (!p) continue;
      const i = p.indexOf('=');
      const k = (i < 0 ? p : p.slice(0, i)).trim().toLowerCase();
      const v = (i < 0 ? '' : p.slice(i + 1)).trim();
      if (k === 'path') {
        if (v.startsWith('/')) path = v;
      } else if (k === 'max-age') {
        if (/^-?\d+$/.test(v)) maxAge = parseInt(v, 10);
      } else if (k === 'expires') {
        const t = Date.parse(v);
        if (!Number.isNaN(t)) expiresSec = Math.floor(t / 1000);
      } else if (k === 'secure') {
        secure = true;
      }
    }
    const now = nowSec();
    if (maxAge !== null) {
      expires = maxAge <= 0 ? now - 1 : now + maxAge;
    } else if (expiresSec !== null) {
      expires = expiresSec;
    }
    return { name, value, path, expires, secure, httpOnly: false };
  }

  function setDocumentCookie(input) {
    const c = parseDocumentCookie(input);
    if (!c) return;
    upsertLocalCookie(c);
    try {
      const ctrl = navigator.serviceWorker && navigator.serviceWorker.controller;
      if (ctrl) ctrl.postMessage({ type: 'p2page-cookie-set', cookie: c });
    } catch (_) {}
  }

  try {
    Object.defineProperty(Document.prototype, 'cookie', {
      configurable: true,
      enumerable: true,
      get() { return getDocumentCookie(); },
      set(v) { setDocumentCookie(v); }
    });
  } catch (_) {}

  // Cookies set by the upstream via fetch/XHR responses are pushed from SW.
  try {
    if (navigator.serviceWorker) {
      navigator.serviceWorker.addEventListener('message', (event) => {
        const msg = event.data || {};
        if (msg.type === 'p2page-cookie-sync' && Array.isArray(msg.cookies)) {
          cookies = msg.cookies.map((c) => ({
            name: String(c.name || ''),
            value: String(c.value == null ? '' : c.value),
            path: typeof c.path === 'string' && c.path.startsWith('/') ? c.path : '/',
            expires: Number(c.expires) || 0,
            secure: !!c.secure,
            httpOnly: false
          })).filter((c) => COOKIE_NAME_RE.test(c.name));
        }
        if (event.ports && event.ports[0]) {
          try { event.ports[0].postMessage({ ok: true }); } catch (_) {}
        }
      });
    }
  } catch (_) {}

  // -------------------------------------------------------------------------
  // URL marker cleanup + top-level address bar sync
  // -------------------------------------------------------------------------
  const origPushState = history.pushState.bind(history);
  const origReplaceState = history.replaceState.bind(history);

  function notifyParent() {
    if (!isDirectTopChild()) return;
    try {
      realTop.postMessage({
        source: 'p2page-runtime',
        type: 'url',
        url: location.pathname + location.search + location.hash
      }, location.origin);
    } catch (_) {}
  }

  history.pushState = function (...args) {
    const ret = origPushState(...args);
    notifyParent();
    return ret;
  };
  history.replaceState = function (...args) {
    const ret = origReplaceState(...args);
    notifyParent();
    return ret;
  };
  window.addEventListener('popstate', notifyParent);
  window.addEventListener('hashchange', notifyParent);

  try {
    const u = new URL(location.href);
    if (u.searchParams.has('__p2page_bridge')) {
      u.searchParams.delete('__p2page_bridge');
      origReplaceState(null, '', u.pathname + u.search + u.hash);
    }
  } catch (_) {}
  notifyParent();

  // -------------------------------------------------------------------------
  // Native <a download> navigations bypass Service Workers in Chromium.
  // Rewrite same-origin download links through a marked iframe navigation so
  // sw.js can fetch the file over WebRTC and attach Content-Disposition.
  // -------------------------------------------------------------------------
  function startTunneledDownload(anchor) {
    try {
      if (!anchor || !anchor.hasAttribute || !anchor.hasAttribute('download')) return false;
      const rawHref = anchor.getAttribute('href') || '';
      if (!rawHref) return false;
      const resolved = new URL(rawHref, location.href);
      if (resolved.origin !== location.origin || (resolved.protocol !== 'http:' && resolved.protocol !== 'https:')) return false;
      let filename = (anchor.getAttribute('download') || '').trim();
      if (!filename) {
        try {
          const base = resolved.pathname.split('/').filter(Boolean).pop() || 'download';
          filename = decodeURIComponent(base);
        } catch (_) {
          filename = 'download';
        }
      }
      const marker = '__p2page_download=' + encodeURIComponent(filename || '1');
      const search = resolved.search ? resolved.search + '&' + marker : '?' + marker;
      location.assign(resolved.pathname + search + resolved.hash);
      return true;
    } catch (_) {
      return false;
    }
  }

  document.addEventListener('click', (event) => {
    if (event.defaultPrevented) return;
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const target = event.target;
    const anchor = target && target.closest ? target.closest('a[download]') : null;
    if (!anchor) return;
    if (startTunneledDownload(anchor)) event.preventDefault();
  }, false);

  try {
    const nativeAnchorClick = HTMLAnchorElement.prototype.click;
    HTMLAnchorElement.prototype.click = function (...args) {
      if (this.hasAttribute && this.hasAttribute('download') && startTunneledDownload(this)) return;
      return nativeAnchorClick.apply(this, args);
    };
  } catch (_) {}

  // -------------------------------------------------------------------------
  // WebSocket polyfill tunneled over the P2P data channel
  // -------------------------------------------------------------------------
  const NativeWebSocket = window.WebSocket;

  function getBridge() {
    try {
      if (realTop && realTop !== window) return realTop.__p2pageBridge || null;
      return window.__p2pageBridge || null;
    } catch (_) {
      return null;
    }
  }

  function makeCloseEvent(code, reason, wasClean) {
    try {
      return new CloseEvent('close', { code: code || 1006, reason: reason || '', wasClean: !!wasClean });
    } catch (_) {
      const ev = new Event('close');
      try {
        Object.defineProperties(ev, {
          code: { value: code || 1006 },
          reason: { value: reason || '' },
          wasClean: { value: !!wasClean }
        });
      } catch (_) {}
      return ev;
    }
  }

  function makeMessageEvent(data) {
    try {
      return new MessageEvent('message', { data, origin: location.origin });
    } catch (_) {
      const ev = new Event('message');
      try { Object.defineProperty(ev, 'data', { value: data }); } catch (_) {}
      return ev;
    }
  }

  class P2PWebSocket extends EventTarget {
    constructor(url, protocols) {
      super();
      this.onopen = null;
      this.onmessage = null;
      this.onerror = null;
      this.onclose = null;
      this.readyState = 0;
      this.protocol = '';
      this.extensions = '';
      this.bufferedAmount = 0;
      this.binaryType = 'blob';
      this._native = null;
      this._bridgeHandle = null;
      this._closeTimer = null;

      let parsed;
      try {
        parsed = new URL(String(url), location.href);
      } catch (_) {
        throw new DOMException('Invalid WebSocket URL', 'SyntaxError');
      }
      if (parsed.protocol === 'http:') parsed.protocol = 'ws:';
      else if (parsed.protocol === 'https:') parsed.protocol = 'wss:';
      if (parsed.protocol !== 'ws:' && parsed.protocol !== 'wss:') {
        throw new DOMException('Unsupported WebSocket protocol', 'SyntaxError');
      }
      this.url = parsed.href;

      let protos = [];
      if (protocols !== undefined) {
        if (typeof protocols === 'string') {
          protos = [protocols];
        } else if (protocols && typeof protocols[Symbol.iterator] === 'function') {
          protos = Array.from(protocols, (p) => String(p));
        } else {
          protos = [String(protocols)];
        }
        const seen = new Set();
        for (const p of protos) {
          if (!p || seen.has(p)) throw new DOMException('Invalid or duplicate subprotocol', 'SyntaxError');
          seen.add(p);
        }
      }

      const sameOrigin = parsed.host === location.host;
      if (!sameOrigin) {
        this._attachNative(new NativeWebSocket(parsed.href, protocols));
        return;
      }

      const bridge = getBridge();
      if (!bridge || !bridge.available) {
        queueMicrotask(() => this._failWithError('P2P 通道尚未就绪'));
        return;
      }

      const self = this;
      try {
        this._bridgeHandle = bridge.openWebSocket({ path: parsed.pathname + parsed.search, protocols: protos }, {
          onopen: (proto) => {
            if (self.readyState !== 0) return;
            self.protocol = proto || '';
            self.readyState = 1;
            self._emit('open', new Event('open'));
          },
          onText: (text) => {
            if (self.readyState !== 1) return;
            self._emit('message', makeMessageEvent(text));
          },
          onBinary: (u8) => {
            if (self.readyState !== 1) return;
            let data;
            if (self.binaryType === 'arraybuffer') {
              // Copy into an ArrayBuffer created in this document's realm so
              // `data instanceof ArrayBuffer` is true for app scripts.
              const copy = new Uint8Array(u8.byteLength);
              copy.set(u8);
              data = copy.buffer;
            } else {
              data = new Blob([u8]);
            }
            self._emit('message', makeMessageEvent(data));
          },
          onError: () => {
            if (self.readyState !== 3) self._emit('error', new Event('error'));
          },
          onClose: (code, reason, wasClean) => {
            self._finalizeClose(code, reason, wasClean);
          }
        });
      } catch (err) {
        queueMicrotask(() => this._failWithError('无法打开 WebSocket 通道'));
      }
    }

    _attachNative(native) {
      this._native = native;
      this.readyState = native.readyState;
      native.onopen = (e) => {
        this.readyState = native.readyState;
        this.protocol = native.protocol;
        this.extensions = native.extensions;
        this._emit('open', e);
      };
      native.onmessage = (e) => {
        this.bufferedAmount = native.bufferedAmount;
        this._emit('message', e);
      };
      native.onerror = (e) => {
        this._emit('error', e);
      };
      native.onclose = (e) => {
        this.readyState = 3;
        this._emit('close', e);
      };
    }

    _emit(type, ev) {
      try { this.dispatchEvent(ev); } catch (_) {}
      const handler = this['on' + type];
      if (typeof handler === 'function') {
        try { handler.call(this, ev); } catch (err) { setTimeout(() => { throw err; }, 0); }
      }
    }

    _failWithError(message) {
      if (this.readyState === 3) return;
      this._emit('error', new Event('error'));
      this._finalizeClose(1006, message || '', false);
    }

    _finalizeClose(code, reason, wasClean) {
      if (this.readyState === 3) return;
      this.readyState = 3;
      if (this._closeTimer) {
        clearTimeout(this._closeTimer);
        this._closeTimer = null;
      }
      this._bridgeHandle = null;
      this._emit('close', makeCloseEvent(code, reason, wasClean));
    }

    send(data) {
      if (this._native) {
        this._native.send(data);
        this.bufferedAmount = this._native.bufferedAmount;
        return;
      }
      if (this.readyState === 0) {
        throw new DOMException("Failed to execute 'send' on 'WebSocket': Still in CONNECTING state.", 'InvalidStateError');
      }
      if (this.readyState !== 1 || !this._bridgeHandle) return;
      const handle = this._bridgeHandle;
      const self = this;
      if (typeof data === 'string') {
        const size = new TextEncoder().encode(data).byteLength;
        this._trackBuffered(size);
        handle.sendText(data);
      } else if (data instanceof Blob) {
        const size = data.size;
        this._trackBuffered(size);
        data.arrayBuffer().then((buf) => {
          if (self.readyState === 1 && self._bridgeHandle) handle.sendBinary(new Uint8Array(buf));
        }).catch(() => {});
      } else if (data instanceof ArrayBuffer) {
        const bytes = new Uint8Array(data);
        this._trackBuffered(bytes.byteLength);
        handle.sendBinary(bytes);
      } else if (ArrayBuffer.isView(data)) {
        const bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
        this._trackBuffered(bytes.byteLength);
        handle.sendBinary(bytes);
      } else {
        const text = String(data);
        const size = new TextEncoder().encode(text).byteLength;
        this._trackBuffered(size);
        handle.sendText(text);
      }
    }

    _trackBuffered(size) {
      this.bufferedAmount += size;
      setTimeout(() => {
        this.bufferedAmount = Math.max(0, this.bufferedAmount - size);
      }, 0);
    }

    close(code, reason) {
      if (this._native) {
        this._native.close(code, reason);
        this.readyState = this._native.readyState;
        return;
      }
      if (code !== undefined) {
        if (!Number.isInteger(code) || (code !== 1000 && (code < 3000 || code > 4999))) {
          throw new DOMException('The close code must be either 1000 or in the range 3000-4999.', 'InvalidAccessError');
        }
      }
      if (reason !== undefined) {
        if (new TextEncoder().encode(String(reason)).byteLength > 123) {
          throw new DOMException('The close reason must not be greater than 123 UTF-8 bytes.', 'SyntaxError');
        }
      }
      if (this.readyState === 2 || this.readyState === 3) return;
      const wasConnecting = this.readyState === 0;
      this.readyState = 2;
      const closeCode = code === undefined ? 1000 : code;
      const closeReason = reason === undefined ? '' : String(reason);
      if (this._bridgeHandle) {
        try { this._bridgeHandle.close(closeCode, closeReason); } catch (_) {}
      }
      if (wasConnecting) {
        // The bridge will echo a close frame when the upstream dial finishes
        // or fail immediately; don't hang forever if the peer vanished.
        const self = this;
        this._closeTimer = setTimeout(() => {
          if (self.readyState !== 3) self._finalizeClose(1006, '', false);
        }, 8000);
      } else {
        const self = this;
        this._closeTimer = setTimeout(() => {
          if (self.readyState !== 3) self._finalizeClose(1006, '', false);
        }, 5000);
      }
    }
  }

  P2PWebSocket.CONNECTING = 0;
  P2PWebSocket.OPEN = 1;
  P2PWebSocket.CLOSING = 2;
  P2PWebSocket.CLOSED = 3;
  P2PWebSocket.prototype.CONNECTING = 0;
  P2PWebSocket.prototype.OPEN = 1;
  P2PWebSocket.prototype.CLOSING = 2;
  P2PWebSocket.prototype.CLOSED = 3;

  try {
    window.WebSocket = P2PWebSocket;
  } catch (_) {}
})();
