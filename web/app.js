'use strict';

const $ = (sel, root) => (root || document).querySelector(sel);
const mainEl = $('#main');

const state = {
  overview: null,
  repos: [],
  detail: null,
  route: { name: 'list' },
  logs: [],
  form: null,
  formDefaults: { src: false, tgt: false },
  settings: null,
};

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

let toastTimer = null;
function toast(msg, bad) {
  const el = $('#toast');
  el.textContent = msg;
  el.className = 'toast show' + (bad ? ' bad' : '');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, 3200);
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

/* ------------------------------------------------------------------ */
/* 顶栏 / 路由                                                          */
/* ------------------------------------------------------------------ */

function updateChrome() {
  const ov = state.overview;
  if (!ov) return;
  $('#brand-sub').textContent = ov.addr + ' · 本地控制台';
  const gs = $('#global-state');
  gs.textContent = ov.paused ? '已暂停' : '运行中';
  gs.className = 'chip ' + (ov.paused ? 'idle' : 'ok');
  $('#btn-pause').textContent = ov.paused ? '恢复对账' : '暂停对账';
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

async function loadRoute() {
  const r = state.route;
  try {
    if (r.name === 'list') {
      await loadList(false);
    } else if (r.name === 'detail') {
      state.logs = [];
      state.detail = null;
      mainEl.innerHTML = '<div class="card empty">正在加载 …</div>';
      await loadDetail(r.id, false);
    } else if (r.name === 'form') {
      mainEl.innerHTML = '<div class="card empty">正在加载 …</div>';
      await loadForm(r.id);
    } else if (r.name === 'settings') {
      await loadSettings();
    }
  } catch (e) {
    mainEl.innerHTML = '<div class="card empty"><p>加载失败：' + esc(e.message) + '</p><button class="btn" type="button" onclick="location.reload()">重试</button></div>';
  }
  updateChrome();
}

/* ------------------------------------------------------------------ */
/* 列表页                                                              */
/* ------------------------------------------------------------------ */

async function loadList(silent) {
  const [ov, repos] = await Promise.all([api('GET', '/api/overview'), api('GET', '/api/repos')]);
  state.overview = ov;
  state.repos = repos;
  updateChrome();
  if (state.route.name === 'list') renderList();
}

function metric(label, value) {
  return '<div class="metric"><div class="label">' + esc(label) + '</div><div class="value">' + esc(value) + '</div></div>';
}

function statusChip(r) {
  if (r.status === 'syncing') return '<span class="chip syncing" title="' + esc(r.activity || '') + '">同步中</span>';
  if (r.status === 'conflict') return '<span class="chip conflict">冲突 ' + r.conflicts + '</span>';
  if (r.status === 'failed') return '<span class="chip failed">失败</span>';
  if (r.status === 'ok') return '<span class="chip ok">已同步</span>';
  return '<span class="chip idle">未同步</span>';
}

function conflictBoxHtml(repoId, c, dim) {
  return '<div class="conflict-box' + (dim ? ' more' : '') + '">'
    + '<div><div class="conflict-title">' + esc(c.ref) + ' · ' + esc(KIND_TEXT[c.kind] || c.kind) + '</div>'
    + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha)) + '</div></div>'
    + '<div class="conflict-actions">'
    + '<button class="btn btn-sm" type="button" data-resolve="' + esc(repoId) + '" data-ref="' + esc(c.ref) + '" data-action="ignore">跳过</button>'
    + '<button class="btn btn-sm" type="button" data-resolve="' + esc(repoId) + '" data-ref="' + esc(c.ref) + '" data-action="overwrite">以源覆盖</button>'
    + '</div></div>';
}

