/* P2Page bootstrap page controller.
 * Establishes the WebRTC data channel to p2page-client via server signaling,
 * relays Service Worker requests over that data channel, and manages the
 * full-screen iframe + floating status orb.
 */
(() => {
  'use strict';

  const FT = {
    OPEN: 1, REQ_DATA: 2, REQ_END: 3, REQ_ABORT: 4,
    RESP_HEAD: 5, RESP_DATA: 6, RESP_END: 7, RESP_ABORT: 8,
    REQ_WINDOW: 9, RESP_WINDOW: 10, PING: 11, PONG: 12, CANCEL: 13,
    WS_OPEN: 20, WS_OPENED: 21, WS_TEXT: 22, WS_BIN: 23, WS_CLOSE: 24, WS_ERROR: 25
  };

  const $ = (id) => document.getElementById(id);
  const encoder = new TextEncoder();
  const decoder = new TextDecoder();

  const els = {};
  let swReady = false;
  let swSetupPromise = null;
  let currentTunnel = null;
  let loopActive = false;
  let pageClosing = false;
  let toastTimer = null;
  let fabPosition = null;
  let dragging = null;

  const bridgeId = makeUUID();
  const state = {
    epoch: 0,
    session: null,
    activeAttempt: null,
    tunnel: null,
    status: 'connecting',
    stats: { mode: 'direct', rtt: null, sent: 0, recv: 0, localType: '', remoteType: '' },
    iframeLoaded: false,
    waitingForFrameLoad: false,
    appName: '',
    overlayKind: 'hidden',
    loginUrl: null,
    fatal: false,
    faviconObserver: null,
    faviconTimer: null
  };

  function makeUUID() {
    if (crypto && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
    const b = new Uint8Array(16);
    crypto.getRandomValues(b);
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
    return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
  }

  function sleep(ms) { return new Promise((resolve) => setTimeout(resolve, ms)); }

  // -------------------------------------------------------------------------
  // Floating status orb + panel
  // -------------------------------------------------------------------------
  function initFloatingUI() {
    const fab = els.fab;
    try {
      const saved = JSON.parse(localStorage.getItem('p2page_fab_pos_v1') || 'null');
      if (saved && Number.isFinite(saved.left) && Number.isFinite(saved.top)) fabPosition = saved;
    } catch (_) {}
    const placeDefault = () => {
      const rect = fab.getBoundingClientRect();
      const w = rect.width || 108;
      const h = rect.height || 48;
      fabPosition = {
        left: Math.max(12, window.innerWidth - w - 20),
        top: Math.max(12, window.innerHeight - h - 24)
      };
    };
    const clamp = () => {
      if (!fabPosition) placeDefault();
      const rect = fab.getBoundingClientRect();
      const w = rect.width || 108;
      const h = rect.height || 48;
      fabPosition.left = Math.min(Math.max(8, fabPosition.left), Math.max(8, window.innerWidth - w - 8));
      fabPosition.top = Math.min(Math.max(8, fabPosition.top), Math.max(8, window.innerHeight - h - 8));
      fab.style.left = `${Math.round(fabPosition.left)}px`;
      fab.style.top = `${Math.round(fabPosition.top)}px`;
    };
    const positionPanel = () => {
      const panel = els.panel;
      if (panel.hidden) return;
      const f = fab.getBoundingClientRect();
      const p = panel.getBoundingClientRect();
      let left = f.right - p.width;
      let top = f.top - p.height - 12;
      if (top < 10) top = f.bottom + 12;
      if (left < 10) left = 10;
      if (left + p.width > window.innerWidth - 10) left = window.innerWidth - p.width - 10;
      if (top + p.height > window.innerHeight - 10) top = Math.max(10, window.innerHeight - p.height - 10);
      panel.style.left = `${Math.round(left)}px`;
      panel.style.top = `${Math.round(top)}px`;
    };
    window.__p2pagePositionPanel = positionPanel;
    window.__p2pageClampFab = clamp;

    if (fabPosition) clamp(); else { placeDefault(); clamp(); }

    const togglePanel = (force) => {
      const open = typeof force === 'boolean' ? force : els.panel.hidden;
      els.panel.hidden = !open;
      els.panelScrim.hidden = !open;
      fab.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (open) positionPanel();
    };
    els.panelScrim.addEventListener('click', () => togglePanel(false));
    window.__p2pageTogglePanel = togglePanel;

    fab.addEventListener('pointerdown', (e) => {
      if (e.button !== undefined && e.button !== 0) return;
      e.preventDefault();
      const rect = fab.getBoundingClientRect();
      dragging = {
        pointerId: e.pointerId, startX: e.clientX, startY: e.clientY,
        origLeft: rect.left, origTop: rect.top, moved: false
      };
      try { fab.setPointerCapture(e.pointerId); } catch (_) {}
    });
    fab.addEventListener('pointermove', (e) => {
      if (!dragging || e.pointerId !== dragging.pointerId) return;
      const dx = e.clientX - dragging.startX;
      const dy = e.clientY - dragging.startY;
      if (!dragging.moved && Math.hypot(dx, dy) > 5) {
        dragging.moved = true;
        fab.classList.add('is-dragging');
        togglePanel(false);
      }
      if (dragging.moved) {
        fabPosition = { left: dragging.origLeft + dx, top: dragging.origTop + dy };
        clamp();
        positionPanel();
      }
    });
    const finishDrag = (e) => {
      if (!dragging || e.pointerId !== dragging.pointerId) return;
      const moved = dragging.moved;
      dragging = null;
      fab.classList.remove('is-dragging');
      try { fab.releasePointerCapture(e.pointerId); } catch (_) {}
      if (moved) {
        try { localStorage.setItem('p2page_fab_pos_v1', JSON.stringify(fabPosition)); } catch (_) {}
      } else {
        togglePanel();
      }
    };
    fab.addEventListener('pointerup', finishDrag);
    fab.addEventListener('pointercancel', finishDrag);
    fab.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); togglePanel(); }
      if (e.key === 'Escape') togglePanel(false);
    });
    document.addEventListener('pointerdown', (e) => {
      if (els.panel.hidden) return;
      if (els.panel.contains(e.target) || fab.contains(e.target)) return;
      togglePanel(false);
    }, true);
    window.addEventListener('resize', () => { clamp(); positionPanel(); });
    document.addEventListener('keydown', (e) => { if (e.key === 'Escape') togglePanel(false); });

    els.btnRefresh.addEventListener('click', () => {
      try {
        if (els.frame.contentWindow && els.frame.contentWindow.location.href !== 'about:blank') {
          els.frame.contentWindow.location.reload();
          return;
        }
      } catch (_) {}
      if (els.frame.src) els.frame.src = els.frame.src;
    });
    els.btnReconnect.addEventListener('click', () => {
      togglePanel(false);
      if (state.activeAttempt && state.activeAttempt.readySettled && !state.activeAttempt.lost) {
        try { state.activeAttempt.handleLost('手动重新连接'); } catch (_) { location.reload(); }
      } else {
        location.reload();
      }
    });
  }

  // -------------------------------------------------------------------------
  // Overlay / toast
  // -------------------------------------------------------------------------
  function showOverlay(kind, title, detail, opts = {}) {
    state.overlayKind = kind;
    els.overlay.hidden = false;
    els.overlay.dataset.kind = kind;
    els.ovTitle.textContent = title || '';
    els.ovDetail.textContent = detail || '';
    const isLogin = kind === 'login';
    els.ovSpinner.hidden = isLogin;
    els.ovActions.hidden = !(isLogin || kind === 'error');
    els.ovRetry.hidden = isLogin || opts.showRetry === false;
    els.ovLogin.hidden = !isLogin;
    if (isLogin && opts.loginUrl) els.ovLogin.href = opts.loginUrl;
  }
  function showOverlayLoading(title, detail) { showOverlay('loading', title, detail, {}); }
  function showOverlayError(title, detail) { showOverlay('error', title, detail, { showRetry: true }); }
  function showOverlayLogin(title, detail, loginUrl) {
    showOverlay('login', title, detail, { loginUrl: loginUrl || '/login' });
  }
  function updateOverlayDetail(detail) { els.ovDetail.textContent = detail || ''; }
  function hideOverlay() {
    state.overlayKind = 'hidden';
    els.overlay.hidden = true;
  }
  function showToast(message) {
    els.toast.textContent = message;
    els.toast.classList.add('show');
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => els.toast.classList.remove('show'), 3200);
  }

  // -------------------------------------------------------------------------
  // Status UI
  // -------------------------------------------------------------------------
  const STATUS_LABEL = { connecting: '连接中', direct: '直连', relay: '转发', disconnected: '已断开' };
  const MODE_LABEL = { direct: '直连（P2P）', relay: '转发（TURN）', connecting: '正在建立连接', disconnected: '已断开' };

  function formatBytes(n) {
    n = Number(n) || 0;
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
    return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
  }

  function setStatus(kind) {
    state.status = kind;
    updateStatusUI();
  }

  function updateStatusUI() {
    const kind = state.status;
    const label = STATUS_LABEL[kind] || kind;
    els.fab.dataset.status = kind;
    els.fabLabel.textContent = label;
    const showRtt = (kind === 'direct' || kind === 'relay') && state.stats.rtt != null;
    els.fabRtt.textContent = showRtt ? `${state.stats.rtt} ms` : '';
    els.fabRtt.hidden = !showRtt;
    els.panelStatus.textContent = label;
    els.panelMode.textContent = MODE_LABEL[kind] || '—';
    els.panelRtt.textContent = state.stats.rtt != null ? `${state.stats.rtt} ms` : '—';
    els.panelTraffic.textContent = formatBytes(state.stats.sent) + ' / ' + formatBytes(state.stats.recv);
    els.panelApp.textContent = state.appName || location.host;
  }

  async function collectStats(attempt) {
    if (!attempt || attempt.lost || attempt.done || !attempt.pc) return;
    const pc = attempt.pc;
    if (pc.connectionState !== 'connected' && pc.connectionState !== 'completed') return;
    let reports;
    try { reports = await pc.getStats(); } catch (_) { return; }
    let pair = null;
    let transport = null;
    reports.forEach((r) => {
      if (r.type === 'transport' && r.selectedCandidatePairId) transport = r;
    });
    if (transport) pair = reports.get(transport.selectedCandidatePairId) || null;
    if (!pair) {
      reports.forEach((r) => {
        if (r.type === 'candidate-pair' && r.nominated && (r.state === 'succeeded' || r.state === 'in-progress')) {
          if (!pair || r.state === 'succeeded') pair = r;
        }
      });
    }
    let mode = 'direct';
    let localType = '';
    let remoteType = '';
    let rtt = null;
    let sent = 0;
    let recv = 0;
    if (pair) {
      const l = reports.get(pair.localCandidateId);
      const r = reports.get(pair.remoteCandidateId);
      localType = l ? (l.candidateType || '') : '';
      remoteType = r ? (r.candidateType || '') : '';
      if (localType === 'relay' || remoteType === 'relay') mode = 'relay';
      if (typeof pair.currentRoundTripTime === 'number') rtt = Math.round(pair.currentRoundTripTime * 1000);
      sent = pair.bytesSent || 0;
      recv = pair.bytesReceived || 0;
      if (!sent && transport && transport.bytesSent) sent = transport.bytesSent;
      if (!recv && transport && transport.bytesReceived) recv = transport.bytesReceived;
    }
    if (attempt.lost || attempt.done || attempt.epoch !== state.epoch) return;
    state.stats = { mode, rtt, sent, recv, localType, remoteType };
    state.status = mode === 'relay' ? 'relay' : 'direct';
    updateStatusUI();
  }

  function startStats(attempt) {
    if (attempt.statsTimer) { clearInterval(attempt.statsTimer); attempt.statsTimer = null; }
    collectStats(attempt);
    attempt.statsTimer = setInterval(() => collectStats(attempt), 2000);
  }

  // -------------------------------------------------------------------------
  // Service Worker bridge
  // -------------------------------------------------------------------------
  function ensureSW() {
    if (swReady) return Promise.resolve();
    if (swSetupPromise) return swSetupPromise;
    swSetupPromise = (async () => {
      if (!('serviceWorker' in navigator)) throw new Error('当前浏览器不支持 Service Worker，无法代理应用请求');
      if (!window.RTCPeerConnection) throw new Error('当前浏览器不支持 WebRTC');
      let reg;
      try {
        reg = await navigator.serviceWorker.register('/_p2page/sw.js?v=3', { scope: '/', updateViaCache: 'none' });
        try { await reg.update(); } catch (_) {}
      } catch (err) {
        throw new Error('Service Worker 注册失败：' + ((err && err.message) || '未知错误'));
      }
      const readyReg = await navigator.serviceWorker.ready;
      // If an updated worker is installing/activating after a deployment, wait
      // for it to take over before loading the proxied app so the app never
      // runs with stale runtime.js from an older worker.
      const pendingWorker = reg.installing || reg.waiting;
      if (pendingWorker && navigator.serviceWorker.controller) {
        await new Promise((resolve) => {
          let done = false;
          const finish = () => { if (done) return; done = true; resolve(); };
          pendingWorker.addEventListener('statechange', () => {
            if (pendingWorker.state === 'activated' || pendingWorker.state === 'redundant') finish();
          });
          navigator.serviceWorker.addEventListener('controllerchange', finish, { once: true });
          setTimeout(finish, 4000);
        });
      }
      if (!navigator.serviceWorker.controller) {
        await new Promise((resolve) => {
          let done = false;
          const finish = () => { if (done) return; done = true; resolve(); };
          navigator.serviceWorker.addEventListener('controllerchange', finish, { once: true });
          const active = readyReg.active || (reg && reg.active);
          if (active) {
            try {
              const ch = new MessageChannel();
              ch.port1.onmessage = finish;
              active.postMessage({ type: 'p2page-claim' }, [ch.port2]);
            } catch (_) { finish(); }
          }
          setTimeout(finish, 2500);
        });
      }
      if (!navigator.serviceWorker.controller) {
        // Browsers bypass the SW controller during a hard reload. If the
        // active worker could not claim this page, do one soft reload (which
        // will be controlled) guarded by a session flag to avoid loops.
        let reloaded = false;
        try { reloaded = sessionStorage.getItem('__p2page_sw_reload') === '1'; } catch (_) {}
        if (!reloaded) {
          try { sessionStorage.setItem('__p2page_sw_reload', '1'); } catch (_) {}
          location.reload();
          return new Promise(() => {});
        }
        throw new Error('Service Worker 尚未接管页面，请刷新后重试');
      }
      try { sessionStorage.removeItem('__p2page_sw_reload'); } catch (_) {}
      swReady = true;
    })().catch((err) => {
      swSetupPromise = null;
      throw err;
    });
    return swSetupPromise;
  }

  function registerBridgeWithSW(session) {
    const config = {
      upstreamOrigin: (session && session.upstream_origin) || '',
      upstreamWsOrigin: (session && session.upstream_ws_origin) || '',
      appName: (session && session.app && session.app.display_name) || ''
    };
    return new Promise((resolve, reject) => {
      if (!navigator.serviceWorker.controller) { reject(new Error('Service Worker 未就绪')); return; }
      const ch = new MessageChannel();
      let done = false;
      const finish = (err) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        if (err) reject(err); else resolve();
      };
      const timer = setTimeout(() => finish(new Error('注册页面通道超时')), 5000);
      ch.port1.onmessage = (e) => {
        if (e.data && e.data.ok) finish(); else finish(new Error((e.data && e.data.error) || '注册页面通道失败'));
      };
      try {
        navigator.serviceWorker.controller.postMessage({
          type: 'p2page-bridge-ready', bridgeId, config
        }, [ch.port2]);
      } catch (err) {
        finish(new Error('无法连接 Service Worker'));
      }
    });
  }

  function requestCookieHeader(path) {
    return new Promise((resolve) => {
      const ctrl = navigator.serviceWorker && navigator.serviceWorker.controller;
      if (!ctrl) { resolve(''); return; }
      let done = false;
      const finish = (val) => { if (done) return; done = true; resolve(val || ''); };
      const ch = new MessageChannel();
      ch.port1.onmessage = (e) => finish(e.data && e.data.cookie);
      try { ctrl.postMessage({ type: 'p2page-cookie-header', path }, [ch.port2]); } catch (_) { finish(''); return; }
      setTimeout(() => finish(''), 1000);
    });
  }

  function onSWMessage(event) {
    const msg = event.data || {};
    if (msg.type === 'p2page-cookie-sync') {
      if (event.ports && event.ports[0]) { try { event.ports[0].postMessage({ ok: true }); } catch (_) {} }
      return;
    }
    if (msg.type !== 'p2page-fetch' || !event.ports || !event.ports[0]) return;
    const port = event.ports[0];
    if (!currentTunnel || !currentTunnel.isOpen()) {
      try { port.postMessage({ type: 'error', message: 'P2P 通道尚未就绪，请稍后重试' }); } catch (_) {}
      return;
    }
    currentTunnel.handleFetch(msg.request, port);
  }

  // -------------------------------------------------------------------------
  // Tunnel: multiplexes SW HTTP streams + WebSockets over one data channel
  // -------------------------------------------------------------------------
  function encodeWSClosePayload(code, reason) {
    let rb = encoder.encode(reason || '');
    if (rb.length > 123) rb = rb.slice(0, 123);
    const payload = new Uint8Array(2 + rb.length);
    new DataView(payload.buffer).setUint16(0, code || 1000, false);
    payload.set(rb, 2);
    return payload;
  }

  class Tunnel {
    constructor() {
      this.pc = null;
      this.dc = null;
      this.open = false;
      this.closed = false;
      this.streams = new Map();
      this.wsStreams = new Map();
      this.outQueue = [];
      this.nextId = 0;
      this.onClose = null;
    }

    attach(pc, dc) {
      this.pc = pc;
      this.dc = dc;
      dc.bufferedAmountLowThreshold = 128 * 1024;
      dc.onopen = () => {
        if (this.closed) return;
        this.open = true;
        this.pumpOut();
      };
      dc.onclose = () => {
        if (!this.closed) this.failAll('P2P 数据通道已关闭');
      };
      dc.onerror = () => {};
      dc.onmessage = (ev) => this.onMessage(ev);
      dc.onbufferedamountlow = () => this.pumpOut();
    }

    allocId() {
      this.nextId = (this.nextId + 1) >>> 0;
      if (this.nextId === 0) this.nextId = 1;
      return this.nextId;
    }

    isOpen() {
      return !this.closed && this.open && this.dc && this.dc.readyState === 'open';
    }

    sendFrame(type, id, payload) {
      if (!this.isOpen()) throw new Error('P2P 通道未就绪');
      const len = payload ? payload.byteLength : 0;
      const buf = new Uint8Array(5 + len);
      buf[0] = type;
      new DataView(buf.buffer).setUint32(1, id, false);
      if (len) buf.set(payload, 5);
      this.outQueue.push(buf.buffer);
      this.pumpOut();
    }

    sendDataChunks(type, id, bytes) {
      const CHUNK = 48 * 1024;
      if (!bytes || bytes.byteLength === 0) return;
      for (let offset = 0; offset < bytes.byteLength; offset += CHUNK) {
        this.sendFrame(type, id, bytes.subarray(offset, Math.min(offset + CHUNK, bytes.byteLength)));
      }
    }

    sendWSMessage(type, id, bytes) {
      const CHUNK = 32 * 1024;
      const total = bytes ? bytes.byteLength : 0;
      if (total === 0) {
        this.sendFrame(type, id, new Uint8Array([0]));
        return;
      }
      for (let offset = 0; offset < total; offset += CHUNK) {
        const end = Math.min(offset + CHUNK, total);
        const more = end < total ? 1 : 0;
        const payload = new Uint8Array(1 + (end - offset));
        payload[0] = more;
        payload.set(bytes.subarray(offset, end), 1);
        this.sendFrame(type, id, payload);
      }
    }

    pumpOut() {
      if (this.closed) { this.outQueue.length = 0; return; }
      const dc = this.dc;
      if (!dc || dc.readyState !== 'open') return;
      while (this.outQueue.length && dc.bufferedAmount < 512 * 1024) {
        const buf = this.outQueue.shift();
        try {
          dc.send(buf);
        } catch (_) {
          this.outQueue.length = 0;
          this.failAll('发送数据到内网客户端失败');
          return;
        }
      }
    }

    failAll(message) {
      if (this.closed) return;
      this.closed = true;
      this.open = false;
      this.outQueue.length = 0;
      for (const [, st] of this.streams) {
        try { st.port.postMessage({ type: 'error', message }); } catch (_) {}
      }
      this.streams.clear();
      for (const [, ws] of this.wsStreams) {
        ws.closed = true;
        try { ws.handlers.onError(message); } catch (_) {}
        try { ws.handlers.onClose(1006, message, false); } catch (_) {}
      }
      this.wsStreams.clear();
      const cb = this.onClose;
      this.onClose = null;
      if (cb) { try { cb(message); } catch (_) {} }
    }

    closeSilently() {
      this.onClose = null;
      this.failAll('连接已关闭');
    }

    handleFetch(req, port) {
      if (!this.isOpen()) {
        try { port.postMessage({ type: 'error', message: 'P2P 通道尚未就绪' }); } catch (_) {}
        return;
      }
      const id = this.allocId();
      const stream = { id, port, closed: false, tunnel: this };
      this.streams.set(id, stream);
      port.onmessage = (e) => this.onPortMessage(stream, e.data);
      const open = {
        method: req.method,
        url: req.url,
        headers: Array.isArray(req.headers) ? req.headers : [],
        has_body: !!req.has_body,
        content_length: Number.isFinite(req.content_length) ? req.content_length : -1,
        public_origin: req.public_origin || location.origin
      };
      try {
        this.sendFrame(FT.OPEN, id, encoder.encode(JSON.stringify(open)));
      } catch (err) {
        stream.closed = true;
        this.streams.delete(id);
        try { port.postMessage({ type: 'error', message: 'P2P 通道已断开' }); } catch (_) {}
      }
    }

    onPortMessage(stream, msg) {
      if (!stream || stream.closed || !msg || !msg.type) return;
      const id = stream.id;
      try {
        switch (msg.type) {
          case 'resp-window': {
            const bytes = Number(msg.bytes) >>> 0;
            if (!bytes) return;
            const p = new Uint8Array(4);
            new DataView(p.buffer).setUint32(0, bytes, false);
            this.sendFrame(FT.RESP_WINDOW, id, p);
            return;
          }
          case 'req-data': {
            const chunk = msg.chunk instanceof Uint8Array ? msg.chunk : new Uint8Array(msg.chunk);
            this.sendDataChunks(FT.REQ_DATA, id, chunk);
            return;
          }
          case 'req-end':
            this.sendFrame(FT.REQ_END, id, null);
            return;
          case 'req-abort':
            this.sendFrame(FT.REQ_ABORT, id, null);
            stream.closed = true;
            this.streams.delete(id);
            return;
          case 'cancel':
            this.sendFrame(FT.CANCEL, id, null);
            stream.closed = true;
            this.streams.delete(id);
            return;
          default:
            return;
        }
      } catch (err) {
        stream.closed = true;
        this.streams.delete(id);
        try { stream.port.postMessage({ type: 'error', message: 'P2P 通道已断开' }); } catch (_) {}
      }
    }

    onMessage(ev) {
      if (this.closed) return;
      const buf = ev.data;
      if (!(buf instanceof ArrayBuffer) || buf.byteLength < 5) return;
      const dv = new DataView(buf);
      const type = dv.getUint8(0);
      const id = dv.getUint32(1, false);
      const payload = new Uint8Array(buf, 5);
      switch (type) {
        case FT.RESP_HEAD: {
          const stream = this.streams.get(id);
          if (!stream) return;
          let head;
          try { head = JSON.parse(decoder.decode(payload)); } catch (_) {
            stream.closed = true; this.streams.delete(id);
            try { stream.port.postMessage({ type: 'error', message: '无效的响应头' }); } catch (_) {}
            return;
          }
          try { stream.port.postMessage({ type: 'head', status: head.status, status_text: head.status_text, headers: head.headers || [] }); } catch (_) {}
          return;
        }
        case FT.RESP_DATA: {
          const stream = this.streams.get(id);
          if (!stream) return;
          const chunk = payload.slice();
          try { stream.port.postMessage({ type: 'data', chunk }, [chunk.buffer]); } catch (_) {}
          return;
        }
        case FT.RESP_END: {
          const stream = this.streams.get(id);
          if (!stream) return;
          stream.closed = true;
          this.streams.delete(id);
          try { stream.port.postMessage({ type: 'end' }); } catch (_) {}
          return;
        }
        case FT.RESP_ABORT: {
          const stream = this.streams.get(id);
          if (!stream) return;
          stream.closed = true;
          this.streams.delete(id);
          const message = decoder.decode(payload) || '上游请求失败';
          try { stream.port.postMessage({ type: 'error', message }); } catch (_) {}
          return;
        }
        case FT.REQ_WINDOW: {
          const stream = this.streams.get(id);
          if (!stream || payload.byteLength < 4) return;
          const bytes = new DataView(buf, 5, 4).getUint32(0, false);
          try { stream.port.postMessage({ type: 'req-window', bytes }); } catch (_) {}
          return;
        }
        case FT.WS_OPENED: {
          const ws = this.wsStreams.get(id);
          if (!ws) return;
          let proto = '';
          try { proto = (JSON.parse(decoder.decode(payload)) || {}).protocol || ''; } catch (_) {}
          ws.opened = true;
          if (ws.pendingClose) {
            const pc = ws.pendingClose;
            ws.pendingClose = null;
            try { this.sendFrame(FT.WS_CLOSE, id, encodeWSClosePayload(pc.code, pc.reason)); } catch (_) {}
          } else {
            try { ws.handlers.onopen(proto); } catch (_) {}
          }
          return;
        }
        case FT.WS_TEXT:
        case FT.WS_BIN: {
          const ws = this.wsStreams.get(id);
          if (!ws || ws.closed) return;
          if (payload.byteLength < 1) return;
          const more = (payload[0] & 1) !== 0;
          const chunk = payload.slice(1);
          if (!ws.rxType) ws.rxType = type;
          else if (ws.rxType !== type) { this.wsError(id, 'WebSocket 消息分片类型不一致'); return; }
          ws.rxChunks = ws.rxChunks || [];
          ws.rxBytes = (ws.rxBytes || 0) + chunk.byteLength;
          if (ws.rxBytes > 32 * 1024 * 1024) { this.wsError(id, 'WebSocket 消息过大'); return; }
          ws.rxChunks.push(chunk);
          if (more) return;
          const whole = new Uint8Array(ws.rxBytes);
          let off = 0;
          for (const c of ws.rxChunks) { whole.set(c, off); off += c.byteLength; }
          const msgType = ws.rxType;
          ws.rxType = 0; ws.rxChunks = []; ws.rxBytes = 0;
          try {
            if (msgType === FT.WS_TEXT) ws.handlers.onText(decoder.decode(whole));
            else ws.handlers.onBinary(whole);
          } catch (_) {}
          return;
        }
        case FT.WS_CLOSE: {
          const ws = this.wsStreams.get(id);
          if (!ws) return;
          const code = payload.byteLength >= 2 ? new DataView(buf, 5, 2).getUint16(0, false) : 1006;
          const reason = payload.byteLength > 2 ? decoder.decode(payload.subarray(2)) : '';
          ws.closed = true;
          this.wsStreams.delete(id);
          try { ws.handlers.onClose(code, reason, true); } catch (_) {}
          return;
        }
        case FT.WS_ERROR: {
          const ws = this.wsStreams.get(id);
          if (!ws) return;
          const message = decoder.decode(payload) || 'WebSocket 连接失败';
          ws.closed = true;
          this.wsStreams.delete(id);
          try { ws.handlers.onError(message); } catch (_) {}
          try { ws.handlers.onClose(1006, message, false); } catch (_) {}
          return;
        }
        case FT.PING:
          try { this.sendFrame(FT.PONG, id, null); } catch (_) {}
          return;
        default:
          return;
      }
    }

    openWebSocket(opts, handlers) {
      if (!this.isOpen()) throw new Error('P2P 通道未就绪');
      const id = this.allocId();
      const ws = {
        id, handlers, opened: false, closing: false, closed: false,
        pendingClose: null, tunnel: this
      };
      this.wsStreams.set(id, ws);
      const tunnel = this;
      const handle = {
        sendText: (text) => {
          if (ws.closed || !ws.opened) return;
          try { tunnel.sendWSMessage(FT.WS_TEXT, id, encoder.encode(text)); }
          catch (_) { tunnel.wsError(id, '发送失败'); }
        },
        sendBinary: (u8) => {
          if (ws.closed || !ws.opened) return;
          try { tunnel.sendWSMessage(FT.WS_BIN, id, u8); }
          catch (_) { tunnel.wsError(id, '发送失败'); }
        },
        close: (code, reason) => {
          if (ws.closed) return;
          const payload = { code: code || 1000, reason: reason || '' };
          ws.closing = true;
          if (ws.opened) {
            try { tunnel.sendFrame(FT.WS_CLOSE, id, encodeWSClosePayload(payload.code, payload.reason)); }
            catch (_) { tunnel.wsError(id, '关闭连接失败'); }
          } else {
            ws.pendingClose = payload;
          }
        },
        abort: () => {
          if (ws.closed) return;
          ws.closed = true;
          tunnel.wsStreams.delete(id);
        }
      };
      (async () => {
        let cookie = '';
        try { cookie = await requestCookieHeader(opts.path || '/'); } catch (_) {}
        if (ws.closed) return;
        if (!tunnel.isOpen()) { tunnel.wsError(id, 'P2P 通道已断开'); return; }
        const headers = [];
        if (cookie) headers.push(['cookie', cookie]);
        const req = {
          path: opts.path || '/',
          protocols: Array.isArray(opts.protocols) ? opts.protocols : [],
          headers,
          public_origin: location.origin
        };
        try { tunnel.sendFrame(FT.WS_OPEN, id, encoder.encode(JSON.stringify(req))); }
        catch (_) { tunnel.wsError(id, '无法打开 WebSocket 通道'); }
      })();
      return handle;
    }

    wsError(id, message) {
      const ws = this.wsStreams.get(id);
      if (!ws) return;
      ws.closed = true;
      this.wsStreams.delete(id);
      try { ws.handlers.onError(message); } catch (_) {}
      try { ws.handlers.onClose(1006, message, false); } catch (_) {}
    }
  }

  // Expose bridge API to the proxied iframe's runtime (same origin).
  const bridgeAPI = {
    get available() { return !!(currentTunnel && currentTunnel.isOpen()); },
    openWebSocket(opts, handlers) {
      if (!currentTunnel || !currentTunnel.isOpen()) throw new Error('P2P 通道未就绪');
      return currentTunnel.openWebSocket(opts, handlers);
    }
  };
  try { window.__p2pageBridge = bridgeAPI; } catch (_) {}

  // -------------------------------------------------------------------------
  // Session / signaling / WebRTC connection lifecycle
  // -------------------------------------------------------------------------
  async function ensureSWAndRegisterBridge(session) {
    await ensureSW();
    await registerBridgeWithSW(session);
  }

  async function requestSession() {
    let res;
    try {
      res = await fetch('/_p2page/api/session', {
        method: 'POST',
        credentials: 'same-origin',
        cache: 'no-store',
        headers: { 'X-P2Page-Request': '1' }
      });
    } catch (_) {
      const err = new Error('无法连接 P2Page 服务器，请检查网络');
      err.code = 'network';
      throw err;
    }
    let data = {};
    try { data = await res.json(); } catch (_) {}
    if (!res.ok) {
      const err = new Error(data.error || `无法创建连接会话 (${res.status})`);
      err.code = data.code || 'session_failed';
      if (data.login_url) err.loginUrl = data.login_url;
      throw err;
    }
    if (!data.ticket || !data.sid || !data.ws_url) {
      const err = new Error('服务器返回了无效的连接会话');
      err.code = 'session_failed';
      throw err;
    }
    return data;
  }

  function signalingURL(session, useResume) {
    const u = new URL(session.ws_url || '/_p2page/ws', location.href);
    u.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const q = new URLSearchParams();
    if (useResume) {
      q.set('sid', session.sid);
      q.set('resume', session.resume_token || '');
    } else {
      q.set('ticket', session.ticket);
    }
    u.search = q.toString();
    return u.href;
  }

  function openSignaling(session, useResume) {
    return new Promise((resolve, reject) => {
      let ws;
      try { ws = new WebSocket(signalingURL(session, useResume)); }
      catch (err) { reject(new Error('无法创建信令连接')); return; }
      let settled = false;
      const timer = setTimeout(() => {
        if (settled) return;
        settled = true;
        try { ws.close(); } catch (_) {}
        reject(new Error('连接信令服务器超时'));
      }, 12000);
      ws.onopen = () => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        ws.onopen = ws.onerror = ws.onclose = null;
        resolve(ws);
      };
      ws.onerror = () => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        reject(new Error('无法连接信令服务器'));
      };
      ws.onclose = (ev) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        reject(new Error('信令连接已关闭' + (ev && ev.code ? ` (${ev.code})` : '')));
      };
    });
  }

  function sendSignal(attempt, obj) {
    if (attempt.lost || attempt.done) return;
    if (attempt.ws && attempt.ws.readyState === 1) {
      try { attempt.ws.send(JSON.stringify(obj)); return; } catch (_) {}
    }
    if (attempt.signalQueue.length < 200) attempt.signalQueue.push(obj);
  }

  function flushSignals(attempt) {
    if (!attempt.ws || attempt.ws.readyState !== 1) return;
    const q = attempt.signalQueue;
    attempt.signalQueue = [];
    for (const item of q) {
      try { attempt.ws.send(JSON.stringify(item)); } catch (_) { break; }
    }
  }

  function sdpJSON(sd) {
    if (!sd) return null;
    return { type: sd.type, sdp: sd.sdp };
  }

  function handleSignalMessage(attempt, msg) {
    if (!msg || !msg.type || attempt.lost || attempt.done) return;
    switch (msg.type) {
      case 'answer': {
        const pc = attempt.pc;
        if (!pc || !msg.sdp) return;
        pc.setRemoteDescription(msg.sdp).then(() => {
          if (attempt.lost || attempt.done) return;
          attempt.remoteDescSet = true;
          const pending = attempt.pendingRemoteIce;
          attempt.pendingRemoteIce = [];
          for (const cand of pending) {
            pc.addIceCandidate(cand).catch(() => {});
          }
        }).catch((err) => {
          if (!attempt.lost) attempt.handleLost('WebRTC 协商失败：' + ((err && err.message) || '未知错误'));
        });
        return;
      }
      case 'ice': {
        if (!msg.candidate || !attempt.pc) return;
        if (!attempt.remoteDescSet) {
          attempt.pendingRemoteIce.push(msg.candidate);
          return;
        }
        attempt.pc.addIceCandidate(msg.candidate).catch(() => {});
        return;
      }
      case 'error':
      case 'client_offline': {
        if (!attempt.readySettled) {
          const message = msg.message || (msg.type === 'client_offline' ? '内网客户端已离线' : '信令错误');
          const err = new Error(message);
          err.code = msg.code || (msg.type === 'client_offline' ? 'client_offline' : 'signal');
          attemptFail(attempt, message, err.code);
        }
        return;
      }
      default:
        return;
    }
  }

  function attachWSHandlers(attempt, ws) {
    ws.onmessage = (ev) => {
      let msg;
      try { msg = JSON.parse(ev.data); } catch (_) { return; }
      handleSignalMessage(attempt, msg);
    };
    ws.onerror = () => {};
    ws.onclose = (ev) => {
      if (attempt.lost || attempt.done || pageClosing) return;
      const pc = attempt.pc;
      const p2pUp = attempt.tunnel && attempt.tunnel.isOpen() && pc &&
        (pc.connectionState === 'connected' || pc.connectionState === 'completed');
      if (p2pUp) {
        resumeSignaling(attempt);
      } else {
        attemptFail(attempt, ev && ev.code === 1000 ? '信令连接已关闭' : '信令连接中断', 'signaling');
      }
    };
  }

  function resumeSignaling(attempt) {
    if (attempt.lost || attempt.done || pageClosing || attempt.resuming) return;
    if (attempt.wsResumeAttempts >= 6) return;
    attempt.resuming = true;
    attempt.wsResumeAttempts++;
    const delay = Math.min(1000 * Math.pow(2, attempt.wsResumeAttempts - 1), 8000);
    attempt.wsResumeTimer = setTimeout(async () => {
      if (attempt.lost || attempt.done || pageClosing) return;
      try {
        const ws = await openSignaling(attempt.session, true);
        if (attempt.lost || attempt.done) { try { ws.close(); } catch (_) {} return; }
        attempt.ws = ws;
        attempt.resuming = false;
        attempt.wsResumeAttempts = 0;
        attachWSHandlers(attempt, ws);
        flushSignals(attempt);
      } catch (_) {
        attempt.resuming = false;
        resumeSignaling(attempt);
      }
    }, delay);
  }

  function attachPCHandlers(attempt, pc) {
    pc.onicecandidate = (e) => {
      if (attempt.lost || attempt.done || !e.candidate) return;
      sendSignal(attempt, {
        type: 'ice',
        candidate: e.candidate.toJSON ? e.candidate.toJSON() : e.candidate
      });
    };
    pc.onconnectionstatechange = () => {
      if (attempt.lost || attempt.done || attempt.epoch !== state.epoch) return;
      const st = pc.connectionState;
      if (st === 'connected') {
        if (attempt.lostTimer) { clearTimeout(attempt.lostTimer); attempt.lostTimer = null; }
        if (attempt.readySettled) {
          collectStats(attempt);
          if (!attempt.statsTimer) {
            attempt.statsTimer = setInterval(() => collectStats(attempt), 2000);
          }
        }
      } else if (st === 'disconnected') {
        if (attempt.readySettled) {
          setStatus('disconnected');
          if (!attempt.lostTimer) {
            attempt.lostTimer = setTimeout(() => {
              if (!attempt.lost && !attempt.done && (pc.connectionState === 'disconnected' || pc.connectionState === 'failed')) {
                attemptFail(attempt, 'P2P 连接中断', 'p2p');
              }
            }, 3500);
          }
        }
      } else if (st === 'failed') {
        attemptFail(attempt, 'P2P 连接失败', 'p2p');
      }
    };
  }

  function attemptFail(attempt, message, code) {
    if (!attempt || attempt.lost) return;
    attempt.lost = true;
    const wasReady = attempt.readySettled;
    cleanupAttempt(attempt);
    if (!wasReady) {
      attempt.readySettled = true;
      const err = new Error(message || '无法建立连接');
      err.code = code || '';
      attempt.rejectReady(err);
    }
    attempt.resolveLost({ message: message || '连接已断开', code: code || '' });
  }

  function cleanupAttempt(attempt) {
    if (!attempt || attempt.done) return;
    attempt.done = true;
    if (attempt.connectingTimer) { clearTimeout(attempt.connectingTimer); attempt.connectingTimer = null; }
    if (attempt.lostTimer) { clearTimeout(attempt.lostTimer); attempt.lostTimer = null; }
    if (attempt.statsTimer) { clearInterval(attempt.statsTimer); attempt.statsTimer = null; }
    if (attempt.wsResumeTimer) { clearTimeout(attempt.wsResumeTimer); attempt.wsResumeTimer = null; }
    const ws = attempt.ws;
    if (ws) {
      ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
      try { if (ws.readyState === 1) ws.send(JSON.stringify({ type: 'hangup' })); } catch (_) {}
      try { ws.close(); } catch (_) {}
      attempt.ws = null;
    }
    const tunnel = attempt.tunnel;
    attempt.tunnel = null;
    if (tunnel) tunnel.closeSilently();
    const pc = attempt.pc;
    if (pc) {
      pc.onicecandidate = null;
      pc.onconnectionstatechange = null;
      try { pc.close(); } catch (_) {}
      attempt.pc = null;
    }
    const dc = attempt.dc;
    if (dc) {
      dc.onopen = dc.onclose = dc.onerror = dc.onmessage = dc.onbufferedamountlow = null;
      attempt.dc = null;
    }
  }

  function startAttempt(session, epoch) {
    let resolveReady, rejectReady, resolveLost;
    const ready = new Promise((res, rej) => { resolveReady = res; rejectReady = rej; });
    const lost = new Promise((res) => { resolveLost = res; });
    const attempt = {
      session, epoch, pc: null, dc: null, ws: null, tunnel: null,
      done: false, lost: false, readySettled: false,
      remoteDescSet: false, pendingRemoteIce: [], signalQueue: [],
      connectingTimer: null, lostTimer: null, statsTimer: null, wsResumeTimer: null,
      wsResumeAttempts: 0, resuming: false,
      rejectReady, resolveLost
    };
    attempt.handleLost = (message, code) => attemptFail(attempt, message || 'P2P 连接已断开', code || 'p2p');
    attempt.forceClose = () => {
      if (attempt.lost) return;
      attempt.lost = true;
      const wasReady = attempt.readySettled;
      cleanupAttempt(attempt);
      if (!wasReady) {
        attempt.readySettled = true;
        const err = new Error('页面已关闭');
        err.code = 'closed';
        rejectReady(err);
      }
      resolveLost({ message: '页面已关闭', code: 'closed' });
    };

    (async () => {
      try {
        const ws = await openSignaling(session, false);
        if (attempt.lost || attempt.done) { try { ws.close(); } catch (_) {} return; }
        attempt.ws = ws;
        attachWSHandlers(attempt, ws);

        const pc = new RTCPeerConnection({
          iceServers: Array.isArray(session.ice_servers) ? session.ice_servers : [],
          bundlePolicy: 'max-bundle'
        });
        attempt.pc = pc;
        const dc = pc.createDataChannel('p2page', { ordered: true });
        dc.binaryType = 'arraybuffer';
        attempt.dc = dc;
        const tunnel = new Tunnel();
        attempt.tunnel = tunnel;
        tunnel.attach(pc, dc);
        tunnel.onClose = (message) => {
          if (!attempt.lost && !attempt.done) attemptFail(attempt, message || 'P2P 数据通道已关闭', 'p2p');
        };
        attachPCHandlers(attempt, pc);

        dc.addEventListener('open', () => {
          if (attempt.lost || attempt.done) return;
          if (!attempt.readySettled) {
            attempt.readySettled = true;
            if (attempt.connectingTimer) { clearTimeout(attempt.connectingTimer); attempt.connectingTimer = null; }
            resolveReady(tunnel);
          }
        });

        attempt.connectingTimer = setTimeout(() => {
          if (!attempt.readySettled && !attempt.lost) {
            attemptFail(attempt, 'WebRTC 连接超时，请检查网络或 STUN/TURN 配置', 'timeout');
          }
        }, 30000);

        const offer = await pc.createOffer();
        if (attempt.lost || attempt.done) return;
        await pc.setLocalDescription(offer);
        if (attempt.lost || attempt.done) return;
        sendSignal(attempt, { type: 'offer', sdp: sdpJSON(pc.localDescription) });
      } catch (err) {
        if (!attempt.lost) attemptFail(attempt, (err && err.message) || '无法建立 WebRTC 连接', 'webrtc');
      }
    })();

    return { attempt, ready, lost };
  }

  function applySessionMeta(session) {
    const app = (session && session.app) || {};
    const display = app.display_name || (app.appname ? `${app.appname}-${app.username || ''}` : '');
    state.appName = display || location.host;
    document.title = `${state.appName} · P2Page`;
    updateStatusUI();
  }

  function stripMarkerFromURLString(u) {
    try {
      const url = new URL(u, location.origin);
      if (!url.searchParams.has('__p2page_bridge')) return url.pathname + url.search + url.hash;
      const raw = url.search.slice(1);
      const kept = raw.split('&').filter((p) => !p.startsWith('__p2page_bridge='));
      return url.pathname + (kept.length ? '?' + kept.join('&') : '') + url.hash;
    } catch (_) {
      return u;
    }
  }

  function loadIframe() {
    const loc = new URL(location.href);
    const rawSearch = loc.search || '';
    const marker = '__p2page_bridge=' + encodeURIComponent(bridgeId);
    const search = rawSearch ? rawSearch + '&' + marker : '?' + marker;
    const target = loc.pathname + search + (loc.hash || '');
    state.waitingForFrameLoad = true;
    els.frame.src = target;
  }

  function syncTopURLFromFrame() {
    try {
      const childLoc = els.frame.contentWindow.location;
      if (!childLoc || childLoc.href === 'about:blank') return;
      if (childLoc.origin !== location.origin) return;
      history.replaceState(null, '', stripMarkerFromURLString(childLoc.pathname + childLoc.search + childLoc.hash));
    } catch (_) {}
  }

  function updateTabIconFromFrame() {
    try {
      const doc = els.frame.contentDocument;
      if (!doc) return;
      const links = Array.from(doc.querySelectorAll('link[rel]'));
      let chosen = '';
      for (const link of links) {
        const rels = (link.getAttribute('rel') || '').toLowerCase().split(/\s+/);
        if (!rels.includes('icon')) continue;
        const href = link.href || link.getAttribute('href');
        if (!href || href === 'about:blank') continue;
        chosen = href;
      }
      if (!chosen || !els.favicon) return;
      if (els.favicon.href === chosen) return;
      els.favicon.removeAttribute('type');
      els.favicon.href = chosen;
    } catch (_) {}
  }

  function observeFrameFavicon() {
    if (state.faviconObserver) {
      state.faviconObserver.disconnect();
      state.faviconObserver = null;
    }
    let doc;
    try { doc = els.frame.contentDocument; } catch (_) { return; }
    if (!doc) return;
    updateTabIconFromFrame();
    const target = doc.head || doc.documentElement;
    if (!target || typeof MutationObserver === 'undefined') return;
    const observer = new MutationObserver(() => {
      if (state.faviconTimer) clearTimeout(state.faviconTimer);
      state.faviconTimer = setTimeout(updateTabIconFromFrame, 40);
    });
    observer.observe(target, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ['href', 'rel', 'type']
    });
    state.faviconObserver = observer;
  }

  function delayForRetry(code, attemptNumber) {
    if (code === 'client_offline') return 3200;
    const base = Math.min(1000 * Math.pow(1.6, Math.max(0, attemptNumber - 1)), 5000);
    return Math.round(base + Math.random() * 400);
  }

  async function connectionLoop() {
    if (loopActive) return;
    loopActive = true;
    let retryCount = 0;
    while (!pageClosing) {
      const epoch = ++state.epoch;
      if (!state.session) {
        showOverlayLoading(retryCount === 0 ? '正在建立 P2P 连接' : '正在重新连接', retryCount === 0 ? '正在获取连接凭证…' : '正在重试连接内网客户端…');
        setStatus('connecting');
      } else if (!state.iframeLoaded) {
        showOverlayLoading('正在重新连接', '正在重新建立 P2P 通道…');
        setStatus('disconnected');
      } else {
        showOverlayLoading('正在重新连接', 'P2P 连接已断开，正在重新建立安全通道…');
        setStatus('disconnected');
      }

      try {
        await ensureSW();
        if (epoch !== state.epoch || pageClosing) break;
        if (!state.iframeLoaded) updateOverlayDetail('正在与内网客户端建立 WebRTC 连接…');
        const session = await requestSession();
        if (epoch !== state.epoch || pageClosing) break;
        state.session = session;
        applySessionMeta(session);
        await ensureSWAndRegisterBridge(session);
        if (epoch !== state.epoch || pageClosing) break;

        const started = startAttempt(session, epoch);
        state.activeAttempt = started.attempt;
        let tunnel;
        try {
          tunnel = await started.ready;
        } catch (err) {
          if (state.activeAttempt === started.attempt) state.activeAttempt = null;
          throw err;
        }
        if (epoch !== state.epoch || pageClosing) {
          started.attempt.handleLost('stale', 'stale');
          break;
        }
        currentTunnel = tunnel;
        state.tunnel = tunnel;
        retryCount = 0;
        state.stats = { mode: 'direct', rtt: null, sent: 0, recv: 0, localType: '', remoteType: '' };
        setStatus('direct');
        startStats(started.attempt);
        if (!state.iframeLoaded) {
          showOverlayLoading('正在加载应用', '正在通过 P2P 通道加载页面…');
          loadIframe();
        } else {
          hideOverlay();
          showToast('P2P 连接已恢复');
        }

        const loss = await started.lost;
        if (pageClosing) break;
        if (state.activeAttempt === started.attempt) state.activeAttempt = null;
        if (currentTunnel === tunnel) currentTunnel = null;
        if (state.tunnel === tunnel) state.tunnel = null;
        retryCount = 0;
        setStatus('disconnected');
        if (state.iframeLoaded) {
          showOverlayLoading('连接已断开', ((loss && loss.message) || 'P2P 连接已断开') + '，正在自动重连…');
        }
        await sleep(delayForRetry(loss && loss.code, 1));
      } catch (err) {
        if (pageClosing) break;
        if (epoch !== state.epoch) continue;
        state.activeAttempt = null;
        currentTunnel = null;
        state.tunnel = null;
        if (err && err.code === 'login_required') {
          state.fatal = true;
          setStatus('disconnected');
          showOverlayLogin('需要登录', '请登录 P2Page 账号后继续访问该私有应用。', err.loginUrl || '/login');
          loopActive = false;
          return;
        }
        retryCount++;
        setStatus('disconnected');
        const offline = err && err.code === 'client_offline';
        const title = offline ? '内网客户端离线' : (retryCount === 1 ? '连接暂时不可用' : '正在重新连接');
        const message = (err && err.message) || '无法建立 P2P 连接';
        showOverlayError(title, message + '，正在自动重试…');
        await sleep(delayForRetry(err && err.code, retryCount));
      }
    }
    loopActive = false;
  }

  function onPageHide() {
    if (pageClosing) return;
    pageClosing = true;
    if (state.faviconObserver) {
      state.faviconObserver.disconnect();
      state.faviconObserver = null;
    }
    if (state.faviconTimer) clearTimeout(state.faviconTimer);
    state.epoch++;
    if (state.activeAttempt) {
      try { state.activeAttempt.forceClose(); } catch (_) {}
      state.activeAttempt = null;
    }
    currentTunnel = null;
    try {
      const ctrl = navigator.serviceWorker && navigator.serviceWorker.controller;
      if (ctrl) ctrl.postMessage({ type: 'p2page-bridge-bye', bridgeId });
    } catch (_) {}
  }

  function bindStaticEvents() {
    els.frame.addEventListener('load', () => {
      if (state.waitingForFrameLoad) {
        state.waitingForFrameLoad = false;
        state.iframeLoaded = true;
        hideOverlay();
      }
      syncTopURLFromFrame();
      observeFrameFavicon();
    });
    window.addEventListener('message', (event) => {
      if (event.origin !== location.origin) return;
      const data = event.data;
      if (!data || data.source !== 'p2page-runtime' || data.type !== 'url') return;
      if (typeof data.url !== 'string' || !data.url.startsWith('/') || data.url.startsWith('//')) return;
      try { history.replaceState(null, '', data.url); } catch (_) {}
      updateTabIconFromFrame();
    });
    window.addEventListener('pagehide', onPageHide);
    window.addEventListener('pageshow', (event) => { if (event.persisted) location.reload(); });

    if (navigator.serviceWorker) {
      navigator.serviceWorker.addEventListener('message', onSWMessage);
      navigator.serviceWorker.addEventListener('controllerchange', () => {
        swReady = true;
        if (state.session) registerBridgeWithSW(state.session).catch(() => {});
      });
    }

    els.ovRetry.addEventListener('click', () => location.reload());
  }

  function boot() {
    els.frame = $('p2page-frame');
    els.favicon = $('p2page-favicon');
    els.overlay = $('p2page-overlay');
    els.ovTitle = $('p2page-ov-title');
    els.ovDetail = $('p2page-ov-detail');
    els.ovSpinner = $('p2page-ov-spinner');
    els.ovActions = $('p2page-ov-actions');
    els.ovRetry = $('p2page-ov-retry');
    els.ovLogin = $('p2page-ov-login');
    els.toast = $('p2page-toast');
    els.fab = $('p2page-fab');
    els.fabLabel = $('p2page-fab-label');
    els.fabRtt = $('p2page-fab-rtt');
    els.panel = $('p2page-panel');
    els.panelScrim = $('p2page-panel-scrim');
    els.panelStatus = $('p2page-panel-status');
    els.panelMode = $('p2page-panel-mode');
    els.panelRtt = $('p2page-panel-rtt');
    els.panelTraffic = $('p2page-panel-traffic');
    els.panelApp = $('p2page-panel-app');
    els.btnRefresh = $('p2page-btn-refresh');
    els.btnReconnect = $('p2page-btn-reconnect');
    initFloatingUI();
    bindStaticEvents();
    updateStatusUI();
    connectionLoop();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
