'use strict';

const $ = (sel, root) => (root || document).querySelector(sel);
const $$ = (sel, root) => Array.from((root || document).querySelectorAll(sel));
const mainEl = $('#main');

const state = {
  overview: null,
  repos: [],
  detail: null,
  route: { name: 'list' },
  logs: [],
  logAutoFollow: true,
  listQuery: '',
  listStatus: 'all',
  form: null,
  formDefaults: { src: false, tgt: false },
  settings: null,
};

/* ------------------------------------------------------------------ */
/* 工具函数                                                             */
/* ------------------------------------------------------------------ */

const HTML_ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, (c) => HTML_ESC[c]);
}
function pad2(n) { return n < 10 ? '0' + n : '' + n; }
function short(sha) { return sha ? String(sha).slice(0, 7) : '—'; }
function fmtTime(iso) {
  if (!iso) return '—';
  const t = new Date(iso);
  if (isNaN(t.getTime())) return '—';
  return t.getFullYear() + '-' + pad2(t.getMonth() + 1) + '-' + pad2(t.getDate()) + ' ' + pad2(t.getHours()) + ':' + pad2(t.getMinutes()) + ':' + pad2(t.getSeconds());
}
function timeAgo(iso) {
  if (!iso) return '—';
  const t = new Date(iso).getTime();
  if (isNaN(t)) return '—';
  const s = Math.floor(Math.max(0, Date.now() - t) / 1000);
  if (s < 10) return '刚刚';
  if (s < 60) return s + ' 秒前';
  const m = Math.floor(s / 60);
  if (m < 60) return m + ' 分钟前';
  const h = Math.floor(m / 60);
  if (h < 24) return h + ' 小时前';
  const d = Math.floor(h / 24);
  if (d < 7) return d + ' 天前';
  return fmtTime(iso);
}
function fmtDur(ms) {
  if (ms == null) return '—';
  if (ms < 1000) return ms + 'ms';
  return (ms / 1000).toFixed(1) + 's';
}

const ICONS = {
  repo: '<path d="M4 7a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  refresh: '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>',
  pause: '<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>',
  play: '<path d="M7 4.5v15l12-7.5z"/>',
  alert: '<path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4M12 17h.01"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  checkCircle: '<circle cx="12" cy="12" r="9"/><path d="m8.5 12.5 2.5 2.5 4.5-5"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  trash: '<path d="M3 6h18M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6M10 11v6M14 11v6"/>',
  edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>',
  arrowRight: '<path d="M5 12h14M13 6l6 6-6 6"/>',
  arrowLeft: '<path d="M19 12H5M11 18l-6-6 6-6"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  activity: '<path d="M22 12h-4l-3 8L9 4l-3 8H2"/>',
  copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>',
  terminal: '<path d="m5 7 5 5-5 5M12 17h7"/>',
  wifi: '<path d="M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M12 19.5h.01M2 9a15 15 0 0 1 20 0"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  eyeOff: '<path d="M3 3l18 18"/><path d="M10.6 5.1A10.9 10.9 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-3 4.2M6.6 6.6A17 17 0 0 0 2 12s3.5 7 10 7c1.4 0 2.7-.3 3.9-.8"/>',
  branches: '<circle cx="6" cy="5" r="2.2"/><circle cx="6" cy="19" r="2.2"/><circle cx="18" cy="8" r="2.2"/><path d="M6 7.2v9.6M18 10.2c0 3-3 3.8-6 4.3-2 .3-4 .8-4 2.3"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5z"/><path d="m3 13 9 5 9-5"/>',
  lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5M4 20h16"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5M4 20h16"/>',
  shield: '<path d="M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6z"/>',
  folder: '<path d="M4 7a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z"/>',
  circleAlert: '<circle cx="12" cy="12" r="9"/><path d="M12 8v5M12 16h.01"/>',
};
function icon(name, size) {
  const s = size || 16;
  return '<svg viewBox="0 0 24 24" width="' + s + '" height="' + s + '" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + (ICONS[name] || '') + '</svg>';
}

async function api(method, path, body) {
  const opt = { method: method, headers: {} };
  if (body !== undefined) {
    opt.headers['Content-Type'] = 'application/json';
    opt.body = JSON.stringify(body);
  }
  const res = await fetch(path, opt);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (e) { data = { error: text || ('HTTP ' + res.status) }; }
  if (!res.ok) throw new Error((data && data.error) || ('请求失败（' + res.status + '）'));
  return data;
}

function toast(msg, type) {
  const box = $('#toasts');
  if (!box) return;
  const el = document.createElement('div');
  el.className = 'toast' + (type ? ' ' + type : '');
  const ic = type === 'bad' ? 'circleAlert' : type === 'ok' ? 'checkCircle' : 'info';
  el.innerHTML = icon(ic, 16) + '<span>' + esc(msg) + '</span>';
  box.appendChild(el);
  const remove = () => {
    el.classList.add('out');
    setTimeout(() => { if (el.parentNode) el.parentNode.removeChild(el); }, 220);
  };
  el.addEventListener('click', remove);
  setTimeout(remove, type === 'bad' ? 5200 : 3200);
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch (e) {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (e2) { ok = false; }
    ta.remove();
    return ok;
  }
}

function confirmDialog(opt) {
  return new Promise((resolve) => {
    const root = $('#modal-root');
    const tone = opt.tone || '';
    const okClass = opt.tone === 'danger' ? 'btn-danger' : 'btn-primary';
    root.innerHTML = '<div class="modal-mask" data-modal-mask>'
      + '<div class="modal" role="dialog" aria-modal="true">'
      + '<div class="modal-icon ' + esc(tone) + '">' + icon(opt.icon || 'info', 20) + '</div>'
      + '<h3>' + esc(opt.title || '确认操作') + '</h3>'
      + '<p>' + esc(opt.message || '') + '</p>'
      + '<div class="modal-actions">'
      + '<button class="btn" type="button" data-modal-cancel>取消</button>'
      + '<button class="btn ' + okClass + '" type="button" data-modal-ok>' + esc(opt.confirmText || '确定') + '</button>'
      + '</div></div></div>';
    let done = false;
    const close = (v) => {
      if (done) return;
      done = true;
      document.removeEventListener('keydown', onKey);
      root.innerHTML = '';
      resolve(v);
    };
    const onKey = (e) => {
      if (e.key === 'Escape') { e.preventDefault(); close(false); }
      else if (e.key === 'Enter') { e.preventDefault(); close(true); }
    };
    document.addEventListener('keydown', onKey);
    root.querySelector('[data-modal-ok]').addEventListener('click', () => close(true));
    root.querySelector('[data-modal-cancel]').addEventListener('click', () => close(false));
    root.querySelector('[data-modal-mask]').addEventListener('click', (e) => {
      if (e.target && e.target.hasAttribute('data-modal-mask')) close(false);
    });
    const okBtn = root.querySelector('[data-modal-ok]');
    if (okBtn) okBtn.focus();
  });
}

const KIND_TEXT = {
  diverged: '目标端被本地改动',
  first_sync: '首次同步：目标已有不同内容',
  tag_rewrite: '同名 tag 指向了不同 commit',
  delete: '源端已删除，但目标被改动',
  force_push: '源端重写历史，按策略拒绝',
};
const TRIGGER_TEXT = { manual: '手动', schedule: '定时', start: '启动', retry: '自动重试', pending: '补跑', resolve: '冲突处理' };
const POLICY_TEXT = {
  on_conflict: { alarm: '标记冲突，等待人工处理', overwrite: '自动以源覆盖' },
  rewrite_tag: { alarm: '标记冲突，等待人工处理', overwrite: '自动覆盖' },
  force_push: { follow: '跟随源端，允许重写目标', reject: '拒绝并标记冲突' },
  skip_ci: { auto: '自动（目标识别为 GitLab 时跳过）', on: '总是跳过', off: '不跳过' },
};
const STATUS_TEXT = { ok: '已同步', syncing: '同步中', conflict: '冲突', failed: '失败', idle: '未同步' };