function repoRowHtml(r) {
  const sub = r.enabled ? ((r.include || []).join(' · ') || '（未设置范围）') : '已停用';
  const href = '#/repo/' + encodeURIComponent(r.id);
  return '<div class="repo-row">'
    + '<div><a class="repo-name" href="' + href + '">' + esc(r.name) + '</a><div class="repo-sub">' + esc(sub) + '</div></div>'
    + '<div class="repo-route">' + esc(r.source_host) + ' → ' + esc(r.target_host) + '</div>'
    + '<div>' + statusChip(r) + '</div>'
    + '<div class="repo-time" title="' + esc(r.last_synced_at || '') + '">' + (r.last_synced_at ? timeAgo(r.last_synced_at) : '—') + '</div>'
    + '<div class="repo-actions">'
    + '<button class="btn btn-sm" type="button" data-sync="' + esc(r.id) + '"' + (r.running ? ' disabled' : '') + '>' + (r.running ? '同步中…' : '立即同步') + '</button>'
    + '<a class="btn btn-sm btn-ghost" href="' + href + '">详情</a>'
    + '</div></div>';
}

function renderList() {
  const ov = state.overview || {};
  const repos = state.repos || [];
  let html = '<div class="metrics">'
    + metric('已配置仓库', ov.repo_count != null ? ov.repo_count : repos.length)
    + metric('待处理冲突', ov.conflict_count != null ? ov.conflict_count : 0)
    + metric('已同步 ref', ov.ref_count != null ? ov.ref_count : 0)
    + metric('上次全量对账', ov.last_reconcile ? timeAgo(ov.last_reconcile) : '尚未对账')
    + '</div>';

  if (!repos.length) {
    html += '<div class="card empty"><p>还没有仓库。添加第一个仓库，填上源仓库与目标仓库的地址（不限于 GitHub / GitLab，Gitee、Gitea、Bitbucket、自建服务或本地路径都行），就能开始同步。</p><a class="btn btn-primary" href="#/new">添加仓库</a></div>';
    mainEl.innerHTML = html;
    return;
  }

  html += '<div class="card"><div class="list-head"><span>仓库</span><span>同步方向</span><span>状态</span><span>上次同步</span><span></span></div>';
  for (const r of repos) {
    html += repoRowHtml(r);
    const confs = r.open_conflicts || [];
    confs.slice(0, 2).forEach((c, i) => { html += conflictBoxHtml(r.id, c, i > 0); });
    if (confs.length > 2) {
      html += '<div class="conflict-box more"><div class="conflict-title">还有 ' + (confs.length - 2) + ' 个冲突，进入详情逐个处理</div>'
        + '<div class="conflict-actions"><a class="btn btn-sm" href="#/repo/' + encodeURIComponent(r.id) + '">查看详情</a></div></div>';
    }
  }
  html += '</div>';
  mainEl.innerHTML = html;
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
    return '<span class="chip syncing">默认令牌</span> <span class="muted">本仓库未单独设置，使用设置页的默认令牌</span>';
  }
  if (from === 'repo') {
    return '<span class="chip ok">已设置</span> <span class="muted">本仓库专属令牌，优先于默认令牌</span>';
  }
  return '<span class="chip idle">未设置</span> <span class="muted">公开仓库可留空；需要认证时到「编辑」或「设置 → 默认访问令牌」填写</span>';
}

function logLinesHtml(lines) {
  if (!lines || !lines.length) return '<span class="log-empty">暂时没有日志。点击「立即同步」查看过程。</span>';
  return lines.map((l) => '<div class="log-line' + (/失败|! /.test(l) ? ' err' : '') + '">' + esc(l) + '</div>').join('');
}

