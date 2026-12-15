/* P2Page browser-side tunnel service worker.
 * All HTTP(S) requests from the proxied iframe are intercepted here and
 * multiplexed over the page's WebRTC data channel. No app data touches the
 * public P2Page server.
 */
'use strict';

const ASSET_VERSION = '2';
const DB_NAME = 'p2page-sw-v1';
const STORE_NAME = 'kv';

const FT = {
  OPEN: 1, REQ_DATA: 2, REQ_END: 3, REQ_ABORT: 4,
  RESP_HEAD: 5, RESP_DATA: 6, RESP_END: 7, RESP_ABORT: 8,
  REQ_WINDOW: 9, RESP_WINDOW: 10, PING: 11, PONG: 12, CANCEL: 13,
  WS_OPEN: 20, WS_OPENED: 21, WS_TEXT: 22, WS_BIN: 23, WS_CLOSE: 24, WS_ERROR: 25
};

const STREAM_WINDOW = 2 * 1024 * 1024;
const BUFFER_WINDOW = 4 * 1024 * 1024;
const HTML_LIMIT = 32 * 1024 * 1024;
const TEXT_LIMIT = 16 * 1024 * 1024;

const COOKIE_NAME_RE = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

const SKIP_REQ_HEADERS = new Set([
  'host', 'connection', 'keep-alive', 'proxy-connection', 'proxy-authorization',
  'te', 'trailer', 'transfer-encoding', 'upgrade', 'content-length', 'cookie',
  'accept-encoding'
]);

const SKIP_RESP_HEADERS = new Set([
  'set-cookie', 'content-security-policy', 'content-security-policy-report-only',
  'x-frame-options', 'strict-transport-security', 'alt-svc', 'connection',
  'keep-alive', 'proxy-authenticate', 'proxy-authorization', 'te', 'trailer',
  'transfer-encoding', 'upgrade', 'cross-origin-opener-policy',
  'cross-origin-embedder-policy', 'cross-origin-resource-policy',
  'clear-site-data', 'permissions-policy', 'report-to', 'nel'
]);

// ---------------------------------------------------------------------------
// IndexedDB state
// ---------------------------------------------------------------------------

let dbPromise = null;
function openDB() {
  if (!dbPromise) {
    dbPromise = new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains(STORE_NAME)) db.createObjectStore(STORE_NAME);
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }
  return dbPromise;
}

async function idbGet(key) {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readonly');
    const req = tx.objectStore(STORE_NAME).get(key);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function idbPut(key, value) {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readwrite');
    tx.objectStore(STORE_NAME).put(value, key);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error);
  });
}

let state = null;
let statePromise = null;
let coreWriteChain = Promise.resolve();
let cookieWriteChain = Promise.resolve();

async function getState() {
  if (state) return state;
  if (!statePromise) {
    statePromise = (async () => {
      const core = (await idbGet('state')) || {};
      const cookies = (await idbGet('cookies')) || [];
      state = {
        bridges: core.bridges || {},
        iframeMap: core.iframeMap || {},
        defaultBridgeId: core.defaultBridgeId || '',
        bridgeConfig: core.bridgeConfig || null,
        cookies: Array.isArray(cookies) ? cookies : []
      };
      return state;
    })().catch((err) => {
      statePromise = null;
      throw err;
    });
  }
  return statePromise;
}

function persistCore() {
  const st = state;
  const snapshot = {
    bridges: st.bridges,
    iframeMap: st.iframeMap,
    defaultBridgeId: st.defaultBridgeId,
    bridgeConfig: st.bridgeConfig
  };
  coreWriteChain = coreWriteChain.catch(() => {}).then(() => idbPut('state', snapshot));
  return coreWriteChain;
}

function persistCookies() {
  const snapshot = state.cookies.slice();
  cookieWriteChain = cookieWriteChain.catch(() => {}).then(() => idbPut('cookies', snapshot));
  return cookieWriteChain;
}

// ---------------------------------------------------------------------------
// Cookie jar (cookies are emulated in the SW so Set-Cookie works through the
// synthetic responses returned by fetch interception)
// ---------------------------------------------------------------------------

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