function applyTheme(theme) {
  const t = theme === 'dark' ? 'dark' : 'light';
  if (document.documentElement.getAttribute('data-theme') !== t) {
    document.documentElement.setAttribute('data-theme', t);
  }
  try { localStorage.setItem('gitsync-theme', t); } catch (e) { /* ignore */ }
}

/* ------------------------------------------------------------------ */
/* 顶栏 / 路由                                                          */
/* ------------------------------------------------------------------ */

function updateChrome() {
  const ov = state.overview;
  if (!ov) return;
  applyTheme(ov.theme);
  $('#brand-sub').textContent = ov.addr + ' · 本地控制台';
  const gs = $('#global-state');
  const dot = $('#global-dot');
  gs.textContent = ov.paused ? '定时对账已暂停' : '定时对账运行中';
  if (dot) dot.className = 'status-dot ' + (ov.paused ? 'idle' : 'ok');
  const btn = $('#btn-pause');
  btn.innerHTML = icon(ov.paused ? 'play' : 'pause', 14) + '<span>' + (ov.paused ? '恢复对账' : '暂停对账') + '</span>';
  document.title = (ov.paused ? '已暂停 · ' : '') + 'git-sync 控制台';
  $('#nav-list').classList.toggle('active', state.route.name !== 'settings');
  $('#nav-settings').classList.toggle('active', state.route.name === 'settings');
}

function parseHash() {
  const h = (location.hash || '#/').replace(/^#/, '') || '/';
  if (h === '/' || h === '') return { name: 'list' };
  if (h === '/new') return { name: 'form', id: null };
  if (h === '/settings') return { name: 'settings' };
  let m = h.match(/^\/repo\/(.+)$/);
  if (m) return { name: 'detail', id: decodeURIComponent(m[1]) };
  m = h.match(/^\/edit\/(.+)$/);
  if (m) return { name: 'form', id: decodeURIComponent(m[1]) };
  return { name: 'list' };
}

function loadingHtml(text) {
  return '<div class="loading-state"><span class="spinner"></span><span>' + esc(text || '正在加载 …') + '</span></div>';
}

function errorHtml(msg) {
  return '<div class="card empty"><div class="empty-icon">' + icon('alert', 26) + '</div>'
    + '<h3>加载失败</h3><p>' + esc(msg) + '</p>'
    + '<button class="btn btn-primary" type="button" onclick="location.reload()">' + icon('refresh', 14) + '重试</button></div>';
}

async function loadRoute() {
  const r = state.route;
  try {
    if (r.name === 'list') {
      if (!state.repos.length) mainEl.innerHTML = loadingHtml();
      await loadList(false);
    } else if (r.name === 'detail') {
      state.logs = [];
      state.logAutoFollow = true;
      state.detail = null;
      mainEl.innerHTML = loadingHtml();
      await loadDetail(r.id, false);
    } else if (r.name === 'form') {
      mainEl.innerHTML = loadingHtml();
      await loadForm(r.id);
    } else if (r.name === 'settings') {
      mainEl.innerHTML = loadingHtml();
      await loadSettings();
    }
  } catch (e) {
    mainEl.innerHTML = errorHtml(e.message);
  }
  updateChrome();
}

/* ------------------------------------------------------------------ */
/* 列表页                                                              */
/* ------------------------------------------------------------------ */

async function loadList(silent) {
  const [ov, repos] = await Promise.all([api('GET', '/api/overview'), api('GET', '/api/repos')]);
  state.overview = ov;
  state.repos = repos || [];
  updateChrome();
  if (state.route.name === 'list') renderList();
}

function statusChip(r) {
  if (r.status === 'syncing') {
    return '<span class="chip syncing" title="' + esc(r.activity || '') + '"><span class="dot"></span>同步中</span>';
  }
  if (r.status === 'conflict') return '<span class="chip conflict"><span class="dot"></span>冲突 ' + esc(r.conflicts) + '</span>';
  if (r.status === 'failed') return '<span class="chip failed"><span class="dot"></span>失败</span>';
  if (r.status === 'ok') return '<span class="chip ok"><span class="dot"></span>已同步</span>';
  return '<span class="chip idle"><span class="dot"></span>未同步</span>';
}

function statHtml(tone, ic, label, value, small) {
  return '<div class="stat"><span class="stat-icon ' + tone + '">' + icon(ic, 18) + '</span>'
    + '<div><div class="label">' + esc(label) + '</div><div class="value' + (small ? ' small' : '') + '">' + esc(value) + '</div></div></div>';
}

function conflictBoxHtml(repoId, c, dim) {
  return '<div class="conflict-box' + (dim ? ' more' : '') + '">'
    + '<div class="conflict-main">'
    + '<div class="conflict-title"><span class="ref">' + esc(c.ref) + '</span><span class="conflict-kind">· ' + esc(KIND_TEXT[c.kind] || c.kind) + '</span></div>'
    + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha)) + '</div>'
    + '</div>'
    + '<div class="conflict-actions">'
    + '<button class="btn btn-sm" type="button" data-resolve="' + esc(repoId) + '" data-ref="' + esc(c.ref) + '" data-action="ignore">跳过</button>'
    + '<button class="btn btn-sm" type="button" data-resolve="' + esc(repoId) + '" data-ref="' + esc(c.ref) + '" data-action="overwrite">以源覆盖</button>'
    + '</div></div>';
}

function repoCardHtml(r) {
  const sub = r.enabled
    ? ('<span class="repo-scope">' + esc((r.include || []).join(' · ') || '（未设置范围）') + '</span>')
    : '已停用 · 不参与定时对账';
  const href = '#/repo/' + encodeURIComponent(r.id);
  const search = [r.name, r.id, r.source_host, r.target_host, r.source_url, r.target_url].join(' ').toLowerCase();
  const confs = r.open_conflicts || [];
  let html = '<article class="repo-card is-clickable" data-open="' + esc(href) + '" data-status="' + esc(r.status || 'idle') + '" data-search="' + esc(search) + '">'
    + '<div class="repo-card-head">'
    + '<div class="repo-info">'
    + '<div class="repo-title-row"><a class="repo-name" href="' + href + '">' + esc(r.name) + '</a>' + statusChip(r)
    + (r.enabled ? '' : '<span class="chip idle"><span class="dot"></span>已停用</span>') + '</div>'
    + '<div class="repo-route"><span class="host-tag" title="' + esc(r.source_url || r.source_host) + '">' + icon('download', 12) + esc(r.source_host || '—') + '</span>'
    + icon('arrowRight', 13)
    + '<span class="host-tag" title="' + esc(r.target_url || r.target_host) + '">' + icon('upload', 12) + esc(r.target_host || '—') + '</span></div>'
    + '<div class="repo-sub">' + icon('branches', 12) + ' ' + sub + '</div>'
    + '</div>'
    + '<div class="repo-side">'
    + '<div class="repo-time"><div class="t-label">上次同步</div><div class="t-val" title="' + esc(r.last_synced_at || '') + '">' + (r.last_synced_at ? timeAgo(r.last_synced_at) : '从未同步') + '</div></div>'
    + '<div class="repo-actions">'
    + '<button class="btn btn-sm" type="button" data-sync="' + esc(r.id) + '"' + (r.running ? ' disabled' : '') + '>' + (r.running ? '<span class="spinner"></span>同步中…' : icon('play', 13) + '立即同步') + '</button>'
    + '<a class="btn btn-sm btn-ghost" href="' + href + '">详情</a>'
    + '</div></div></div>';
  if (confs.length) {
    html += '<div class="repo-conflicts">';
    confs.slice(0, 2).forEach((c, i) => { html += conflictBoxHtml(r.id, c, i > 0); });
    if (confs.length > 2) {
      html += '<div class="conflict-box more"><div class="conflict-main"><div class="conflict-title">还有 ' + (confs.length - 2) + ' 个冲突待处理</div></div>'
        + '<div class="conflict-actions"><a class="btn btn-sm" href="' + href + '">查看详情</a></div></div>';
    }
    html += '</div>';
  }
  html += '</article>';
  return html;
}