function renderDetail() {
  const d = state.detail;
  if (!d) return;
  const p = d.policy || {};
  const confs = d.all_conflicts || [];
  const openConfs = confs.filter((c) => c.status === 'open' || c.status === '');
  const otherConfs = confs.filter((c) => c.status === 'ignored' || c.status === 'overwrite');

  let html = '<a class="back" href="#/">← 返回仓库列表</a>';
  html += '<div class="detail-head"><div><h1>' + esc(d.name) + ' ' + statusChip(d)
    + (d.enabled ? '' : ' <span class="chip idle">已停用</span>') + '</h1>'
    + '<div class="sub">' + esc(d.source_url) + ' → ' + esc(d.target_url) + '</div></div>'
    + '<div class="detail-actions">'
    + '<button class="btn btn-primary" type="button" data-sync="' + esc(d.id) + '"' + (d.running ? ' disabled' : '') + '>' + (d.running ? '同步中…' : '立即同步') + '</button>'
    + '<a class="btn" href="#/edit/' + encodeURIComponent(d.id) + '">编辑</a>'
    + '<button class="btn btn-danger" type="button" data-delete="' + esc(d.id) + '">删除</button>'
    + '</div></div>';

  const lastRun = d.last_run;
  if (lastRun && lastRun.status === 'failed' && !d.running) {
    html += '<div class="fail-box"><div class="fail-body"><div class="fail-title">最近一次同步失败</div>'
      + '<div class="fail-text">' + esc(lastRun.error || '未知错误') + '</div></div>'
      + '<div class="conflict-actions"><a class="btn btn-sm" href="#/edit/' + encodeURIComponent(d.id) + '">编辑仓库</a>'
      + '<button class="btn btn-sm" type="button" data-sync="' + esc(d.id) + '">重试</button></div></div>';
  }

  html += '<div class="detail-grid">';
  html += '<div class="card"><div class="card-title">同步设置</div><dl class="kv">'
    + kv('同步范围', (d.include || []).map(esc).join('<br>') || '—')
    + ((d.exclude && d.exclude.length) ? kv('排除', d.exclude.map(esc).join('<br>')) : '')
    + kv('目标被改动', esc((POLICY_TEXT.on_conflict || {})[p.on_conflict] || p.on_conflict))
    + kv('源端重写历史', esc((POLICY_TEXT.force_push || {})[p.force_push] || p.force_push))
    + kv('同名 tag 变更', esc((POLICY_TEXT.rewrite_tag || {})[p.rewrite_tag] || p.rewrite_tag))
    + kv('删除传播', p.propagate_delete ? '开启（只删除由本工具推送过的 ref）' : '关闭（源端删除不影响目标）')
    + kv('CI 跳过', esc((POLICY_TEXT.skip_ci || {})[p.skip_ci] || p.skip_ci))
    + kv('源令牌', tokenFromHtml(d.source_token_source || ''))
    + kv('目标令牌', tokenFromHtml(d.target_token_source || ''))
    + kv('镜像目录', '<span class="mono">' + esc(d.mirror_dir) + '</span>')
    + '</dl></div>';
  html += '<div class="card"><div class="card-title">实时日志<span class="sub">' + (d.running ? '同步中 …' : '最近一次运行') + '</span></div>'
    + '<div class="log-pane" id="log-pane">' + logLinesHtml(state.logs) + '</div></div>';
  html += '</div>';

  if (openConfs.length || otherConfs.length) {
    html += '<div class="card"><div class="card-title">冲突处理<span class="sub">' + openConfs.length + ' 个待处理</span></div>';
    for (const c of openConfs) {
      html += '<div class="conflict-item"><div><div class="conflict-title">' + esc(c.ref) + ' · ' + esc(KIND_TEXT[c.kind] || c.kind) + '</div>'
        + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha))
        + ' · ' + esc(timeAgo(c.detected_at)) + '</div>'
        + '<div class="conflict-meta" style="font-family:inherit">' + esc(c.message || '') + '</div></div>'
        + '<div class="conflict-actions">'
        + '<button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="ignore">跳过</button>'
        + '<button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="overwrite">以源覆盖</button>'
        + '</div></div>';
    }
    for (const c of otherConfs) {
      const ignored = c.status === 'ignored';
      html += '<div class="conflict-item"><div><div class="conflict-title">' + esc(c.ref) + ' · ' + esc(KIND_TEXT[c.kind] || c.kind)
        + ' <span class="chip ' + (ignored ? 'idle' : 'syncing') + '">' + (ignored ? '已跳过' : '待覆盖') + '</span></div>'
        + '<div class="conflict-meta">源 ' + esc(short(c.source_sha)) + ' · 基线 ' + esc(short(c.base_sha)) + ' · 目标 ' + esc(short(c.target_sha)) + '</div></div>'
        + '<div class="conflict-actions"><button class="btn btn-sm" type="button" data-resolve="' + esc(d.id) + '" data-ref="' + esc(c.ref) + '" data-action="reopen">重新检测</button></div></div>';
    }
    html += '</div>';
  }

  html += '<div class="card"><div class="card-title">已跟踪的 ref<span class="sub">共 ' + (d.refs || []).length + ' 条</span></div>';
  if (!d.refs || !d.refs.length) {
    html += '<div class="empty">还没有同步过。点击「立即同步」，第一次成功后这里会出现基线。</div>';
  } else {
    html += '<table class="table"><thead><tr><th>ref</th><th>源 SHA（基线）</th><th>目标 SHA</th><th>上次同步</th><th>状态</th></tr></thead><tbody>';
    for (const r of d.refs) {
      let st;
      if (r.conflict && r.conflict.status === 'ignored') {
        st = '<span class="chip idle">冲突已跳过</span>';
      } else if (r.conflict) {
        st = '<span class="chip conflict">' + esc(KIND_TEXT[r.conflict.kind] || '冲突') + '</span>';
      } else {
        st = '<span class="chip ok">已同步</span>';
      }
      html += '<tr><td class="mono">' + esc(r.ref) + '</td><td class="sha">' + esc(short(r.source_sha)) + '</td><td class="sha">' + esc(short(r.target_sha))
        + '</td><td class="msg">' + (r.synced_at ? timeAgo(r.synced_at) : '—') + '</td><td>' + st + '</td></tr>';
    }
    html += '</tbody></table>';
  }
  html += '</div>';

  html += '<div class="card"><div class="card-title">运行历史<span class="sub">最近 20 次</span></div>';
  if (!d.runs || !d.runs.length) {
    html += '<div class="empty">暂无运行记录</div>';
  } else {
    html += '<table class="table"><thead><tr><th>开始时间</th><th>触发</th><th>结果</th><th>摘要</th><th>耗时</th></tr></thead><tbody>';
    for (const run of d.runs) {
      const okRun = run.status === 'success';
      const msg = okRun ? (run.summary || '成功') : (run.error || '失败');
      html += '<tr><td class="msg">' + esc(fmtTime(run.started_at)) + '</td><td class="msg">' + esc(TRIGGER_TEXT[run.trigger] || run.trigger)
        + '</td><td><span class="chip ' + (okRun ? 'ok' : 'failed') + '">' + (okRun ? '成功' : '失败') + '</span></td>'
        + '<td class="msg' + (okRun ? '' : ' bad') + '">' + esc(msg) + '</td><td class="msg">' + esc(fmtDur(run.duration_ms)) + '</td></tr>';
    }
    html += '</tbody></table>';
  }
  html += '</div>';

  mainEl.innerHTML = html;
  const pane = $('#log-pane');
  if (pane) pane.scrollTop = pane.scrollHeight;
}

