'use strict';
/* dbgit web UI — JavaScript thuần, không cần build. */

// ============ tiện ích ============
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const short = (s, n = 80) => { s = String(s ?? ''); return s.length > n ? s.slice(0, n - 1) + '…' : s; };
const fmtTime = (t) => { const d = new Date(t); return isNaN(d) ? '' : d.toLocaleString('vi-VN', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }); };
const shortId = (id) => String(id || '').slice(0, 7);
const firstLine = (s) => String(s || '').split('\n')[0];
const num = (n) => Number(n || 0).toLocaleString('vi-VN');

const api = {
  async req(method, path, body, params) {
    const url = new URL(path, location.origin);
    if (params) for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== '') url.searchParams.set(k, v);
    const opt = { method, headers: { 'X-Dbgit': '1' } };
    if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
    const res = await fetch(url, opt);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) { const e = new Error(data.error || res.statusText); e.status = res.status; throw e; }
    return data;
  },
  get(p, params) { return this.req('GET', p, undefined, params); },
  post(p, body) { return this.req('POST', p, body || {}); },
  put(p, body) { return this.req('PUT', p, body || {}); },
  del(p, params) { return this.req('DELETE', p, undefined, params); },
  async upload(file) {
    const fd = new FormData(); fd.append('file', file);
    const res = await fetch('/api/upload', { method: 'POST', body: fd, headers: { 'X-Dbgit': '1' } });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error);
    return data.path;
  },
};

function toast(msg, kind = '') {
  const t = document.createElement('div');
  t.className = 'toast ' + kind; t.textContent = msg;
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), kind === 'err' ? 8000 : 4000);
}

async function guard(fn) {
  try { return await fn(); } catch (e) {
    if (e.status === 428) { state.repo = { opened: false }; go('welcome'); return; }
    toast(e.message, 'err'); throw e;
  }
}