function renderList() {
  const ov = state.overview || {};
  const repos = state.repos || [];
  const prevActive = document.activeElement;
  const wasSearch = prevActive && prevActive.id === 'repo-search';
  const selStart = wasSearch ? prevActive.selectionStart : null;

  let html = '<div class="page-head"><div><h1>仓库</h1>'
    + '<p class="page-sub">把远程 Git 仓库的新提交单向同步到目标仓库，目标端被改动时会标记冲突，不会盲目覆盖。</p></div>'
    + '<div class="page-actions"><button class="btn" type="button" data-refresh-list>' + icon('refresh', 14) + '刷新</button>'
    + '<a class="btn btn-primary" href="#/new">' + icon('plus', 14) + '添加仓库</a></div></div>';

  html += '<div class="stats">'
    + statHtml('blue', 'folder', '已配置仓库', ov.repo_count != null ? ov.repo_count : repos.length)
    + statHtml('amber', 'alert', '待处理冲突', ov.conflict_count != null ? ov.conflict_count : 0)
    + statHtml('green', 'layers', '已同步 ref', ov.ref_count != null ? ov.ref_count : 0)
    + statHtml('gray', 'clock', '上次全量对账', ov.last_reconcile ? timeAgo(ov.last_reconcile) : '尚未对账', true)
    + '</div>';

  if (!repos.length) {
    html += '<div class="card empty"><div class="empty-icon">' + icon('repo', 28) + '</div>'
      + '<h3>还没有仓库</h3>'
      + '<p>添加第一个仓库，填上源仓库与目标仓库的地址（不限于 GitHub / GitLab，Gitee、Gitea、Bitbucket、自建服务或本地路径都行），就能开始同步。</p>'
      + '<a class="btn btn-primary" href="#/new">' + icon('plus', 14) + '添加仓库</a></div>';
    mainEl.innerHTML = html;
    return;
  }

  const cnt = { all: repos.length, conflict: 0, failed: 0, ok: 0, other: 0 };
  for (const r of repos) {
    if (r.status === 'conflict') cnt.conflict++;
    else if (r.status === 'failed') cnt.failed++;
    else if (r.status === 'ok') cnt.ok++;
    else cnt.other++;
  }
  const filters = [['all', '全部'], ['conflict', '冲突'], ['failed', '失败'], ['ok', '已同步'], ['other', '未同步']];
  html += '<div class="toolbar">'
    + '<div class="search-box">' + icon('search', 15)
    + '<input type="text" id="repo-search" placeholder="搜索仓库名称、主机或地址 …" value="' + esc(state.listQuery) + '" autocomplete="off" spellcheck="false"></div>'
    + '<div class="filters">' + filters.map((f) =>
      '<button type="button" data-filter="' + f[0] + '"' + (state.listStatus === f[0] ? ' class="active"' : '') + '>' + f[1] + ' ' + cnt[f[0]] + '</button>').join('') + '</div>'
    + '</div>';

  html += '<div class="repo-list" id="repo-list">';
  for (const r of repos) html += repoCardHtml(r);
  html += '</div>';

  html += '<div class="card empty" id="filter-empty" style="display:none"><div class="empty-icon">' + icon('search', 26) + '</div>'
    + '<h3>没有匹配的仓库</h3><p>换个关键词，或切换到「全部」查看所有仓库。</p></div>';

  mainEl.innerHTML = html;
  if (wasSearch) {
    const el = $('#repo-search');
    if (el) {
      el.focus();
      try { el.setSelectionRange(selStart, selStart); } catch (e) { /* ignore */ }
    }
  }
  applyFilters();
}

function applyFilters() {
  const q = (state.listQuery || '').trim().toLowerCase();
  const st = state.listStatus || 'all';
  let shown = 0;
  $$('.repo-card').forEach((card) => {
    const status = card.getAttribute('data-status') || 'idle';
    const cat = status === 'conflict' ? 'conflict' : status === 'failed' ? 'failed' : status === 'ok' ? 'ok' : 'other';
    const okStatus = st === 'all' || cat === st;
    const search = card.getAttribute('data-search') || '';
    const okQuery = !q || search.indexOf(q) !== -1;
    const show = okStatus && okQuery;
    card.style.display = show ? '' : 'none';
    if (show) shown++;
  });
  const none = $('#filter-empty');
  if (none) none.style.display = shown ? 'none' : '';
}

/* ------------------------------------------------------------------ */
/* 详情页                                                              */
/* ------------------------------------------------------------------ */

async function loadDetail(id, silent) {
  const d = await api('GET', '/api/repos/' + encodeURIComponent(id));
  state.detail = d;
  if (!silent) state.logs = (d.logs || []).slice(-400);
  if (state.route.name === 'detail' && state.route.id === id) renderDetail();
  if (!silent) refreshOverview();
}

async function refreshOverview() {
  try {
    state.overview = await api('GET', '/api/overview');
    updateChrome();
  } catch (e) { /* ignore */ }
}

function kv(label, valueHtml) {
  return '<dt>' + esc(label) + '</dt><dd>' + valueHtml + '</dd>';
}

function tokenFromHtml(from) {
  if (from === 'default') {
    return '<span class="chip syncing"><span class="dot"></span>默认令牌</span><div class="hint">本仓库未单独设置，使用设置页的默认令牌</div>';
  }
  if (from === 'repo') {
    return '<span class="chip ok"><span class="dot"></span>已设置</span><div class="hint">本仓库专属令牌，优先于默认令牌</div>';
  }
  return '<span class="chip idle"><span class="dot"></span>未设置</span><div class="hint">公开仓库可留空；需要认证时到「编辑」或「设置 → 默认访问令牌」填写</div>';
}

function logLineClass(l) {
  if (/失败|! /.test(l)) return ' err';
  if (/成功|完成|已同步|done/i.test(l)) return ' ok';
  return '';
}

function logLinesHtml(lines) {
  if (!lines || !lines.length) return '<span class="log-empty">暂时没有日志。点击「立即同步」查看过程。</span>';
  return lines.map((l) => '<div class="log-line' + logLineClass(l) + '">' + esc(l) + '</div>').join('');
}

function updateFollowBtn() {
  const b = $('#log-follow');
  if (!b) return;
  b.innerHTML = icon('terminal', 13) + '<span>自动滚动：' + (state.logAutoFollow ? '开' : '关') + '</span>';
}

