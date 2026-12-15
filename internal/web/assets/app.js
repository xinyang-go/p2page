/* P2Page dashboard single-page application (vanilla JS, no build step). */
(() => {
  'use strict';

  // -------------------------------------------------------------------------
  // Icons & tiny helpers
  // -------------------------------------------------------------------------
  const ICONS = {
    dashboard: 'M3 13h8V3H3v10zm0 8h8v-6H3v6zm10 0h8V11h-8v10zm0-18v6h8V3h-8z',
    apps: 'M4 8h4V4H4v4zm6 12h4v-4h-4v4zm-6 0h4v-4H4v4zm0-6h4v-4H4v4zm6 0h4v-4h-4v4zm6-10v4h4V4h-4zm-6 4h4V4h-4v4zm6 6h4v-4h-4v4zm0 6h4v-4h-4v4z',
    server: 'M20 18c1.1 0 2-.9 2-2V6c0-1.1-.9-2-2-2H4c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2H0v2h24v-2h-4zM4 6h16v10H4V6z',
    key: 'M12.65 10C11.83 7.67 9.61 6 7 6c-3.31 0-6 2.69-6 6s2.69 6 6 6c2.61 0 4.83-1.67 5.65-4H17v4h4v-4h2v-4H12.65zM7 14c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2z',
    users: 'M16 11c1.66 0 2.99-1.34 2.99-3S17.66 5 16 5c-1.66 0-3 1.34-3 3s1.34 3 3 3zm-8 0c1.66 0 2.99-1.34 2.99-3S9.66 5 8 5C6.34 5 5 6.34 5 8s1.34 3 3 3zm0 2c-2.33 0-7 1.17-7 3.5V19h14v-2.5c0-2.33-4.67-3.5-7-3.5zm8 0c-.29 0-.62.02-.97.05 1.16.84 1.97 1.97 1.97 3.45V19h6v-2.5c0-2.33-4.67-3.5-7-3.5z',
    settings: 'M19.14 12.94c.04-.3.06-.61.06-.94 0-.32-.02-.64-.07-.94l2.03-1.58c.18-.14.23-.41.12-.61l-1.92-3.32c-.12-.22-.37-.29-.59-.22l-2.39.96c-.5-.38-1.03-.7-1.62-.94l-.36-2.54c-.04-.24-.24-.41-.48-.41h-3.84c-.24 0-.43.17-.47.41l-.36 2.54c-.59.24-1.13.57-1.62.94l-2.39-.96c-.22-.08-.47 0-.59.22L2.74 8.87c-.12.21-.08.47.12.61l2.03 1.58c-.05.3-.09.63-.09.94s.02.64.07.94l-2.03 1.58c-.18.14-.23.41-.12.61l1.92 3.32c.12.22.37.29.59.22l2.39-.96c.5.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54c.59-.24 1.13-.56 1.62-.94l2.39.96c.22.08.47 0 .59-.22l1.92-3.32c.12-.22.07-.47-.12-.61l-2.01-1.58zM12 15.6c-1.98 0-3.6-1.62-3.6-3.6s1.62-3.6 3.6-3.6 3.6 1.62 3.6 3.6-1.62 3.6-3.6 3.6z',
    account: 'M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z',
    logout: 'M17 7l-1.41 1.41L18.17 11H8v2h10.17l-2.58 2.58L17 17l5-5zM4 5h8V3H4c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h8v-2H4V5z',
    add: 'M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6v2z',
    edit: 'M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04c.39-.39.39-1.02 0-1.41l-2.34-2.34c-.39-.39-1.02-.39-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z',
    delete: 'M6 19c0 1.1.9 2 2 2h8c1.1 0 2-.9 2-2V7H6v12zM19 4h-3.5l-1-1h-5l-1 1H5v2h14V4z',
    copy: 'M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z',
    refresh: 'M17.65 6.35C16.2 4.9 14.21 4 12 4c-4.42 0-7.99 3.58-7.99 8s3.57 8 7.99 8c3.73 0 6.84-2.55 7.73-6h-2.08c-.82 2.33-3.04 4-5.65 4-3.31 0-6-2.69-6-6s2.69-6 6-6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35z',
    close: 'M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z',
    public: 'M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm-1 17.93c-3.95-.49-7-3.85-7-7.93 0-.62.08-1.21.21-1.79L9 15v1c0 1.1.9 2 2 2v1.93zm6.9-2.54c-.26-.81-1-1.39-1.9-1.39h-1v-3c0-.55-.45-1-1-1H8v-2h2c.55 0 1-.45 1-1V7h2c1.1 0 2-.9 2-2v-.41c2.93 1.19 5 4.06 5 7.41 0 2.08-.8 3.97-2.1 5.39z',
    lock: 'M18 8h-1V6c0-2.76-2.24-5-5-5S7 3.24 7 6v2H6c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V10c0-1.1-.9-2-2-2zm-6 9c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2zm3.1-9H8.9V6c0-1.71 1.39-3.1 3.1-3.1s3.1 1.39 3.1 3.1v2z',
    menu: 'M3 18h18v-2H3v2zm0-5h18v-2H3v2zm0-7v2h18V6H3z',
    open: 'M19 19H5V5h7V3H5c-1.11 0-2 .9-2 2v14c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2v-7h-2v7zM14 3v2h3.59l-9.83 9.83 1.41 1.41L19 6.41V10h2V3h-7z',
    check: 'M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z',
    search: 'M15.5 14h-.79l-.28-.27A6.471 6.471 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14z',
    block: 'M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zM4 12c0-4.42 3.58-8 8-8 1.85 0 3.55.63 4.9 1.69L5.69 16.9C4.63 15.55 4 13.85 4 12zm8 8c-1.85 0-3.55-.63-4.9-1.69L18.31 7.1C19.37 8.45 20 10.15 20 12c0 4.42-3.58 8-8 8z',
    link: 'M3.9 12c0-1.71 1.39-3.1 3.1-3.1h4V7H7c-2.76 0-5 2.24-5 5s2.24 5 5 5h4v-1.9H7c-1.71 0-3.1-1.39-3.1-3.1zM8 13h8v-2H8v2zm9-6h-4v1.9h4c1.71 0 3.1 1.39 3.1 3.1s-1.39 3.1-3.1 3.1h-4V17h4c2.76 0 5-2.24 5-5s-2.24-5-5-5z',
    warning: 'M1 21h22L12 2 1 21zm12-3h-2v-2h2v2zm0-4h-2v-4h2v4z',
    arrow: 'M12 4l-1.41 1.41L16.17 11H4v2h12.17l-5.58 5.59L12 20l8-8z'
  };

  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));
  const esc = (v) => String(v == null ? '' : v).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const icon = (name, cls = '') => `<svg class="icon ${cls}" viewBox="0 0 24 24" aria-hidden="true"><path d="${ICONS[name] || ICONS.info || ICONS.apps}"/></svg>`;
  const logoMark = `<svg viewBox="0 0 48 48" width="22" height="22" fill="none" aria-hidden="true"><circle cx="14" cy="24" r="6" fill="currentColor"/><circle cx="34" cy="13" r="5" fill="currentColor" opacity=".86"/><circle cx="34" cy="35" r="5" fill="currentColor" opacity=".86"/><path d="M19 21.5 29.5 15M19 26.5l10.5 6.5" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/></svg>`;
  const spinnerHTML = '<div class="spinner" aria-hidden="true"></div>';

  const state = {
    config: null,
    me: null,
    meta: null,
    clients: [],
    apps: [],
    invites: [],
    users: [],
    settings: null,
    renderSeq: 0
  };
  let modalState = null;
  let presenceTimer = null;
  let unauthorizedLock = false;

  function fmtDate(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  }
  function fmtDateTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    return `${fmtDate(iso)} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  }
  function initialOf(name) {
    const s = String(name || '?').trim();
    return s ? s.charAt(0).toUpperCase() : '?';
  }
  function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

  function toast(message, type = '') {
    const root = $('#toast-root');
    if (!root) return;
    const el = document.createElement('div');
    el.className = `toast-item ${type}`;
    el.textContent = message;
    root.appendChild(el);
    setTimeout(() => { el.remove(); }, 3600);
  }

  async function copyText(text) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.className = 'clipboard-helper';
        document.body.appendChild(ta);
        ta.select();
        const ok = document.execCommand('copy');
        ta.remove();
        if (!ok) throw new Error('copy failed');
      }
      toast('已复制到剪贴板', 'success');
    } catch (_) {
      toast('复制失败，请手动选择文本复制', 'error');
    }
  }
  function bindCopyButtons(root) {
    $$('[data-copy]', root).forEach((btn) => {
      btn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        copyText(btn.dataset.copy || '');
      });
    });
  }

  // -------------------------------------------------------------------------
  // API layer
  // -------------------------------------------------------------------------
  function handleUnauthorized() {
    state.me = null;
    state.meta = null;
    if (location.pathname.startsWith('/login') || location.pathname.startsWith('/register')) return;
    if (unauthorizedLock) return;
    unauthorizedLock = true;
    const next = location.pathname + location.search;
    navigate('/login?next=' + encodeURIComponent(next), true).finally(() => { setTimeout(() => { unauthorizedLock = false; }, 500); });
  }

  async function api(method, path, body) {
    const headers = { 'X-P2Page-Request': '1' };
    const opts = { method, credentials: 'same-origin', cache: 'no-store', headers };
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    let res;
    try {
      res = await fetch(path, opts);
    } catch (_) {
      throw new Error('网络连接失败，请检查网络后重试');
    }
    let data = null;
    const text = await res.text();
    if (text) { try { data = JSON.parse(text); } catch (_) { data = null; } }
    if (!res.ok) {
      const err = new Error((data && data.error) || `请求失败 (${res.status})`);
      err.status = res.status;
      err.code = data && data.code;
      if (res.status === 401 && state.me && !path.startsWith('/api/login') && !path.startsWith('/api/register')) {
        handleUnauthorized();
      }
      throw err;
    }
    return data || {};
  }

  async function fetchMe() {
    try {
      const data = await api('GET', '/api/me');
      state.me = data.user;
    } catch (_) {
      state.me = null;
    }
  }
  async function fetchMeta() {
    if (!state.me) { state.meta = null; return; }
    const data = await api('GET', '/api/meta');
    state.meta = data;
    if (data.user) state.me = data.user;
  }

  function isSafeNext(next) {
    if (!next) return false;
    try {
      const u = new URL(next, location.origin);
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return false;
      const domain = (state.config && state.config.domain) || '';
      const host = u.hostname.toLowerCase();
      if (host === location.hostname.toLowerCase()) return true;
      if (host === domain || (domain && host.endsWith('.' + domain))) return true;
      return false;
    } catch (_) {
      return false;
    }
  }

  // -------------------------------------------------------------------------
  // Modal system
  // -------------------------------------------------------------------------
  function closeModal() {
    if (!modalState) return;
    const s = modalState;
    modalState = null;
    if (s.onKey) document.removeEventListener('keydown', s.onKey);
    s.wrap.remove();
    if (typeof s.onClose === 'function') {
      try { s.onClose(); } catch (_) {}
    }
  }
  let modalCloseReason = null;

  function openModal(opts) {
    const { title, bodyHTML = '', buttons = [], onSubmit = null, wide = false, onClose = null } = opts;
    closeModal();
    modalCloseReason = null;
    const root = $('#modal-root');
    const wrap = document.createElement('div');
    wrap.className = 'modal-backdrop';
    const buttonsHTML = buttons.map((b, i) => `<button type="${b.type || 'button'}" class="btn ${b.className || 'btn-text'}" data-btn-index="${i}">${b.icon ? icon(b.icon, 'icon-sm') : ''}${esc(b.label)}</button>`).join('');
    wrap.innerHTML = `<div class="modal-card ${wide ? 'wide' : ''}" role="dialog" aria-modal="true" aria-label="${esc(title)}">
      <div class="modal-head"><h2>${esc(title)}</h2><button type="button" class="btn-icon" data-modal-close aria-label="关闭">${icon('close')}</button></div>
      <form class="modal-form" novalidate>
        <div class="modal-body">${bodyHTML}<div class="form-error modal-error" role="alert"></div></div>
        <div class="modal-actions">${buttonsHTML}</div>
      </form>
    </div>`;
    root.appendChild(wrap);
    const form = $('form', wrap);
    const errEl = $('.modal-error', wrap);
    let busy = false;
    let settled = false;
    const helpers = {
      form,
      modal: $('.modal-card', wrap),
      close: () => closeModal(),
      setError(message) {
        errEl.textContent = message || '';
        errEl.classList.toggle('show', !!message);
        if (message) { try { errEl.scrollIntoView({ block: 'nearest' }); } catch (_) {} }
      },
      setBusy(v) {
        busy = v;
        $$('button', wrap).forEach((b) => { b.disabled = v; });
      }
    };
    const doClose = () => {
      if (busy) return;
      if (!settled) { settled = true; modalCloseReason = { cancelled: true }; }
      closeModal();
    };
    const s = {
      wrap, helpers,
      onKey: (e) => { if (e.key === 'Escape') { e.preventDefault(); doClose(); } }
    };
    const wrappedOnClose = () => {
      if (!settled) { settled = true; modalCloseReason = { cancelled: true }; }
      if (typeof onClose === 'function') onClose();
    };
    s.onClose = wrappedOnClose;
    modalState = s;
    document.addEventListener('keydown', s.onKey);
    wrap.addEventListener('pointerdown', (e) => { if (e.target === wrap) doClose(); });
    $('[data-modal-close]', wrap).addEventListener('click', doClose);
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (busy) return;
      helpers.setError('');
      if (!onSubmit) { settled = true; closeModal(); return; }
      helpers.setBusy(true);
      try {
        const ret = await onSubmit(form, helpers);
        settled = true;
        modalCloseReason = { ok: true, ret };
        closeModal();
        if (typeof ret === 'function') ret();
      } catch (err) {
        helpers.setBusy(false);
        helpers.setError((err && err.message) || '操作失败，请稍后再试');
      }
    });
    $$('[data-btn-index]', wrap).forEach((btn) => {
      const def = buttons[Number(btn.dataset.btnIndex)];
      if (!def || def.type === 'submit') return;
      btn.addEventListener('click', async (e) => {
        if (busy) return;
        helpers.setError('');
        if (def.onClick) {
          try {
            const ret = await def.onClick(e, form, helpers);
            if (ret === false) return;
          } catch (err) {
            helpers.setError((err && err.message) || '操作失败');
            return;
          }
        }
        if (def.close === false) return;
        settled = true;
        modalCloseReason = { ok: true, cancelledAction: true };
        closeModal();
      });
    });
    bindCopyButtons(wrap);
    setTimeout(() => {
      const first = $('.modal-body input:not([type=hidden]):not([disabled]), .modal-body select, .modal-body textarea', wrap);
      if (first) { try { first.focus(); } catch (_) {} }
    }, 40);
    return helpers;
  }

  function openInfoModal({ title, bodyHTML, buttons, wide = false, onClose = null }) {
    const bs = buttons && buttons.length ? buttons : [{ label: '关闭', className: 'btn-primary' }];
    const helpers = openModal({ title, bodyHTML, buttons: bs, wide, onClose });
    bindCopyButtons(helpers.modal);
    return helpers;
  }

  function confirmDialog({ title, message, confirmLabel = '确认', danger = false, extraHTML = '' }) {
    return new Promise((resolve) => {
      let answered = false;
      openModal({
        title,
        bodyHTML: `<p>${esc(message)}</p>${extraHTML}`,
        buttons: [
          { label: '取消', className: 'btn-text' },
          {
            label: confirmLabel, className: danger ? 'btn-danger' : 'btn-primary',
            onClick: async () => { answered = true; resolve(true); }
          }
        ],
        onClose: () => { if (!answered) resolve(false); }
      });
    });
  }

  // -------------------------------------------------------------------------
  // ICE server editor
  // -------------------------------------------------------------------------
  function iceRowHTML(entry = {}) {
    const urls = Array.isArray(entry.urls) ? entry.urls.join('\n') : '';
    return `<div class="ice-row">
      <div class="ice-row-head"><span>ICE 服务器</span><button type="button" class="btn-icon sm danger" data-ice-remove title="移除">${icon('delete', 'icon-sm')}</button></div>
      <div class="field">
        <label>服务器地址</label>
        <textarea class="textarea mono ice-urls" rows="2" placeholder="stun:stun.cloudflare.com:3478&#10;turn:turn.example.com:3478?transport=udp">${esc(urls)}</textarea>
        <span class="hint">每行或用逗号分隔一个地址，支持 stun:、stuns:、turn:、turns:。</span>
      </div>
      <div class="two-col">
        <div class="field"><label>TURN 用户名</label><input class="input ice-username" value="${esc(entry.username || '')}" autocomplete="off" placeholder="STUN 可留空"></div>
        <div class="field"><label>TURN 凭据</label><input class="input ice-credential" value="${esc(entry.credential || '')}" autocomplete="off" placeholder="STUN 可留空"></div>
      </div>
    </div>`;
  }

  function iceEditorHTML(list, noteHTML) {
    const rows = (Array.isArray(list) ? list : []).map((e) => iceRowHTML(e)).join('');
    return `<div class="ice-editor-wrap">
      ${noteHTML ? `<div class="form-note">${noteHTML}</div>` : ''}
      <div class="ice-list">${rows}</div>
      <div class="ice-empty" ${rows ? 'hidden' : ''}>尚未配置 ICE 服务器，将回退到全局默认配置。</div>
      <div><button type="button" class="btn btn-tonal btn-sm" data-ice-add>${icon('add', 'icon-sm')} 添加 ICE 服务器</button></div>
    </div>`;
  }

  function bindIceEditor(root) {
    const wrap = $('.ice-editor-wrap', root);
    if (!wrap) return;
    const list = $('.ice-list', wrap);
    const empty = $('.ice-empty', wrap);
    const syncEmpty = () => { if (empty) empty.hidden = list.children.length > 0; };
    wrap.addEventListener('click', (e) => {
      const add = e.target.closest('[data-ice-add]');
      if (add) {
        e.preventDefault();
        list.insertAdjacentHTML('beforeend', iceRowHTML({}));
        syncEmpty();
        const rows = $$('.ice-row', list);
        const ta = rows.length ? $('.ice-urls', rows[rows.length - 1]) : null;
        if (ta) ta.focus();
        return;
      }
      const rm = e.target.closest('[data-ice-remove]');
      if (rm) {
        e.preventDefault();
        const row = rm.closest('.ice-row');
        if (row) row.remove();
        syncEmpty();
      }
    });
    syncEmpty();
  }

  function readIceEditor(root) {
    const list = $('.ice-list', root);
    if (!list) return [];
    const out = [];
    $$('.ice-row', list).forEach((row) => {
      const urls = ($('.ice-urls', row)?.value || '').split(/[,\n]+/).map((s) => s.trim()).filter(Boolean);
      const username = ($('.ice-username', row)?.value || '').trim();
      const credential = ($('.ice-credential', row)?.value || '').trim();
      if (!urls.length && !username && !credential) return;
      const entry = { urls };
      if (username) entry.username = username;
      if (credential) entry.credential = credential;
      out.push(entry);
    });
    return out;
  }

  function iceSummaryText(list) {
    if (!Array.isArray(list) || !list.length) return '无';
    const urls = [];
    list.forEach((s) => { (s.urls || []).forEach((u) => urls.push(u)); });
    return urls.join('，');
  }

  function availableIceInfo() {
    if (state.meta) return { list: state.meta.default_ice_servers || [], builtin: state.meta.builtin_ice_servers || [] };
    return { list: [], builtin: [] };
  }

  // -------------------------------------------------------------------------
  // Routing & shell
  // -------------------------------------------------------------------------
  async function navigate(url, replace = false) {
    try {
      if (replace) history.replaceState(null, '', url);
      else history.pushState(null, '', url);
    } catch (_) { location.href = url; return; }
    await render();
    window.scrollTo(0, 0);
  }

  document.addEventListener('click', (e) => {
    const a = e.target.closest('a[data-link]');
    if (!a) return;
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target === '_blank') return;
    const href = a.getAttribute('href');
    if (!href || href.startsWith('http') || href.startsWith('//')) return;
    e.preventDefault();
    navigate(href);
  });
  window.addEventListener('popstate', () => { render(); });

  function stopPresencePolling() {
    if (presenceTimer) { clearInterval(presenceTimer); presenceTimer = null; }
  }
  function updatePresenceDom(clients) {
    const map = new Map(clients.map((c) => [c.id, c]));
    $$('[data-client-presence]').forEach((el) => {
      const c = map.get(Number(el.dataset.clientPresence));
      if (!c) return;
      const online = c.online && c.enabled;
      el.className = `chip ${!c.enabled ? 'neutral' : (online ? 'success online' : 'neutral')}`;
      el.innerHTML = `<span class="dot"></span>${!c.enabled ? '已停用' : (online ? '在线' : '离线')}`;
    });
    $$('[data-app-client-presence]').forEach((el) => {
      const c = map.get(Number(el.dataset.appClientPresence));
      if (!c) return;
      const online = c.online && c.enabled;
      el.className = `chip ${!c.enabled ? 'neutral' : (online ? 'success online' : 'neutral')}`;
      el.innerHTML = `<span class="dot"></span>${!c.enabled ? '已停用' : (online ? '在线' : '离线')}`;
    });
  }
  function startPresencePolling() {
    stopPresencePolling();
    presenceTimer = setInterval(async () => {
      if (!state.me || document.hidden) return;
      try {
        const data = await api('GET', '/api/clients');
        state.clients = data.clients || [];
        updatePresenceDom(state.clients);
      } catch (_) {}
    }, 5000);
  }

  function navLink(href, iconName, label, active, activeKey) {
    const isActive = active === activeKey;
    return `<a class="nav-item ${isActive ? 'active' : ''}" href="${href}" data-link>${icon(iconName)}<span>${label}</span></a>`;
  }

  function shellHTML(title, content, active) {
    const me = state.me;
    const adminNav = me.is_admin ? `
      <div class="nav-section">管理员</div>
      ${navLink('/admin/invites', 'key', '邀请码', active, 'invites')}
      ${navLink('/admin/users', 'users', '用户管理', active, 'users')}
      ${navLink('/admin/settings', 'settings', 'STUN / TURN 默认', active, 'settings')}
    ` : '';
    return `
      <header class="topbar">
        <button class="btn-icon menu-btn" id="menu-btn" aria-label="打开导航">${icon('menu')}</button>
        <a class="topbar-brand" href="/" data-link><span class="brand-mark-sm">${logoMark}</span><span class="brand-text">P2Page</span></a>
        <div class="topbar-title">${esc(title)}</div>
        <a class="btn btn-tonal btn-sm topbar-account" href="/account" data-link title="账户设置"><span class="avatar" style="width:26px;height:26px;font-size:12px">${esc(initialOf(me.display_name))}</span><span class="account-name">${esc(me.display_name)}</span>${me.is_admin ? '<span class="chip info account-role" style="padding:1px 7px;font-size:10.5px">管理员</span>' : ''}</a>
      </header>
      <aside class="drawer" id="drawer">
        <div class="drawer-head-mobile"><span>P2Page</span><button class="btn-icon" id="drawer-close" aria-label="关闭导航">${icon('close')}</button></div>
        <div class="nav-section">工作台</div>
        ${navLink('/', 'dashboard', '概览', active, 'overview')}
        ${navLink('/apps', 'apps', '上游应用', active, 'apps')}
        ${navLink('/clients', 'server', '内网客户端', active, 'clients')}
        ${adminNav}
        <div class="drawer-spacer"></div>
        <div class="drawer-footer">
          ${navLink('/account', 'account', '账户设置', active, 'account')}
          <button class="nav-item" id="logout-btn" type="button">${icon('logout')}<span>退出登录</span></button>
        </div>
      </aside>
      <div class="drawer-scrim" id="drawer-scrim"></div>
      <main class="main"><div class="page" id="page-root">${content}</div></main>
    `;
  }

  function bindShell() {
    const drawer = $('#drawer');
    const scrim = $('#drawer-scrim');
    const closeDrawer = () => { if (drawer) drawer.classList.remove('open'); if (scrim) scrim.classList.remove('open'); };
    const menuBtn = $('#menu-btn');
    if (menuBtn) menuBtn.addEventListener('click', () => { drawer.classList.add('open'); scrim.classList.add('open'); });
    const closeBtn = $('#drawer-close');
    if (closeBtn) closeBtn.addEventListener('click', closeDrawer);
    if (scrim) scrim.addEventListener('click', closeDrawer);
    if (drawer) $$('a', drawer).forEach((a) => a.addEventListener('click', closeDrawer));
    const logout = $('#logout-btn');
    if (logout) logout.addEventListener('click', async () => {
      logout.disabled = true;
      try { await api('POST', '/api/logout'); } catch (_) {}
      state.me = null; state.meta = null;
      stopPresencePolling();
      closeDrawer();
      await navigate('/login', true);
    });
  }

  function pageHeadHTML(title, desc, actionsHTML = '') {
    return `<div class="page-head"><div><h1>${esc(title)}</h1><p class="desc">${desc || ''}</p></div><div class="page-actions">${actionsHTML || ''}</div></div>`;
  }

  // -------------------------------------------------------------------------
  // Auth pages
  // -------------------------------------------------------------------------
  function authHeroHTML() {
    return `<section class="auth-hero">
      <div class="auth-brand"><span class="brand-mark-sm">${logoMark}</span><span>P2Page</span></div>
      <div class="auth-hero-body">
        <h1>把内网应用<br>安全地带到公网</h1>
        <p>浏览器与内网客户端通过 WebRTC 端到端直连，应用数据不再经过公网服务器中转。</p>
        <ul class="auth-points">
          <li>${icon('check', 'icon-sm')}<span>点对点直连，支持 TURN 转发兜底</span></li>
          <li>${icon('check', 'icon-sm')}<span>独立应用域名，公开或登录后访问</span></li>
          <li>${icon('check', 'icon-sm')}<span>邀请码注册制，客户端 Token 随时轮换</span></li>
        </ul>
      </div>
      <div class="auth-hero-foot">P2Page · 内网应用 P2P 反向代理</div>
    </section>`;
  }

  function registerURL(extra = {}) {
    const q = new URLSearchParams();
    Object.entries(extra).forEach(([k, v]) => { if (v) q.set(k, v); });
    const s = q.toString();
    return '/register' + (s ? '?' + s : '');
  }
  function loginURL(extra = {}) {
    const q = new URLSearchParams();
    Object.entries(extra).forEach(([k, v]) => { if (v) q.set(k, v); });
    const s = q.toString();
    return '/login' + (s ? '?' + s : '');
  }

  async function renderAuth(mode) {
    stopPresencePolling();
    const params = new URLSearchParams(location.search);
    const next = params.get('next') || '';
    const invite = params.get('invite') || '';
    const appEl = $('#app');
    appEl.hidden = false;
    if (mode === 'login') {
      appEl.innerHTML = `<div class="auth-page">${authHeroHTML()}
        <section class="auth-panel"><div class="auth-card">
          <div class="auth-mobile-brand"><span class="brand-mark-sm" style="width:38px;height:38px;border-radius:12px;display:grid;place-items:center;background:linear-gradient(145deg,#0b57d0,#0095a8);color:#fff">${logoMark}</span>P2Page</div>
          <h2>欢迎回来</h2>
          <p class="sub">登录 P2Page 控制台，管理你的内网应用与客户端。</p>
          <div id="auth-alert" class="auth-alert" hidden></div>
          <form id="login-form" class="auth-form" novalidate>
            <div class="field"><label for="login-username">用户名</label><input id="login-username" class="input" name="username" autocomplete="username" required autofocus placeholder="仅字母和数字"></div>
            <div class="field"><label for="login-password">密码</label><input id="login-password" class="input" name="password" type="password" autocomplete="current-password" required placeholder="输入密码"></div>
            <button id="login-submit" class="btn btn-primary" type="submit">登录</button>
          </form>
          <div class="auth-switch">还没有账号？<a href="${registerURL({ next })}" data-link>使用邀请码注册</a></div>
        </div></section>
      </div>`;
      $('#login-form').addEventListener('submit', async (e) => {
        e.preventDefault();
        const form = e.target;
        const alertEl = $('#auth-alert');
        const btn = $('#login-submit');
        const username = form.username.value.trim();
        const password = form.password.value;
        alertEl.hidden = true;
        if (!username || !password) { alertEl.textContent = '请输入用户名和密码'; alertEl.hidden = false; return; }
        btn.disabled = true; btn.textContent = '正在登录…';
        try {
          const data = await api('POST', '/api/login', { username, password });
          state.me = data.user;
          await fetchMeta();
          if (next && isSafeNext(next)) { location.href = next; return; }
          await navigate('/', true);
        } catch (err) {
          alertEl.textContent = err.message || '登录失败';
          alertEl.hidden = false;
          btn.disabled = false; btn.textContent = '登录';
        }
      });
    } else {
      appEl.innerHTML = `<div class="auth-page">${authHeroHTML()}
        <section class="auth-panel"><div class="auth-card">
          <div class="auth-mobile-brand"><span class="brand-mark-sm" style="width:38px;height:38px;border-radius:12px;display:grid;place-items:center;background:linear-gradient(145deg,#0b57d0,#0095a8);color:#fff">${logoMark}</span>P2Page</div>
          <h2>创建账号</h2>
          <p class="sub">P2Page 采用邀请码注册，请输入管理员提供的邀请码。</p>
          <div id="auth-alert" class="auth-alert" hidden></div>
          <form id="register-form" class="auth-form" novalidate>
            <div class="field"><label for="reg-invite">邀请码</label><input id="reg-invite" class="input mono" name="invite_code" value="${esc(invite)}" autocomplete="off" required placeholder="P2P-XXXX-XXXX-XXXX-XXXX"></div>
            <div class="field"><label for="reg-username">用户名</label><input id="reg-username" class="input" name="username" autocomplete="username" required placeholder="仅字母和数字，例如 alice"><span class="hint">用户名会出现在应用域名中，只能包含字母和数字。</span></div>
            <div class="field"><label for="reg-display">显示名称</label><input id="reg-display" class="input" name="display_name" autocomplete="nickname" required placeholder="例如：小明的 NAS"><span class="hint">可自由输入，用于界面显示。</span></div>
            <div class="field"><label for="reg-password">密码</label><input id="reg-password" class="input" name="password" type="password" autocomplete="new-password" required placeholder="至少 8 位"></div>
            <div class="field"><label for="reg-password2">确认密码</label><input id="reg-password2" class="input" name="password2" type="password" autocomplete="new-password" required placeholder="再次输入密码"></div>
            <button id="register-submit" class="btn btn-primary" type="submit">注册并登录</button>
          </form>
          <div class="auth-switch">已有账号？<a href="${loginURL({ next })}" data-link>返回登录</a></div>
        </div></section>
      </div>`;
      $('#register-form').addEventListener('submit', async (e) => {
        e.preventDefault();
        const form = e.target;
        const alertEl = $('#auth-alert');
        const btn = $('#register-submit');
        const showErr = (m) => { alertEl.textContent = m; alertEl.hidden = false; };
        alertEl.hidden = true;
        const inviteCode = form.invite_code.value.trim();
        const username = form.username.value.trim();
        const displayName = form.display_name.value.trim();
        const password = form.password.value;
        const password2 = form.password2.value;
        if (!inviteCode) return showErr('请输入邀请码');
        if (!/^[A-Za-z0-9]{1,32}$/.test(username)) return showErr('用户名只能由字母和数字组成（1-32 位）');
        if (!displayName) return showErr('请输入显示名称');
        if (password.length < 8) return showErr('密码长度至少为 8 位');
        if (password !== password2) return showErr('两次输入的密码不一致');
        btn.disabled = true; btn.textContent = '正在注册…';
        try {
          const data = await api('POST', '/api/register', { invite_code: inviteCode, username, display_name: displayName, password });
          state.me = data.user;
          await fetchMeta();
          if (next && isSafeNext(next)) { location.href = next; return; }
          await navigate('/', true);
        } catch (err) {
          showErr(err.message || '注册失败');
          btn.disabled = false; btn.textContent = '注册并登录';
        }
      });
    }
  }

  // -------------------------------------------------------------------------
  // Overview page
  // -------------------------------------------------------------------------
  function renderOverviewHTML() {
    const apps = state.apps;
    const clients = state.clients;
    const onlineClients = clients.filter((c) => c.online && c.enabled).length;
    const publicApps = apps.filter((a) => a.is_public).length;
    const privateApps = apps.length - publicApps;
    const appCards = apps.slice(0, 5).map((app) => `
      <div class="mini-app">
        <div class="app-tile">${esc(initialOf(app.display_name))}</div>
        <div class="mini-app-main">
          <div class="mini-app-name">${esc(app.display_name)} <span class="chip ${app.is_public ? 'info' : 'neutral'}" style="margin-left:4px">${app.is_public ? '公开' : '私有'}</span></div>
          <div class="mini-app-url">${esc(app.app_url)}</div>
        </div>
        <button class="btn-icon sm" type="button" data-copy="${esc(app.app_url)}" title="复制链接">${icon('copy', 'icon-sm')}</button>
        <a class="btn-icon sm" href="${esc(app.app_url)}" target="_blank" rel="noopener" title="打开应用">${icon('open', 'icon-sm')}</a>
      </div>`).join('');
    const quickStart = `
      <ol class="steps">
        <li><span class="step-num">1</span><div class="step-body"><strong>添加内网客户端</strong><br>在「内网客户端」创建客户端并复制随机 Token。</div></li>
        <li><span class="step-num">2</span><div class="step-body"><strong>在内网机器运行客户端</strong><br><code class="mono">p2page-client --server ${esc(apiServerURL())} --token &lt;Token&gt;</code></div></li>
        <li><span class="step-num">3</span><div class="step-body"><strong>添加上游应用</strong><br>选择客户端并填写内网上游地址、应用名称和访问权限。</div></li>
        <li><span class="step-num">4</span><div class="step-body"><strong>打开生成的外部 URL</strong><br>浏览器加载轻量引导页后，会与内网客户端建立 WebRTC 直连，后续流量不经过公网服务器。</div></li>
      </ol>`;
    return `
      ${pageHeadHTML(`你好，${esc(state.me.display_name)}`, '从公网安全访问你的内网应用，所有应用数据通过 WebRTC 点对点传输。',
        `<button class="btn btn-tonal" type="button" id="overview-add-client">${icon('add', 'icon-sm')} 添加客户端</button>
         <button class="btn btn-primary" type="button" id="overview-add-app">${icon('add', 'icon-sm')} 添加应用</button>`)}
      <div class="stats-grid">
        <div class="card stat-card"><div class="stat-icon blue">${icon('apps', 'icon-lg')}</div><div class="stat-info"><div class="stat-value">${apps.length}</div><div class="stat-label">上游应用</div></div></div>
        <div class="card stat-card"><div class="stat-icon teal">${icon('server', 'icon-lg')}</div><div class="stat-info"><div class="stat-value">${onlineClients} / ${clients.length}</div><div class="stat-label">在线客户端</div></div></div>
        <div class="card stat-card"><div class="stat-icon green">${icon('public', 'icon-lg')}</div><div class="stat-info"><div class="stat-value">${publicApps}</div><div class="stat-label">公开应用</div></div></div>
        <div class="card stat-card"><div class="stat-icon amber">${icon('lock', 'icon-lg')}</div><div class="stat-info"><div class="stat-value">${privateApps}</div><div class="stat-label">私有应用</div></div></div>
      </div>
      <div class="overview-grid">
        <div class="card card-pad">
          <h2 class="section-title">${icon('apps', 'icon-sm')} 我的应用</h2>
          ${apps.length ? `<div class="mini-app-list">${appCards}</div>${apps.length > 5 ? `<div style="margin-top:12px"><a href="/apps" data-link>查看全部 ${apps.length} 个应用 →</a></div>` : ''}` : `<div class="empty-state" style="padding:28px 12px"><div class="empty-icon">${icon('apps', 'icon-lg')}</div><h3>还没有应用</h3><p>先添加一个客户端，再创建你的第一个内网上游应用。</p><button class="btn btn-primary" type="button" id="overview-empty-add">${icon('add', 'icon-sm')} 创建应用</button></div>`}
        </div>
        <div class="card card-pad">
          <h2 class="section-title">${icon('link', 'icon-sm')} 快速开始</h2>
          ${quickStart}
        </div>
      </div>`;
  }

  function apiServerURL() {
    return (state.meta && state.meta.public_url) || (state.config && state.config.public_url) || location.origin;
  }

  async function pageOverview(seq) {
    const [appsData, clientsData] = await Promise.all([api('GET', '/api/apps'), api('GET', '/api/clients')]);
    if (seq !== state.renderSeq) return;
    state.apps = appsData.apps || [];
    state.clients = clientsData.clients || [];
    const root = $('#page-root');
    root.innerHTML = renderOverviewHTML();
    bindCopyButtons(root);
    const bindAdd = (id) => { const el = $('#' + id); if (el) el.addEventListener('click', () => openAppModal(null)); };
    bindAdd('overview-add-app'); bindAdd('overview-empty-add');
    const addClient = $('#overview-add-client');
    if (addClient) addClient.addEventListener('click', () => openClientModal(null));
    startPresencePolling();
  }

  // -------------------------------------------------------------------------
  // Apps page
  // -------------------------------------------------------------------------
  function appCardHTML(app, clientsMap) {
    const client = clientsMap.get(app.client_id);
    const clientName = client ? client.name : (app.client_name || '未知客户端');
    const online = app.client_online;
    const iceLabel = app.uses_default_ice ? '全局默认' : `自定义（${(app.ice_servers || []).length} 组）`;
    const search = `${app.display_name} ${app.appname} ${app.app_url} ${app.upstream_url} ${clientName}`.toLowerCase();
    return `<article class="card entity-card" data-app-id="${app.id}" data-search="${esc(search)}">
      <div class="entity-head">
        <div class="app-tile">${esc(initialOf(app.display_name))}</div>
        <div class="entity-head-main">
          <h3 class="entity-title">${esc(app.display_name)}</h3>
          <div class="entity-sub">应用名称：<span class="mono">${esc(app.appname)}</span></div>
        </div>
        <span class="chip ${app.is_public ? 'info' : 'neutral'}">${icon(app.is_public ? 'public' : 'lock', 'icon-sm')} ${app.is_public ? '公开' : '私有'}</span>
      </div>
      <div class="url-box">
        <span class="url-text" title="${esc(app.app_url)}">${esc(app.app_url)}</span>
        <button class="btn-icon sm" type="button" data-copy="${esc(app.app_url)}" title="复制链接">${icon('copy', 'icon-sm')}</button>
        <a class="btn-icon sm" href="${esc(app.app_url)}" target="_blank" rel="noopener" title="打开应用">${icon('open', 'icon-sm')}</a>
      </div>
      <div class="entity-meta">
        <div class="meta-row"><span class="k">所属客户端</span><span class="v">${esc(clientName)} <span class="chip ${!client || !client.enabled ? 'neutral' : (online ? 'success online' : 'neutral')}" data-app-client-presence="${app.client_id}" style="margin-left:4px"><span class="dot"></span>${client && !client.enabled ? '已停用' : (online ? '在线' : '离线')}</span></span></div>
        <div class="meta-row"><span class="k">上游地址</span><span class="v mono">${esc(app.upstream_url)}</span></div>
        <div class="meta-row"><span class="k">STUN / TURN</span><span class="v">${esc(iceLabel)}</span></div>
      </div>
      <div class="entity-foot">
        <span class="left-note">更新于 ${fmtDate(app.updated_at)}</span>
        <button class="btn-icon sm" type="button" data-action="edit" title="编辑应用">${icon('edit', 'icon-sm')}</button>
        <button class="btn-icon sm danger" type="button" data-action="delete" title="删除应用">${icon('delete', 'icon-sm')}</button>
      </div>
    </article>`;
  }

  function renderAppsPageHTML() {
    const clientsMap = new Map(state.clients.map((c) => [c.id, c]));
    const cards = state.apps.map((a) => appCardHTML(a, clientsMap)).join('');
    const content = state.apps.length
      ? `<div class="toolbar"><div class="search">${icon('search')}<input id="entity-search" class="input" type="search" placeholder="搜索应用名称、URL 或客户端…"></div><span class="chip outline">${state.apps.length} 个应用</span></div><div class="entity-grid" id="apps-grid">${cards}</div>`
      : `<div class="card empty-state"><div class="empty-icon">${icon('apps', 'icon-lg')}</div><h3>还没有上游应用</h3><p>添加一个内网应用，P2Page 会为它生成独立的公网 URL，访问时通过 WebRTC 直接连接到内网客户端。</p><button class="btn btn-primary" type="button" id="empty-add-app">${icon('add', 'icon-sm')} 添加应用</button></div>`;
    return pageHeadHTML('上游应用', '每个应用拥有独立的外部地址，可选择公开访问或登录后访问。',
      `<button class="btn btn-primary" type="button" id="add-app-btn">${icon('add', 'icon-sm')} 添加应用</button>`) + content;
  }

  function bindSearch(inputSel, itemSel) {
    const input = $(inputSel);
    if (!input) return;
    input.addEventListener('input', () => {
      const q = input.value.trim().toLowerCase();
      $$(itemSel).forEach((el) => { el.hidden = q && !(el.dataset.search || '').includes(q); });
    });
  }

  async function pageApps(seq) {
    const [appsData, clientsData] = await Promise.all([api('GET', '/api/apps'), api('GET', '/api/clients')]);
    if (seq !== state.renderSeq) return;
    state.apps = appsData.apps || [];
    state.clients = clientsData.clients || [];
    const root = $('#page-root');
    root.innerHTML = renderAppsPageHTML();
    bindCopyButtons(root);
    bindSearch('#entity-search', '#apps-grid .entity-card');
    const addBtn = $('#add-app-btn');
    if (addBtn) addBtn.addEventListener('click', () => openAppModal(null));
    const emptyAdd = $('#empty-add-app');
    if (emptyAdd) emptyAdd.addEventListener('click', () => openAppModal(null));
    const grid = $('#apps-grid');
    if (grid) grid.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-action]');
      if (!btn) return;
      const card = btn.closest('[data-app-id]');
      const app = state.apps.find((a) => a.id === Number(card.dataset.appId));
      if (!app) return;
      if (btn.dataset.action === 'edit') openAppModal(app);
      if (btn.dataset.action === 'delete') {
        const ok = await confirmDialog({ title: '删除应用', message: `确定要删除应用「${app.display_name}」吗？删除后外部 URL ${app.app_url} 将立即失效，当前活动连接也会被断开。`, confirmLabel: '删除应用', danger: true });
        if (!ok) return;
        try {
          await api('DELETE', `/api/apps/${app.id}`);
          toast('应用已删除', 'success');
          await pageReloadCurrent();
        } catch (err) { toast(err.message || '删除失败', 'error'); }
      }
    });
    startPresencePolling();
  }

  function openAppModal(app) {
    const isEdit = !!app;
    const clients = state.clients;
    if (!clients.length) {
      toast('请先添加一个内网客户端', 'error');
      navigate('/clients');
      return;
    }
    const selectedClient = app ? app.client_id : clients[0].id;
    const publicMode = app ? app.is_public : true;
    const customIce = app ? (app.ice_servers && app.ice_servers.length > 0) : false;
    const suffix = state.meta.app_host_suffix || '';
    const scheme = (state.meta && state.meta.public_scheme) || 'https';
    const previewURL = (name) => `${scheme}://${(name || 'app')}${suffix}`;
    const ice = availableIceInfo();
    const clientOptions = clients.map((c) => `<option value="${c.id}" ${c.id === selectedClient ? 'selected' : ''}>${esc(c.name)}${c.enabled ? (c.online ? '（在线）' : '（离线）') : '（已停用）'}</option>`).join('');
    const body = `
      <div class="field"><label>显示名称</label><input class="input" name="display_name" maxlength="64" required value="${esc(app ? app.display_name : '')}" placeholder="例如：家庭 NAS 面板"><span class="hint">显示在浏览器标题和状态面板中，支持任意字符。</span></div>
      <div class="field"><label>应用名称（用于外部 URL）</label><input class="input mono" id="app-appname" name="appname" maxlength="32" required value="${esc(app ? app.appname : '')}" placeholder="例如：nas" autocomplete="off"><span class="hint">只能包含字母和数字。外部地址：<span id="app-url-preview" class="mono" style="color:#0b3a82">${esc(previewURL(app ? app.appname : ''))}</span></span></div>
      <div class="form-row-2">
        <div class="field"><label>所属客户端</label><select class="select" name="client_id">${clientOptions}</select></div>
        <div class="field"><label>上游地址</label><input class="input mono" name="upstream_url" required value="${esc(app ? app.upstream_url : '')}" placeholder="http://192.168.1.10:8080" autocomplete="off"></div>
      </div>
      <div class="field"><span class="field-label">访问权限</span>
        <div class="radio-cards">
          <label class="radio-card"><input type="radio" name="visibility" value="public" ${publicMode ? 'checked' : ''}><span><span class="rc-title">${icon('public', 'icon-sm')} 公开</span><span class="rc-desc">任何人知道 URL 即可访问。</span></span></label>
          <label class="radio-card"><input type="radio" name="visibility" value="private" ${!publicMode ? 'checked' : ''}><span><span class="rc-title">${icon('lock', 'icon-sm')} 私有</span><span class="rc-desc">必须登录 P2Page 账号后才能访问。</span></span></label>
        </div>
      </div>
      <div class="switch-row">
        <div><div class="switch-text">自定义 STUN / TURN 服务器</div><div class="switch-desc">关闭时使用管理员配置的全局默认服务器</div></div>
        <label class="switch"><input type="checkbox" id="app-custom-ice" ${customIce ? 'checked' : ''}><span class="slider"></span></label>
      </div>
      <div id="app-ice-wrap" ${customIce ? '' : 'hidden'}>${iceEditorHTML(app ? app.ice_servers || [] : [], `当前全局默认：${esc(iceSummaryText(ice.list))}`)}</div>
    `;
    const helper = openModal({
      title: isEdit ? '编辑应用' : '添加应用',
      bodyHTML: body,
      wide: true,
      buttons: [
        { label: '取消', className: 'btn-text' },
        { label: isEdit ? '保存更改' : '创建应用', className: 'btn-primary', type: 'submit' }
      ],
      onSubmit: async (form) => {
        const displayName = form.display_name.value.trim();
        const appname = form.appname.value.trim();
        const upstream = form.upstream_url.value.trim();
        const clientId = Number(form.client_id.value);
        const vis = form.querySelector('input[name="visibility"]:checked');
        if (!displayName) throw new Error('请填写显示名称');
        if (!/^[A-Za-z0-9]{1,32}$/.test(appname)) throw new Error('应用名称只能由字母和数字组成（1-32 位）');
        if (!/^https?:\/\/[^\s/]+/i.test(upstream)) throw new Error('上游地址必须以 http:// 或 https:// 开头');
        if (!clientId) throw new Error('请选择所属客户端');
        const iceServers = $('#app-custom-ice', form).checked ? readIceEditor($('#app-ice-wrap', form)) : [];
        const payload = {
          display_name: displayName,
          appname,
          client_id: clientId,
          upstream_url: upstream,
          is_public: vis ? vis.value === 'public' : true,
          ice_servers: iceServers
        };
        await api(isEdit ? 'PUT' : 'POST', isEdit ? `/api/apps/${app.id}` : '/api/apps', payload);
        return () => { toast(isEdit ? '应用已更新' : '应用已创建', 'success'); pageReloadCurrent(); };
      }
    });
    const modal = helper.modal;
    const appnameInput = $('#app-appname', modal);
    const preview = $('#app-url-preview', modal);
    appnameInput.addEventListener('input', () => {
      const clean = appnameInput.value.replace(/[^A-Za-z0-9]/g, '').slice(0, 32);
      if (clean !== appnameInput.value) appnameInput.value = clean;
      preview.textContent = previewURL(clean);
    });
    const customToggle = $('#app-custom-ice', modal);
    customToggle.addEventListener('change', () => { $('#app-ice-wrap', modal).hidden = !customToggle.checked; });
    bindIceEditor($('#app-ice-wrap', modal));
  }

  // -------------------------------------------------------------------------
  // Clients page
  // -------------------------------------------------------------------------
  function clientCardHTML(c) {
    const online = c.online && c.enabled;
    const search = `${c.name} ${c.token_hint} ${c.last_ip}`.toLowerCase();
    return `<article class="card entity-card" data-client-id="${c.id}" data-search="${esc(search)}">
      <div class="entity-head">
        <div class="app-tile" style="background:linear-gradient(145deg,#d5f3f3,#dbe8ff);color:#005b68">${icon('server', 'icon-lg')}</div>
        <div class="entity-head-main">
          <h3 class="entity-title">${esc(c.name)}</h3>
          <div class="entity-sub mono">Token ${esc(c.token_hint)}</div>
        </div>
        <span class="chip ${!c.enabled ? 'neutral' : (online ? 'success online' : 'neutral')}" data-client-presence="${c.id}"><span class="dot"></span>${!c.enabled ? '已停用' : (online ? '在线' : '离线')}</span>
      </div>
      <div class="entity-meta">
        <div class="meta-row"><span class="k">关联应用</span><span class="v">${c.app_count} 个</span></div>
        <div class="meta-row"><span class="k">最近上线</span><span class="v">${c.last_seen_at ? fmtDateTime(c.last_seen_at) : '从未连接'}</span></div>
        <div class="meta-row"><span class="k">${online ? '连接时间' : '最近来源 IP'}</span><span class="v mono">${online ? esc(fmtDateTime(c.connected_at)) : esc(c.last_ip || '—')}</span></div>
      </div>
      <div class="entity-foot">
        <span class="left-note">创建于 ${fmtDate(c.created_at)}</span>
        <button class="btn-icon sm" type="button" data-action="rename" title="重命名">${icon('edit', 'icon-sm')}</button>
        <button class="btn-icon sm" type="button" data-action="rotate" title="重置 Token">${icon('refresh', 'icon-sm')}</button>
        <button class="btn-icon sm" type="button" data-action="toggle" title="${c.enabled ? '停用客户端' : '启用客户端'}">${icon(c.enabled ? 'block' : 'check', 'icon-sm')}</button>
        <button class="btn-icon sm danger" type="button" data-action="delete" title="删除客户端">${icon('delete', 'icon-sm')}</button>
      </div>
    </article>`;
  }

  function renderClientsPageHTML() {
    const cards = state.clients.map(clientCardHTML).join('');
    const content = state.clients.length
      ? `<div class="toolbar"><div class="search">${icon('search')}<input id="entity-search" class="input" type="search" placeholder="搜索客户端名称或 Token 提示…"></div><span class="chip outline">${state.clients.length} 个客户端</span></div><div class="entity-grid" id="clients-grid">${cards}</div>`
      : `<div class="card empty-state"><div class="empty-icon">${icon('server', 'icon-lg')}</div><h3>还没有内网客户端</h3><p>添加客户端后，在内网机器上使用生成的 Token 运行 p2page-client，即可把内网应用接入 P2Page。</p><button class="btn btn-primary" type="button" id="empty-add-client">${icon('add', 'icon-sm')} 添加客户端</button></div>`;
    return pageHeadHTML('内网客户端', '每个客户端通过独立的随机 Token 接入服务器；客户端只需服务器地址和 Token 即可运行。',
      `<button class="btn btn-primary" type="button" id="add-client-btn">${icon('add', 'icon-sm')} 添加客户端</button>`) + content;
  }

  async function pageClients(seq) {
    const data = await api('GET', '/api/clients');
    if (seq !== state.renderSeq) return;
    state.clients = data.clients || [];
    const root = $('#page-root');
    root.innerHTML = renderClientsPageHTML();
    bindSearch('#entity-search', '#clients-grid .entity-card');
    const openAdd = () => openClientModal(null);
    const addBtn = $('#add-client-btn'); if (addBtn) addBtn.addEventListener('click', openAdd);
    const emptyAdd = $('#empty-add-client'); if (emptyAdd) emptyAdd.addEventListener('click', openAdd);
    const grid = $('#clients-grid');
    if (grid) grid.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-action]');
      if (!btn) return;
      const card = btn.closest('[data-client-id]');
      const client = state.clients.find((c) => c.id === Number(card.dataset.clientId));
      if (!client) return;
      if (btn.dataset.action === 'rename') openClientModal(client);
      if (btn.dataset.action === 'rotate') {
        const ok = await confirmDialog({ title: '重置接入 Token', message: `确定要重置客户端「${client.name}」的 Token 吗？旧 Token 将立即失效，正在运行的客户端需要更换新 Token 后重新连接。`, confirmLabel: '重置 Token', danger: true });
        if (!ok) return;
        try {
          const res = await api('POST', `/api/clients/${client.id}/rotate-token`);
          await pageReloadCurrent();
          showTokenModal(res.token, client.name);
        } catch (err) { toast(err.message || '重置失败', 'error'); }
      }
      if (btn.dataset.action === 'toggle') {
        if (client.enabled) {
          const ok = await confirmDialog({ title: '停用客户端', message: `停用后客户端「${client.name}」将立即断开连接，且无法再建立新的 P2P 会话。确定停用吗？`, confirmLabel: '停用', danger: true });
          if (!ok) return;
        }
        try {
          await api('PATCH', `/api/clients/${client.id}`, { enabled: !client.enabled });
          toast(client.enabled ? '客户端已停用' : '客户端已启用', 'success');
          await pageReloadCurrent();
        } catch (err) { toast(err.message || '操作失败', 'error'); }
      }
      if (btn.dataset.action === 'delete') {
        const ok = await confirmDialog({ title: '删除客户端', message: `确定要删除客户端「${client.name}」吗？如果仍有上游应用使用该客户端，需要先删除对应应用。`, confirmLabel: '删除客户端', danger: true });
        if (!ok) return;
        try {
          await api('DELETE', `/api/clients/${client.id}`);
          toast('客户端已删除', 'success');
          await pageReloadCurrent();
        } catch (err) { toast(err.message || '删除失败', 'error'); }
      }
    });
    startPresencePolling();
  }

  function openClientModal(client) {
    const isEdit = !!client;
    openModal({
      title: isEdit ? '重命名客户端' : '添加客户端',
      bodyHTML: `<div class="field"><label>客户端名称</label><input class="input" name="name" maxlength="64" required value="${esc(client ? client.name : '')}" placeholder="例如：家里的 NAS"><span class="hint">用于区分不同内网机器，支持任意字符。</span></div>`,
      buttons: [{ label: '取消', className: 'btn-text' }, { label: isEdit ? '保存' : '创建并生成 Token', className: 'btn-primary', type: 'submit' }],
      onSubmit: async (form) => {
        const name = form.name.value.trim();
        if (!name) throw new Error('请填写客户端名称');
        if (isEdit) {
          await api('PATCH', `/api/clients/${client.id}`, { name });
          return () => { toast('客户端名称已更新', 'success'); pageReloadCurrent(); };
        }
        const res = await api('POST', '/api/clients', { name });
        return () => { pageReloadCurrent(); showTokenModal(res.token, res.client.name); };
      }
    });
  }

  function showTokenModal(token, clientName) {
    const server = apiServerURL();
    const cmd = `p2page-client --server ${server} --token ${token}`;
    const body = `
      <div class="token-warning">${icon('warning', 'icon-sm')} 请立即复制并妥善保存。关闭此窗口后，Token 不会再次显示；如果遗失，只能重置生成新的 Token。</div>
      <div class="copy-cmd">
        <div class="copy-cmd-label">客户端「${esc(clientName)}」的接入 Token</div>
        <div class="code-block"><span class="code-text">${esc(token)}</span><button type="button" class="btn-icon" data-copy="${esc(token)}" title="复制 Token">${icon('copy', 'icon-sm')}</button></div>
      </div>
      <div class="copy-cmd">
        <div class="copy-cmd-label">在内网机器上运行客户端</div>
        <div class="code-block"><span class="code-text">${esc(cmd)}</span><button type="button" class="btn-icon" data-copy="${esc(cmd)}" title="复制命令">${icon('copy', 'icon-sm')}</button></div>
      </div>
      <p style="margin:0;color:#5b5f68;font-size:13px;line-height:1.65">客户端连接成功后会自动出现在在线列表中；随后在「上游应用」里选择该客户端并填写内网上游地址即可。</p>`;
    openInfoModal({ title: '客户端已就绪', bodyHTML: body, wide: true, buttons: [{ label: '我已保存', className: 'btn-primary' }] });
  }

  // -------------------------------------------------------------------------
  // Account page
  // -------------------------------------------------------------------------
  async function pageAccount(seq) {
    if (!state.meta) await fetchMeta();
    if (seq !== state.renderSeq) return;
    const me = state.me;
    const root = $('#page-root');
    root.innerHTML = `
      ${pageHeadHTML('账户设置', '管理你的显示名称与登录密码。')}
      <div class="settings-grid">
        <div class="card card-pad">
          <div class="card-section-head"><h2>账号信息</h2><p>用户名用于生成应用域名，创建后不可修改。</p></div>
          <div class="kv-list">
            <div class="kv-row"><span class="k">用户名</span><span class="v mono">${esc(me.username)}</span></div>
            <div class="kv-row"><span class="k">角色</span><span class="v">${me.is_admin ? '管理员' : '普通用户'}</span></div>
            <div class="kv-row"><span class="k">应用域名后缀</span><span class="v mono">${esc(state.meta ? state.meta.app_host_suffix : '')}</span></div>
            <div class="kv-row"><span class="k">注册时间</span><span class="v">${fmtDateTime(me.created_at)}</span></div>
          </div>
        </div>
        <div class="card card-pad">
          <div class="card-section-head"><h2>个人资料</h2><p>显示名称可以自由输入，不受字母数字限制。</p></div>
          <form id="profile-form" class="form-grid" novalidate>
            <div class="field"><label>显示名称</label><input class="input" name="display_name" maxlength="64" required value="${esc(me.display_name)}"></div>
            <div class="form-error" id="profile-error"></div>
            <div><button class="btn btn-primary" type="submit">保存显示名称</button></div>
          </form>
        </div>
        <div class="card card-pad">
          <div class="card-section-head"><h2>修改密码</h2><p>修改密码后，其他设备上的登录会话会被退出。</p></div>
          <form id="password-form" class="form-grid" novalidate>
            <div class="field"><label>当前密码</label><input class="input" name="current_password" type="password" autocomplete="current-password" required></div>
            <div class="form-row-2">
              <div class="field"><label>新密码</label><input class="input" name="new_password" type="password" autocomplete="new-password" required placeholder="至少 8 位"></div>
              <div class="field"><label>确认新密码</label><input class="input" name="new_password2" type="password" autocomplete="new-password" required></div>
            </div>
            <div class="form-error" id="password-error"></div>
            <div><button class="btn btn-primary" type="submit">修改密码</button></div>
          </form>
        </div>
      </div>`;
    $('#profile-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const form = e.target; const errEl = $('#profile-error');
      errEl.classList.remove('show');
      const name = form.display_name.value.trim();
      if (!name) { errEl.textContent = '显示名称不能为空'; errEl.classList.add('show'); return; }
      try {
        const res = await api('PATCH', '/api/me', { display_name: name });
        state.me = res.user;
        if (state.meta) state.meta.user = res.user;
        toast('显示名称已更新', 'success');
        await pageReloadCurrent();
      } catch (err) { errEl.textContent = err.message || '保存失败'; errEl.classList.add('show'); }
    });
    $('#password-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const form = e.target; const errEl = $('#password-error');
      errEl.classList.remove('show');
      const cur = form.current_password.value;
      const np = form.new_password.value;
      const np2 = form.new_password2.value;
      const showErr = (m) => { errEl.textContent = m; errEl.classList.add('show'); };
      if (!cur) return showErr('请输入当前密码');
      if (np.length < 8) return showErr('新密码长度至少为 8 位');
      if (np !== np2) return showErr('两次输入的新密码不一致');
      try {
        await api('POST', '/api/me/password', { current_password: cur, new_password: np });
        form.reset();
        toast('密码已修改，其他设备已退出登录', 'success');
      } catch (err) { showErr(err.message || '修改密码失败'); }
    });
  }

  // -------------------------------------------------------------------------
  // Admin: invites
  // -------------------------------------------------------------------------
  function inviteStatus(inv) {
    if (inv.revoked) return { label: '已撤销', cls: 'neutral' };
    if (inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now()) return { label: '已过期', cls: 'danger' };
    if (inv.max_uses > 0 && inv.uses >= inv.max_uses) return { label: '已用完', cls: 'warn' };
    return { label: '有效', cls: 'success' };
  }

  function inviteRowHTML(inv) {
    const st = inviteStatus(inv);
    const regLink = `${state.meta.public_url}/register?invite=${encodeURIComponent(inv.code)}`;
    const uses = inv.max_uses > 0 ? `${inv.uses} / ${inv.max_uses}` : `${inv.uses} / 不限`;
    return `<div class="row-item" data-invite-id="${inv.id}">
      <div class="row-main">
        <div class="row-title"><span class="invite-code">${esc(inv.code)}</span><span class="chip ${st.cls}">${st.label}</span>${inv.note ? `<span style="font-weight:500;color:#5b5f68;font-size:13px">${esc(inv.note)}</span>` : ''}</div>
        <div class="row-sub">
          <span>已使用 ${esc(uses)} 次</span>
          <span>有效期：${inv.expires_at ? fmtDateTime(inv.expires_at) : '永久有效'}</span>
          <span>创建于 ${fmtDateTime(inv.created_at)}${inv.created_by ? ` · ${esc(inv.created_by)}` : ''}</span>
        </div>
      </div>
      <div class="row-actions">
        <button class="btn-icon sm" type="button" data-action="copy-link" data-copy="${esc(regLink)}" title="复制注册链接">${icon('link', 'icon-sm')}</button>
        <button class="btn-icon sm" type="button" data-action="copy-code" data-copy="${esc(inv.code)}" title="复制邀请码">${icon('copy', 'icon-sm')}</button>
        ${!inv.revoked ? `<button class="btn-icon sm danger" type="button" data-action="revoke" title="撤销邀请码">${icon('block', 'icon-sm')}</button>` : ''}
        <button class="btn-icon sm danger" type="button" data-action="delete" title="删除邀请码">${icon('delete', 'icon-sm')}</button>
      </div>
    </div>`;
  }

  async function pageInvites(seq) {
    const data = await api('GET', '/api/admin/invites');
    if (seq !== state.renderSeq) return;
    state.invites = data.invites || [];
    const root = $('#page-root');
    root.innerHTML = pageHeadHTML('邀请码', 'P2Page 采用邀请码注册制。创建邀请码并分享给需要注册的成员。',
      `<button class="btn btn-primary" type="button" id="add-invite-btn">${icon('add', 'icon-sm')} 创建邀请码</button>`) +
      (state.invites.length ? `<div class="card list-card" id="invites-list">${state.invites.map(inviteRowHTML).join('')}</div>` :
        `<div class="card empty-state"><div class="empty-icon">${icon('key', 'icon-lg')}</div><h3>还没有邀请码</h3><p>创建一个邀请码，新用户可凭邀请码注册 P2Page 账号。</p><button class="btn btn-primary" type="button" id="empty-add-invite">${icon('add', 'icon-sm')} 创建邀请码</button></div>`);
    bindCopyButtons(root);
    const openAdd = () => openInviteModal();
    const b1 = $('#add-invite-btn'); if (b1) b1.addEventListener('click', openAdd);
    const b2 = $('#empty-add-invite'); if (b2) b2.addEventListener('click', openAdd);
    const list = $('#invites-list');
    if (list) list.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-action]');
      if (!btn) return;
      const row = btn.closest('[data-invite-id]');
      const inv = state.invites.find((x) => x.id === Number(row.dataset.inviteId));
      if (!inv) return;
      if (btn.dataset.action === 'revoke') {
        const ok = await confirmDialog({ title: '撤销邀请码', message: `撤销后邀请码 ${inv.code} 将无法再用于注册，确定撤销吗？`, confirmLabel: '撤销', danger: true });
        if (!ok) return;
        try { await api('POST', `/api/admin/invites/${inv.id}/revoke`); toast('邀请码已撤销', 'success'); await pageReloadCurrent(); }
        catch (err) { toast(err.message || '操作失败', 'error'); }
      }
      if (btn.dataset.action === 'delete') {
        const ok = await confirmDialog({ title: '删除邀请码', message: `确定删除邀请码 ${inv.code} 吗？已注册的账号不受影响。`, confirmLabel: '删除', danger: true });
        if (!ok) return;
        try { await api('DELETE', `/api/admin/invites/${inv.id}`); toast('邀请码已删除', 'success'); await pageReloadCurrent(); }
        catch (err) { toast(err.message || '删除失败', 'error'); }
      }
    });
  }

  function openInviteModal() {
    openModal({
      title: '创建邀请码',
      bodyHTML: `
        <div class="field"><label>备注（可选）</label><input class="input" name="note" maxlength="120" placeholder="例如：给同事 Alice"></div>
        <div class="form-row-2">
          <div class="field"><label>最大使用次数</label><input class="input" name="max_uses" type="number" min="0" max="10000" value="1" required><span class="hint">0 表示不限制次数</span></div>
          <div class="field"><label>有效期（小时）</label><input class="input" name="expires_in_hours" type="number" min="0" max="43800" value="168" required><span class="hint">0 表示永久有效</span></div>
        </div>`,
      buttons: [{ label: '取消', className: 'btn-text' }, { label: '生成邀请码', className: 'btn-primary', type: 'submit' }],
      onSubmit: async (form) => {
        const note = form.note.value.trim();
        const maxUses = Number(form.max_uses.value);
        const hours = Number(form.expires_in_hours.value);
        if (!Number.isInteger(maxUses) || maxUses < 0) throw new Error('最大使用次数必须为不小于 0 的整数');
        if (!Number.isInteger(hours) || hours < 0) throw new Error('有效期必须为不小于 0 的整数');
        const res = await api('POST', '/api/admin/invites', { note, max_uses: maxUses, expires_in_hours: hours });
        return () => { pageReloadCurrent(); showInviteCreated(res.invite); };
      }
    });
  }

  function showInviteCreated(inv) {
    const link = `${state.meta.public_url}/register?invite=${encodeURIComponent(inv.code)}`;
    openInfoModal({
      title: '邀请码已创建',
      bodyHTML: `
        <div class="copy-cmd"><div class="copy-cmd-label">邀请码</div><div class="code-block"><span class="code-text">${esc(inv.code)}</span><button type="button" class="btn-icon" data-copy="${esc(inv.code)}" title="复制邀请码">${icon('copy', 'icon-sm')}</button></div></div>
        <div class="copy-cmd"><div class="copy-cmd-label">注册链接</div><div class="code-block"><span class="code-text">${esc(link)}</span><button type="button" class="btn-icon" data-copy="${esc(link)}" title="复制链接">${icon('copy', 'icon-sm')}</button></div></div>
        <p style="margin:0;color:#5b5f68;font-size:13px;line-height:1.65">把链接或邀请码发给对方，对方即可在注册页面创建账号。</p>`,
      buttons: [{ label: '完成', className: 'btn-primary' }],
      wide: true
    });
  }

  // -------------------------------------------------------------------------
  // Admin: users
  // -------------------------------------------------------------------------
  function userRowHTML(u) {
    const isSelf = state.me && u.id === state.me.id;
    const roleChip = u.role === 'admin' ? '<span class="chip info">管理员</span>' : '<span class="chip neutral">普通用户</span>';
    const statusChip = u.disabled ? '<span class="chip danger">已停用</span>' : '<span class="chip success">正常</span>';
    return `<div class="row-item" data-user-id="${u.id}">
      <div class="user-avatar">${esc(initialOf(u.display_name))}</div>
      <div class="row-main">
        <div class="row-title"><span>${esc(u.display_name)}</span><span style="font-weight:500;color:#5b5f68;font-size:13px">@${esc(u.username)}</span>${isSelf ? '<span class="chip outline">当前账号</span>' : ''}${roleChip}${statusChip}</div>
        <div class="row-sub">
          <span>${u.app_count} 个应用 · ${u.client_count} 个客户端</span>
          <span>注册于 ${fmtDateTime(u.created_at)}</span>
        </div>
      </div>
      <div class="row-actions">
        ${isSelf ? '<span class="left-note" style="font-size:12px;color:#777b85;margin-right:6px">请在账户设置中管理</span>' : `
          <button class="btn-icon sm" type="button" data-action="role" title="${u.role === 'admin' ? '设为普通用户' : '设为管理员'}">${icon('key', 'icon-sm')}</button>
          <button class="btn-icon sm" type="button" data-action="toggle" title="${u.disabled ? '启用账号' : '停用账号'}">${icon(u.disabled ? 'check' : 'block', 'icon-sm')}</button>
          <button class="btn-icon sm" type="button" data-action="password" title="重置密码">${icon('lock', 'icon-sm')}</button>
          <button class="btn-icon sm danger" type="button" data-action="delete" title="删除用户">${icon('delete', 'icon-sm')}</button>
        `}
      </div>
    </div>`;
  }

  async function pageUsers(seq) {
    const data = await api('GET', '/api/admin/users');
    if (seq !== state.renderSeq) return;
    state.users = data.users || [];
    const root = $('#page-root');
    root.innerHTML = pageHeadHTML('用户管理', '管理已注册账号：调整角色、停用/启用账号、重置密码或删除账号。') +
      `<div class="card list-card" id="users-list">${state.users.map(userRowHTML).join('')}</div>`;
    const list = $('#users-list');
    if (list) list.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-action]');
      if (!btn) return;
      const row = btn.closest('[data-user-id]');
      const user = state.users.find((u) => u.id === Number(row.dataset.userId));
      if (!user) return;
      const action = btn.dataset.action;
      if (action === 'role') {
        const newRole = user.role === 'admin' ? 'user' : 'admin';
        const ok = await confirmDialog({ title: newRole === 'admin' ? '设为管理员' : '取消管理员权限', message: newRole === 'admin' ? `确定将用户「${user.display_name}」(@${user.username}) 设为管理员吗？管理员可以管理邀请码和所有用户账号。` : `确定取消用户「${user.display_name}」(@${user.username}) 的管理员权限吗？`, confirmLabel: newRole === 'admin' ? '设为管理员' : '取消管理员', danger: newRole !== 'admin' });
        if (!ok) return;
        try { await api('PATCH', `/api/admin/users/${user.id}`, { role: newRole }); toast('用户角色已更新', 'success'); await pageReloadCurrent(); }
        catch (err) { toast(err.message || '操作失败', 'error'); }
      }
      if (action === 'toggle') {
        if (!user.disabled) {
          const ok = await confirmDialog({ title: '停用账号', message: `停用后用户「${user.display_name}」(@${user.username}) 将被立即退出登录，其客户端会断开连接，所有应用外部 URL 将暂时不可访问。确定停用吗？`, confirmLabel: '停用账号', danger: true });
          if (!ok) return;
        }
        try { await api('PATCH', `/api/admin/users/${user.id}`, { disabled: !user.disabled }); toast(user.disabled ? '账号已启用' : '账号已停用', 'success'); await pageReloadCurrent(); }
        catch (err) { toast(err.message || '操作失败', 'error'); }
      }
      if (action === 'password') openResetPasswordModal(user);
      if (action === 'delete') {
        const ok = await confirmDialog({ title: '删除用户', message: `确定要删除用户「${user.display_name}」(@${user.username}) 吗？该用户的所有客户端、上游应用和登录会话都会被永久删除，无法恢复。`, confirmLabel: '永久删除', danger: true });
        if (!ok) return;
        try { await api('DELETE', `/api/admin/users/${user.id}`); toast('用户已删除', 'success'); await pageReloadCurrent(); }
        catch (err) { toast(err.message || '删除失败', 'error'); }
      }
    });
  }

  function randomPassword(len = 16) {
    const chars = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!@#$%^&*-_=+';
    const arr = new Uint32Array(len);
    crypto.getRandomValues(arr);
    let out = '';
    for (let i = 0; i < len; i++) out += chars[arr[i] % chars.length];
    return out;
  }

  function openResetPasswordModal(user) {
    openModal({
      title: `重置密码 · ${user.display_name}`,
      bodyHTML: `<p>为用户 <strong>@${esc(user.username)}</strong> 设置新密码。重置后该用户的所有登录会话会被立即退出。</p>
        <div class="field"><label>新密码</label><input class="input mono" name="new_password" minlength="8" maxlength="128" required autocomplete="new-password"><span class="hint">至少 8 位。可以点击下方按钮生成随机密码并复制。</span></div>
        <div><button type="button" class="btn btn-tonal btn-sm" id="gen-password-btn">${icon('refresh', 'icon-sm')} 生成随机密码</button></div>`,
      buttons: [{ label: '取消', className: 'btn-text' }, { label: '重置密码', className: 'btn-primary', type: 'submit' }],
      onSubmit: async (form) => {
        const np = form.new_password.value;
        if (np.length < 8) throw new Error('新密码长度至少为 8 位');
        await api('POST', `/api/admin/users/${user.id}/password`, { new_password: np });
        return () => toast(`已重置 @${user.username} 的密码`, 'success');
      }
    });
    const modal = modalState && modalState.wrap;
    if (modal) {
      const btn = $('#gen-password-btn', modal);
      const input = $('input[name="new_password"]', modal);
      btn.addEventListener('click', () => {
        const pw = randomPassword(16);
        input.value = pw;
        input.type = 'text';
        copyText(pw);
      });
    }
  }

  // -------------------------------------------------------------------------
  // Admin: default ICE settings
  // -------------------------------------------------------------------------
  async function pageSettings(seq) {
    const data = await api('GET', '/api/admin/settings');
    if (seq !== state.renderSeq) return;
    state.settings = data;
    const root = $('#page-root');
    root.innerHTML = `
      ${pageHeadHTML('STUN / TURN 默认配置', '为所有未单独配置 ICE 服务器的应用提供默认的 STUN / TURN 服务器。每个应用也可以在编辑页面独立覆盖。')}
      <div class="settings-grid">
        <div class="card card-pad">
          <div class="card-section-head"><h2>全局默认 ICE 服务器</h2><p>当前${data.is_custom ? '使用自定义全局配置' : '使用内置默认配置'}。修改后将用于所有未单独配置的应用，新建立的 P2P 连接会立即生效。</p></div>
          <form id="settings-form" class="form-grid" novalidate>
            <div class="form-note">内置默认：${esc(iceSummaryText(data.builtin_ice_servers))}</div>
            ${iceEditorHTML(data.default_ice_servers || [], '')}
            <div class="form-error" id="settings-error"></div>
            <div style="display:flex;gap:8px;flex-wrap:wrap">
              <button class="btn btn-primary" type="submit">保存默认配置</button>
              <button class="btn btn-outlined" type="button" id="reset-ice-btn">恢复内置默认</button>
            </div>
          </form>
        </div>
        <div class="card card-pad">
          <div class="card-section-head"><h2>配置说明</h2></div>
          <div class="form-note" style="display:grid;gap:8px">
            <div><strong>STUN</strong>：用于发现公网地址并尝试 NAT 打洞，例如 <span class="mono">stun:stun.cloudflare.com:3478</span>。</div>
            <div><strong>TURN</strong>：当双方无法直连时通过中继转发，需要填写地址、用户名和凭据，例如 <span class="mono">turn:turn.example.com:3478?transport=udp</span>。</div>
            <div>浏览器与内网客户端会使用同一组配置。使用 TURN 时，流量会经过 TURN 服务器，带宽受 TURN 服务器限制，但仍不经过 P2Page 公网服务器。</div>
            <div>清空所有服务器并保存等同于恢复内置默认配置。</div>
          </div>
        </div>
      </div>`;
    const form = $('#settings-form');
    bindIceEditor(form);
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = $('#settings-error');
      errEl.classList.remove('show');
      try {
        const iceServers = readIceEditor(form);
        const res = await api('PUT', '/api/admin/settings', { ice_servers: iceServers });
        state.settings = res;
        await fetchMeta();
        toast('默认 STUN / TURN 配置已保存', 'success');
        await pageReloadCurrent();
      } catch (err) {
        errEl.textContent = err.message || '保存失败';
        errEl.classList.add('show');
      }
    });
    $('#reset-ice-btn').addEventListener('click', async () => {
      const errEl = $('#settings-error');
      errEl.classList.remove('show');
      try {
        await api('PUT', '/api/admin/settings', { ice_servers: [] });
        await fetchMeta();
        toast('已恢复内置默认配置', 'success');
        await pageReloadCurrent();
      } catch (err) {
        errEl.textContent = err.message || '操作失败';
        errEl.classList.add('show');
      }
    });
  }

  // -------------------------------------------------------------------------
  // Page renderer
  // -------------------------------------------------------------------------
  async function pageReloadCurrent() {
    await render();
  }

  async function renderProtected(path, seq) {
    const me = state.me;
    const routes = [
      { match: /^\/$/, title: '概览', active: 'overview', load: pageOverview },
      { match: /^\/apps\/?$/, title: '上游应用', active: 'apps', load: pageApps },
      { match: /^\/clients\/?$/, title: '内网客户端', active: 'clients', load: pageClients },
      { match: /^\/account\/?$/, title: '账户设置', active: 'account', load: pageAccount }
    ];
    if (me.is_admin) {
      routes.push(
        { match: /^\/admin\/invites\/?$/, title: '邀请码', active: 'invites', load: pageInvites },
        { match: /^\/admin\/users\/?$/, title: '用户管理', active: 'users', load: pageUsers },
        { match: /^\/admin\/settings\/?$/, title: 'STUN / TURN 默认配置', active: 'settings', load: pageSettings }
      );
    }
    const route = routes.find((r) => r.match.test(path));
    if (!route) {
      state.renderSeq++;
      const appEl = $('#app');
      appEl.innerHTML = shellHTML('页面不存在', `<div class="card empty-state"><div class="empty-icon">${icon('warning', 'icon-lg')}</div><h3>页面不存在</h3><p>你访问的页面不存在或没有权限访问。</p><a class="btn btn-primary" href="/" data-link>返回概览</a></div>`, '');
      bindShell();
      return;
    }
    const appEl = $('#app');
    appEl.hidden = false;
    appEl.innerHTML = shellHTML(route.title, `<div class="empty-state"><div class="spinner" style="margin:0 auto 14px"></div><p>正在加载…</p></div>`, route.active);
    bindShell();
    try {
      await route.load(seq);
    } catch (err) {
      if (seq !== state.renderSeq) return;
      if (err && err.status === 401) return;
      const root = $('#page-root');
      if (root) root.innerHTML = `<div class="card empty-state"><div class="empty-icon">${icon('warning', 'icon-lg')}</div><h3>加载失败</h3><p>${esc(err.message || '无法加载页面数据')}</p><button class="btn btn-primary" type="button" id="page-retry">重试</button></div>`;
      const retry = $('#page-retry');
      if (retry) retry.addEventListener('click', () => pageReloadCurrent());
    }
  }

  async function render() {
    const seq = ++state.renderSeq;
    stopPresencePolling();
    const path = location.pathname;
    const isAuthPath = path === '/login' || path === '/register';
    if (!state.config) {
      try { state.config = await fetch('/api/public/config', { cache: 'no-store' }).then((r) => r.json()); } catch (_) { state.config = { domain: location.hostname, public_url: location.origin, public_scheme: location.protocol.replace(':', '') }; }
    }
    $('#boot-splash').hidden = true;
    if (!state.me) await fetchMe();
    if (seq !== state.renderSeq) return;
    if (isAuthPath) {
      if (state.me) {
        const next = new URLSearchParams(location.search).get('next');
        if (next && isSafeNext(next)) { location.href = next; return; }
        await navigate('/', true);
        return;
      }
      await renderAuth(path === '/login' ? 'login' : 'register');
      return;
    }
    if (!state.me) {
      const next = path === '/' ? '' : path + location.search;
      history.replaceState(null, '', '/login' + (next ? '?next=' + encodeURIComponent(next) : ''));
      await renderAuth('login');
      return;
    }
    try {
      if (!state.meta) await fetchMeta();
    } catch (err) {
      if (err && err.status === 401) return;
      state.me = null;
      history.replaceState(null, '', '/login');
      await renderAuth('login');
      return;
    }
    if (seq !== state.renderSeq) return;
    await renderProtected(path, seq);
  }

  // -------------------------------------------------------------------------
  // Boot
  // -------------------------------------------------------------------------
  async function boot() {
    try {
      state.config = await fetch('/api/public/config', { cache: 'no-store' }).then((r) => r.json());
    } catch (_) {
      state.config = { domain: location.hostname, public_url: location.origin };
    }
    await render();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