// ============ hiển thị giá trị ============
function isJSONVal(v) { return v && v.t === 'text' && /^\s*[\[{]/.test(v.v || ''); }
function fmtVal(v, n = 80) {
  if (v === undefined || v === null) return '';
  switch (v.t) {
    case 'null': return '<span class="null">NULL</span>';
    case 'real': { let s = v.v; if (!/[.eEIN]/.test(s)) s += '.0'; return esc(s); }
    case 'int': return esc(v.v);
    case 'blob': return `<span class="mu">&lt;blob ${Math.round((v.v || '').length * 3 / 4)} bytes&gt;</span>`;
  }
  if (v.v === '') return '<span class="null">(rỗng)</span>';
  return esc(short(v.v, n));
}
function rawVal(v) { if (!v) return ''; if (v.t === 'null') return 'NULL'; if (v.t === 'real' && !/[.eEIN]/.test(v.v)) return v.v + '.0'; return v.v ?? ''; }
function prettyJSON(s) { try { return JSON.stringify(JSON.parse(s), null, 2); } catch { return s; } }
// Giá trị literal JSON → hiển thị ("\"VIP\"" → VIP, giữ nguyên số / true / null).
function fmtLit(s, n = 60) {
  if (s === undefined || s === null) return '<span class="null">(không có)</span>';
  try { const v = JSON.parse(s); if (typeof v === 'string') return v === '' ? '<span class="null">(rỗng)</span>' : esc(short(v, n)); } catch { /* giữ nguyên */ }
  return `<span class="mono">${esc(short(s, n))}</span>`;
}
// Danh sách gọn các trường JSON thay đổi — cùng kiểu với ô thường: trường: cũ → mới.
function jsonChanges(list, max = 99) {
  if (!list || !list.length) return '<span class="mu">(không đổi nội dung JSON)</span>';
  const out = list.slice(0, max).map((c) => {
    const tag = c.op === 'add' ? '<span class="ftag a">mới</span>' : c.op === 'del' ? '<span class="ftag d">bỏ</span>' : '';
    const oldV = c.op === 'add' ? '' : `<span class="old">${fmtLit(c.old, 40)}</span>`;
    const newV = c.op === 'del' ? '' : `<span class="new">${fmtLit(c.new, 40)}</span>`;
    return `<span class="jchg"><span class="jpath">${esc(c.path)}</span>: ${tag}${oldV}${c.op === 'mod' ? '→ ' : ''}${newV}</span>`;
  });
  if (list.length > max) out.push(`<span class="mu">… +${list.length - max} trường</span>`);
  return out.join('');
}
// Bảng trường JSON trải phẳng: mỗi trường một dòng như một cột của bảng.
function jsonFieldTable(fields, two, id) {
  const changed = fields.filter((f) => f.op !== 'same').length;
  const rowsHTML = fields.map((f) => {
    const cls = { mod: 'chg', add: 'add', del: 'del', same: 'same' }[f.op];
    const mark = { mod: '~', add: '+', del: '−', same: '' }[f.op];
    return `<tr class="jf ${cls}"><td class="mk">${mark}</td><td class="jpath mono">${esc(f.path)}</td>` +
      (two ? `<td>${f.op === 'add' ? '<span class="null">(không có)</span>' : fmtLit(f.old, 200)}</td><td>${f.op === 'del' ? '<span class="null">(không có)</span>' : fmtLit(f.new, 200)}</td>`
        : `<td>${fmtLit(f.op === 'del' ? f.old : f.new, 200)}</td>`) + '</tr>';
  }).join('');
  return `<div class="toolbar" style="margin:0 0 6px">${two ? `<span class="mu">${changed} / ${fields.length} trường thay đổi</span>
      <label class="mu"><input type="checkbox" class="jf-only" data-for="${id}" ${changed ? 'checked' : ''}> Chỉ trường thay đổi</label>` : `<span class="mu">${fields.length} trường</span>`}
      <input class="jf-filter" data-for="${id}" placeholder="🔍 lọc tên trường" style="width:180px"></div>
    <div class="gridwrap" style="max-height:420px"><table class="g jft ${two && changed ? 'only' : ''}" id="${id}"><thead><tr><th></th><th>Trường trong JSON</th>${two ? '<th>Trước</th><th>Sau</th>' : '<th>Giá trị</th>'}</tr></thead><tbody>${rowsHTML}</tbody></table></div>`;
}
// Bảng tóm tắt: mỗi thay đổi một dòng; nhánh thêm/xoá nguyên khối ghi số trường con.
function jsonSummary(changes, fields, pickCol) {
  const count = (path) => fields.filter((f) => f.path === path || f.path.startsWith(path + '.') || f.path.startsWith(path + '[')).length;
  const val = (raw, op) => {
    if (raw === undefined) return '<span class="null">(không có)</span>';
    const t = raw.trim();
    if ((t.startsWith('{') || t.startsWith('[')) && t.length > 2) {
      const n = count(changes.path);
      return `<details><summary>${op === 'add' ? '＋ nhánh mới' : '− nhánh bị bỏ'} · ${n} trường</summary><pre class="json" style="max-height:260px">${esc(prettyJSON(t))}</pre></details>`;
    }
    return fmtLit(raw, 200);
  };
  return `<div class="gridwrap" style="max-height:420px"><table class="g jft"><thead><tr>${pickCol ? '<th class="ck"></th>' : ''}<th></th><th>Trường trong JSON</th><th>Trước</th><th>Sau</th></tr></thead><tbody>` +
    changes.map((c) => {
      changes.path = c.path;
      const cls = { mod: 'chg', add: 'add', del: 'del' }[c.op];
      return `<tr class="jf ${cls}">${pickCol ? `<td class="ck"><input type="checkbox" data-pc="${esc(pickCol)}" data-ppath="${esc(c.path)}"></td>` : ''}<td class="mk">${{ mod: '~', add: '+', del: '−' }[c.op]}</td><td class="jpath mono">${esc(c.path)}</td>
        <td>${c.op === 'add' ? '<span class="null">(không có)</span>' : val(c.old, 'del')}</td><td>${c.op === 'del' ? '<span class="null">(không có)</span>' : val(c.new, 'add')}</td></tr>`;
    }).join('') + '</tbody></table></div>';
}

function bindJSONTables(root) {
  $$('.jf-only', root).forEach((cb) => cb.onchange = () => $('#' + cb.dataset.for, root).classList.toggle('only', cb.checked));
  $$('.jf-filter', root).forEach((inp) => inp.oninput = () => {
    const f = inp.value.toLowerCase();
    $$('#' + inp.dataset.for + ' tr.jf', root).forEach((tr) => { tr.hidden = f && !$('.jpath', tr).textContent.toLowerCase().includes(f); });
  });
}
function impactHTML(list) {
  if (!list || !list.length) return '';
  return '<div class="impact">' + list.map((e) =>
    `<div class="${e.severity === 'warn' ? 'warn' : ''}">${e.severity === 'warn' ? '⚠' : '→'} <b>${esc(e.table)}</b>: ${esc(e.message)}${e.sample && e.sample.length ? ` <span class="mu">(${esc(e.sample.join('; '))})</span>` : ''}</div>`).join('') + '</div>';
}

// ============ trạng thái + router ============
const state = { repo: null, route: '', params: {} };

function go(route, params = {}) {
  const qs = new URLSearchParams(Object.entries(params).filter(([, v]) => v !== undefined && v !== '')).toString();
  const h = '#/' + route + (qs ? '?' + qs : '');
  if (location.hash === h) render(); else location.hash = h;
}
function parseHash() {
  const h = location.hash.replace(/^#\/?/, '');
  const [route, qs] = h.split('?');
  return { route: route || 'compare', params: Object.fromEntries(new URLSearchParams(qs || '')) };
}

const routes = {};
async function render() {
  const { route, params } = parseHash();
  state.route = route; state.params = params;
  closeDrawer();
  $$('#nav a').forEach((a) => a.classList.toggle('on', a.dataset.route === route.split('/')[0]));
  const needRepo = !['welcome', 'compare'].includes(route);
  if (needRepo && !state.repo) await refreshRepo();
  if (needRepo && !state.repo.opened) { return routes.welcome(); }
  const fn = routes[route.split('/')[0]] || routes.compare;
  const view = $('#view');
  view.innerHTML = '<div class="loading"><span class="spin"></span> Đang tải…</div>';
  try { await fn(params, route); } catch (e) {
    if (e.status === 428) { state.repo = { opened: false }; return routes.welcome(); }
    view.innerHTML = `<div class="content"><div class="banner warn">⚠ ${esc(e.message)}</div></div>`;
  }
}

async function refreshRepo() {
  state.repo = await api.get('/api/repo');
  const r = state.repo;
  if (!$('#db-name')) return r; // giao diện rút gọn: không có thanh repo
  $('#db-name').textContent = r.opened ? r.db.split(/[\\/]/).pop() : 'Chưa mở repo';
  $('#db-dir').textContent = r.opened ? r.dir : '';
  $('#branch-name').textContent = r.branch || '—';
  $('#head-id').textContent = r.head ? shortId(r.head.id) : '—';
  $('#badge-merge').hidden = !r.merging; $('#badge-merge').textContent = '!';
  return r;
}

// ============ drawer / modal ============
function openDrawer(html) { const d = $('#drawer'); d.innerHTML = `<button class="x sm" onclick="closeDrawer()">✕ Đóng</button>` + html; d.hidden = false; d.scrollTop = 0; }
function closeDrawer() { $('#drawer').hidden = true; }
function modal(html) { $('#modal').innerHTML = html; $('#modal-bg').hidden = false; return $('#modal'); }
function closeModal() { $('#modal-bg').hidden = true; }
$('#modal-bg').addEventListener('click', (e) => { if (e.target.id === 'modal-bg') closeModal(); });
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') { closeModal(); closeDrawer(); } });

function confirmBox(title, body, okLabel = 'Đồng ý', danger = false) {
  return new Promise((resolve) => {
    const m = modal(`<h3>${esc(title)}</h3><div>${body}</div><div class="actions"><button id="c-no">Huỷ</button><button id="c-ok" class="${danger ? 'danger' : 'primary'}">${esc(okLabel)}</button></div>`);
    $('#c-no', m).onclick = () => { closeModal(); resolve(false); };
    $('#c-ok', m).onclick = () => { closeModal(); resolve(true); };
  });
}
function promptBox(title, label, value = '') {
  return new Promise((resolve) => {
    const m = modal(`<h3>${esc(title)}</h3><label class="mu">${esc(label)}</label><input id="p-in" style="width:100%;margin-top:6px" value="${esc(value)}"><div class="actions"><button id="p-no">Huỷ</button><button id="p-ok" class="primary">OK</button></div>`);
    const inp = $('#p-in', m); inp.focus(); inp.select();
    const ok = () => { closeModal(); resolve(inp.value.trim()); };
    $('#p-ok', m).onclick = ok; inp.onkeydown = (e) => { if (e.key === 'Enter') ok(); };
    $('#p-no', m).onclick = () => { closeModal(); resolve(null); };
  });
}

// Trình chọn file .db trên máy (qua /api/fs).
function pickFile(title = 'Chọn file .db', start = '') {
  return new Promise((resolve) => {
    const m = modal(`<h3>${esc(title)}</h3><div class="toolbar"><input id="fs-path" style="flex:1"><button id="fs-go">Đi</button></div><div class="fslist" id="fs-list"></div><div class="actions"><button id="fs-cancel">Huỷ</button></div>`);
    const load = async (p) => {
      let data;
      try { data = await api.get('/api/fs', { path: p }); } catch (e) { toast(e.message, 'err'); return; }
      $('#fs-path', m).value = data.path;
      const rows = [];
      if (data.parent !== '') rows.push(`<div data-dir="${esc(data.parent)}">⬆ <span class="mu">..</span></div>`);
      for (const e of data.entries) {
        rows.push(e.dir ? `<div data-dir="${esc(e.path)}">📁 ${esc(e.name)}</div>`
          : `<div data-file="${esc(e.path)}">🗄 ${esc(e.name)} <span class="mu" style="margin-left:auto">${(e.size / 1048576).toFixed(1)} MB · ${esc(e.mtime)}${e.repo ? ' · <span class="a">đã có repo</span>' : ''}</span></div>`);
      }
      $('#fs-list', m).innerHTML = rows.join('') || '<div class="mu">Không có file .db</div>';
      $$('#fs-list [data-dir]', m).forEach((el) => el.onclick = () => load(el.dataset.dir));
      $$('#fs-list [data-file]', m).forEach((el) => el.onclick = () => { closeModal(); resolve(el.dataset.file); });
    };
    $('#fs-go', m).onclick = () => load($('#fs-path', m).value);
    $('#fs-path', m).onkeydown = (e) => { if (e.key === 'Enter') load(e.target.value); };
    $('#fs-cancel', m).onclick = () => { closeModal(); resolve(null); };
    load(start || (state.repo && state.repo.dir) || '');
  });
}

// Ô chọn file: nhập đường dẫn / duyệt / kéo-thả.
function fileSlot(el, label, onChange) {
  el.innerHTML = `<div class="drop"><b class="fname">${esc(label)}</b><span class="mu">Kéo thả file .db vào đây, hoặc </span><a class="browse">chọn file…</a>
    <div class="toolbar" style="margin:8px 0 0"><input class="fpath" placeholder="hoặc dán đường dẫn đầy đủ" style="flex:1"></div></div>`;
  const drop = $('.drop', el); const inp = $('.fpath', el);
  const set = (p) => { inp.value = p; $('.fname', el).textContent = p.split(/[\\/]/).pop(); onChange(p); };
  $('.browse', el).onclick = async (e) => { e.stopPropagation(); const p = await pickFile(); if (p) set(p); };
  inp.onchange = () => set(inp.value.trim());
  drop.ondragover = (e) => { e.preventDefault(); drop.classList.add('over'); };
  drop.ondragleave = () => drop.classList.remove('over');
  drop.ondrop = async (e) => {
    e.preventDefault(); drop.classList.remove('over');
    const f = e.dataTransfer.files[0]; if (!f) return;
    $('.fname', el).innerHTML = '<span class="spin"></span> Đang tải lên…';
    try { set(await api.upload(f)); $('.fname', el).textContent = f.name; } catch (err) { toast(err.message, 'err'); }
  };
  return { get: () => inp.value.trim(), set };
}

// ============ lưới diff ============
/* Vẽ trang dòng (RowPage) thành bảng. opts: {onlyChanged, mode:'diff'|'data'} */
function gridHTML(page, opts = {}) {
  if (!page.rows.length) return '<div class="empty">Không có dòng nào.</div>';
  let cols = page.columns;
  const changed = new Set(page.changed_cols || []);
  const keySet = new Set(page.key || []);
  if (opts.onlyChanged && changed.size) cols = cols.filter((c) => changed.has(c) || keySet.has(c));
  cols = [...cols.filter((c) => keySet.has(c)), ...cols.filter((c) => !keySet.has(c))];
  const hasBlame = page.rows.some((r) => r.commit);
  const pk = opts.pick;
  let h = '<div class="gridwrap"><table class="g"><thead><tr>' + (pk ? '<th class="ck" title="Chọn / bỏ các dòng trong trang"><input type="checkbox" data-ckall></th>' : '') + (opts.mode === 'data' ? '' : '<th></th>') +
    cols.map((c) => `<th class="${changed.has(c) ? 'chgcol' : ''}">${keySet.has(c) ? '🔑 ' : ''}${esc(c)}</th>`).join('') +
    (hasBlame ? '<th>Sửa lần cuối</th>' : '') + '</tr></thead><tbody>';
  page.rows.forEach((r, i) => {
    const byCol = Object.fromEntries(r.cells.map((c) => [c.col, c]));
    const sign = { add: '+', del: '−', mod: '~' }[r.kind] || '';
    const cls = { add: 'add', del: 'del', mod: 'mod' }[r.kind] || '';
    h += `<tr class="${cls}" data-i="${i}">` + (pk ? `<td class="ck"><input type="checkbox" data-ck="${esc(r.id)}" ${pk.enabled ? '' : 'disabled title="Bảng đổi cấu trúc / thêm / xoá: chỉ lấy được cả bảng"'}></td>` : '') + (opts.mode === 'data' ? '' : `<td class="mk ${{ add: 'a', del: 'd', mod: 'm' }[r.kind] || ''}">${sign}${r.impact && r.impact.some((e) => e.severity === 'warn') ? '<span title="Có cảnh báo ảnh hưởng">⚠</span>' : ''}</td>`);
    for (const col of cols) {
      const c = byCol[col] || {};
      const isKey = keySet.has(col);
      if (r.kind === 'mod' && c.changed) {
        if (c.is_json) h += `<td class="chg"><span class="jtag">JSON</span>${jsonChanges(c.json, 2)}</td>`;
        else h += `<td class="chg"><span class="old">${fmtVal(c.old, 40)}</span><span class="new">${fmtVal(c.new, 40)}</span></td>`;
      } else {
        const v = r.kind === 'del' ? c.old : (c.new ?? c.old);
        h += `<td class="${isKey ? 'k' : ''}">${isJSONVal(v) ? '<span class="jtag">JSON</span>' : ''}${fmtVal(v, 60)}</td>`;
      }
    }
    if (hasBlame) h += `<td class="mu mono">${esc(r.commit || '')}</td>`;
    h += '</tr>';
  });
  return h + '</tbody></table></div>';
}

function pagerHTML(page) {
  if (page.total <= page.rows.length && page.offset === 0) return `<div class="pager">${num(page.total)} dòng</div>`;
  const from = page.offset + 1, to = page.offset + page.rows.length;
  return `<div class="pager"><button class="sm" data-pg="prev" ${page.offset === 0 ? 'disabled' : ''}>‹ Trước</button>
    ${num(from)}–${num(to)} / ${num(page.total)} dòng
    <button class="sm" data-pg="next" ${to >= page.total ? 'disabled' : ''}>Sau ›</button></div>`;
}

function bindGrid(container, page, onPage, fetchRow, pick) {
  $$('tr[data-i]', container).forEach((tr) => tr.onclick = (e) => {
    if (e.target.closest('td.ck')) return;
    showRow(page, page.rows[+tr.dataset.i], fetchRow, pick);
  });
  if (pick) {
    const sync = () => {
      const boxes = $$('input[data-ck]', container);
      let on = 0;
      boxes.forEach((b) => { const st = pick.rowState(b.dataset.ck); b.checked = st === 'all'; b.indeterminate = st === 'some'; if (st !== 'none') on++; });
      const all = $('input[data-ckall]', container);
      if (all) { all.checked = on > 0 && on === boxes.length; all.indeterminate = on > 0 && on < boxes.length; all.disabled = !pick.enabled; }
    };
    $$('input[data-ck]', container).forEach((b) => b.onchange = () => pick.setRow(b.dataset.ck, b.checked));
    const all = $('input[data-ckall]', container);
    if (all) all.onchange = () => page.rows.forEach((r) => pick.setRow(r.id, all.checked));
    pick.watch(container, sync);
    sync();
  }
  $$('[data-pg]', container).forEach((b) => b.onclick = () => onPage(b.dataset.pg === 'next' ? page.offset + page.rows.length : Math.max(0, page.offset - 100)));
}

// Drawer chi tiết một dòng: bản ghi trước/sau, ô JSON trải phẳng thành từng trường, ảnh hưởng.
async function showRow(page, r, fetchRow, pick) {
  openDrawer('<div class="loading"><span class="spin"></span> Đang tải…</div>');
  if (fetchRow) {
    try { const p = await fetchRow(r.id); if (p.rows && p.rows[0]) r = p.rows[0]; } catch (e) { toast(e.message, 'err'); }
  }
  const kindLabel = { add: 'Dòng mới', del: 'Dòng bị xoá', mod: 'Dòng bị sửa', same: 'Dữ liệu' }[r.kind];
  let h = `<h2>${esc(page.table)} <span class="mu">[${esc(r.key)}]</span></h2><div class="sub">${kindLabel} · khoá ${esc((page.key || []).join(', ') || 'theo nội dung')}</div>`;
  if (r.impact && r.impact.length) h += `<div class="card"><h4>🔗 Ảnh hưởng tới bảng khác</h4>${impactHTML(r.impact)}</div>`;
  else if (r.kind !== 'same') h += `<div class="card mu">🔗 Không phát hiện bảng nào liên quan tới dòng này.</div>`;
  const showOld = r.kind === 'mod' || r.kind === 'del', showNew = r.kind !== 'del';
  const pk = pick && pick.enabled ? pick : null;
  if (pk) {
    const what = { add: 'Thêm dòng này vào A', del: 'Xoá dòng này khỏi A', mod: 'Lấy toàn bộ thay đổi của dòng này' }[r.kind];
    h += `<div class="card pickcard"><label><input type="checkbox" data-prow> <b>${what}</b></label>${r.kind === 'mod' ? '<div class="mu" style="margin-top:4px">…hoặc chỉ tick từng cột / từng trường JSON bên dưới.</div>' : ''}</div>`;
  }
  const pkCol = pk && r.kind === 'mod';
  h += `<table class="rec"><tr>${pkCol ? '<th class="ck"></th>' : ''}<th>Cột</th>${showOld ? '<th>Trước</th>' : ''}${showNew ? `<th>${r.kind === 'same' ? 'Giá trị' : 'Sau'}</th>` : ''}</tr>`;
  const jsonCols = [];
  for (const c of r.cells) {
    const isJ = (c.fields && c.fields.length) || c.is_json;
    const cell = (v) => isJ && v && v.t === 'text' ? `<span class="jtag">JSON</span><a class="jlink" data-col="${esc(c.col)}">xem từng trường ↓</a>` : `<span class="mono">${fmtVal(v, 400)}</span>`;
    let changedNote = '';
    if (isJ && c.changed && c.fields) changedNote = ` <span class="m">(${c.fields.filter((f) => f.op !== 'same').length} trường đổi)</span>`;
    h += `<tr class="${c.changed ? 'chg' : ''}">${pkCol ? `<td class="ck">${c.changed ? `<input type="checkbox" data-pcol="${esc(c.col)}">` : ''}</td>` : ''}<th>${esc(c.col)}${changedNote}</th>${showOld ? `<td>${cell(c.old)}</td>` : ''}${showNew ? `<td>${cell(c.new)}</td>` : ''}</tr>`;
    if (isJ) jsonCols.push(c);
  }
  h += '</table>';
  jsonCols.forEach((c, i) => {
    const two = r.kind === 'mod';
    h += `<div class="card" id="jcol-${esc(c.col)}"><h4>{ } ${esc(c.col)}${c.changed ? ' — thay đổi bên trong JSON' : ''}</h4>`;
    if (two && c.json && c.json.length && c.fields) {
      h += `<div class="mu" style="margin-bottom:6px">Tóm tắt: ${c.json.length} thay đổi (nhánh thêm/xoá nguyên khối được gói lại)${pkCol ? ' — tick để chỉ lấy những trường muốn merge' : ''}</div>` + jsonSummary(c.json, c.fields, pkCol ? c.col : null);
      h += `<details style="margin-top:10px"><summary><b>Chi tiết từng trường</b> <span class="mu">(${c.fields.filter((f) => f.op !== 'same').length} trường đổi / ${c.fields.length})</span></summary><div style="margin-top:6px">${jsonFieldTable(c.fields, two, 'jft' + i)}</div></details>`;
    } else {
      h += c.fields ? jsonFieldTable(c.fields, two, 'jft' + i) : jsonChanges(c.json);
    }
    h += `<details style="margin-top:8px"><summary class="mu">Xem JSON gốc</summary><div class="two" style="margin-top:6px">`;
    if (showOld && c.old) h += `<div><div class="mu">Trước</div><pre class="json">${esc(prettyJSON(c.old.v))}</pre></div>`;
    if (showNew && c.new) h += `<div><div class="mu">${r.kind === 'same' ? 'Giá trị' : 'Sau'}</div><pre class="json">${esc(prettyJSON(c.new.v))}</pre></div>`;
    h += '</div></details></div>';
  });
  openDrawer(h);
  const d = $('#drawer');
  bindJSONTables(d);
  if (pk) {
    const sync = () => {
      const rs = pk.rowState(r.id);
      const rb = $('input[data-prow]', d);
      if (rb) { rb.checked = rs === 'all'; rb.indeterminate = rs === 'some'; }
      $$('input[data-pcol]', d).forEach((b) => { const st = pk.colState(r.id, b.dataset.pcol, r); b.checked = st === 'all'; b.indeterminate = st === 'some'; });
      $$('input[data-ppath]', d).forEach((b) => { b.checked = pk.pathState(r.id, b.dataset.pc, b.dataset.ppath, r); });
    };
    const rb = $('input[data-prow]', d);
    if (rb) rb.onchange = () => pk.setRow(r.id, rb.checked);
    $$('input[data-pcol]', d).forEach((b) => b.onchange = () => pk.setCol(r.id, b.dataset.pcol, b.checked, r));
    $$('input[data-ppath]', d).forEach((b) => b.onchange = () => pk.setPath(r.id, b.dataset.pc, b.dataset.ppath, b.checked, r));
    pk.watch(d, sync);
    sync();
  }
  $$('.jlink', d).forEach((a) => a.onclick = () => { const t = document.getElementById('jcol-' + a.dataset.col); if (t) t.scrollIntoView({ behavior: 'smooth' }); });
}

// ============ màn hình: chưa có repo ============
routes.welcome = async () => {
  const v = $('#view');
  v.innerHTML = `<div class="content"><div class="welcome">
    <h2>Chào mừng tới dbgit 👋</h2>
    <div class="sub">Theo dõi thay đổi của file database SQLite (vd. <code>Nail_Data.db</code>) giống git: xem khác biệt, lưu phiên bản, tạo nhánh, merge.</div>
    <div class="card"><h4>1. Chọn file database</h4><div id="w-slot"></div></div>
    <div class="card"><h4>2. Tên người dùng (hiển thị trong lịch sử)</h4><input id="w-author" placeholder="vd. Ryan" style="width:100%"></div>
    <div class="toolbar"><button class="primary" id="w-init">✓ Bắt đầu theo dõi file này</button><button id="w-open">📂 Mở repo đã có</button>
    <span class="grow"></span><a onclick="go('compare')">Chỉ so sánh nhanh 2 file →</a></div>
    <div class="card mu">dbgit tạo thư mục <code>.dbgit</code> cạnh file DB để lưu lịch sử. File DB gốc không bị thay đổi cho tới khi bạn checkout / merge / khôi phục (luôn có bản sao lưu tự động trong <code>.dbgit/backup</code>).</div>
  </div></div>`;
  const slot = fileSlot($('#w-slot'), 'Chưa chọn file', () => {});
  $('#w-init').onclick = () => guard(async () => {
    const p = slot.get(); if (!p) return toast('Hãy chọn file .db', 'err');
    $('#w-init').disabled = true; $('#w-init').innerHTML = '<span class="spin"></span> Đang tạo snapshot đầu tiên…';
    try { state.repo = await api.post('/api/repo/init', { path: p, author: $('#w-author').value }); } finally { $('#w-init').disabled = false; }
    await refreshRepo(); toast('Đã tạo repo và commit snapshot đầu tiên', 'ok'); go('changes');
  });
  $('#w-open').onclick = () => guard(async () => {
    const p = slot.get(); if (!p) return toast('Hãy chọn file .db đã có repo', 'err');
    await api.post('/api/repo/open', { path: p }); await refreshRepo(); go('changes');
  });
};

// ============ màn hình: Thay đổi ============
routes.changes = async (params) => {
  const st = await api.get('/api/status');
  $('#badge-changes').hidden = st.clean;
  $('#badge-changes').textContent = st.diff.added + st.diff.removed + st.diff.modified;
  const v = $('#view');
  const tables = st.diff.tables;
  const sel = params.table && tables.find((t) => t.name === params.table) ? params.table : '';
  v.innerHTML = `<div class="list col">
      <div class="hd">Bảng thay đổi <span style="margin-left:auto">so với HEAD</span></div>
      <div style="flex:1;overflow:auto">
        <div class="item ${sel ? '' : 'on'}" data-t="">📊 Tổng quan</div>
        ${tables.map((t) => tableItem(t, sel)).join('')}
        ${(st.diff.objects || []).map((o) => `<div class="item mu"><span class="sq S">S</span>${esc(o.type)} ${esc(o.name)}<span class="n">${esc(o.status)}</span></div>`).join('')}
        <div class="item mu" style="cursor:default">${st.clean ? 'Không có thay đổi' : num(st.diff.unchanged_tables) + ' bảng không đổi'}</div>
      </div>
      <div class="commitbox">
        <input id="c-msg" placeholder="Nội dung commit (bắt buộc)">
        <textarea id="c-desc" rows="2" placeholder="Mô tả thêm…"></textarea>
        <button class="primary" id="c-btn" ${st.clean || st.merging ? 'disabled' : ''}>Commit ${num(st.diff.added + st.diff.removed + st.diff.modified)} thay đổi lên ${esc(st.branch)}</button>
        ${st.clean ? '' : '<button class="danger sm" id="c-discard">Bỏ tất cả thay đổi…</button>'}
      </div>
    </div><div class="content" id="c-right"></div>`;
  $$('.list .item[data-t]', v).forEach((el) => el.onclick = () => go('changes', { table: el.dataset.t }));
  $('#c-btn').onclick = () => guard(async () => {
    const msg = [$('#c-msg').value.trim(), $('#c-desc').value.trim()].filter(Boolean).join('\n\n');
    if (!msg) return toast('Nhập nội dung commit', 'err');
    const c = await api.post('/api/commit', { message: msg });
    toast(`Đã commit ${shortId(c.id)}`, 'ok'); await refreshRepo(); go('changes');
  });
  const dis = $('#c-discard');
  if (dis) dis.onclick = () => guard(async () => {
    if (!await confirmBox('Bỏ tất cả thay đổi?', 'File DB sẽ được ghi lại về đúng trạng thái HEAD. Một bản sao lưu được tạo trước.<br><b>Hãy đóng phần mềm POS trước.</b>', 'Bỏ thay đổi', true)) return;
    const r = await api.post('/api/discard', { tables: [] }); toast('Đã khôi phục. Sao lưu: ' + r.backup, 'ok'); go('changes');
  });
  const right = $('#c-right');
  if (st.merging) right.insertAdjacentHTML('afterbegin', `<div class="banner conf">⤨ Đang có merge dở dang. <a onclick="go('merge')">Tiếp tục merge →</a></div>`);
  if (!sel) return changesOverview(right, st);
  diffTablePane(right, tables.find((t) => t.name === sel), {
    from: 'HEAD', to: 'WORKING', title: `Working copy so với ${st.diff.from_label}`,
    actions: '<button class="sm danger" id="t-discard">Bỏ thay đổi bảng này</button>',
    bind: (el) => {
      $('#t-discard', el).onclick = () => guard(async () => {
        if (!await confirmBox('Bỏ thay đổi bảng ' + sel + '?', 'Bảng này trong file DB sẽ được khôi phục về HEAD (có sao lưu).<br><b>Hãy đóng phần mềm POS trước.</b>', 'Bỏ thay đổi', true)) return;
        const r = await api.post('/api/discard', { tables: [sel] }); toast('Đã khôi phục bảng. Sao lưu: ' + r.backup, 'ok'); go('changes');
      });
    },
  }, params);
};

function tableItem(t, sel, extra = '') {
  const mark = t.status === 'added' ? 'A' : t.status === 'removed' ? 'D' : (t.schema_changed ? 'S' : 'M');
  return `<div class="item ${t.name === sel ? 'on' : ''}" data-t="${esc(t.name)}"><span class="sq ${mark}">${mark}</span>${esc(t.name)}<span class="n">
    ${t.added ? `<span class="a">+${num(t.added)}</span>` : ''}${t.modified ? `<span class="m">~${num(t.modified)}</span>` : ''}${t.removed ? `<span class="d">-${num(t.removed)}</span>` : ''}${t.schema_changed && t.status === 'modified' ? '<span class="m">schema</span>' : ''}${extra}</span></div>`;
}

async function changesOverview(el, st) {
  const d = st.diff;
  el.insertAdjacentHTML('beforeend', `<h2>Tổng quan thay đổi</h2><div class="sub">${esc(st.dir)} · ${num(st.tables)} bảng · ${num(st.rows)} dòng · so với ${esc(d.from_label)}</div>
    <div class="stats"><div class="stat"><b class="a">+${num(d.added)}</b><span>dòng thêm</span></div><div class="stat"><b class="m">~${num(d.modified)}</b><span>dòng sửa</span></div>
    <div class="stat"><b class="d">−${num(d.removed)}</b><span>dòng xoá</span></div><div class="stat"><b>${d.tables.length}</b><span>bảng thay đổi</span></div></div>
    <div id="impact-box"></div>`);
  if (st.clean) { $('#impact-box', el).innerHTML = '<div class="card mu">File DB giống hệt commit HEAD.</div>'; return; }
  await impactBox($('#impact-box', el), () => api.get('/api/status', { impact: 1 }).then((s) => s.diff.impact));
}

async function impactBox(box, loader) {
  box.innerHTML = '<div class="card"><h4>🔗 Bảng có thể bị ảnh hưởng</h4><span class="spin"></span> Đang phân tích quan hệ…</div>';
  const imp = await loader();
  if (!imp || !imp.length) { box.innerHTML = '<div class="card"><h4>🔗 Bảng có thể bị ảnh hưởng</h4><span class="mu">Không phát hiện bảng liên quan nào ngoài các bảng đã thay đổi.</span></div>'; return; }
  box.innerHTML = `<div class="card"><h4>🔗 Bảng có thể bị ảnh hưởng</h4><table class="g"><tr><th>Bảng</th><th>Qua thay đổi ở</th><th>Dòng liên quan</th><th>Cảnh báo</th><th>Chi tiết</th></tr>
    ${imp.map((i) => `<tr><td><b>${esc(i.table)}</b>${i.changed ? ' <span class="mu">(cũng thay đổi)</span>' : ''}</td><td>${esc(i.via.join(', '))}</td><td>${num(i.rows)}</td>
      <td>${i.warnings ? `<span class="m">⚠ ${i.warnings}</span>` : '<span class="mu">—</span>'}</td><td style="white-space:normal">${(i.messages || []).map((m) => `<div class="mu">${esc(m)}</div>`).join('')}</td></tr>`).join('')}
  </table><div class="mu" style="margin-top:8px">Quan hệ được dò tự động từ tên cột, dữ liệu và trigger — chỉnh ở <a onclick="go('relations')">Quan hệ bảng</a>.</div></div>`;
}

/* Khung diff của một bảng: dùng chung cho Thay đổi / Chi tiết commit / So sánh file.
   src: {from,to,title, endpoint?, extra?} */
async function diffTablePane(el, t, src, params = {}) {
  const st = { kind: params.kind || 'all', filter: '', only: true, view: 'rows', offset: 0 };
  el.insertAdjacentHTML('beforeend', `<h2>${esc(t.name)} <span class="mu" style="font-size:12px;font-weight:400">khoá: <code>${esc((t.key || []).join(', ') || 'theo nội dung')}</code> (${esc(t.key_source)}) · ${num(t.old_rows)} → ${num(t.new_rows)} dòng</span></h2>
    <div class="sub">${esc(src.title || '')}</div>
    <div class="toolbar">
      <div class="seg" id="v-seg"><span data-v="rows" class="on">Dòng</span><span data-v="schema">Cấu trúc${t.schema_changed ? ' •' : ''}</span></div>
      <div class="seg" id="k-seg"><span data-k="all">Tất cả</span><span data-k="add">+ Thêm (${num(t.added)})</span><span data-k="mod">~ Sửa (${num(t.modified)})</span><span data-k="del">− Xoá (${num(t.removed)})</span></div>
      <label class="mu"><input type="checkbox" id="only" checked> Chỉ cột đã đổi</label>
      <input id="flt" placeholder="🔍 Lọc theo giá trị" style="flex:1;min-width:160px">
      ${src.actions || ''}
    </div><div id="pane"></div>`);
  const pane = $('#pane', el);
  const segK = $('#k-seg', el);
  const syncSeg = () => { $$('[data-k]', segK).forEach((s) => s.classList.toggle('on', s.dataset.k === st.kind)); $$('#v-seg [data-v]', el).forEach((s) => s.classList.toggle('on', s.dataset.v === st.view)); };
  const load = async () => {
    syncSeg();
    if (st.view === 'schema') {
      pane.innerHTML = t.schema_changed
        ? `<div class="two"><div><div class="mu">Trước</div><pre class="sql">${esc(t.old_sql || '(chưa có bảng)')}</pre></div><div><div class="mu">Sau</div><pre class="sql">${esc(t.new_sql || '(bảng bị xoá)')}</pre></div></div>
           ${t.added_cols ? `<p class="a">+ Cột mới: ${esc(t.added_cols.join(', '))}</p>` : ''}${t.removed_cols ? `<p class="d">− Cột bị xoá: ${esc(t.removed_cols.join(', '))}</p>` : ''}`
        : '<div class="card mu">Cấu trúc bảng không đổi.</div>';
      return;
    }
    pane.innerHTML = '<div class="loading"><span class="spin"></span></div>';
    const page = await (src.load ? src.load({ table: t.name, kind: st.kind, offset: st.offset, filter: st.filter })
      : api.get('/api/rows', { from: src.from, to: src.to, table: t.name, kind: st.kind, offset: st.offset, limit: 100, filter: st.filter, impact: 1 }));
    pane.innerHTML = gridHTML(page, { onlyChanged: st.only, pick: src.pick }) + pagerHTML(page);
    const fetchRow = (id) => (src.load ? src.load({ table: t.name, kind: 'all', key: id, fields: 1 })
      : api.get('/api/rows', { from: src.from, to: src.to, table: t.name, key: id, fields: 1, impact: 1 }));
    bindGrid(pane, page, (off) => { st.offset = off; load(); }, fetchRow, src.pick);
  };
  $$('[data-k]', segK).forEach((s) => s.onclick = () => { st.kind = s.dataset.k; st.offset = 0; load(); });
  $$('#v-seg [data-v]', el).forEach((s) => s.onclick = () => { st.view = s.dataset.v; load(); });
  $('#only', el).onchange = (e) => { st.only = e.target.checked; load(); };
  let tm; $('#flt', el).oninput = (e) => { clearTimeout(tm); tm = setTimeout(() => { st.filter = e.target.value.trim(); st.offset = 0; load(); }, 300); };
  if (src.bind) src.bind(el);
  await load();
}

// ============ màn hình: Lịch sử ============
const LANE_COLORS = ['#4f8cff', '#2ea043', '#bc4cff', '#d29922', '#f85149', '#39c5cf', '#e07bd7'];
function graphLayout(commits) {
  const lanes = []; const rows = []; let max = 1;
  for (const c of commits) {
    let idx = lanes.indexOf(c.id);
    const converging = [];
    lanes.forEach((id, i) => { if (id === c.id && i !== idx) converging.push(i); });
    const tip = idx < 0;
    if (tip) { idx = lanes.indexOf(null); if (idx < 0) idx = lanes.length; lanes[idx] = c.id; }
    const before = lanes.slice();
    if (tip) before[idx] = null;
    converging.forEach((i) => { lanes[i] = null; });
    const parents = c.parents || [];
    lanes[idx] = parents[0] || null;
    const parentLanes = [idx];
    for (const p of parents.slice(1)) {
      let j = lanes.indexOf(p);
      if (j < 0) { j = lanes.indexOf(null); if (j < 0) j = lanes.length; lanes[j] = p; }
      parentLanes.push(j);
    }
    // gộp lane trùng (hai nhánh cùng trỏ một parent)
    lanes.forEach((id, i) => { if (id && lanes.indexOf(id) !== i && i !== idx && !parentLanes.includes(i)) lanes[i] = null; });
    while (lanes.length && lanes[lanes.length - 1] === null) lanes.pop();
    rows.push({ idx, before, after: lanes.slice(), converging, parentLanes: parentLanes.filter((j) => j !== idx || parents.length) });
    max = Math.max(max, before.length, lanes.length);
  }
  return { rows, max };
}
function graphSVG(row, max) {
  const W = 14, H = 34, mid = H / 2, x = (i) => 8 + i * W;
  const col = (i) => LANE_COLORS[i % LANE_COLORS.length];
  let s = `<svg width="${8 + max * W}" height="${H}" style="display:block">`;
  row.before.forEach((id, i) => { if (id && !row.converging.includes(i)) s += `<line x1="${x(i)}" y1="0" x2="${x(i)}" y2="${i === row.idx ? mid : H}" stroke="${col(i)}" stroke-width="2"/>`; });
  row.converging.forEach((i) => { s += `<path d="M${x(i)} 0 C${x(i)} ${mid} ${x(row.idx)} ${mid / 2} ${x(row.idx)} ${mid}" stroke="${col(i)}" fill="none" stroke-width="2"/>`; });
  row.after.forEach((id, i) => {
    if (!id) return;
    if (i === row.idx) s += `<line x1="${x(i)}" y1="${mid}" x2="${x(i)}" y2="${H}" stroke="${col(i)}" stroke-width="2"/>`;
    else if (row.parentLanes.includes(i) && row.before[i] !== id) s += `<path d="M${x(row.idx)} ${mid} C${x(row.idx)} ${H} ${x(i)} ${mid} ${x(i)} ${H}" stroke="${col(i)}" fill="none" stroke-width="2"/>`;
    else if (!row.before[i] || row.before[i] !== id) s += `<line x1="${x(i)}" y1="${mid}" x2="${x(i)}" y2="${H}" stroke="${col(i)}" stroke-width="2"/>`;
  });
  if (!row.before[row.idx]) { /* đầu nhánh: không có đường phía trên */ }
  s += `<circle cx="${x(row.idx)}" cy="${mid}" r="5" fill="${col(row.idx)}" stroke="#0f1115" stroke-width="2"/></svg>`;
  return s;
}

routes.history = async (params) => {
  const [log, tables] = await Promise.all([
    api.get('/api/log', { search: params.search, table: params.table, limit: 500 }),
    api.get('/api/tables', { rev: 'HEAD' }).catch(() => []),
  ]);
  const v = $('#view');
  v.innerHTML = `<div class="content"><h2>Lịch sử</h2>
    <div class="toolbar"><input id="h-search" placeholder="🔍 Tìm nội dung / tác giả / mã commit" value="${esc(params.search || '')}" style="width:300px">
      <select id="h-table"><option value="">Bảng: tất cả</option>${tables.map((t) => `<option ${t.name === params.table ? 'selected' : ''}>${esc(t.name)}</option>`).join('')}</select>
      <span class="grow"></span><button id="h-cmp" disabled>⇄ So sánh 2 commit đã chọn</button></div>
    <div class="card" style="padding:0"><table class="log" id="h-log"></table></div>
    <div class="mu">Mẹo: giữ Ctrl và bấm để chọn 2 commit rồi so sánh.</div></div>`;
  const { rows, max } = graphLayout(log);
  $('#h-log').innerHTML = log.map((c, i) => {
    const refs = (c.head ? '<span class="ref h">HEAD</span>' : '') + (c.refs || []).map((r) => r.kind === 'tags' ? `<span class="ref t">🏷 ${esc(r.name)}</span>` : `<span class="ref b">${esc(r.name)}</span>`).join('');
    const s = c.stats;
    return `<tr data-id="${esc(c.id)}"><td class="graph">${graphSVG(rows[i], max)}</td><td>${refs}${c.parents && c.parents.length > 1 ? '⤨ ' : ''}${esc(firstLine(c.message))}</td>
      <td class="mu" style="white-space:nowrap"><span class="a">+${num(s.added)}</span> <span class="m">~${num(s.modified)}</span> <span class="d">-${num(s.removed)}</span> · ${s.tables} bảng</td>
      <td class="mu">${esc(c.author)}</td><td class="mu mono">${shortId(c.id)}</td><td class="mu" style="white-space:nowrap">${fmtTime(c.time)}</td></tr>`;
  }).join('') || '<tr><td class="empty">Không có commit</td></tr>';
  const picked = [];
  $$('#h-log tr[data-id]').forEach((tr) => tr.onclick = (e) => {
    if (e.ctrlKey || e.metaKey) {
      const id = tr.dataset.id; const i = picked.indexOf(id);
      if (i >= 0) picked.splice(i, 1); else { picked.push(id); if (picked.length > 2) picked.shift(); }
      $$('#h-log tr').forEach((r) => r.classList.toggle('on', picked.includes(r.dataset.id)));
      $('#h-cmp').disabled = picked.length !== 2; return;
    }
    go('commit', { id: tr.dataset.id });
  });
  $('#h-cmp').onclick = () => {
    const ordered = log.filter((c) => picked.includes(c.id)).reverse();
    go('diff', { from: ordered[0].id, to: ordered[1].id });
  };
  let tm; $('#h-search').oninput = (e) => { clearTimeout(tm); tm = setTimeout(() => go('history', { search: e.target.value.trim(), table: params.table }), 400); };
  $('#h-table').onchange = (e) => go('history', { search: params.search, table: e.target.value });
};

// ============ màn hình: Chi tiết commit & diff 2 revision ============
routes.commit = async (params) => {
  const d = await api.get('/api/show', { rev: params.id });
  const c = d.commit;
  await diffScreen(d.diff, params, 'commit', {
    header: `<div style="padding:12px;border-bottom:1px solid var(--line)"><b>${esc(firstLine(c.message))}</b>
      <div class="mu" style="margin-top:4px;white-space:pre-wrap">${esc(c.message.split('\n').slice(1).join('\n').trim())}</div>
      <div class="mu" style="margin-top:4px">${esc(c.author)} · ${fmtTime(c.time)}<br>commit <code>${shortId(c.id)}</code>${(c.parents || []).map((p, i) => `<br>${i ? 'merge từ' : 'parent'} <a onclick="go('commit',{id:'${esc(p)}'})"><code>${shortId(p)}</code></a>`).join('')}</div></div>
      <div style="padding:10px;border-bottom:1px solid var(--line);display:flex;flex-wrap:wrap;gap:6px">
        <button class="sm" id="a-branch">⎇ Tạo branch từ đây</button><button class="sm" id="a-tag">🏷 Tag</button>
        <button class="sm" id="a-restore">↺ Khôi phục DB về đây</button><button class="sm" id="a-work">⇄ So với hiện tại</button>
        <button class="sm" id="a-sql">⇩ SQL patch</button><button class="sm" id="a-export">⇩ Xuất .db</button></div>`,
    bind: () => {
      $('#a-branch').onclick = () => guard(async () => { const n = await promptBox('Tạo branch', 'Tên branch mới (từ commit ' + shortId(c.id) + ')'); if (!n) return; await api.post('/api/branches', { name: n, from: c.id }); toast('Đã tạo branch ' + n, 'ok'); });
      $('#a-tag').onclick = () => guard(async () => { const n = await promptBox('Gắn tag', 'Tên tag'); if (!n) return; await api.post('/api/tags', { name: n, rev: c.id }); toast('Đã gắn tag ' + n, 'ok'); });
      $('#a-restore').onclick = () => guard(async () => {
        if (!await confirmBox('Khôi phục DB?', `File DB sẽ được ghi lại theo nội dung commit <code>${shortId(c.id)}</code> (chưa commit — bạn có thể xem thay đổi rồi commit). Có sao lưu tự động.<br><b>Hãy đóng phần mềm POS trước.</b>`, 'Khôi phục', true)) return;
        const r = await api.post('/api/restore', { rev: c.id }); toast('Đã khôi phục. Sao lưu: ' + r.backup, 'ok'); go('changes');
      });
      $('#a-work').onclick = () => go('diff', { from: c.id, to: 'WORKING' });
      $('#a-sql').onclick = () => { location.href = `/api/export/sql?from=${encodeURIComponent(c.parents && c.parents[0] || '')}&to=${encodeURIComponent(c.id)}`; };
      $('#a-export').onclick = () => guard(async () => {
        const out = await promptBox('Xuất ra file .db', 'Đường dẫn file mới', `${state.repo.dir}${state.repo.sep}export-${shortId(c.id)}.db`); if (!out) return;
        await api.post('/api/export/db', { rev: c.id, out }); toast('Đã xuất ' + out, 'ok');
      });
    },
  });
};

routes.diff = async (params) => {
  const d = await api.get('/api/diff', { from: params.from, to: params.to });
  await diffScreen(d, params, 'diff', { header: `<div style="padding:12px;border-bottom:1px solid var(--line)"><b>So sánh</b><div class="mu">${esc(d.from_label)}<br>→ ${esc(d.to_label)}</div>
    <div style="margin-top:8px"><button class="sm" onclick="location.href='/api/export/sql?from=${encodeURIComponent(params.from)}&to=${encodeURIComponent(params.to)}'">⇩ SQL patch</button></div></div>` });
};

async function diffScreen(d, params, route, opts) {
  const v = $('#view');
  const sel = params.table && d.tables.find((t) => t.name === params.table) ? params.table : '';
  v.innerHTML = `<div class="list col"><div class="hd">${route === 'commit' ? 'Commit' : 'Diff'}</div>${opts.header || ''}
    <div style="flex:1;overflow:auto"><div class="item ${sel ? '' : 'on'}" data-t="">📊 Tổng quan</div>${d.tables.map((t) => tableItem(t, sel)).join('')}</div></div><div class="content" id="d-right"></div>`;
  if (opts.bind) opts.bind();
  $$('.list .item[data-t]', v).forEach((el) => el.onclick = () => go(route, { ...params, table: el.dataset.t }));
  const right = $('#d-right');
  if (!sel) {
    right.innerHTML = `<h2>${esc(d.from_label)} → ${esc(d.to_label)}</h2>
      <div class="stats"><div class="stat"><b class="a">+${num(d.added)}</b><span>dòng thêm</span></div><div class="stat"><b class="m">~${num(d.modified)}</b><span>dòng sửa</span></div>
      <div class="stat"><b class="d">−${num(d.removed)}</b><span>dòng xoá</span></div><div class="stat"><b>${d.tables.length}</b><span>bảng thay đổi</span></div></div><div id="impact-box"></div>`;
    if (d.from) await impactBox($('#impact-box'), () => api.get('/api/diff', { from: d.from, to: d.to, impact: 1 }).then((x) => x.impact));
    return;
  }
  await diffTablePane(right, d.tables.find((t) => t.name === sel), { from: d.from, to: d.to, title: `${d.from_label} → ${d.to_label}` }, params);
}

// ============ màn hình: Nhánh & tag ============
routes.branches = async () => {
  const [branches, tags] = await Promise.all([api.get('/api/branches'), api.get('/api/tags')]);
  const v = $('#view');
  v.innerHTML = `<div class="content"><h2>Nhánh (branch)</h2><div class="sub">Mỗi nhánh là một dòng lịch sử riêng — vd. mỗi máy POS / mỗi phiên bản DB / thử nghiệm.</div>
    <div class="toolbar"><input id="b-name" placeholder="Tên branch mới"><input id="b-from" placeholder="từ (mặc định HEAD)" style="width:180px"><button class="primary" id="b-create">+ Tạo branch</button></div>
    <table class="g"><tr><th>Branch</th><th>Commit cuối</th><th>So với branch hiện tại</th><th>Cập nhật</th><th></th></tr>
    ${branches.map((b) => `<tr><td>${b.current ? '<span class="ref h">đang dùng</span>' : ''}<span class="ref b">${esc(b.name)}</span></td>
      <td>${b.commit ? `<a onclick="go('commit',{id:'${esc(b.commit.id)}'})">${esc(short(firstLine(b.commit.message), 50))}</a> <span class="mu mono">${shortId(b.commit.id)}</span>` : '<span class="mu">(chưa có commit)</span>'}</td>
      <td>${b.current ? '<span class="mu">—</span>' : `<span class="a">↑${b.ahead}</span> <span class="mu">↓${b.behind}</span>`}</td>
      <td class="mu">${b.commit ? fmtTime(b.commit.time) : ''}</td>
      <td>${b.current ? '' : `<button class="sm" data-co="${esc(b.name)}">Checkout</button> <button class="sm" data-mg="${esc(b.name)}">Merge vào ${esc(state.repo.branch)}</button> <button class="sm danger" data-del="${esc(b.name)}">Xoá</button>`}</td></tr>`).join('')}
    </table>
    <div class="card" style="margin-top:14px"><h4>⚠ Checkout sẽ ghi đè file DB</h4><div class="mu">Trước khi checkout/merge, dbgit tự tạo bản sao an toàn trong <code>.dbgit/backup</code> và từ chối nếu còn thay đổi chưa commit. Hãy đóng phần mềm POS khi checkout.</div></div>
    <h2 style="margin-top:20px">Tag</h2><div class="toolbar"><input id="t-name" placeholder="Tên tag"><input id="t-rev" placeholder="revision (mặc định HEAD)" style="width:180px"><button id="t-create">🏷 Gắn tag</button></div>
    <table class="g"><tr><th>Tag</th><th>Commit</th><th></th></tr>${tags.map((t) => `<tr><td><span class="ref t">🏷 ${esc(t.name)}</span></td><td><a class="mono" onclick="go('commit',{id:'${esc(t.target)}'})">${shortId(t.target)}</a></td><td><button class="sm danger" data-dtag="${esc(t.name)}">Xoá</button></td></tr>`).join('') || '<tr><td colspan="3" class="mu">Chưa có tag</td></tr>'}</table></div>`;
  $('#b-create').onclick = () => guard(async () => { await api.post('/api/branches', { name: $('#b-name').value.trim(), from: $('#b-from').value.trim() }); toast('Đã tạo branch', 'ok'); render(); });
  $('#t-create').onclick = () => guard(async () => { await api.post('/api/tags', { name: $('#t-name').value.trim(), rev: $('#t-rev').value.trim() }); toast('Đã gắn tag', 'ok'); render(); });
  $$('[data-co]').forEach((b) => b.onclick = () => checkout(b.dataset.co));
  $$('[data-mg]').forEach((b) => b.onclick = () => startMerge({ theirs: b.dataset.mg }));
  $$('[data-del]').forEach((b) => b.onclick = () => guard(async () => { if (!await confirmBox('Xoá branch?', `Xoá branch <b>${esc(b.dataset.del)}</b>? (commit vẫn còn trong kho)`, 'Xoá', true)) return; await api.del('/api/branches', { name: b.dataset.del }); render(); }));
  $$('[data-dtag]').forEach((b) => b.onclick = () => guard(async () => { await api.del('/api/tags', { name: b.dataset.dtag }); render(); }));
};

async function checkout(name) {
  await guard(async () => {
    if (!await confirmBox('Checkout branch ' + name + '?', 'File DB sẽ được ghi lại theo nội dung của branch này (có sao lưu tự động).<br><b>Hãy đóng phần mềm POS trước.</b>', 'Checkout')) return;
    try {
      const r = await api.post('/api/checkout', { name });
      toast(`Đã chuyển sang ${name}. Sao lưu: ${r.backup}`, 'ok');
    } catch (e) {
      if (e.status === 409 && /chưa commit/.test(e.message) && await confirmBox('Còn thay đổi chưa commit', esc(e.message) + '<br>Vẫn checkout và BỎ các thay đổi này? (vẫn có bản sao lưu)', 'Bỏ thay đổi & checkout', true)) {
        await api.post('/api/checkout', { name, force: true });
      } else throw e;
    }
    await refreshRepo(); render();
  });
}

if ($('#pill-branch')) $('#pill-branch').onclick = async () => {
  if (!state.repo || !state.repo.opened) return;
  const branches = await api.get('/api/branches');
  const m = modal(`<h3>Chuyển branch</h3><div class="fslist">${branches.map((b) => `<div data-b="${esc(b.name)}">${b.current ? '✓' : '⎇'} ${esc(b.name)} <span class="mu" style="margin-left:auto">${b.commit ? esc(short(firstLine(b.commit.message), 40)) : ''}</span></div>`).join('')}</div>
    <div class="actions"><button onclick="closeModal();go('branches')">Quản lý branch…</button><button onclick="closeModal()">Đóng</button></div>`);
  $$('[data-b]', m).forEach((el) => el.onclick = () => { closeModal(); if (el.dataset.b !== state.repo.branch) checkout(el.dataset.b); });
};

// ============ màn hình: Merge ============
async function startMerge(body) {
  await guard(async () => {
    const r = await api.post('/api/merge/start', body);
    if (r.status === 'up_to_date') toast('Đã cập nhật — không có gì để merge', 'ok');
    else if (r.status === 'fast_forward') toast('Fast-forward: đã cập nhật file DB. Sao lưu: ' + r.backup, 'ok');
    else toast('Đã bắt đầu merge', 'ok');
    await refreshRepo(); go(r.status === 'merging' ? 'merge' : 'history');
  });
}

routes.merge = async (params) => {
  const mv = await api.get('/api/merge', { fast: params.fast });
  if (mv.active === false) return mergeStartScreen();
  const v = $('#view');
  const tables = mv.tables;
  const sel = params.table || (mv.conflicts.find((c) => !c.resolution) || {}).table || '';
  const left = tables.map((t) => {
    const unresolved = mv.conflicts.filter((c) => c.table === t.name && !c.resolution).length;
    return `<div class="item ${t.name === sel ? 'on' : ''}" data-t="${esc(t.name)}"><span class="sq ${t.conflicts ? (unresolved ? 'C' : 'K') : 'K'}">${t.conflicts ? (unresolved ? '!' : '✓') : '✓'}</span>${esc(t.name)}
      <span class="n">${t.conflicts ? `<span class="c">${unresolved}/${t.conflicts} conflict</span>` : `<span class="a">tự động ${num(t.auto)}</span>`}</span></div>`;
  }).join('');
  v.innerHTML = `<div class="list col"><div class="hd">Merge ${esc(mv.theirs_label)} → ${esc(mv.branch)}</div>
      <div style="flex:1;overflow:auto"><div class="item ${sel ? '' : 'on'}" data-t="">📊 Tất cả conflict</div>${left || '<div class="item mu">Không có thay đổi</div>'}</div>
      <div class="commitbox"><div class="mu">Đã giải quyết ${mv.total - mv.unresolved}/${mv.total} conflict</div>
        <input id="m-msg" placeholder="Nội dung merge commit (tuỳ chọn)">
        <button class="ok" id="m-finish" ${mv.unresolved ? 'disabled' : ''}>✓ Hoàn tất merge &amp; ghi vào DB</button>
        <button id="m-abort">Huỷ merge</button></div></div>
    <div class="content" id="m-right"></div>`;
  $$('.list .item[data-t]', v).forEach((el) => el.onclick = () => go('merge', { table: el.dataset.t }));
  $('#m-abort').onclick = () => guard(async () => { if (!await confirmBox('Huỷ merge?', 'File DB chưa bị thay đổi nên chỉ cần huỷ trạng thái merge.', 'Huỷ merge', true)) return; await api.post('/api/merge/abort'); await refreshRepo(); go('merge'); });
  $('#m-finish').onclick = () => guard(async () => {
    if (!await confirmBox('Hoàn tất merge?', 'Kết quả merge sẽ được ghi vào file DB (có sao lưu tự động) và tạo merge commit.<br><b>Hãy đóng phần mềm POS trước.</b>', 'Ghi & commit')) return;
    $('#m-finish').innerHTML = '<span class="spin"></span> Đang ghi…';
    const r = await api.post('/api/merge/finish', { message: $('#m-msg').value });
    toast(`Đã merge: commit ${shortId(r.commit.id)}. Sao lưu: ${r.backup}`, 'ok'); await refreshRepo(); go('commit', { id: r.commit.id });
  });
  const right = $('#m-right');
  const s = mv.stats;
  right.innerHTML = `<div class="banner ${mv.unresolved ? 'conf' : 'ok'}">${mv.unresolved ? `⚠ <b>${mv.unresolved} conflict</b> cần bạn quyết định.` : '✓ Không còn conflict — có thể hoàn tất merge.'}
      <span class="mu">Tự động gộp: ${num(s.from_theirs)} dòng từ ${esc(mv.theirs_label)}, ${num(s.cell_merged)} ô, ${num(s.json_merged)} ô JSON (gộp theo key).</span></div>
    <div class="kv mu" style="margin-bottom:12px"><span>Ours (đang dùng)</span><span>${esc(mv.ours_label)}</span><span>Theirs (được merge)</span><span>${esc(mv.theirs_label)}</span><span>Base (tổ tiên chung)</span><span>${esc(mv.base_label)}</span></div>
    <div class="toolbar"><b>${sel ? esc(sel) : 'Tất cả bảng'}</b><span class="grow"></span>
      <button data-all="ours">Lấy hết “Ours” (${esc(mv.branch)})</button><button data-all="theirs">Lấy hết “Theirs” (${esc(mv.theirs_label)})</button></div>
    <div id="m-list"></div>`;
  $$('[data-all]', right).forEach((b) => b.onclick = () => guard(async () => { const r = await api.post('/api/merge/resolve-all', { choice: b.dataset.all, table: sel }); toast(`Đã áp dụng cho ${r.resolved} conflict`, 'ok'); render(); }));
  const list = mv.conflicts.filter((c) => !sel || c.table === sel);
  $('#m-list').innerHTML = list.length ? list.map(conflictHTML).join('') : '<div class="card mu">Bảng này không có conflict — mọi thay đổi đã được gộp tự động.</div>';
  bindConflicts($('#m-list'), list);
};

const CHOICE_LABEL = { ours: 'Giữ Ours', theirs: 'Lấy Theirs', base: 'Khôi phục Base', custom: 'Giá trị khác', both: 'Giữ cả hai', json_ours: 'Gộp JSON, ưu tiên Ours', json_theirs: 'Gộp JSON, ưu tiên Theirs' };
// Hiển thị text JSON đã giải mã (\u00e1 → á) cho dễ đọc.
function fmtJSONText(v, n = 120) { if (!isJSONVal(v)) return fmtVal(v, n); try { return esc(short(JSON.stringify(JSON.parse(v.v)), n)); } catch { return fmtVal(v, n); } }
function choiceBox(c, choice, body) {
  const sel = c.resolution && c.resolution.choice === choice;
  return `<div class="choice ${sel ? 'sel' : ''}" data-cid="${esc(c.id)}" data-choice="${choice}"><b>${sel ? '✓ ' : ''}${CHOICE_LABEL[choice]}</b>${body}${impactHTML(c.impact && c.impact[choice])}</div>`;
}
function rowDiffTable(c) {
  const cols = c.columns || [];
  const rows = [['Base', c.base_row], ['Ours', c.ours_row], ['Theirs', c.theirs_row]];
  const differs = (i) => new Set(rows.filter(([, r]) => r).map(([, r]) => JSON.stringify(r[i]))).size > 1;
  const show = cols.map((_, i) => i).filter((i) => differs(i) || i < 2);
  return `<div class="gridwrap" style="max-height:220px;margin-bottom:8px"><table class="g"><tr><th></th>${show.map((i) => `<th class="${differs(i) ? 'chgcol' : ''}">${esc(cols[i])}</th>`).join('')}</tr>
    ${rows.map(([n, r]) => `<tr><td class="mu">${n}</td>${r ? show.map((i) => `<td class="${differs(i) ? 'chg' : ''}">${fmtVal(r[i], 50)}</td>`).join('') : `<td colspan="${show.length}" class="d">✕ không có / đã xoá</td>`}</tr>`).join('')}</table></div>`;
}
function conflictHTML(c) {
  const done = !!c.resolution;
  let h = `<div class="cfl ${done ? 'done' : ''}"><div class="ttl"><span class="sq ${done ? 'K' : 'C'}">${done ? '✓' : '!'}</span><b>${esc(c.table)}</b>`;
  switch (c.kind) {
    case 'cell': {
      h += ` <span class="mu">[${esc(c.key)}] · cột <code>${esc(c.column)}</code> — cùng một ô bị sửa khác nhau</span></div>`;
      const json = c.ours_json || c.theirs_json;
      if (json) {
        const paths = (c.json_paths || []).map((p) => `<code>${esc(p)}</code>`).join(', ');
        if (c.json_fields && c.json_fields.length) {
          const v3 = (x, base) => x === null || x === undefined ? '<span class="null">(không có)</span>' : fmtLit(x, 80);
          h += `<div class="gridwrap" style="max-height:320px;margin-bottom:8px"><table class="g jft3"><thead><tr><th>Trường trong JSON</th><th>Base</th><th>Ours</th><th>Theirs</th><th></th></tr></thead><tbody>` +
            c.json_fields.map((f) => {
              const oc = f.ours !== f.base, tc = f.theirs !== f.base;
              return `<tr class="${f.conflict ? 'jconf' : ''}"><td class="mono">${esc(f.path)}</td><td>${v3(f.base)}</td><td class="${oc ? 'chg' : ''}">${v3(f.ours)}</td><td class="${tc ? 'chg' : ''}">${v3(f.theirs)}</td>
                <td>${f.conflict ? '<span class="c">⚠ xung đột</span>' : `<span class="a">tự gộp (${oc && !tc ? 'Ours' : !oc && tc ? 'Theirs' : 'giống nhau'})</span>`}</td></tr>`;
            }).join('') + '</tbody></table></div>';
        } else {
          h += `<div class="two" style="margin-bottom:8px"><div class="card" style="margin:0"><h4>Ours đổi so với base</h4>${jsonChanges(c.ours_json)}</div><div class="card" style="margin:0"><h4>Theirs đổi so với base</h4>${jsonChanges(c.theirs_json)}</div></div>`;
        }
        if (c.previews) {
          h += `<div class="mu" style="margin-bottom:6px">Ô JSON: hai bên sửa nhiều key; chỉ xung đột thật tại ${paths}. Khuyên dùng <b>Gộp JSON</b> để giữ mọi thay đổi khác của cả hai bên:</div>`;
          // Kết quả gộp: liệt kê giá trị cuối cùng của các trường có thay đổi.
          const result = (preferOurs) => (c.json_fields || []).map((f) => {
            const oc = f.ours !== f.base, tc = f.theirs !== f.base;
            const v = f.conflict ? (preferOurs ? f.ours : f.theirs) : (oc ? f.ours : tc ? f.theirs : f.base);
            return `<span class="jchg"><span class="jpath">${esc(f.path)}</span> = ${v === null || v === undefined ? '<span class="d">(bỏ)</span>' : `<span class="new">${fmtLit(v, 40)}</span>`}${f.conflict ? ' <span class="c">⚠</span>' : ''}</span>`;
          }).join('');
          h += ['json_ours', 'json_theirs'].map((ch) => choiceBox(c, ch, `<span class="mu">tại ${paths} lấy giá trị của ${ch === 'json_ours' ? 'Ours' : 'Theirs'}, các trường khác gộp cả hai:</span>${result(ch === 'json_ours')}
            <details><summary class="mu">JSON kết quả</summary><pre class="json" style="max-height:160px">${esc(prettyJSON(c.previews[ch].v))}</pre></details>`)).join('');
          h += '<div class="mu" style="margin:4px 0 6px">…hoặc lấy nguyên cả ô:</div>';
        }
      }
      h += `<div class="mg"><div class="h">Base</div><div class="h">Ours</div><div class="h">Theirs</div><div class="h">Giá trị khác</div><div class="h">Đang chọn</div>
        <div class="mono">${fmtJSONText(c.base)}</div>
        <div class="pick conf ${c.resolution && c.resolution.choice === 'ours' ? 'sel' : ''}" data-cid="${esc(c.id)}" data-choice="ours">${fmtJSONText(c.ours)}</div>
        <div class="pick conf ${c.resolution && c.resolution.choice === 'theirs' ? 'sel' : ''}" data-cid="${esc(c.id)}" data-choice="theirs">${fmtJSONText(c.theirs)}</div>
        <div><input class="custom" data-cid="${esc(c.id)}" data-t="${esc(c.ours.t === 'null' ? c.theirs.t : c.ours.t)}" placeholder="nhập rồi Enter" value="${c.resolution && c.resolution.choice === 'custom' && c.resolution.value ? esc(rawVal(c.resolution.value)) : ''}" style="width:100%"></div>
        <div>${done ? `<b class="a">${CHOICE_LABEL[c.resolution.choice]}</b> <a class="mu" data-undo="${esc(c.id)}">bỏ chọn</a>` : '<span class="mu">— chưa chọn —</span>'}</div></div>
        <div><a data-cid="${esc(c.id)}" data-choice="base">↺ dùng giá trị base</a></div>`;
      h += impactHTML([...(c.impact && c.impact.ours || [])]);
      break;
    }
    case 'del_mod':
      h += ` <span class="mu">[${esc(c.key)}] — một bên xoá dòng, bên kia sửa</span></div>${rowDiffTable(c)}` +
        (c.allowed || []).map((ch) => choiceBox(c, ch, `<span class="mu">${{ ours: c.ours_row ? 'giữ bản đã sửa ở ours' : 'xoá dòng (như ours)', theirs: c.theirs_row ? 'giữ bản đã sửa ở theirs' : 'xoá dòng (như theirs)', base: 'giữ dòng như ban đầu' }[ch]}</span>`)).join('');
      break;
    case 'add_add':
      h += ` <span class="mu">[${esc(c.key)}] — cả hai bên thêm cùng khoá nhưng nội dung khác (thường do 2 máy tự tăng id độc lập)</span></div>${rowDiffTable(c)}` +
        (c.allowed || []).map((ch) => choiceBox(c, ch, `<span class="mu">${{ ours: 'chỉ giữ dòng của ours', theirs: 'chỉ giữ dòng của theirs', both: `giữ cả hai — dòng theirs đổi khoá thành <b>${esc(c.new_key)}</b><br>⚠ các bảng khác đang trỏ tới id cũ của theirs sẽ không tự cập nhật` }[ch]}</span>`)).join('');
      break;
    case 'schema':
      h += ' <span class="mu">— cấu trúc bảng bị đổi khác nhau ở hai bên</span></div>' +
        `<div class="two"><div>${choiceBox(c, 'ours', `<pre class="sql">${esc(c.ours_sql)}</pre>`)}</div><div>${choiceBox(c, 'theirs', `<pre class="sql">${esc(c.theirs_sql)}</pre>`)}</div></div>`;
      break;
    case 'table_del':
      h += ' <span class="mu">— một bên xoá cả bảng, bên kia vẫn sửa dữ liệu</span></div>' +
        choiceBox(c, 'ours', `<span class="mu">${c.ours_sql ? 'giữ bảng' : 'xoá bảng'}</span>`) + choiceBox(c, 'theirs', `<span class="mu">${c.theirs_sql ? 'giữ bảng' : 'xoá bảng'}</span>`);
      break;
  }
  return h + '</div>';
}
function bindConflicts(el, list) {
  const resolve = (body) => guard(async () => { await api.post('/api/merge/resolve', body); render(); });
  $$('[data-choice]', el).forEach((b) => b.onclick = () => resolve({ id: b.dataset.cid, choice: b.dataset.choice }));
  $$('input.custom', el).forEach((inp) => inp.onkeydown = (e) => {
    if (e.key !== 'Enter') return;
    const raw = inp.value; let t = inp.dataset.t;
    if (raw.toUpperCase() === 'NULL') t = 'null';
    else if ((t === 'int' && !/^-?\d+$/.test(raw)) || (t === 'real' && isNaN(Number(raw)))) t = 'text';
    resolve({ id: inp.dataset.cid, choice: 'custom', value: { t, v: raw } });
  });
  $$('[data-undo]', el).forEach((a) => a.onclick = () => guard(async () => { await api.post('/api/merge/unresolve', { id: a.dataset.undo }); render(); }));
}

async function mergeStartScreen() {
  const branches = await api.get('/api/branches');
  const others = branches.filter((b) => !b.current && b.commit);
  const v = $('#view');
  v.innerHTML = `<div class="content"><h2>Merge</h2><div class="sub">Gộp thay đổi từ một branch khác hoặc từ <b>một file .db phiên bản khác</b> vào branch hiện tại <span class="ref b">${esc(state.repo.branch)}</span>. Merge 3 chiều theo tổ tiên chung, tới từng ô và từng key JSON.</div>
    <div class="two"><div class="card"><h4>⎇ Merge từ branch</h4>
      ${others.length ? `<select id="mb-sel" style="width:100%">${others.map((b) => `<option value="${esc(b.name)}">${esc(b.name)} — ${esc(short(firstLine(b.commit.message), 40))} (↑${b.ahead})</option>`).join('')}</select>
      <div style="margin-top:10px"><button class="primary" id="mb-go">Bắt đầu merge</button></div>` : '<div class="mu">Chưa có branch nào khác.</div>'}</div>
    <div class="card"><h4>🗄 Merge từ file .db khác</h4><div id="mf-slot"></div>
      <div style="margin-top:10px"><label class="mu">Tổ tiên chung (bản gốc mà file kia được sao ra):</label>
      <select id="mf-base" style="width:100%;margin-top:4px"><option value="">Tự động đoán (khuyên dùng)</option><option value="none">Không có — so 2 chiều</option></select>
      <div id="mf-hint" class="mu" style="margin-top:4px"></div></div>
      <div style="margin-top:10px"><button class="primary" id="mf-go">Bắt đầu merge file</button></div></div></div>
    <div class="card mu">Merge không thay đổi file DB cho tới khi bạn bấm “Hoàn tất”. Thay đổi không đụng nhau được gộp tự động; với JSON, hai bên sửa key khác nhau trong cùng ô cũng được gộp tự động.</div></div>`;
  if ($('#mb-go')) $('#mb-go').onclick = () => startMerge({ theirs: $('#mb-sel').value });
  const slot = fileSlot($('#mf-slot'), 'Chưa chọn file', (p) => guard(async () => {
    $('#mf-hint').innerHTML = '<span class="spin"></span> Đang tìm tổ tiên chung…';
    const bases = await api.get('/api/merge/bases', { path: p });
    const sel = $('#mf-base');
    sel.innerHTML = '<option value="">Tự động đoán (khuyên dùng)</option><option value="none">Không có — so 2 chiều</option>' +
      bases.map((b) => `<option value="${esc(b.commit.id)}">${shortId(b.commit.id)} · ${esc(short(firstLine(b.commit.message), 40))} · ${fmtTime(b.commit.time)} (điểm ${num(b.score)})</option>`).join('');
    $('#mf-hint').textContent = bases.length && bases[0].score > 0 ? `Gợi ý: ${shortId(bases[0].commit.id)} “${firstLine(bases[0].commit.message)}” giống file này nhất.` : 'Không tìm được commit chung — sẽ so 2 chiều.';
  }));
  $('#mf-go').onclick = () => { const p = slot.get(); if (!p) return toast('Chọn file .db', 'err'); startMerge({ file: p, base: $('#mf-base').value }); };
}

// ============ màn hình: So sánh & Merge (chọn thay đổi từ B áp vào A) ============

/* Mô hình lựa chọn. Mỗi bảng: { all, except:Set(id), rows:{ id: { all, cols:{ col: { all, paths:Set } } } } }
   - all=true: lấy mọi thay đổi của bảng (trừ các dòng trong except / được chọn riêng trong rows). */
function makePick(tables, onChange) {
  const sel = {};
  const watchers = new Map();
  const info = Object.fromEntries(tables.map((t) => [t.name, t]));
  const T = (t) => sel[t] || (sel[t] = { all: false, except: new Set(), rows: {} });
  const changedCols = (row) => row.cells.filter((c) => c.changed).map((c) => c.col);
  const pathsOf = (row, col) => ((row.cells.find((c) => c.col === col) || {}).json || []).map((j) => j.path);
  const notify = () => {
    for (const [el, fn] of watchers) { if (el.isConnected) fn(); else watchers.delete(el); }
    onChange();
  };
  const cleanup = (t) => {
    const s = sel[t];
    if (s && !s.all && !Object.keys(s.rows).length) delete sel[t];
  };
  const P = {
    canRows: (t) => info[t] && info[t].status === 'modified' && !info[t].schema_changed,
    tableState(t) {
      const s = sel[t];
      if (!s) return 'none';
      if (s.all && !s.except.size && !Object.keys(s.rows).length) return 'all';
      return 'some';
    },
    setTable(t, on) { if (on) sel[t] = { all: true, except: new Set(), rows: {} }; else delete sel[t]; notify(); },
    rowState(t, id) {
      const s = sel[t];
      if (!s) return 'none';
      const r = s.rows[id];
      if (r) return r.all ? 'all' : (Object.keys(r.cols).length ? 'some' : 'none');
      return s.all && !s.except.has(id) ? 'all' : 'none';
    },
    setRow(t, id, on) {
      const s = T(t);
      delete s.rows[id];
      if (s.all) { if (on) s.except.delete(id); else s.except.add(id); } else if (on) s.rows[id] = { all: true, cols: {} };
      cleanup(t); notify();
    },
    // tách dòng khỏi chế độ "cả bảng" để chọn từng cột
    rowObj(t, id, row) {
      const s = T(t);
      const st = P.rowState(t, id);
      let r = s.rows[id];
      if (!r) { r = s.rows[id] = { all: st === 'all', cols: {} }; if (s.all) s.except.add(id); }
      if (r.all) { r.all = false; for (const c of changedCols(row)) r.cols[c] = { all: true, paths: new Set() }; }
      return r;
    },
    normRow(t, id, row) {
      const s = sel[t]; const r = s.rows[id];
      const cols = changedCols(row);
      if (cols.length && cols.every((c) => r.cols[c] && r.cols[c].all)) { r.all = true; r.cols = {}; }
      if (!r.all && !Object.keys(r.cols).length) delete s.rows[id];
      else if (r.all && s.all) { delete s.rows[id]; s.except.delete(id); }
      cleanup(t);
    },
    colState(t, id, col, row) {
      if (P.rowState(t, id) === 'all') return 'all';
      const r = sel[t] && sel[t].rows[id];
      const c = r && r.cols[col];
      if (!c) return 'none';
      if (c.all) return 'all';
      return c.paths.size ? 'some' : 'none';
    },
    setCol(t, id, col, on, row) {
      const r = P.rowObj(t, id, row);
      if (on) r.cols[col] = { all: true, paths: new Set() }; else delete r.cols[col];
      P.normRow(t, id, row); notify();
    },
    pathState(t, id, col, path, row) {
      if (P.colState(t, id, col, row) === 'all') return true;
      const r = sel[t] && sel[t].rows[id];
      const c = r && r.cols[col];
      return !!(c && c.paths.has(path));
    },
    setPath(t, id, col, path, on, row) {
      const r = P.rowObj(t, id, row);
      let c = r.cols[col];
      if (!c) c = r.cols[col] = { all: false, paths: new Set() };
      if (c.all) { c.all = false; c.paths = new Set(pathsOf(row, col)); }
      if (on) c.paths.add(path); else c.paths.delete(path);
      const all = pathsOf(row, col);
      if (!c.paths.size) delete r.cols[col];
      else if (all.length && all.every((x) => c.paths.has(x))) { c.all = true; c.paths = new Set(); }
      P.normRow(t, id, row); notify();
    },
    items() {
      const out = [];
      for (const [t, s] of Object.entries(sel)) {
        const explicit = Object.keys(s.rows);
        if (s.all) {
          const except = [...new Set([...s.except, ...explicit])];
          out.push(except.length ? { table: t, except } : { table: t });
        }
        for (const [id, r] of Object.entries(s.rows)) {
          if (r.all) { out.push({ table: t, id }); continue; }
          for (const [col, c] of Object.entries(r.cols)) {
            if (c.all) out.push({ table: t, id, col });
            else if (c.paths.size) out.push({ table: t, id, col, paths: [...c.paths] });
          }
        }
      }
      return out;
    },
    count() { // số dòng có lấy thay đổi
      let rows = 0, tbls = 0;
      for (const [t, s] of Object.entries(sel)) {
        const ti = info[t]; let n = 0;
        if (s.all) n += ti.added + ti.removed + ti.modified - [...s.except].filter((id) => !s.rows[id]).length - Object.keys(s.rows).length;
        n += Object.values(s.rows).filter((r) => r.all || Object.keys(r.cols).length).length;
        if (s.all && !ti.added && !ti.removed && !ti.modified) n = 1; // chỉ đổi cấu trúc
        if (n > 0) { rows += n; tbls++; }
      }
      return { rows, tables: tbls };
    },
    clear() { for (const k of Object.keys(sel)) delete sel[k]; notify(); },
    selectAll() { for (const t of tables) sel[t.name] = { all: true, except: new Set(), rows: {} }; notify(); },
    watch(el, fn) { watchers.set(el, fn); },
    // giao diện thu gọn cho một bảng (dùng trong lưới & drawer)
    forTable(t) {
      return {
        enabled: P.canRows(t),
        rowState: (id) => P.rowState(t, id),
        setRow: (id, on) => P.setRow(t, id, on),
        colState: (id, col, row) => P.colState(t, id, col, row),
        setCol: (id, col, on, row) => P.setCol(t, id, col, on, row),
        pathState: (id, col, path, row) => P.pathState(t, id, col, path, row),
        setPath: (id, col, path, on, row) => P.setPath(t, id, col, path, on, row),
        watch: P.watch,
      };
    },
  };
  return P;
}

routes.compare = async (params) => {
  const v = $('#view');
  v.innerHTML = `<div class="content cmp-page"><h2>So sánh &amp; Merge</h2>
    <div class="sub">Chọn <b>A</b> là file sẽ được cập nhật, <b>B</b> là file có thay đổi muốn lấy. Tick những thay đổi muốn đưa từ B sang A (cả bảng, từng dòng, từng cột hoặc từng trường JSON), xem trước rồi áp dụng.</div>
    <div class="slots"><div><div class="slot-lbl">A — file đích (sẽ được cập nhật)</div><div id="cA"></div></div>
      <button id="c-swap" title="Đổi chỗ A và B">⇄</button>
      <div><div class="slot-lbl">B — file nguồn (lấy thay đổi từ đây)</div><div id="cB"></div></div></div>
    <div class="toolbar"><button class="primary" id="c-go">So sánh</button><button id="c-sql" disabled>⇩ SQL patch (A → B)</button></div>
    <div id="c-out"></div></div>
    <div class="pickbar" id="pickbar" hidden><span id="pk-count"></span><span class="grow"></span>
      <button id="pk-clear">Bỏ chọn</button><button id="pk-preview">👁 Xem trước</button>
      <button class="ok" id="pk-apply">✓ Áp dụng vào A</button><button id="pk-save">💾 Lưu thành file mới…</button></div>`;
  const a = fileSlot($('#cA'), 'Chưa chọn file A', () => {}), b = fileSlot($('#cB'), 'Chưa chọn file B', () => {});
  if (params.a) a.set(params.a);
  if (params.b) b.set(params.b);
  $('#c-swap').onclick = () => { const x = a.get(), y = b.get(); if (y) a.set(y); if (x) b.set(x); };

  const run = async () => guard(async () => {
    const pa = a.get(), pb = b.get();
    if (!pa || !pb) return toast('Chọn đủ 2 file', 'err');
    const out = $('#c-out');
    $('#pickbar').hidden = true;
    out.innerHTML = '<div class="loading"><span class="spin"></span> Đang đọc 2 file…</div>';
    const d = await api.get('/api/compare', { a: pa, b: pb });
    $('#c-sql').disabled = false;
    $('#c-sql').onclick = () => { location.href = `/api/compare/sql?a=${encodeURIComponent(pa)}&b=${encodeURIComponent(pb)}`; };
    if (!d.tables.length) { out.innerHTML = '<div class="banner ok">✓ Hai file giống hệt nhau — không có gì để merge.</div>'; return; }

    const pick = makePick(d.tables, () => refresh());
    out.innerHTML = `<div class="stats"><div class="stat"><b class="a">+${num(d.added)}</b><span>dòng chỉ có ở B</span></div><div class="stat"><b class="m">~${num(d.modified)}</b><span>dòng khác nhau</span></div>
      <div class="stat"><b class="d">−${num(d.removed)}</b><span>dòng chỉ có ở A</span></div><div class="stat"><b>${d.tables.length}</b><span>bảng khác nhau · ${num(d.unchanged_tables)} giống nhau</span></div></div>
      <details id="c-impact-wrap"><summary class="mu">🔗 Bảng có thể bị ảnh hưởng nếu lấy toàn bộ thay đổi</summary><div id="c-impact" style="margin-top:8px"></div></details>
      <div class="cmpgrid"><div class="card tlist"><div class="toolbar" style="margin-bottom:6px"><b>Bảng khác nhau</b><span class="grow"></span><a id="pk-all">chọn tất cả</a></div>
        ${d.tables.map((t) => `<div class="titem" data-t="${esc(t.name)}"><input type="checkbox" data-tck="${esc(t.name)}">
          <span class="tname">${esc(t.name)}</span><span class="n">${t.added ? `<span class="a">+${num(t.added)}</span>` : ''}${t.modified ? `<span class="m">~${num(t.modified)}</span>` : ''}${t.removed ? `<span class="d">-${num(t.removed)}</span>` : ''}
          ${t.status !== 'modified' ? `<span class="m">${t.status === 'added' ? 'bảng mới' : 'bảng bị xoá'}</span>` : t.schema_changed ? '<span class="m">đổi cấu trúc</span>' : ''}</span></div>`).join('')}
        <div class="mu" style="margin-top:8px;font-size:12px">Tick ô bên trái để lấy cả bảng; bấm vào tên bảng để chọn từng dòng.</div></div>
        <div id="c-detail"><div class="card mu">← Bấm vào một bảng để xem chi tiết và chọn từng dòng / cột / trường JSON.</div></div></div>`;

    const refresh = () => {
      $$('input[data-tck]').forEach((cb) => { const st = pick.tableState(cb.dataset.tck); cb.checked = st === 'all'; cb.indeterminate = st === 'some'; });
      const { rows, tables } = pick.count();
      $('#pickbar').hidden = false;
      $('#pk-count').innerHTML = rows ? `Đã chọn <b>${num(rows)}</b> thay đổi trong <b>${tables}</b> bảng để đưa từ B sang A` : '<span class="mu">Chưa chọn thay đổi nào</span>';
      ['pk-preview', 'pk-apply', 'pk-save', 'pk-clear'].forEach((id) => { $('#' + id).disabled = !rows; });
    };
    $$('input[data-tck]').forEach((cb) => cb.onchange = () => pick.setTable(cb.dataset.tck, cb.checked));
    $('#pk-all').onclick = () => pick.selectAll();
    $$('.titem').forEach((el) => el.onclick = (e) => {
      if (e.target.matches('input')) return;
      $$('.titem').forEach((x) => x.classList.toggle('on', x === el));
      const t = d.tables.find((x) => x.name === el.dataset.t);
      const det = $('#c-detail'); det.innerHTML = '';
      const note = pick.canRows(t.name) ? '' : `<div class="banner warn">Bảng này ${t.status === 'added' ? 'chỉ có ở B' : t.status === 'removed' ? 'chỉ có ở A' : 'bị đổi cấu trúc'} — chỉ có thể lấy <b>cả bảng</b> (tick ô bên trái).</div>`;
      det.innerHTML = note;
      diffTablePane(det, t, { title: 'A → B (dòng “+” chỉ có ở B, “−” chỉ có ở A)', pick: pick.forTable(t.name),
        load: (q) => api.get('/api/compare/rows', { a: pa, b: pb, ...q, limit: 100, impact: 1 }) });
    });
    $('#pk-clear').onclick = () => pick.clear();
    $('#pk-preview').onclick = () => previewPick(pa, pb, pick, run);
    $('#pk-apply').onclick = () => applyPick(pa, pb, pick, '', run);
    $('#pk-save').onclick = async () => {
      const outPath = await promptBox('Lưu kết quả thành file mới', 'A không bị thay đổi; kết quả (A + thay đổi đã chọn) được ghi ra file này:', pa.replace(/(\.[^.\\/]+)?$/, '-merged$1'));
      if (outPath) applyPick(pa, pb, pick, outPath, run);
    };
    refresh();
    $('#c-impact-wrap').ontoggle = () => {
      if ($('#c-impact-wrap').open && !$('#c-impact').innerHTML) impactBox($('#c-impact'), () => api.get('/api/compare', { a: pa, b: pb, impact: 1 }).then((x) => x.impact));
    };
  });
  $('#c-go').onclick = () => run();
  if (params.a && params.b) run();
};

async function previewPick(pa, pb, pick, rerun) {
  await guard(async () => {
    const m = modal('<h3>Xem trước kết quả</h3><div class="loading"><span class="spin"></span> Đang tính…</div>');
    const r = await api.post('/api/compare/preview', { a: pa, b: pb, items: pick.items() });
    const d = r.diff;
    const warn = (d.impact || []).filter((i) => i.warnings);
    m.innerHTML = `<h3>Xem trước: A sẽ thay đổi thế nào</h3>
      <div class="stats" style="grid-template-columns:repeat(3,1fr)"><div class="stat"><b class="a">+${num(r.report.added)}</b><span>dòng thêm vào A</span></div>
        <div class="stat"><b class="m">~${num(r.report.modified)}</b><span>dòng sửa</span></div><div class="stat"><b class="d">−${num(r.report.removed)}</b><span>dòng xoá khỏi A</span></div></div>
      <table class="g"><tr><th>Bảng</th><th>+</th><th>~</th><th>−</th></tr>${d.tables.map((t) => `<tr><td>${esc(t.name)}${t.schema_changed ? ' <span class="m">(cấu trúc)</span>' : ''}</td><td class="a">${num(t.added)}</td><td class="m">${num(t.modified)}</td><td class="d">${num(t.removed)}</td></tr>`).join('')}</table>
      ${warn.length ? `<div class="banner warn" style="margin-top:12px;display:block"><b>⚠ Cần chú ý — ảnh hưởng tới bảng khác:</b>${warn.map((i) => `<div style="margin-top:4px"><b>${esc(i.table)}</b>: ${(i.messages || []).map(esc).join('<br>')}</div>`).join('')}
        <div class="mu" style="margin-top:6px">Ví dụ: thêm dòng Turn nhưng không thêm Bill mà nó trỏ tới. Có thể quay lại tick thêm các dòng liên quan.</div></div>` : '<div class="banner ok" style="margin-top:12px">✓ Không phát hiện vấn đề liên kết giữa các bảng.</div>'}
      <div class="actions"><button onclick="closeModal()">Đóng</button><button id="pv-save">💾 Lưu thành file mới…</button><button class="ok" id="pv-apply">✓ Áp dụng vào A</button></div>`;
    $('#pv-apply', m).onclick = () => { closeModal(); applyPick(pa, pb, pick, '', rerun); };
    $('#pv-save', m).onclick = () => { closeModal(); $('#pk-save').click(); };
  });
}

async function applyPick(pa, pb, pick, output, rerun) {
  if (!output && !await confirmBox('Áp dụng vào A?', `File <code>${esc(pa)}</code> sẽ được ghi lại với các thay đổi đã chọn. Bản sao lưu được tạo tự động trước khi ghi.<br><b>Hãy đóng phần mềm POS đang dùng file này.</b>`, 'Áp dụng')) return;
  await guard(async () => {
    const r = await api.post('/api/compare/apply', { a: pa, b: pb, items: pick.items(), output });
    const rp = r.report;
    toast(`Đã ghi ${r.output}\n+${rp.added} ~${rp.modified} −${rp.removed} dòng trong ${rp.tables} bảng` + (r.backup ? `\nSao lưu A: ${r.backup}` : ''), 'ok');
    if (!output) rerun(); // A đã đổi → so sánh lại để thấy phần còn khác
  });
}

// ============ màn hình: Duyệt dữ liệu ============
routes.browse = async (params) => {
  const rev = params.rev || 'HEAD';
  const [tables, branches, tags] = await Promise.all([api.get('/api/tables', { rev }), api.get('/api/branches'), api.get('/api/tags')]);
  const sel = params.table || (tables[0] && tables[0].name) || '';
  const v = $('#view');
  const opts = [['WORKING', 'File hiện tại (chưa commit)'], ['HEAD', 'HEAD (commit mới nhất)'], ...branches.filter((b) => b.commit).map((b) => [b.name, 'branch ' + b.name]), ...tags.map((t) => [t.name, 'tag ' + t.name])];
  if (!opts.some(([k]) => k === rev)) opts.push([rev, 'commit ' + shortId(rev)]);
  v.innerHTML = `<div class="list col"><div class="hd">Bảng tại <code>${esc(rev === 'WORKING' ? 'file hiện tại' : rev)}</code></div><div style="flex:1;overflow:auto">
    ${tables.map((t) => `<div class="item ${t.name === sel ? 'on' : ''}" data-t="${esc(t.name)}">${esc(t.name)}<span class="n mu">${num(t.rows)}</span></div>`).join('')}</div></div>
    <div class="content"><div class="toolbar"><select id="br-rev">${opts.map(([k, l]) => `<option value="${esc(k)}" ${k === rev ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>
      <input id="br-flt" placeholder="🔍 Lọc theo giá trị" style="flex:1"><label class="mu"><input type="checkbox" id="br-blame" ${rev === 'WORKING' ? 'disabled' : ''}> Hiện commit sửa lần cuối</label></div>
      <div id="br-info" class="sub"></div><div id="br-grid"></div></div>`;
  $$('.list .item[data-t]', v).forEach((el) => el.onclick = () => go('browse', { rev, table: el.dataset.t }));
  $('#br-rev').onchange = (e) => go('browse', { rev: e.target.value, table: sel });
  const t = tables.find((x) => x.name === sel);
  if (!t) return;
  $('#br-info').innerHTML = `<b>${esc(t.name)}</b> · ${num(t.rows)} dòng · khoá <code>${esc((t.key || []).join(', ') || 'theo nội dung')}</code> (${esc(t.key_source)}) <a id="br-sql">xem CREATE</a>`;
  $('#br-sql').onclick = () => modal(`<h3>${esc(t.name)}</h3><pre class="sql">${esc(t.sql)}</pre><div class="actions"><button onclick="closeModal()">Đóng</button></div>`);
  const st = { offset: 0, filter: '' };
  const load = async () => {
    const g = $('#br-grid'); g.innerHTML = '<div class="loading"><span class="spin"></span></div>';
    const page = await api.get('/api/browse', { rev, table: sel, offset: st.offset, limit: 100, filter: st.filter, blame: $('#br-blame').checked ? 1 : '' });
    g.innerHTML = gridHTML(page, { mode: 'data' }) + pagerHTML(page);
    bindGrid(g, page, (off) => { st.offset = off; load(); }, (id) => api.get('/api/browse', { rev, table: sel, key: id, fields: 1 }));
  };
  let tm; $('#br-flt').oninput = (e) => { clearTimeout(tm); tm = setTimeout(() => { st.filter = e.target.value.trim(); st.offset = 0; load(); }, 300); };
  $('#br-blame').onchange = load;
  await load();
};

// ============ màn hình: Quan hệ bảng ============
routes.relations = async () => {
  const [rels, tables] = await Promise.all([api.get('/api/relations'), api.get('/api/tables', { rev: 'HEAD' })]);
  const v = $('#view');
  const srcLabel = { fk: 'FOREIGN KEY', auto: 'tên cột + dữ liệu', trigger: 'trigger', config: 'thủ công' };
  v.innerHTML = `<div class="content"><h2>Quan hệ giữa các bảng</h2>
    <div class="sub">DB này không khai báo FOREIGN KEY nên dbgit tự dò quan hệ từ tên cột (<code>bill_id</code> → <code>Bill</code>), đối chiếu dữ liệu thật (kể cả khoá ghép với cột ngày khi số bill đánh lại mỗi ngày) và đọc trigger. Quan hệ được dùng để báo <b>thay đổi ảnh hưởng tới bảng nào</b>.</div>
    <table class="g"><tr><th>Bảng con (cột)</th><th></th><th>Bảng cha (cột)</th><th>Nguồn</th><th>Độ khớp</th><th>Trigger</th><th></th></tr>
    ${(rels || []).map((r) => `<tr style="${r.disabled ? 'opacity:.45' : ''}"><td><b>${esc(r.from)}</b> (${esc(r.from_cols.join(', '))})</td><td>→</td><td><b>${esc(r.to)}</b> (${esc(r.to_cols.join(', '))})</td>
      <td>${r.sources.map((s) => `<span class="tag-src">${esc(srcLabel[s] || s)}</span>`).join('')}</td><td>${Math.round(r.confidence * 100)}%</td>
      <td>${r.trigger ? `<span class="m">${esc(r.trigger)}</span> <span class="mu">(${r.cascade === 'delete' ? 'xoá dây chuyền' : esc(r.cascade)})</span>` : ''}</td>
      <td>${r.disabled ? `<button class="sm" data-on='${esc(JSON.stringify(r))}'>Bật lại</button>` : `<button class="sm" data-off='${esc(JSON.stringify(r))}'>Tắt</button>`}</td></tr>`).join('') || '<tr><td colspan="7" class="mu">Không phát hiện quan hệ nào.</td></tr>'}
    </table>
    <div class="card" style="margin-top:14px"><h4>+ Thêm quan hệ thủ công</h4><div class="toolbar">
      <select id="r-from">${tables.map((t) => `<option>${esc(t.name)}</option>`).join('')}</select><input id="r-fcols" placeholder="cột con, vd. bill_id, date" style="width:200px">
      <span>→</span><select id="r-to">${tables.map((t) => `<option>${esc(t.name)}</option>`).join('')}</select><input id="r-tcols" placeholder="cột cha, vd. Id, realday" style="width:200px">
      <button class="primary" id="r-add">Thêm</button></div></div></div>`;
  const ruleOf = (r) => ({ from: r.from, from_cols: r.from_cols, to: r.to, to_cols: r.to_cols });
  $$('[data-off]').forEach((b) => b.onclick = () => guard(async () => { await api.post('/api/relations', { ...ruleOf(JSON.parse(b.dataset.off)), disabled: true }); render(); }));
  $$('[data-on]').forEach((b) => b.onclick = () => guard(async () => {
    const r = JSON.parse(b.dataset.on);
    const id = `${r.from}(${r.from_cols.join(',')})->${r.to}(${r.to_cols.join(',')})`.toLowerCase();
    await api.del('/api/relations', { id }); render();
  }));
  $('#r-add').onclick = () => guard(async () => {
    const split = (s) => s.split(',').map((x) => x.trim()).filter(Boolean);
    await api.post('/api/relations', { from: $('#r-from').value, from_cols: split($('#r-fcols').value), to: $('#r-to').value, to_cols: split($('#r-tcols').value) });
    toast('Đã thêm quan hệ', 'ok'); render();
  });
};

// ============ màn hình: Cài đặt ============
routes.settings = async () => {
  const [s, tables] = await Promise.all([api.get('/api/settings'), api.get('/api/tables', { rev: 'HEAD' })]);
  const v = $('#view');
  const ko = s.key_overrides || {}, ic = s.ignore_columns || {}, it = new Set((s.ignore_tables || []).map((x) => x.toLowerCase()));
  const srcLabel = { pk: 'PRIMARY KEY', unique: 'UNIQUE NOT NULL', rowid: 'Không khai báo khoá → dùng rowid', content: 'Không có khoá → so theo nội dung', config: 'Tự chỉnh' };
  v.innerHTML = `<div class="content"><h2>Cài đặt</h2><div class="sub">Repo: <code>${esc(state.repo.dir)}</code> · DB: <code>${esc(s.database)}</code></div>
    <div class="card"><h4>Chung</h4><div class="kv"><label>Tên người dùng</label><input id="s-author" value="${esc(s.author)}">
      <label>Số bản sao lưu giữ lại</label><input id="s-keep" type="number" min="1" value="${s.backup_keep || 20}" style="width:100px"></div></div>
    <div class="card"><h4>Khoá nhận diện dòng &amp; bỏ qua</h4><div class="mu" style="margin-bottom:8px">dbgit tự chọn khoá (PRIMARY KEY → UNIQUE NOT NULL → theo nội dung). Nhập tên cột (cách nhau dấu phẩy) để chỉnh; để trống = tự động; <code>rowid</code> = theo rowid; <code>-</code> = so theo nội dung.</div>
    <table class="g"><tr><th>Bảng</th><th>Khoá đang dùng</th><th>Nguồn</th><th>Chỉnh khoá</th><th>Theo dõi</th><th>Cột bỏ qua khi so sánh</th></tr>
    ${tables.map((t) => `<tr data-t="${esc(t.name)}"><td><b>${esc(t.name)}</b></td><td><code>${esc((t.key || []).join(', ') || '(toàn bộ dòng)')}</code></td>
      <td class="${t.key_source === 'content' ? 'm' : 'mu'}">${esc(srcLabel[t.key_source] || t.key_source)}</td>
      <td><input class="s-key" value="${esc(ko[t.name] ? (ko[t.name].length ? ko[t.name].join(', ') : '-') : '')}" placeholder="tự động" style="width:150px"></td>
      <td><input type="checkbox" class="s-track" ${it.has(t.name.toLowerCase()) ? '' : 'checked'}></td>
      <td><input class="s-ign" value="${esc((ic[t.name] || []).join(', '))}" placeholder="vd. Working_Day" style="width:200px"></td></tr>`).join('')}</table></div>
    <div class="card"><h4>An toàn khi ghi vào DB (checkout / merge / khôi phục)</h4><div class="mu">✓ Luôn sao lưu file DB vào <code>.dbgit/backup</code> trước khi ghi (dùng VACUUM INTO — an toàn cả khi DB ở chế độ WAL).<br>
      ✓ Dựng DB mới trong file tạm rồi thay thế nguyên tử; trigger được tạo SAU khi chèn dữ liệu nên không xoá dây chuyền ngoài ý muốn.<br>✓ Giữ nguyên rowid, <code>sqlite_sequence</code>, <code>user_version</code>; chạy <code>PRAGMA quick_check</code> sau khi ghi.<br>✓ Từ chối ghi nếu file đang bị chương trình khác giữ (WAL chưa gộp được).</div></div>
    <button class="primary" id="s-save">Lưu cài đặt</button></div>`;
  $('#s-save').onclick = () => guard(async () => {
    const split = (x) => x.split(',').map((y) => y.trim()).filter(Boolean);
    const n = { ...s, author: $('#s-author').value.trim(), backup_keep: +$('#s-keep').value || 20, key_overrides: {}, ignore_columns: {}, ignore_tables: [] };
    $$('tr[data-t]').forEach((tr) => {
      const t = tr.dataset.t; const k = $('.s-key', tr).value.trim();
      if (k === '-') n.key_overrides[t] = []; else if (k) n.key_overrides[t] = split(k);
      if (!$('.s-track', tr).checked) n.ignore_tables.push(t);
      const ig = split($('.s-ign', tr).value); if (ig.length) n.ignore_columns[t] = ig;
    });
    await api.put('/api/settings', n); toast('Đã lưu cài đặt', 'ok'); render();
  });
};

// ============ khởi động ============
$$('#nav a').forEach((a) => a.onclick = () => go(a.dataset.route));
if ($('#btn-rescan')) $('#btn-rescan').onclick = () => { state.repo = null; render(); };
if ($('#btn-switch')) $('#btn-switch').onclick = async () => {
  const p = await pickFile('Mở repo / file .db khác'); if (!p) return;
  await guard(async () => {
    try { await api.post('/api/repo/open', { path: p }); }
    catch (e) { if (e.status === 428 && await confirmBox('Chưa có repo', `File <code>${esc(p)}</code> chưa được theo dõi. Tạo repo mới cho file này?`, 'Tạo repo')) await api.post('/api/repo/init', { path: p }); else throw e; }
    await refreshRepo(); go('changes');
  });
};
window.addEventListener('hashchange', render);
render();