function renderDetail() {
  const d = state.detail;
  if (!d) return;
  const p = d.policy || {};
  const confs = d.all_conflicts || [];
  const openConfs = confs.filter((c) => c.status === 'open' || c.status === '');
  const otherConfs = confs.filter((c) => c.status === 'ignored' || c.status === 'overwrite');
  const oldPane = $('#log-pane');
  const oldScroll = oldPane ? oldPane.scrollTop : null;

  let html = '<a class="back" href="#/">' + icon('arrowLeft', 14) + '返回仓库列表</a>';
  html += '<div class="page-head"><div><h1>' + esc(d.name) + ' <span class="badge-row">' + statusChip(d)
    + (d.enabled ? '' : '<span class="chip idle"><span class="dot"></span>已停用</span>') + '</span></h1>'
    + '<p class="page-sub">' + esc(d.source_url) + ' → ' + esc(d.target_url) + '</p></div>'
    + '<div class="page-actions">'
    + '<button class="btn btn-primary" type="button" data-sync="' + esc(d.id) + '"' + (d.running ? ' disabled' : '') + '>'
    + (d.running ? '<span class="spinner"></span>同步中…' : icon('play', 14) + '立即同步') + '</button>'
    + '<a class="btn" href="#/edit/' + encodeURIComponent(d.id) + '">' + icon('edit', 14) + '编辑</a>'
    + '<button class="btn btn-danger" type="button" data-delete="' + esc(d.id) + '">' + icon('trash', 14) + '删除</button>'
    + '</div></div>';

  const lastRun = d.last_run;
  if (lastRun && lastRun.status === 'failed' && !d.running) {
    html += '<div class="fail-box"><div class="fail-main"><span class="fail-icon">' + icon('alert', 18) + '</span><div>'
      + '<div class="fail-title">最近一次同步失败</div>'
      + '<div class="fail-text">' + esc(lastRun.error || '未知错误') + '</div></div></div>'
      + '<div class="conflict-actions"><a class="btn btn-sm" href="#/edit/' + encodeURIComponent(d.id) + '">编辑仓库</a>'
      + '<button class="btn btn-sm" type="button" data-sync="' + esc(d.id) + '">' + icon('refresh', 13) + '重试</button></div></div>';
  }

  html += '<div class="detail-grid">';
  html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('shield', 15) + '同步设置</span></div><dl class="kv">'
    + kv('同步范围', (d.include || []).map((x) => '<span class="mono">' + esc(x) + '</span>').join('<br>') || '—')
    + ((d.exclude && d.exclude.length) ? kv('排除', d.exclude.map((x) => '<span class="mono">' + esc(x) + '</span>').join('<br>')) : '')
    + kv('目标被改动', esc((POLICY_TEXT.on_conflict || {})[p.on_conflict] || p.on_conflict))
    + kv('源端重写历史', esc((POLICY_TEXT.force_push || {})[p.force_push] || p.force_push))
    + kv('同名 tag 变更', esc((POLICY_TEXT.rewrite_tag || {})[p.rewrite_tag] || p.rewrite_tag))
    + kv('删除传播', p.propagate_delete ? '开启（只删除由本工具推送过的 ref）' : '关闭（源端删除不影响目标）')
    + kv('CI 跳过', esc((POLICY_TEXT.skip_ci || {})[p.skip_ci] || p.skip_ci))
    + kv('源令牌', tokenFromHtml(d.source_token_source || ''))
    + kv('目标令牌', tokenFromHtml(d.target_token_source || ''))
    + kv('镜像目录', '<span class="mono">' + esc(d.mirror_dir) + '</span>')
    + '</dl></div>';
  html += '<div class="card"><div class="card-title"><span class="title-left"><span class="log-dot"></span>' + icon('terminal', 15) + '实时日志</span>'
    + '<span class="log-toolbar">'
    + '<button class="btn btn-sm btn-ghost" type="button" id="log-follow" data-follow>' + icon('terminal', 13) + '<span>自动滚动：' + (state.logAutoFollow ? '开' : '关') + '</span></button>'
    + '<button class="btn btn-sm btn-ghost" type="button" data-copy-log>' + icon('copy', 13) + '<span>复制</span></button>'
    + '</span></div>'
    + '<div class="log-pane" id="log-pane">' + logLinesHtml(state.logs) + '</div></div>';
  html += '</div>';

  if (openConfs.length || otherConfs.length) {
    html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('alert', 15) + '冲突处理</span><span class="sub">' + openConfs.length + ' 个待处理</span></div>';
    for (const c of openConfs) {
      html += '<div class="conflict-item"><div class="conflict-main"><div class="conflict-title"><span class="ref">' + esc(c.ref) + '</span>'
        + '<span class="conflict-kind">· ' + esc(KIND_TEXT[c.kind] || c.kind) + '</span></div>'
        + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha))
        + ' · ' + esc(timeAgo(c.detected_at)) + '</div>'
        + (c.message ? '<div class="conflict-message">' + esc(c.message) + '</div>' : '')
        + '</div>'
        + '<div class="conflict-actions">'
        + '<button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="ignore">跳过</button>'
        + '<button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="overwrite">以源覆盖</button>'
        + '</div></div>';
    }
    for (const c of otherConfs) {
      const ignored = c.status === 'ignored';
      html += '<div class="conflict-item resolved"><div class="conflict-main"><div class="conflict-title"><span class="ref">' + esc(c.ref) + '</span>'
        + '<span class="conflict-kind">· ' + esc(KIND_TEXT[c.kind] || c.kind) + '</span>'
        + '<span class="chip ' + (ignored ? 'idle' : 'syncing') + '">' + (ignored ? '已跳过' : '待覆盖') + '</span></div>'
        + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha)) + '</div></div>'
        + '<div class="conflict-actions"><button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="reopen">重新检测</button></div></div>';
    }
    html += '</div>';
  }

  html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('branches', 15) + '已跟踪的 ref</span><span class="sub">共 ' + (d.refs || []).length + ' 条</span></div>';
  if (!d.refs || !d.refs.length) {
    html += '<div class="empty"><div class="empty-icon">' + icon('branches', 26) + '</div><h3>还没有基线</h3><p>点击「立即同步」，第一次成功后这里会出现每条 ref 的同步状态。</p></div>';
  } else {
    html += '<div class="table-wrap"><table class="table"><thead><tr><th>ref</th><th>源 SHA（基线）</th><th>目标 SHA</th><th>上次同步</th><th>状态</th></tr></thead><tbody>';
    for (const r of d.refs) {
      let st;
      if (r.conflict && r.conflict.status === 'ignored') {
        st = '<span class="chip idle"><span class="dot"></span>冲突已跳过</span>';
      } else if (r.conflict) {
        st = '<span class="chip conflict"><span class="dot"></span>' + esc(KIND_TEXT[r.conflict.kind] || '冲突') + '</span>';
      } else {
        st = '<span class="chip ok"><span class="dot"></span>已同步</span>';
      }
      html += '<tr><td class="ref">' + esc(r.ref) + '</td><td class="sha">' + esc(short(r.source_sha)) + '</td><td class="sha">' + esc(short(r.target_sha))
        + '</td><td class="msg">' + (r.synced_at ? timeAgo(r.synced_at) : '—') + '</td><td>' + st + '</td></tr>';
    }
    html += '</tbody></table></div>';
  }
  html += '</div>';

  html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('clock', 15) + '运行历史</span><span class="sub">最近 20 次</span></div>';
  if (!d.runs || !d.runs.length) {
    html += '<div class="empty"><div class="empty-icon">' + icon('clock', 26) + '</div><h3>暂无运行记录</h3><p>同步执行后，每次运行的时间、触发方式、结果与耗时都会记录在这里。</p></div>';
  } else {
    html += '<div class="table-wrap"><table class="table"><thead><tr><th>开始时间</th><th>触发</th><th>结果</th><th>摘要</th><th>耗时</th></tr></thead><tbody>';
    for (const run of d.runs) {
      const okRun = run.status === 'success';
      const msg = okRun ? (run.summary || '成功') : (run.error || '失败');
      html += '<tr><td class="msg">' + esc(fmtTime(run.started_at)) + '</td><td class="msg">' + esc(TRIGGER_TEXT[run.trigger] || run.trigger)
        + '</td><td><span class="badge-' + (okRun ? 'ok' : 'bad') + '">' + icon(okRun ? 'check' : 'x', 12) + (okRun ? '成功' : '失败') + '</span></td>'
        + '<td class="msg' + (okRun ? '' : ' bad') + '">' + esc(msg) + '</td><td class="msg">' + esc(fmtDur(run.duration_ms)) + '</td></tr>';
    }
    html += '</tbody></table></div>';
  }
  html += '</div>';

  mainEl.innerHTML = html;

  const pane = $('#log-pane');
  if (pane) {
    if (state.logAutoFollow) pane.scrollTop = pane.scrollHeight;
    else if (oldScroll != null) pane.scrollTop = oldScroll;
    pane.addEventListener('scroll', () => {
      const atBottom = pane.scrollHeight - pane.scrollTop - pane.clientHeight < 24;
      if (atBottom !== state.logAutoFollow) {
        state.logAutoFollow = atBottom;
        updateFollowBtn();
      }
    });
  }
}