function parseSetCookie(header, requestPath, now) {
  if (typeof header !== 'string') return null;
  const parts = header.split(';');
  const nv = parts.shift();
  if (!nv) return null;
  const eq = nv.indexOf('=');
  if (eq <= 0) return null;
  const name = nv.slice(0, eq).trim();
  let value = nv.slice(eq + 1).trim();
  if (!COOKIE_NAME_RE.test(name)) return null;
  if (value.length >= 2 && value[0] === '"' && value[value.length - 1] === '"') {
    value = value.slice(1, -1);
  }
  let path = defaultCookiePath(requestPath);
  let expires = 0;
  let httpOnly = false;
  let secure = false;
  let sameSite = 'Lax';
  let maxAge = null;
  let hasExpires = false;
  let expiresSec = 0;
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
      if (!Number.isNaN(t)) { hasExpires = true; expiresSec = Math.floor(t / 1000); }
    } else if (k === 'httponly') {
      httpOnly = true;
    } else if (k === 'secure') {
      secure = true;
    } else if (k === 'samesite') {
      const s = v.toLowerCase();
      sameSite = s === 'strict' ? 'Strict' : (s === 'none' ? 'None' : 'Lax');
    }
  }
  if (maxAge !== null) {
    expires = maxAge <= 0 ? now - 1 : now + maxAge;
  } else if (hasExpires) {
    expires = expiresSec;
  }
  return { name, value, path, expires, httpOnly, secure, sameSite };
}

function normalizeRuntimeCookie(c) {
  if (!c || typeof c !== 'object') return null;
  const name = String(c.name || '').trim();
  if (!COOKIE_NAME_RE.test(name)) return null;
  let value = String(c.value == null ? '' : c.value);
  if (/[\r\n;]/.test(value)) return null;
  let path = typeof c.path === 'string' && c.path.startsWith('/') ? c.path : '/';
  let expires = Number(c.expires);
  if (!Number.isFinite(expires) || expires < 0) expires = 0;
  expires = Math.floor(expires);
  return {
    name, value, path, expires,
    httpOnly: false,
    secure: !!c.secure,
    sameSite: 'Lax'
  };
}

function upsertCookie(jar, cookie, now) {
  const expired = cookie.expires > 0 && cookie.expires <= now;
  const idx = jar.findIndex((c) => c.name === cookie.name && c.path === cookie.path);
  if (expired) {
    if (idx >= 0) jar.splice(idx, 1);
    return;
  }
  if (idx >= 0) jar[idx] = cookie;
  else jar.push(cookie);
  if (jar.length > 500) jar.splice(0, jar.length - 500);
}

function cookieHeaderFor(st, pathname, isHTTPS, now) {
  const list = st.cookies.filter((c) =>
    (c.expires === 0 || c.expires > now) &&
    (!c.secure || isHTTPS) &&
    pathMatches(pathname, c.path || '/')
  );
  list.sort((a, b) => (b.path || '/').length - (a.path || '/').length);
  return list.map((c) => `${c.name}=${c.value}`).join('; ');
}

function visibleCookies(jar, now) {
  return jar
    .filter((c) => !c.httpOnly && (c.expires === 0 || c.expires > now))
    .map((c) => ({ name: c.name, value: c.value, path: c.path || '/', expires: c.expires || 0, secure: !!c.secure }));
}

// ---------------------------------------------------------------------------
// SW lifecycle & page messages
// ---------------------------------------------------------------------------