function appendLog(line) {
  state.logs.push(line);
  if (state.logs.length > 400) state.logs = state.logs.slice(-400);
  const pane = $('#log-pane');
  if (!pane) return;
  const empty = pane.querySelector('.log-empty');
  if (empty) empty.remove();
  const div = document.createElement('div');
  div.className = 'log-line' + (/失败|! /.test(line) ? ' err' : '');
  div.textContent = line;
  pane.appendChild(div);
  while (pane.children.length > 400) pane.removeChild(pane.firstChild);
  pane.scrollTop = pane.scrollHeight;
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

function endpointCard(prefix, title, sub, urlPh, tokenPh, hasToken, hasDefault, defLabel) {
  const ep = prefix === 'src' ? state.form.source : state.form.target;
  const ph = hasToken ? '已保存，留空则不修改' : (hasDefault ? '留空则使用默认令牌（已在设置页配置）' : tokenPh);
  let hint = '';
  if (hasToken) {
    hint = '<div class="hint">本仓库使用自己的令牌，优先于设置页的默认令牌</div>';
  } else if (hasDefault) {
    hint = '<div class="hint">已配置默认' + esc(defLabel) + '，这里留空即可；填写后将用本仓库专属令牌覆盖默认值</div>';
  }
  return '<div class="card"><div class="card-title">' + title + '<span class="sub">' + sub + '</span></div><div class="card-body">'
    + '<div class="field"><label>仓库地址</label><input type="text" name="' + prefix + '_url" value="' + esc(ep.url || '') + '" placeholder="' + esc(urlPh) + '" spellcheck="false"></div>'
    + '<div class="field"><label>访问令牌（Token）</label><input type="password" name="' + prefix + '_token" value="" autocomplete="new-password" placeholder="' + esc(ph) + '">' + hint + '</div>'
    + '<div class="field"><label>认证用户名（可选）</label><input type="text" name="' + prefix + '_username" value="' + esc(ep.username || '') + '" placeholder="留空自动识别：GitHub 用 x-access-token，Bitbucket 用 x-token-auth，其余用 oauth2" spellcheck="false">'
    + '<div class="hint">只有自建服务要求固定用户名时才需要填；填了会替换自动识别的用户名，密码仍然是上面的令牌。使用 ssh:// 或本地路径时此项无效</div></div>'
    + (hasToken ? '<label class="check"><input type="checkbox" name="' + prefix + '_clear"> 清除本仓库已保存的令牌' + (hasDefault ? '（清除后改用默认令牌）' : '') + '</label>' : '')
    + '<div class="test-row"><button class="btn btn-sm" type="button" data-test="' + prefix + '">测试连接</button><span class="test-result" id="test-' + prefix + '"></span></div>'
    + '</div></div>';
}

function renderForm() {
  const f = state.form;
  const isEdit = !!f.id;
  const backHref = isEdit ? '#/repo/' + encodeURIComponent(f.id) : '#/';
  let html = '<a class="back" href="' + backHref + '">← ' + (isEdit ? '返回仓库详情' : '返回仓库列表') + '</a>';
  html += '<div class="detail-head"><div><h1>' + (isEdit ? '编辑仓库' : '添加仓库') + '</h1>'
    + '<div class="sub">' + (isEdit ? esc(f.id) : '源仓库只读拉取，目标仓库需要有写权限；两端都不限于 GitHub / GitLab') + '</div></div></div>';
  html += '<form id="repo-form" autocomplete="off">';
  html += '<div class="card"><div class="card-title">基本信息</div><div class="card-body">'
    + '<div class="field"><label>仓库名称</label><input type="text" name="name" value="' + esc(f.name) + '" placeholder="例如 acme/web-portal（留空则从地址自动推断）"></div>'
    + '<label class="check"><input type="checkbox" name="enabled"' + (f.enabled ? ' checked' : '') + '> 启用定时对账</label>'
    + '</div></div>';
  const fd = state.formDefaults || { src: false, tgt: false };
  html += endpointCard('src', '源仓库（只读拉取）', 'GitHub / GitLab / Gitee / Gitea / Bitbucket / 自建', 'https://github.com/owner/repo.git', '私有仓库必填：GitHub 填 ghp_… / github_pat_…，GitLab 填 glpat_…，Gitee/Gitea 填私人令牌；公开仓库可留空', f.has_src, fd.src, '源仓库令牌');
  html += endpointCard('tgt', '目标仓库（写入推送）', '需有推送权限，不限于 GitLab', 'https://gitlab.example.com/group/repo.git', '推送需要写权限：GitLab 填 glpat_…（write_repository），GitHub 填 ghp_…（repo 写权限），Gitee/Gitea 填私人令牌；自建/私有仓库必填', f.has_tgt, fd.tgt, '目标仓库令牌');
  html += '<div class="card"><div class="card-title">同步范围与策略</div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>包含的 ref（每行一条，支持 * 通配）</label><textarea name="include" rows="4" spellcheck="false">' + esc(f.include) + '</textarea><div class="hint">* 会跨过 / 匹配，所以 refs/heads/* 也覆盖 release/1.0 这类分支</div></div>'
    + '<div class="field"><label>排除的 ref（每行一条）</label><textarea name="exclude" rows="4" spellcheck="false">' + esc(f.exclude) + '</textarea><div class="hint">例如 refs/heads/gh-pages、refs/tags/*-rc*</div></div>'
    + '<div class="field"><label>目标端被直接改动时</label>' + sel('on_conflict', f.policy.on_conflict, [['alarm', '标记冲突，等待人工处理'], ['overwrite', '自动以源覆盖']]) + '</div>'
    + '<div class="field"><label>源端重写历史（force push）时</label>' + sel('force_push', f.policy.force_push, [['follow', '跟随源端，允许重写目标'], ['reject', '拒绝并标记冲突']]) + '</div>'
    + '<div class="field"><label>源端同名 tag 指向变化时</label>' + sel('rewrite_tag', f.policy.rewrite_tag, [['alarm', '标记冲突，等待人工处理'], ['overwrite', '自动覆盖']]) + '</div>'
    + '<div class="field"><label>推送时跳过 CI</label>' + sel('skip_ci', f.policy.skip_ci, [['auto', '自动（仅当目标识别为 GitLab 时跳过）'], ['on', '总是跳过'], ['off', '不跳过']])
    + '<div class="hint">GitLab 用推送选项 ci.skip 跳过流水线；GitHub / Gitee / Gitea 等没有这个选项，请选「不跳过」。自建 GitLab 域名不含 gitlab 时选「总是跳过」（非 GitLab 目标用它会推送失败）</div></div>'
    + '</div>'
    + '<label class="check"><input type="checkbox" name="propagate_delete"' + (f.policy.propagate_delete ? ' checked' : '') + '> 源端删除分支 / 标签时同步删除目标端（只删除由本工具推送过的 ref）</label>'
    + '</div></div>';
  html += '<div class="form-actions"><a class="btn btn-ghost" href="' + backHref + '">取消</a>'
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
  if (el) { el.className = 'test-result'; el.textContent = '正在连接 …'; }
  try {
    const res = await api('POST', '/api/test', { url: url, token: token, username: username, kind: side, repo_id: (state.form && state.form.id) || '' });
    if (el) {
      el.className = 'test-result ' + (res.ok ? 'ok' : 'bad');
      el.textContent = res.message || (res.ok ? '连接成功' : '连接失败');
    }
  } catch (e) {
    if (el) { el.className = 'test-result bad'; el.textContent = e.message; }
  }
}

async function saveRepo(form) {
  const payload = readForm();
  const btn = form.querySelector('button[type="submit"]');
  if (btn) btn.disabled = true;
  try {
    let saved;
    if (state.form && state.form.id) {
      saved = await api('PUT', '/api/repos/' + encodeURIComponent(state.form.id), payload);
      toast('已保存');
    } else {
      saved = await api('POST', '/api/repos', payload);
      toast('已添加，正在首次同步 …');
    }
    location.hash = '#/repo/' + encodeURIComponent(saved.id);
  } catch (e) {
    if (btn) btn.disabled = false;
    toast(e.message, true);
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

function renderSettings() {
  const s = state.settings || {};
  const ov = state.overview || {};
  const git = ov.git || {};
  const px = ov.proxy || {};
  const pc = s.proxy || { mode: 'system', url: '' };
  const dt = s.default_tokens || {};
  const gitSrc = git.source === 'bundled' ? '（随包 MinGit）' : git.source === 'system' ? '（系统 Git）' : '';
  let html = '<div class="detail-head"><div><h1>设置</h1><div class="sub">对账节奏、默认令牌、网络代理与运行环境</div></div></div>';
  html += '<form id="settings-form">';
  html += '<div class="card"><div class="card-title">同步节奏</div><div class="card-body"><div class="form-grid">'
    + '<div class="field"><label>定时对账间隔</label><input type="text" name="reconcile_every" value="' + esc(s.reconcile_every || '') + '" placeholder="60s"><div class="hint">支持 30s、5m、1h；改完下一次计时生效</div></div>'
    + '<div class="field"><label>全局最大并发同步数</label><input type="number" name="max_concurrent" min="1" max="16" value="' + esc(s.max_concurrent != null ? s.max_concurrent : 2) + '"><div class="hint">同一仓库永远串行，这里是不同仓库之间的并行度</div></div>'
    + '<div class="field"><label>失败自动重试次数</label><input type="number" name="retry_max" min="0" max="10" value="' + esc(s.retry_max != null ? s.retry_max : 2) + '"><div class="hint">按 5s、10s、20s… 退避重试，用完后等下一轮对账</div></div>'
    + '</div></div></div>';
  html += '<div class="card mt16"><div class="card-title">默认访问令牌<span class="sub">仓库自己没填令牌时自动使用</span></div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>默认源仓库令牌</label>'
    + '<input type="password" name="def_src_token" value="" autocomplete="new-password" placeholder="' + esc(dt.source ? '已保存（加密），留空则不修改' : '私有仓库填令牌，如 ghp_… / glpat_… / Gitee、Gitea 的私人令牌；公开仓库可留空') + '">'
    + '<div class="hint">当前：' + (dt.source ? '<strong>已设置</strong>（DPAPI 加密保存）' : '未设置') + '。源仓库的「访问令牌」留空时，拉取就用这个令牌（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务通用）。</div>'
    + (dt.source ? '<label class="check mt8"><input type="checkbox" name="def_src_clear"> 清除默认源仓库令牌</label>' : '')
    + '</div>'
    + '<div class="field"><label>默认目标仓库令牌</label>'
    + '<input type="password" name="def_tgt_token" value="" autocomplete="new-password" placeholder="' + esc(dt.target ? '已保存（加密），留空则不修改' : '推送需要写权限：GitLab 的 glpat_… / GitHub 的 ghp_… / Gitee、Gitea 的私人令牌') + '">'
    + '<div class="hint">当前：' + (dt.target ? '<strong>已设置</strong>（DPAPI 加密保存）' : '未设置') + '。目标仓库的「访问令牌」留空时，读取与推送都用这个令牌（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务通用）。</div>'
    + (dt.target ? '<label class="check mt8"><input type="checkbox" name="def_tgt_clear"> 清除默认目标仓库令牌</label>' : '')
    + '</div>'
    + '</div>'
    + '<div class="proxy-now">仓库单独填写的令牌优先于默认令牌；修改默认令牌后，对所有使用默认令牌的仓库在下一次同步立即生效，不用逐个编辑。仅对 http(s) 地址生效；认证用户名默认按平台自动识别，可在仓库编辑页单独指定。</div>'
    + '</div></div>';
  html += '<div class="card mt16"><div class="card-title">网络代理<span class="sub">拉取源仓库、推送目标仓库时生效</span></div><div class="card-body">'
    + '<div class="form-grid">'
    + '<div class="field"><label>代理模式</label>' + sel('proxy_mode', pc.mode || 'system', [['system', '跟随系统代理（推荐）'], ['none', '不使用代理（直连）'], ['manual', '手动指定']])
    + '<div class="hint">跟随系统时读取 Windows「Internet 选项」里的代理；如果环境变量设了 HTTP_PROXY / HTTPS_PROXY，优先用环境变量</div></div>'
    + '<div class="field"><label>手动代理地址（仅「手动指定」时生效）</label><input type="text" name="proxy_url" value="' + esc(pc.url || '') + '" placeholder="http://127.0.0.1:7890" spellcheck="false">'
    + '<div class="hint">支持 http:// 与 socks5://；localhost、127.0.0.1 和系统例外列表始终直连</div></div>'
    + '</div>'
    + '<div class="proxy-now">当前生效：' + esc(effectiveProxyText(px)) + (px.note ? '　' + esc(px.note) : '') + '</div>'
    + '</div></div>';
  html += '<div class="form-actions"><button class="btn btn-primary" type="submit">保存设置</button></div></form>';
  html += '<div class="card mt16"><div class="card-title">运行环境</div><dl class="kv">'
    + kv('程序版本', esc(ov.version || ''))
    + kv('监听地址', '<span class="mono">' + esc(ov.addr || '') + '</span>')
    + kv('数据目录', '<span class="mono">' + esc(ov.data_dir || '') + '</span>')
    + kv('Git', '<span class="mono">' + esc(git.version || '未找到') + '</span>' + esc(gitSrc)
      + '<div class="hint mono">' + esc(git.bin || '') + '</div>')
    + '</dl></div>';
  mainEl.innerHTML = html;
}

async function saveSettings(form) {
  const fd = new FormData(form);
  const retry = parseInt(fd.get('retry_max'), 10);
  try {
    await api('PUT', '/api/settings', {
      reconcile_every: String(fd.get('reconcile_every') || '').trim(),
      max_concurrent: parseInt(fd.get('max_concurrent'), 10) || 1,
      retry_max: isNaN(retry) ? 0 : retry,
      proxy: { mode: String(fd.get('proxy_mode') || 'system'), url: String(fd.get('proxy_url') || '').trim() },
      defaults: {
        source_token: String(fd.get('def_src_token') || '').trim(),
        target_token: String(fd.get('def_tgt_token') || '').trim(),
        clear_source_token: fd.get('def_src_clear') === 'on',
        clear_target_token: fd.get('def_tgt_clear') === 'on',
      },
    });
    toast('设置已保存');
    await loadSettings();
  } catch (e) {
    toast(e.message, true);
  }
}

/* ------------------------------------------------------------------ */
/* 交互与实时刷新                                                       */
/* ------------------------------------------------------------------ */

mainEl.addEventListener('click', async (ev) => {
  const t = ev.target.closest('[data-sync],[data-resolve],[data-delete],[data-test]');
  if (!t) return;
  try {
    if (t.hasAttribute('data-sync')) {
      const id = t.getAttribute('data-sync');
      if (t.tagName === 'BUTTON') t.disabled = true;
      await api('POST', '/api/repos/' + encodeURIComponent(id) + '/sync', {});
      toast('已开始同步');
      setTimeout(scheduleRefresh, 300);
    } else if (t.hasAttribute('data-resolve')) {
      const id = t.getAttribute('data-resolve');
      await api('POST', '/api/repos/' + encodeURIComponent(id) + '/conflicts/resolve', {
        ref: t.getAttribute('data-ref'),
        action: t.getAttribute('data-action'),
      });
      const act = t.getAttribute('data-action');
      toast(act === 'overwrite' ? '已选择以源覆盖，正在重新同步' : act === 'ignore' ? '已跳过该冲突' : '正在重新检测');
      setTimeout(scheduleRefresh, 300);
    } else if (t.hasAttribute('data-delete')) {
      const id = t.getAttribute('data-delete');
      if (!confirm('删除仓库「' + id + '」？\n\n会移除它的同步配置、基线状态和本地镜像，不会动源仓库 / 目标仓库所在的 Git 服务。')) return;
      await api('DELETE', '/api/repos/' + encodeURIComponent(id));
      toast('已删除');
      location.hash = '#/';
    } else if (t.hasAttribute('data-test')) {
      await runTest(t.getAttribute('data-test'));
    }
  } catch (e) {
    toast(e.message, true);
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

$('#btn-pause').addEventListener('click', async () => {
  const cur = state.overview ? state.overview.paused : false;
  try {
    await api('POST', '/api/pause', { paused: !cur });
    await refreshOverview();
    toast(!cur ? '已暂停定时对账（手动同步仍可使用）' : '已恢复定时对账');
  } catch (e) {
    toast(e.message, true);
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
    scheduleRefresh();
  };
}

function init() {
  state.route = parseHash();
  loadRoute();
  connectEvents();
}

window.addEventListener('hashchange', () => {
  state.route = parseHash();
  window.scrollTo(0, 0);
  loadRoute();
});

init();