function appendLog(line) {
  state.logs.push(line);
  if (state.logs.length > 400) state.logs = state.logs.slice(-400);
  const pane = $('#log-pane');
  if (!pane) return;
  const empty = pane.querySelector('.log-empty');
  if (empty) empty.remove();
  const div = document.createElement('div');
  div.className = 'log-line' + logLineClass(line);
  div.textContent = line;
  pane.appendChild(div);
  while (pane.children.length > 400) pane.removeChild(pane.firstChild);
  if (state.logAutoFollow) pane.scrollTop = pane.scrollHeight;
}

/* ------------------------------------------------------------------ */
/* 添加 / 编辑仓库                                                      */
/* ------------------------------------------------------------------ */

async function loadForm(id) {
  try {
    const [ov, st] = await Promise.all([api('GET', '/api/overview'), api('GET', '/api/settings')]);
    state.overview = ov;
    const dt = st.default_tokens || {};
    state.formDefaults = { src: !!dt.source, tgt: !!dt.target };
  } catch (e) {
    state.formDefaults = { src: false, tgt: false };
  }
  if (id) {
    const d = await api('GET', '/api/repos/' + encodeURIComponent(id));
    const p = Object.assign({ on_conflict: 'alarm', propagate_delete: true, rewrite_tag: 'alarm', force_push: 'follow', skip_ci: 'auto' }, d.policy || {});
    state.form = {
      id: d.id, name: d.name, enabled: d.enabled,
      source: { url: d.source_url, username: d.source_username || '' },
      target: { url: d.target_url, username: d.target_username || '' },
      include: (d.include || []).join('\n'),
      exclude: (d.exclude || []).join('\n'),
      policy: p,
      has_src: d.has_source_token, has_tgt: d.has_target_token,
    };
  } else {
    state.form = {
      id: null, name: '', enabled: true,
      source: { url: '', username: '' },
      target: { url: '', username: '' },
      include: 'refs/heads/*\nrefs/tags/*',
      exclude: '',
      policy: { on_conflict: 'alarm', propagate_delete: true, rewrite_tag: 'alarm', force_push: 'follow', skip_ci: 'auto' },
      has_src: false, has_tgt: false,
    };
  }
  renderForm();
}

function sel(name, value, options) {
  return '<select name="' + name + '">' + options.map((o) =>
    '<option value="' + esc(o[0]) + '"' + (o[0] === value ? ' selected' : '') + '>' + esc(o[1]) + '</option>').join('') + '</select>';
}

function endpointCard(prefix, title, sub, urlPh, tokenPh, hasToken, hasDefault, defLabel, badge) {
  const ep = prefix === 'src' ? state.form.source : state.form.target;
  const ph = hasToken ? '已保存，留空则不修改' : (hasDefault ? '留空则使用默认令牌（已在设置页配置）' : tokenPh);
  let hint = '';
  if (hasToken) {
    hint = '<div class="hint">本仓库使用自己的令牌，优先于设置页的默认令牌</div>';
  } else if (hasDefault) {
    hint = '<div class="hint">已配置默认' + esc(defLabel) + '，这里留空即可；填写后将用本仓库专属令牌覆盖默认值</div>';
  }
  return '<div class="card"><div class="card-title"><span class="title-left"><span class="section-badge' + (prefix === 'tgt' ? ' target' : '') + '">' + badge + '</span>' + title + '</span><span class="sub">' + sub + '</span></div><div class="card-body">'
    + '<div class="field"><label>仓库地址</label><input type="text" name="' + prefix + '_url" value="' + esc(ep.url || '') + '" placeholder="' + esc(urlPh) + '" spellcheck="false"></div>'
    + '<div class="field"><label>访问令牌（Token）</label><div class="input-wrap">'
    + '<input type="password" name="' + prefix + '_token" value="" autocomplete="new-password" placeholder="' + esc(ph) + '">'
    + '<button class="input-eye" type="button" data-eye="' + prefix + '" title="显示 / 隐藏令牌" aria-label="显示或隐藏令牌">' + icon('eye', 15) + '</button></div>' + hint + '</div>'
    + '<div class="field"><label>认证用户名（可选）</label><input type="text" name="' + prefix + '_username" value="' + esc(ep.username || '') + '" placeholder="留空自动识别：GitHub 用 x-access-token，Bitbucket 用 x-token-auth，其余用 oauth2" spellcheck="false">'
    + '<div class="hint">只有自建服务要求固定用户名时才需要填；填了会替换自动识别的用户名，密码仍然是上面的令牌。使用 ssh:// 或本地路径时此项无效</div></div>'
    + (hasToken ? '<label class="check"><input type="checkbox" name="' + prefix + '_clear"> 清除本仓库已保存的令牌' + (hasDefault ? '（清除后改用默认令牌）' : '') + '</label>' : '')
    + '<div class="test-row"><button class="btn btn-sm" type="button" data-test="' + prefix + '">' + icon('wifi', 14) + '测试连接</button><span class="test-result" id="test-' + prefix + '"></span></div>'
    + '</div></div>';
}