self.addEventListener('install', (event) => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener('message', (event) => {
  event.waitUntil(handlePageMessage(event).catch((err) => {
    console.error('[p2page-sw] message handler error', err);
    try {
      if (event.ports && event.ports[0]) event.ports[0].postMessage({ ok: false, error: String(err) });
    } catch (_) {}
  }));
});

async function handlePageMessage(event) {
  const msg = event.data || {};
  const st = await getState();
  switch (msg.type) {
    case 'p2page-bridge-ready': {
      const clientId = event.source && event.source.id;
      if (!clientId || !msg.bridgeId) {
        if (event.ports && event.ports[0]) event.ports[0].postMessage({ ok: false, error: 'missing bridge client id' });
        return;
      }
      st.bridges[msg.bridgeId] = { clientId, lastSeen: Date.now() };
      st.defaultBridgeId = msg.bridgeId;
      if (msg.config && typeof msg.config === 'object') {
        st.bridgeConfig = {
          upstreamOrigin: String(msg.config.upstreamOrigin || ''),
          upstreamWsOrigin: String(msg.config.upstreamWsOrigin || ''),
          appName: String(msg.config.appName || '')
        };
      }
      await persistCore();
      if (event.ports && event.ports[0]) event.ports[0].postMessage({ ok: true });
      return;
    }
    case 'p2page-bridge-bye': {
      const id = msg.bridgeId;
      if (id && st.bridges[id]) {
        delete st.bridges[id];
        for (const [k, v] of Object.entries(st.iframeMap)) {
          if (v === id) delete st.iframeMap[k];
        }
        if (st.defaultBridgeId === id) {
          const keys = Object.keys(st.bridges);
          st.defaultBridgeId = keys.length ? keys[keys.length - 1] : '';
        }
        await persistCore();
      }
      return;
    }
    case 'p2page-cookie-set': {
      const c = normalizeRuntimeCookie(msg.cookie);
      if (c) {
        upsertCookie(st.cookies, c, nowSec());
        await persistCookies();
      }
      return;
    }
    case 'p2page-cookie-header': {
      const path = typeof msg.path === 'string' && msg.path.startsWith('/') ? msg.path : '/';
      const cookie = cookieHeaderFor(st, path, self.location.protocol === 'https:', nowSec());
      if (event.ports && event.ports[0]) event.ports[0].postMessage({ cookie });
      return;
    }
    case 'p2page-claim': {
      // Hard reloads (Ctrl+Shift+R) load the page without an active SW
      // controller even though this worker is already active; claim it so
      // the bootstrap page can proceed without requiring another reload.
      try { await self.clients.claim(); } catch (_) {}
      if (event.ports && event.ports[0]) {
        try { event.ports[0].postMessage({ ok: true }); } catch (_) {}
      }
      return;
    }
    default:
      return;
  }
}

async function syncCookiesToClient(clientId) {
  if (!clientId) return;
  let client = null;
  try { client = await clients.get(clientId); } catch (_) {}
  if (!client) return;
  const st = await getState();
  const cookies = visibleCookies(st.cookies, nowSec());
  await new Promise((resolve) => {
    let done = false;
    const finish = () => { if (!done) { done = true; resolve(); } };
    const ch = new MessageChannel();
    ch.port1.onmessage = finish;
    try {
      client.postMessage({ type: 'p2page-cookie-sync', cookies }, [ch.port2]);
    } catch (_) {
      finish();
      return;
    }
    setTimeout(finish, 200);
  });
}

// ---------------------------------------------------------------------------
// Fetch interception
// ---------------------------------------------------------------------------

self.addEventListener('fetch', (event) => {
  const req = event.request;
  let url;
  try { url = new URL(req.url); } catch (_) { return; }
  if (url.origin !== self.location.origin) return;
  // Private control-plane / bootstrap static resources always come from the
  // public server directly.
  if (url.pathname.startsWith('/_p2page/')) return;
  // Top-level navigations load the bootstrap page from the public server.
  // Iframe navigations are proxied to the upstream app.
  if (req.mode === 'navigate' && (req.destination === 'document' || req.destination === '')) return;
  event.respondWith(handleProxyFetch(event).catch((err) => {
    console.error('[p2page-sw] fetch handler failed', err);
    if (req.signal && req.signal.aborted) return new Response(null, { status: 499 });
    return makeErrorResponse(req, 502, (err && err.message) || 'P2P 代理发生内部错误');
  }));
});

function stripInternalParams(pathname, search) {
  if (!search || search.length <= 1) return pathname;
  const raw = search.slice(1);
  const parts = raw.split('&');
  const kept = parts.filter((p) => !p.startsWith('__p2page_bridge=') && !p.startsWith('__p2page_download='));
  return pathname + (kept.length ? '?' + kept.join('&') : '');
}

function trimIframeMap(map) {
  const keys = Object.keys(map);
  if (keys.length > 600) {
    for (let i = 0; i < 200; i++) delete map[keys[i]];
  }
}

async function findLiveClientForBridge(st, bridgeId) {
  if (!bridgeId) return { client: null, bridgeId: '' };
  const entry = st.bridges[bridgeId];
  if (entry) {
    try {
      const client = await clients.get(entry.clientId);
      if (client) return { client, bridgeId };
    } catch (_) {}
  }
  for (const [bid, e] of Object.entries(st.bridges)) {
    if (bid === bridgeId) continue;
    try {
      const client = await clients.get(e.clientId);
      if (client) return { client, bridgeId: bid };
    } catch (_) {}
  }
  return { client: null, bridgeId: '' };
}

function isRewritableType(ct) {
  if (!ct) return false;
  if (ct.includes('text/event-stream')) return false;
  return ct.includes('javascript') || ct.includes('ecmascript') ||
    ct.includes('text/css') || ct.includes('json') || ct.includes('xml') ||
    ct.includes('image/svg+xml');
}

function replaceOriginsInText(text, cfg) {
  if (!cfg) return text;
  if (cfg.upstreamOrigin) {
    text = text.split(cfg.upstreamOrigin).join(self.location.origin);
  }
  if (cfg.upstreamWsOrigin) {
    const publicWs = self.location.origin.replace(/^http/i, 'ws');
    text = text.split(cfg.upstreamWsOrigin).join(publicWs);
  }
  return text;
}

function rewriteResponseOrigins(value, cfg) {
  if (!cfg) return value;
  let out = value;
  if (cfg.upstreamOrigin && cfg.upstreamOrigin !== self.location.origin) {
    out = out.split(cfg.upstreamOrigin).join(self.location.origin);
  }
  if (cfg.upstreamWsOrigin) {
    const publicWs = self.location.origin.replace(/^http/i, 'ws');
    out = out.split(cfg.upstreamWsOrigin).join(publicWs);
  }
  return out;
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function makeErrorResponse(req, status, message) {
  const nav = req.mode === 'navigate';
  const headers = new Headers({
    'cache-control': 'no-store',
    'content-type': nav ? 'text/html; charset=utf-8' : 'text/plain; charset=utf-8'
  });
  if (!nav) return new Response(message + '\n', { status, headers });
  const detail = escapeHtml(message);
  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>P2Page 连接中断</title><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f8fafd;color:#1a1b1f;font-family:system-ui,-apple-system,"Segoe UI","Noto Sans SC",sans-serif}
.box{max-width:440px;margin:24px;padding:34px;background:#fff;border-radius:24px;box-shadow:0 8px 32px rgba(11,87,208,.12);text-align:center}
.mark{width:56px;height:56px;border-radius:18px;background:#0b57d0;color:#fff;display:grid;place-items:center;margin:0 auto 18px;font-weight:800;font-size:20px}
h1{font-size:21px;margin:0 0 10px}p{color:#5b5f68;line-height:1.65;margin:0 0 20px}
button{border:0;border-radius:999px;background:#0b57d0;color:#fff;padding:11px 26px;font-size:14px;font-weight:600;cursor:pointer}
button:hover{background:#0842a0}</style></head><body><div class="box"><div class="mark">P2</div><h1>无法加载内网应用</h1><p>${detail}</p><button onclick="location.reload()">重新加载</button></div></body></html>`;
  return new Response(html, { status, headers });
}

async function handleProxyFetch(event) {
  const req = event.request;
  const url = new URL(req.url);
  const st = await getState();
  const hasMarker = url.searchParams.has('__p2page_bridge');
  const marker = hasMarker ? (url.searchParams.get('__p2page_bridge') || '') : '';
  const downloadMarker = url.searchParams.has('__p2page_download') ? (url.searchParams.get('__p2page_download') || '') : null;

  // Resolve which top-level bridge/client this request belongs to.
  let bridgeId = '';
  if (marker && st.bridges[marker]) {
    bridgeId = marker;
  }
  if (!bridgeId && event.clientId) {
    if (st.iframeMap[event.clientId]) bridgeId = st.iframeMap[event.clientId];
    if (!bridgeId) {
      for (const [bid, entry] of Object.entries(st.bridges)) {
        if (entry.clientId === event.clientId) { bridgeId = bid; break; }
      }
    }
  }
  if (!bridgeId) bridgeId = st.defaultBridgeId || '';
  if (bridgeId && !st.bridges[bridgeId]) bridgeId = '';
  if (!bridgeId) {
    const keys = Object.keys(st.bridges);
    if (keys.length) bridgeId = keys[keys.length - 1];
  }

  let mapDirty = false;
  if (bridgeId && event.resultingClientId) {
    if (st.iframeMap[event.resultingClientId] !== bridgeId) {
      st.iframeMap[event.resultingClientId] = bridgeId;
      trimIframeMap(st.iframeMap);
      mapDirty = true;
    }
  }

  const chosen = await findLiveClientForBridge(st, bridgeId);
  if (!chosen.client) {
    if (mapDirty) { try { await persistCore(); } catch (_) {} }
    return makeErrorResponse(req, 503, 'P2P 页面通道尚未就绪，请刷新页面重试。');
  }
  bridgeId = chosen.bridgeId;
  if (event.resultingClientId && st.iframeMap[event.resultingClientId] !== bridgeId) {
    st.iframeMap[event.resultingClientId] = bridgeId;
    trimIframeMap(st.iframeMap);
    mapDirty = true;
  }
  if (mapDirty) {
    try { await persistCore(); } catch (_) {}
  }

  const upstreamPath = stripInternalParams(url.pathname, url.search);
  const now = nowSec();
  const cookieHeader = cookieHeaderFor(st, url.pathname, self.location.protocol === 'https:', now);

  const headers = [];
  const clHeader = req.headers.get('content-length');
  let contentLength = -1;
  if (clHeader && /^\d+$/.test(clHeader.trim())) {
    const n = parseInt(clHeader.trim(), 10);
    if (Number.isSafeInteger(n) && n >= 0) contentLength = n;
  }
  let hasReferer = false;
  for (const [k, v] of req.headers) {
    const lk = k.toLowerCase();
    if (SKIP_REQ_HEADERS.has(lk)) continue;
    if (lk === 'referer') hasReferer = true;
    headers.push([lk, v]);
  }
  if (!hasReferer && req.referrer && req.referrer !== 'about:client') {
    headers.push(['referer', req.referrer]);
  }
  headers.push(['accept-encoding', 'identity']);
  if (cookieHeader) headers.push(['cookie', cookieHeader]);

  const hasBody = req.body !== null && req.method !== 'GET' && req.method !== 'HEAD';
  const requestMeta = {
    method: req.method,
    url: upstreamPath,
    headers,
    has_body: hasBody,
    content_length: contentLength,
    public_origin: self.location.origin
  };

  return await performTunnelFetch(event, chosen.client, requestMeta, url, st, bridgeId, hasBody, downloadMarker);
}

function performTunnelFetch(event, bridgeClient, requestMeta, url, st, bridgeId, hasBody, downloadMarker) {
  const req = event.request;
  const isNav = req.mode === 'navigate';
  const isDownload = downloadMarker !== null;

  const channel = new MessageChannel();
  const port = channel.port1;
  let portClosed = false;
  function closePort() {
    if (portClosed) return;
    portClosed = true;
    try { port.close(); } catch (_) {}
  }
  function cancelAndClose() {
    postPort({ type: 'cancel' });
    setTimeout(closePort, 80);
  }
  function postPort(msg, transfer) {
    if (portClosed) return;
    try {
      if (transfer) port.postMessage(msg, transfer);
      else port.postMessage(msg);
    } catch (_) {
      portClosed = true;
    }
  }

  let headResolve, headReject;
  const headPromise = new Promise((resolve, reject) => { headResolve = resolve; headReject = reject; });
  let headSettled = false;
  let headTimer = setTimeout(() => {
    if (!headSettled) {
      headSettled = true;
      cancelAndClose();
      headReject(new Error('等待内网应用响应超时'));
    }
  }, 120000);

  function settleHead(resp) {
    if (headSettled) return;
    headSettled = true;
    clearTimeout(headTimer);
    headResolve(resp);
  }
  function rejectHead(message) {
    if (headSettled) return;
    headSettled = true;
    clearTimeout(headTimer);
    headReject(new Error(message));
  }

  let mode = 'pending'; // none | stream | html | rewrite
  let stage = 'open';   // open | ended | errored | closed
  let streamError = '';

  // Stream mode state
  let controller = null;
  let pullResolver = null;
  let pendingChunks = [];
  let pendingBytes = 0;
  let inFlight = 0;

  // Buffer mode state
  let bufferChunks = [];
  let bufferReceived = 0;
  let bufferLimit = 0;
  let bufferStatus = 200;
  let bufferStatusText = '';
  let bufferHeaders = null;

  // Request upload state
  let reqReader = hasBody ? req.body.getReader() : null;
  let reqCredit = 0;
  let reqPumping = false;
  let reqDone = false;
  let reqPending = null;

  function topUpStreamCredit() {
    if (mode !== 'stream' || stage !== 'open' || portClosed) return;
    const avail = STREAM_WINDOW - pendingBytes - inFlight;
    if (avail > 0) {
      inFlight += avail;
      postPort({ type: 'resp-window', bytes: avail });
    }
  }

  function grantBufferCredit() {
    if (portClosed || stage !== 'open') return;
    if (mode !== 'html' && mode !== 'rewrite') return;
    const remaining = bufferLimit - bufferReceived;
    if (remaining <= 0) return;
    const avail = Math.min(remaining, Math.max(0, BUFFER_WINDOW - inFlight));
    if (avail > 0) {
      inFlight += avail;
      postPort({ type: 'resp-window', bytes: avail });
    }
  }

  function failProxy(message) {
    if (stage === 'errored' || stage === 'closed') return;
    stage = 'errored';
    streamError = message || 'P2P 代理错误';
    if (!headSettled) {
      rejectHead(streamError);
      closePort();
      return;
    }
    if (pullResolver) {
      const pr = pullResolver;
      pullResolver = null;
      try { pr.controller.error(new Error(streamError)); } catch (_) {}
      pr.resolve();
    } else if (controller) {
      try { controller.error(new Error(streamError)); } catch (_) {}
    }
    if (mode === 'stream') cancelAndClose(); else closePort();
  }

  function streamData(chunk) {
    if (stage !== 'open') return;
    inFlight = Math.max(0, inFlight - chunk.byteLength);
    if (pullResolver) {
      const pr = pullResolver;
      pullResolver = null;
      try { pr.controller.enqueue(chunk); } catch (_) {}
      topUpStreamCredit();
      pr.resolve();
    } else {
      pendingChunks.push(chunk);
      pendingBytes += chunk.byteLength;
    }
  }

  async function onHead(head) {
    const statusNum = Number(head && head.status) || 0;
    const statusText = String((head && head.status_text) || '').replace(/[\r\n]/g, ' ').slice(0, 200);
    const pairs = Array.isArray(head && head.headers) ? head.headers : [];
    const now = nowSec();

    let visibleChanged = false;
    let anyCookieHeader = false;
    for (const pair of pairs) {
      if (!Array.isArray(pair) || pair.length < 2) continue;
      if (String(pair[0]).toLowerCase() !== 'set-cookie') continue;
      anyCookieHeader = true;
      const c = parseSetCookie(String(pair[1]), url.pathname, now);
      if (c) {
        if (!c.httpOnly) visibleChanged = true;
        upsertCookie(st.cookies, c, now);
      }
    }
    if (anyCookieHeader) {
      await persistCookies();
      if (visibleChanged && !isNav) {
        await syncCookiesToClient(event.clientId);
      }
    }

    const hmap = Object.create(null);
    for (const pair of pairs) {
      if (!Array.isArray(pair) || pair.length < 2) continue;
      const lk = String(pair[0]).toLowerCase();
      (hmap[lk] || (hmap[lk] = [])).push(String(pair[1]));
    }
    const ct = (hmap['content-type'] && hmap['content-type'][0] || '').toLowerCase();
    const ce = ((hmap['content-encoding'] && hmap['content-encoding'][0]) || '').trim().toLowerCase();
    const identityEncoding = !ce || ce === 'identity';
    const clRaw = (hmap['content-length'] && hmap['content-length'][0] || '').trim();
    const declaredLen = /^\d+$/.test(clRaw) ? parseInt(clRaw, 10) : -1;

    const safeStatus = (statusNum >= 200 && statusNum <= 599) ? statusNum : 502;
    const noBody = req.method === 'HEAD' || safeStatus === 204 || safeStatus === 205 ||
      safeStatus === 304 || (safeStatus >= 300 && safeStatus < 400);
    const isHtml = ct.includes('text/html') || ct.includes('application/xhtml+xml');
    const isHtmlDoc = !isDownload && isNav && isHtml && safeStatus >= 200 && safeStatus < 300;

    let nextMode = 'stream';
    if (noBody) nextMode = 'none';
    else if (isDownload || !identityEncoding) nextMode = 'stream';
    else if (isHtmlDoc) nextMode = (declaredLen >= 0 && declaredLen > HTML_LIMIT) ? 'stream' : 'html';
    else if (isRewritableType(ct)) nextMode = (declaredLen >= 0 && declaredLen > TEXT_LIMIT) ? 'stream' : 'rewrite';

    const respHeaders = new Headers();
    const cfg = st.bridgeConfig;
    for (const pair of pairs) {
      if (!Array.isArray(pair) || pair.length < 2) continue;
      const lk = String(pair[0]).toLowerCase();
      if (SKIP_RESP_HEADERS.has(lk)) continue;
      if ((nextMode === 'html' || nextMode === 'rewrite') && (lk === 'content-length' || lk === 'content-encoding')) continue;
      let value = String(pair[1]);
      if (lk === 'location' || lk === 'refresh' || lk === 'content-location') {
        value = rewriteResponseOrigins(value, cfg);
      }
      try { respHeaders.append(lk, value); } catch (_) {}
    }
    if (isDownload) {
      const existingCD = (hmap['content-disposition'] && hmap['content-disposition'][0]) || '';
      if (!/attachment/i.test(existingCD)) {
        let filename = downloadMarker && downloadMarker !== '1' ? downloadMarker : '';
        if (!filename) {
          try {
            const base = url.pathname.split('/').filter(Boolean).pop() || 'download';
            filename = decodeURIComponent(base);
          } catch (_) { filename = 'download'; }
        }
        filename = String(filename).replace(/[\r\n"\\/]/g, '_').slice(0, 180) || 'download';
        const ascii = filename.replace(/[^\x20-\x7e]/g, '_');
        const encoded = encodeURIComponent(filename).replace(/['()]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase());
        respHeaders.set('content-disposition', `attachment; filename="${ascii}"; filename*=UTF-8''${encoded}`);
      }
    }

    mode = nextMode;
    if (nextMode === 'none') {
      if (hasBody) cancelAndClose(); else closePort();
      settleHead(new Response(null, { status: safeStatus, statusText, headers: respHeaders }));
      return;
    }

    if (nextMode === 'stream') {
      const stream = new ReadableStream({
        start(c) { controller = c; },
        pull(c) {
          if (pendingChunks.length) {
            const chunk = pendingChunks.shift();
            pendingBytes -= chunk.byteLength;
            try { c.enqueue(chunk); } catch (_) {}
            topUpStreamCredit();
            return;
          }
          if (stage === 'ended') {
            try { c.close(); } catch (_) {}
            return;
          }
          if (stage === 'errored' || stage === 'closed') {
            try { c.error(new Error(streamError || 'stream closed')); } catch (_) {}
            return;
          }
          return new Promise((resolve) => { pullResolver = { resolve, controller: c }; });
        },
        cancel() {
          if (stage === 'open') {
            stage = 'closed';
            if (pullResolver) {
              const pr = pullResolver;
              pullResolver = null;
              pr.resolve();
            }
            cancelAndClose();
          } else {
            stage = 'closed';
            closePort();
          }
        }
      });
      settleHead(new Response(stream, { status: safeStatus, statusText, headers: respHeaders }));
      inFlight = 0;
      pendingChunks = [];
      pendingBytes = 0;
      topUpStreamCredit();
      return;
    }

    // Buffer modes: html (navigation document injection) or rewrite (text).
    bufferStatus = safeStatus;
    bufferStatusText = statusText;
    bufferHeaders = respHeaders;
    bufferChunks = [];
    bufferReceived = 0;
    bufferLimit = nextMode === 'html' ? HTML_LIMIT : TEXT_LIMIT;
    inFlight = 0;
    grantBufferCredit();
  }

  function concatChunks(chunks, total) {
    const out = new Uint8Array(total);
    let offset = 0;
    for (const ch of chunks) {
      out.set(ch, offset);
      offset += ch.byteLength;
    }
    return out;
  }

  function buildRuntimeSnippet() {
    const cookies = visibleCookies(st.cookies, nowSec());
    const cfg = st.bridgeConfig || {};
    const init = {
      cookies,
      bridgeId,
      upstreamOrigin: cfg.upstreamOrigin || '',
      upstreamWsOrigin: cfg.upstreamWsOrigin || '',
      publicOrigin: self.location.origin
    };
    const json = JSON.stringify(init)
      .replace(/</g, '\\u003c')
      .replace(/\u2028/g, '\\u2028')
      .replace(/\u2029/g, '\\u2029');
    return `<script>window.__P2PAGE_INIT__=${json};</script><script src="/_p2page/runtime.js?v=${ASSET_VERSION}"></script>`;
  }

  function processHtml(bytes) {
    let html = new TextDecoder('utf-8').decode(bytes);
    html = replaceOriginsInText(html, st.bridgeConfig);
    const snippet = buildRuntimeSnippet();
    const headRe = /<head\b[^>]*>/i;
    let m = headRe.exec(html);
    if (m) {
      const idx = m.index + m[0].length;
      html = html.slice(0, idx) + snippet + html.slice(idx);
    } else {
      const htmlRe = /<html\b[^>]*>/i;
      m = htmlRe.exec(html);
      if (m) {
        const idx = m.index + m[0].length;
        html = html.slice(0, idx) + snippet + html.slice(idx);
      } else {
        html = snippet + html;
      }
    }
    return new TextEncoder().encode(html);
  }

  function processText(bytes) {
    let text = new TextDecoder('utf-8').decode(bytes);
    text = replaceOriginsInText(text, st.bridgeConfig);
    return new TextEncoder().encode(text);
  }

  function onEnd() {
    if (stage !== 'open') return;
    if (mode === 'stream') {
      stage = 'ended';
      if (pullResolver) {
        const pr = pullResolver;
        pullResolver = null;
        try { pr.controller.close(); } catch (_) {}
        pr.resolve();
      }
      closePort();
      return;
    }
    if (mode === 'html' || mode === 'rewrite') {
      const bytes = concatChunks(bufferChunks, bufferReceived);
      let finalBytes;
      try {
        finalBytes = mode === 'html' ? processHtml(bytes) : processText(bytes);
      } catch (err) {
        rejectHead('处理上游响应失败');
        closePort();
        return;
      }
      stage = 'ended';
      closePort();
      settleHead(new Response(finalBytes, { status: bufferStatus, statusText: bufferStatusText, headers: bufferHeaders }));
    }
  }

  async function pumpRequestBody() {
    if (reqPumping || reqDone || !reqReader || portClosed || stage !== 'open') return;
    reqPumping = true;
    try {
      while (!reqDone && reqCredit > 0 && !portClosed && stage === 'open') {
        let chunk;
        if (reqPending && reqPending.byteLength > 0) {
          chunk = reqPending;
        } else {
          const res = await reqReader.read();
          if (res.done) {
            reqDone = true;
            postPort({ type: 'req-end' });
            break;
          }
          const val = res.value;
          chunk = val instanceof Uint8Array ? val : new Uint8Array(val);
        }
        if (!chunk || chunk.byteLength === 0) { reqPending = null; continue; }
        const n = Math.min(chunk.byteLength, reqCredit);
        const piece = chunk.slice(0, n);
        reqPending = n < chunk.byteLength ? chunk.slice(n) : null;
        reqCredit -= n;
        postPort({ type: 'req-data', chunk: piece }, [piece.buffer]);
      }
    } catch (err) {
      reqDone = true;
      postPort({ type: 'req-abort' });
    } finally {
      reqPumping = false;
    }
  }

  async function processPortMessage(msg) {
    if (!msg || !msg.type) return;
    switch (msg.type) {
      case 'head':
        await onHead(msg);
        return;
      case 'data': {
        const chunk = msg.chunk instanceof Uint8Array ? msg.chunk : new Uint8Array(msg.chunk);
        if (mode === 'stream') {
          streamData(chunk);
        } else if (mode === 'html' || mode === 'rewrite') {
          if (stage !== 'open') return;
          bufferReceived += chunk.byteLength;
          inFlight = Math.max(0, inFlight - chunk.byteLength);
          if (bufferReceived > bufferLimit) {
            failProxy('上游响应过大，无法进行代理处理');
            return;
          }
          bufferChunks.push(chunk);
          grantBufferCredit();
        }
        return;
      }
      case 'end':
        onEnd();
        return;
      case 'error':
        failProxy(msg.message || '上游请求失败');
        return;
      case 'req-window':
        reqCredit += Number(msg.bytes) || 0;
        pumpRequestBody();
        return;
      default:
        return;
    }
  }

  let portChain = Promise.resolve();
  port.onmessage = (e) => {
    const msg = e.data;
    portChain = portChain.then(() => processPortMessage(msg)).catch((err) => {
      console.error('[p2page-sw] port processing error', err);
      failProxy((err && err.message) || '代理处理失败');
    });
  };

  if (req.signal) {
    req.signal.addEventListener('abort', () => {
      if (stage === 'open') {
        postPort({ type: 'cancel' });
        failProxy('请求已取消');
      }
    }, { once: true });
  }

  try {
    bridgeClient.postMessage({ type: 'p2page-fetch', request: requestMeta }, [channel.port2]);
  } catch (err) {
    closePort();
    rejectHead('无法连接到 P2P 页面通道');
  }

  return headPromise.finally(() => {
    // If the head never arrived and the port is still needed for a response
    // body, keep it; nothing else to clean up here.
  });
}