function renderForm() {
  const f = state.form;
  const isEdit = !!f.id;
  const backHref = isEdit ? '#/repo/' + encodeURIComponent(f.id) : '#/';
  let html = '<a class="back" href="' + backHref + '">' + icon('arrowLeft', 14) + (isEdit ? '返回仓库详情' : '返回仓库列表') + '</a>';
  html += '<div class="page-head"><div><h1>' + (isEdit ? '编辑仓库' : '添加仓库') + '</h1>'
    + '<p class="page-sub">' + (isEdit ? esc(f.id) : '源仓库只读拉取，目标仓库需要有写权限；两端都不限于 GitHub / GitLab') + '</p></div></div>';
  html += '<form id="repo-form" autocomplete="off">';
  html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('edit', 15) + '基本信息</span></div><div class="card-body">'
    + '<div class="field"><label>仓库名称</label><input type="text" name="name" value="' + esc(f.name) + '" placeholder="例如 acme/web-portal（留空则从地址自动推断）"></div>'
    + '<div class="switch-row"><div class="sw-text"><div class="sw-title">启用定时对账</div><div class="sw-desc">关闭后不再自动定时同步，但仍可以在列表或详情页点击「立即同步」手动触发</div></div>'
    + '<label class="switch"><input type="checkbox" name="enabled"' + (f.enabled ? ' checked' : '') + '><span class="track"></span></label></div>'
    + '</div></div>';
  const fd = state.formDefaults || { src: false, tgt: false };
  html += '<div class="form-grid mt16">';
  html += endpointCard('src', '源仓库（只读拉取）', 'GitHub / GitLab / Gitee / Gitea / Bitbucket / 自建', 'https://github.com/owner/repo.git', '私有仓库必填：GitHub 填 ghp_… / github_pat_…，GitLab 填 glpat_…，Gitee/Gitea 填私人令牌；公开仓库可留空', f.has_src, fd.src, '源仓库令牌', '源');
  html += endpointCard('tgt', '目标仓库（写入推送）', '需有推送权限，不限于 GitLab', 'https://gitlab.example.com/group/repo.git', '推送需要写权限：GitLab 填 glpat_…（write_repository），GitHub 填 ghp_…（repo 写权限），Gitee/Gitea 填私人令牌；自建/私有仓库必填', f.has_tgt, fd.tgt, '目标仓库令牌', '目');
  html += '</div>';
  html += '<div class="card mt16"><div class="card-title"><span class="title-left">' + icon('branches', 15) + '同步范围与策略</span></div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>包含的 ref（每行一条，支持 * 通配）</label><textarea name="include" rows="4" spellcheck="false">' + esc(f.include) + '</textarea><div class="hint">* 会跨过 / 匹配，所以 refs/heads/* 也覆盖 release/1.0 这类分支</div></div>'
    + '<div class="field"><label>排除的 ref（每行一条）</label><textarea name="exclude" rows="4" spellcheck="false">' + esc(f.exclude) + '</textarea><div class="hint">例如 refs/heads/gh-pages、refs/tags/*-rc*</div></div>'
    + '<div class="field"><label>目标端被直接改动时</label>' + sel('on_conflict', f.policy.on_conflict, [['alarm', '标记冲突，等待人工处理'], ['overwrite', '自动以源覆盖']]) + '</div>'
    + '<div class="field"><label>源端重写历史（force push）时</label>' + sel('force_push', f.policy.force_push, [['follow', '跟随源端，允许重写目标'], ['reject', '拒绝并标记冲突']]) + '</div>'
    + '<div class="field"><label>源端同名 tag 指向变化时</label>' + sel('rewrite_tag', f.policy.rewrite_tag, [['alarm', '标记冲突，等待人工处理'], ['overwrite', '自动覆盖']]) + '</div>'
    + '<div class="field"><label>推送时跳过 CI</label>' + sel('skip_ci', f.policy.skip_ci, [['auto', '自动（仅当目标识别为 GitLab 时跳过）'], ['on', '总是跳过'], ['off', '不跳过']])
    + '<div class="hint">GitLab 用推送选项 ci.skip 跳过流水线；GitHub / Gitee / Gitea 等没有这个选项，请选「不跳过」。自建 GitLab 域名不含 gitlab 时选「总是跳过」（非 GitLab 目标用它会推送失败）</div></div>'
    + '</div>'
    + '<div class="switch-row mt8"><div class="sw-text"><div class="sw-title">源端删除分支 / 标签时同步删除目标端</div><div class="sw-desc">只删除由本工具推送过的 ref；目标端被本地改动过时会记冲突而不会删除</div></div>'
    + '<label class="switch"><input type="checkbox" name="propagate_delete"' + (f.policy.propagate_delete ? ' checked' : '') + '><span class="track"></span></label></div>'
    + '</div></div>';
  html += '<div class="form-actions"><span class="note">' + (isEdit ? '保存后对下一次同步生效' : '保存后会立即开始首次同步') + '</span>'
    + '<a class="btn btn-ghost" href="' + backHref + '">取消</a>'
    + '<button class="btn btn-primary" type="submit">' + (isEdit ? '保存修改' : '添加并开始同步') + '</button></div>';
  html += '</form>';
  mainEl.innerHTML = html;
}

function readForm() {
  const form = $('#repo-form');
  const fd = new FormData(form);
  const lines = (s) => String(s || '').split(/[\n,]+/).map((x) => x.trim()).filter(Boolean);
  return {
    name: String(fd.get('name') || '').trim(),
    enabled: fd.get('enabled') === 'on',
    source: { url: String(fd.get('src_url') || '').trim(), token: String(fd.get('src_token') || '').trim(), clear_token: fd.get('src_clear') === 'on', username: String(fd.get('src_username') || '').trim() },
    target: { url: String(fd.get('tgt_url') || '').trim(), token: String(fd.get('tgt_token') || '').trim(), clear_token: fd.get('tgt_clear') === 'on', username: String(fd.get('tgt_username') || '').trim() },
    refs: { include: lines(fd.get('include')), exclude: lines(fd.get('exclude')) },
    policy: {
      on_conflict: fd.get('on_conflict'),
      propagate_delete: fd.get('propagate_delete') === 'on',
      rewrite_tag: fd.get('rewrite_tag'),
      force_push: fd.get('force_push'),
      skip_ci: fd.get('skip_ci'),
    },
  };
}

async function runTest(side) {
  const form = $('#repo-form');
  if (!form) return;
  const fd = new FormData(form);
  const url = String(fd.get(side + '_url') || '').trim();
  const token = String(fd.get(side + '_token') || '').trim();
  const username = String(fd.get(side + '_username') || '').trim();
  const el = $('#test-' + side);
  const btn = form.querySelector('[data-test="' + side + '"]');
  if (btn) btn.disabled = true;
  if (el) { el.className = 'test-result'; el.innerHTML = '<span class="spinner"></span>正在连接 …'; }
  try {
    const res = await api('POST', '/api/test', { url: url, token: token, username: username, kind: side, repo_id: (state.form && state.form.id) || '' });
    if (el) {
      el.className = 'test-result ' + (res.ok ? 'ok' : 'bad');
      el.innerHTML = icon(res.ok ? 'checkCircle' : 'alert', 14) + '<span>' + esc(res.message || (res.ok ? '连接成功' : '连接失败')) + '</span>';
    }
  } catch (e) {
    if (el) { el.className = 'test-result bad'; el.innerHTML = icon('alert', 14) + '<span>' + esc(e.message) + '</span>'; }
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function saveRepo(form) {
  const payload = readForm();
  if (!payload.source.url || !payload.target.url) {
    toast('请填写源仓库地址和目标仓库地址', 'bad');
    return;
  }
  const btn = form.querySelector('button[type="submit"]');
  const origHtml = btn ? btn.innerHTML : '';
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spinner"></span>保存中 …'; }
  try {
    let saved;
    if (state.form && state.form.id) {
      saved = await api('PUT', '/api/repos/' + encodeURIComponent(state.form.id), payload);
      toast('已保存', 'ok');
    } else {
      saved = await api('POST', '/api/repos', payload);
      toast('已添加，正在首次同步 …', 'ok');
    }
    location.hash = '#/repo/' + encodeURIComponent(saved.id);
  } catch (e) {
    if (btn) { btn.disabled = false; btn.innerHTML = origHtml; }
    toast(e.message, 'bad');
  }
}

/* ------------------------------------------------------------------ */
/* 设置页                                                              */
/* ------------------------------------------------------------------ */

async function loadSettings() {
  const [ov, st] = await Promise.all([api('GET', '/api/overview'), api('GET', '/api/settings')]);
  state.overview = ov;
  state.settings = st;
  updateChrome();
  renderSettings();
}

function effectiveProxyText(px) {
  if (!px) return '未知';
  if (px.source === 'env') return '环境变量代理 ' + (px.url || '');
  if (px.enabled && px.source === 'system') return '系统代理 ' + (px.url || '');
  if (px.enabled && px.source === 'manual') return '手动代理 ' + (px.url || '');
  if (px.mode === 'none') return '直连（已关闭代理）';
  return '直连（未检测到可用的系统代理）';
}

function themeCard(value, current, name, desc) {
  const checked = value === current ? ' checked' : '';
  return '<label class="theme-card"><input type="radio" name="theme" value="' + value + '"' + checked + '>'
    + '<span class="theme-card-body"><span class="theme-swatch ' + value + '"><span class="sw-side"></span><span class="sw-main"><span class="sw-bar"></span><span class="sw-card"></span></span></span>'
    + '<span class="theme-text"><span class="theme-name">' + esc(name) + '</span><span class="theme-desc">' + esc(desc) + '</span></span></span></label>';
}

function renderSettings() {
  const s = state.settings || {};
  const ov = state.overview || {};
  const git = ov.git || {};
  const px = ov.proxy || {};
  const pc = s.proxy || { mode: 'system', url: '' };
  const dt = s.default_tokens || {};
  const gitSrc = git.source === 'bundled' ? '（随包 MinGit）' : git.source === 'system' ? '（系统 Git）' : '';
  const gitTag = git.source === 'bundled' ? '已内置' : git.source === 'system' ? '系统' : '未找到';
  const theme = s.theme === 'dark' ? 'dark' : 'light';
  let html = '<div class="page-head"><div><h1>设置</h1><p class="page-sub">外观主题、对账节奏、默认令牌、网络代理与运行环境</p></div></div>';
  html += '<form id="settings-form">';
  html += '<div class="card"><div class="card-title"><span class="title-left">' + icon('eye', 15) + '外观主题</span><span class="sub">默认浅色；点选可立即预览，保存设置后持久生效</span></div><div class="card-body">'
    + '<div class="theme-options">'
    + themeCard('light', theme, '浅色', '默认，明亮清爽')
    + themeCard('dark', theme, '深色', '夜间护眼')
    + '</div></div></div>';
  html += '<div class="card mt16"><div class="card-title"><span class="title-left">' + icon('clock', 15) + '同步节奏</span></div><div class="card-body"><div class="form-grid three">'
    + '<div class="field"><label>定时对账间隔</label><input type="text" name="reconcile_every" value="' + esc(s.reconcile_every || '') + '" placeholder="60s"><div class="hint">支持 30s、5m、1h；改完下一次计时生效</div></div>'
    + '<div class="field"><label>全局最大并发同步数</label><input type="number" name="max_concurrent" min="1" max="16" value="' + esc(s.max_concurrent != null ? s.max_concurrent : 2) + '"><div class="hint">同一仓库永远串行，这里是不同仓库之间的并行度</div></div>'
    + '<div class="field"><label>失败自动重试次数</label><input type="number" name="retry_max" min="0" max="10" value="' + esc(s.retry_max != null ? s.retry_max : 2) + '"><div class="hint">按 5s、10s、20s… 退避重试，用完后等下一轮对账</div></div>'
    + '</div></div></div>';
  html += '<div class="card mt16"><div class="card-title"><span class="title-left">' + icon('lock', 15) + '默认访问令牌</span><span class="sub">仓库自己没填令牌时自动使用</span></div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>默认源仓库令牌</label>'
    + '<input type="password" name="def_src_token" value="" autocomplete="new-password" placeholder="' + esc(dt.source ? '已保存（加密），留空则不修改' : '私有仓库填令牌，如 ghp_… / glpat_… / Gitee、Gitea 的私人令牌；公开仓库可留空') + '">'
    + '<div class="hint">当前：' + (dt.source ? '<span class="chip ok"><span class="dot"></span>已设置</span>（DPAPI 加密保存）' : '<span class="chip idle"><span class="dot"></span>未设置</span>') + '。源仓库的「访问令牌」留空时，拉取就用这个令牌（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务通用）。</div>'
    + (dt.source ? '<label class="check mt8"><input type="checkbox" name="def_src_clear"> 清除默认源仓库令牌</label>' : '')
    + '</div>'
    + '<div class="field"><label>默认目标仓库令牌</label>'
    + '<input type="password" name="def_tgt_token" value="" autocomplete="new-password" placeholder="' + esc(dt.target ? '已保存（加密），留空则不修改' : '推送需要写权限：GitLab 的 glpat_… / GitHub 的 ghp_… / Gitee、Gitea 的私人令牌') + '">'
    + '<div class="hint">当前：' + (dt.target ? '<span class="chip ok"><span class="dot"></span>已设置</span>（DPAPI 加密保存）' : '<span class="chip idle"><span class="dot"></span>未设置</span>') + '。目标仓库的「访问令牌」留空时，读取与推送都用这个令牌（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务通用）。</div>'
    + (dt.target ? '<label class="check mt8"><input type="checkbox" name="def_tgt_clear"> 清除默认目标仓库令牌</label>' : '')
    + '</div>'
    + '</div>'
    + '<div class="info-banner mt8">' + icon('info', 15) + '<div>仓库单独填写的令牌优先于默认令牌；修改默认令牌后，对所有使用默认令牌的仓库在下一次同步立即生效，不用逐个编辑。仅对 http(s) 地址生效；认证用户名默认按平台自动识别，可在仓库编辑页单独指定。</div></div>'
    + '</div></div>';
  html += '<div class="card mt16"><div class="card-title"><span class="title-left">' + icon('wifi', 15) + '网络代理</span><span class="sub">拉取源仓库、推送目标仓库时生效</span></div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>代理模式</label>' + sel('proxy_mode', pc.mode || 'system', [['system', '跟随系统代理（推荐）'], ['none', '不使用代理（直连）'], ['manual', '手动指定']])
    + '<div class="hint">跟随系统时读取 Windows「Internet 选项」里的代理；如果环境变量设了 HTTP_PROXY / HTTPS_PROXY，优先用环境变量</div></div>'
    + '<div class="field"><label>手动代理地址（仅「手动指定」时生效）</label><input type="text" name="proxy_url" value="' + esc(pc.url || '') + '" placeholder="http://127.0.0.1:7890" spellcheck="false">'
    + '<div class="hint">支持 http:// 与 socks5://；localhost、127.0.0.1 和系统例外列表始终直连</div></div>'
    + '</div>'
    + '<div class="proxy-now">' + icon('wifi', 15) + '<span>当前生效：<strong>' + esc(effectiveProxyText(px)) + '</strong></span>' + (px.note ? '　' + esc(px.note) : '') + '</div>'
    + '</div></div>';
  html += '<div class="form-actions"><button class="btn btn-primary" type="submit">' + icon('check', 14) + '保存设置</button></div></form>';
  html += '<div class="card mt16"><div class="card-title"><span class="title-left">' + icon('info', 15) + '运行环境</span></div><dl class="kv">'
    + kv('程序版本', '<span class="chip syncing"><span class="dot"></span>v' + esc(ov.version || '') + '</span>')
    + kv('监听地址', '<span class="mono">' + esc(ov.addr || '') + '</span> <button class="btn btn-sm btn-ghost" type="button" data-copy="' + esc(ov.addr || '') + '" title="复制">' + icon('copy', 12) + '</button>')
    + kv('数据目录', '<span class="mono">' + esc(ov.data_dir || '') + '</span> <button class="btn btn-sm btn-ghost" type="button" data-copy="' + esc(ov.data_dir || '') + '" title="复制">' + icon('copy', 12) + '</button>')
    + kv('Git', '<span class="mono">' + esc(git.version || '未找到') + '</span> ' + (git.source ? '<span class="chip ' + (git.source === 'bundled' ? 'ok' : 'syncing') + '"><span class="dot"></span>' + esc(gitTag) + esc(gitSrc) + '</span>' : '')
      + '<div class="hint mono">' + esc(git.bin || '') + '</div>')
    + '</dl></div>';
  mainEl.innerHTML = html;
}

async function saveSettings(form) {
  const fd = new FormData(form);
  const retry = parseInt(fd.get('retry_max'), 10);
  const btn = form.querySelector('button[type="submit"]');
  const origHtml = btn ? btn.innerHTML : '';
  if (btn) { btn.disabled = true; btn.innerHTML = '<span class="spinner"></span>保存中 …'; }
  try {
    await api('PUT', '/api/settings', {
      reconcile_every: String(fd.get('reconcile_every') || '').trim(),
      max_concurrent: parseInt(fd.get('max_concurrent'), 10) || 1,
      retry_max: isNaN(retry) ? 0 : retry,
      proxy: { mode: String(fd.get('proxy_mode') || 'system'), url: String(fd.get('proxy_url') || '').trim() },
      theme: String(fd.get('theme') || 'light'),
      defaults: {
        source_token: String(fd.get('def_src_token') || '').trim(),
        target_token: String(fd.get('def_tgt_token') || '').trim(),
        clear_source_token: fd.get('def_src_clear') === 'on',
        clear_target_token: fd.get('def_tgt_clear') === 'on',
      },
    });
    toast('设置已保存', 'ok');
    await loadSettings();
  } catch (e) {
    if (btn) { btn.disabled = false; btn.innerHTML = origHtml; }
    toast(e.message, 'bad');
  }
}

/* ------------------------------------------------------------------ */
/* 交互与实时刷新                                                       */
/* ------------------------------------------------------------------ */

mainEl.addEventListener('input', (ev) => {
  if (ev.target && ev.target.id === 'repo-search') {
    state.listQuery = ev.target.value;
    applyFilters();
  }
});

mainEl.addEventListener('change', (ev) => {
  if (ev.target && ev.target.name === 'theme') {
    applyTheme(ev.target.value);
  }
});

mainEl.addEventListener('click', async (ev) => {
  const t = ev.target.closest('[data-sync],[data-resolve],[data-delete],[data-test],[data-open],[data-refresh-list],[data-copy],[data-copy-log],[data-eye],[data-follow]');
  if (!t) return;
  try {
    if (t.hasAttribute('data-open')) {
      if (ev.target.closest('a,button')) return;
      const sel = window.getSelection ? String(window.getSelection()) : '';
      if (sel) return;
      location.hash = t.getAttribute('data-open');
      return;
    }
    if (t.hasAttribute('data-refresh-list')) {
      t.disabled = true;
      t.innerHTML = '<span class="spinner"></span>刷新中';
      try { await loadList(true); toast('已刷新'); } finally { if (t.isConnected) { t.disabled = false; t.innerHTML = icon('refresh', 14) + '刷新'; } }
      return;
    }
    if (t.hasAttribute('data-copy')) {
      const ok = await copyText(t.getAttribute('data-copy') || '');
      toast(ok ? '已复制到剪贴板' : '复制失败，请手动复制', ok ? 'ok' : 'bad');
      return;
    }
    if (t.hasAttribute('data-copy-log')) {
      const text = state.logs.join('\n');
      if (!text) { toast('暂无日志可复制'); return; }
      const ok = await copyText(text);
      toast(ok ? '日志已复制' : '复制失败', ok ? 'ok' : 'bad');
      return;
    }
    if (t.hasAttribute('data-follow')) {
      state.logAutoFollow = !state.logAutoFollow;
      updateFollowBtn();
      const pane = $('#log-pane');
      if (pane && state.logAutoFollow) pane.scrollTop = pane.scrollHeight;
      return;
    }
    if (t.hasAttribute('data-eye')) {
      const side = t.getAttribute('data-eye');
      const input = mainEl.querySelector('input[name="' + side + '_token"]');
      if (input) {
        const show = input.type === 'password';
        input.type = show ? 'text' : 'password';
        t.innerHTML = icon(show ? 'eyeOff' : 'eye', 15);
      }
      return;
    }
    if (t.hasAttribute('data-sync')) {
      const id = t.getAttribute('data-sync');
      if (t.tagName === 'BUTTON') t.disabled = true;
      await api('POST', '/api/repos/' + encodeURIComponent(id) + '/sync', {});
      toast('已开始同步，日志会实时刷新');
      setTimeout(scheduleRefresh, 300);
    } else if (t.hasAttribute('data-resolve')) {
      const id = t.getAttribute('data-resolve');
      const ref = t.getAttribute('data-ref');
      const act = t.getAttribute('data-action');
      if (act === 'overwrite') {
        const ok = await confirmDialog({
          title: '以源覆盖目标端',
          message: '将把 ' + ref + ' 在目标仓库中的内容强制替换为源仓库版本。\n目标端尚未同步的本地提交会被覆盖，且无法从本工具恢复。',
          confirmText: '确认覆盖',
          tone: 'warn',
          icon: 'alert',
        });
        if (!ok) return;
      }
      t.disabled = true;
      await api('POST', '/api/repos/' + encodeURIComponent(id) + '/conflicts/resolve', { ref: ref, action: act });
      toast(act === 'overwrite' ? '已选择以源覆盖，正在重新同步' : act === 'ignore' ? '已跳过该冲突' : '正在重新检测');
      setTimeout(scheduleRefresh, 300);
    } else if (t.hasAttribute('data-delete')) {
      const id = t.getAttribute('data-delete');
      const ok = await confirmDialog({
        title: '删除仓库',
        message: '将删除「' + id + '」的同步配置、基线状态和本地镜像。\n不会影响源仓库 / 目标仓库所在的 Git 服务。',
        confirmText: '删除仓库',
        tone: 'danger',
        icon: 'trash',
      });
      if (!ok) return;
      await api('DELETE', '/api/repos/' + encodeURIComponent(id));
      toast('已删除');
      location.hash = '#/';
    } else if (t.hasAttribute('data-test')) {
      await runTest(t.getAttribute('data-test'));
    }
  } catch (e) {
    toast(e.message, 'bad');
    if (t && t.tagName === 'BUTTON') t.disabled = false;
  }
});

mainEl.addEventListener('submit', async (ev) => {
  const form = ev.target;
  if (form.id === 'repo-form') {
    ev.preventDefault();
    await saveRepo(form);
  } else if (form.id === 'settings-form') {
    ev.preventDefault();
    await saveSettings(form);
  }
});

mainEl.addEventListener('keydown', (ev) => {
  if (ev.key === 'Enter' && ev.target && ev.target.id === 'repo-search') {
    ev.preventDefault();
  }
});

$('#btn-pause').addEventListener('click', async () => {
  const cur = state.overview ? state.overview.paused : false;
  try {
    await api('POST', '/api/pause', { paused: !cur });
    await refreshOverview();
    toast(!cur ? '已暂停定时对账（手动同步仍可使用）' : '已恢复定时对账', 'ok');
  } catch (e) {
    toast(e.message, 'bad');
  }
});

let refreshTimer = null;
function scheduleRefresh() {
  if (refreshTimer) return;
  refreshTimer = setTimeout(() => {
    refreshTimer = null;
    refreshCurrent();
  }, 280);
}

async function refreshCurrent() {
  const r = state.route;
  try {
    if (r.name === 'list') await loadList(true);
    else if (r.name === 'detail') await loadDetail(r.id, true);
  } catch (e) { /* 下一次事件或操作时再刷新 */ }
}

function connectEvents() {
  const es = new EventSource('/api/events');
  es.onmessage = (ev) => {
    let msg;
    try { msg = JSON.parse(ev.data); } catch (e) { return; }
    if (msg.type === 'log') {
      if (state.route.name === 'detail' && state.route.id === msg.repo) appendLog(msg.line);
      return;
    }
    if (msg.type === 'settings') {
      if (state.route.name === 'settings') loadSettings().catch(() => {});
      return;
    }
    scheduleRefresh();
  };
}

function init() {
  state.route = parseHash();
  loadRoute();
  connectEvents();
  // 相对时间定时刷新（不打扰表单编辑）
  setInterval(() => {
    if (document.hidden) return;
    if (state.route.name === 'list' || state.route.name === 'detail') refreshCurrent();
  }, 20000);
}

window.addEventListener('hashchange', () => {
  state.route = parseHash();
  window.scrollTo(0, 0);
  loadRoute();
});

init();
