/*
 * CodeLedger GUI
 * SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
 * Required Notice: Copyright Techinshit (https://github.com/Techinshit)
 */
'use strict';

(function () {
  const $ = (id) => document.getElementById(id);

  const state = {
    data: null,
    history: { stats: {}, rows: [] },
    jobId: null,
    polling: false,
    jobTimer: null,
    activeTab: 'records',
    expandedSanctions: new Set(),
  };

  // ---------------------------------------------------------------------
  // Helpers
  // ---------------------------------------------------------------------

  const ESC_MAP = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
  function esc(v) {
    return String(v === null || v === undefined ? '' : v).replace(/[&<>"']/g, (ch) => ESC_MAP[ch]);
  }

  function safeUrl(u) {
    if (!u) return '#';
    try {
      const parsed = new URL(String(u), location.origin);
      if (parsed.protocol === 'http:' || parsed.protocol === 'https:') return parsed.href;
    } catch (e) { /* ignore */ }
    return '#';
  }

  function pad2(n) { return String(n).padStart(2, '0'); }

  function fmtDT(v) {
    if (!v) return '—';
    const s = String(v);
    if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(s)) return s.slice(0, 19);
    const d = new Date(s);
    if (isNaN(d.getTime())) return s;
    return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
  }

  function fmtShort(v) {
    if (!v) return '—';
    const s = String(v);
    if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(s)) return s.slice(0, 16);
    const d = new Date(s);
    if (isNaN(d.getTime())) return s;
    return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  }

  function shortDate(v) {
    if (!v) return '—';
    const s = String(v);
    if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(s)) return s.slice(5, 16);
    return fmtShort(s);
  }

  function fmtBytes(n) {
    const v = Number(n) || 0;
    if (v < 1024) return `${v} B`;
    if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
    return `${(v / 1024 / 1024).toFixed(1)} MB`;
  }

  function shortPath(p) {
    const parts = String(p || '').split(/[\\/]+/).filter(Boolean);
    if (parts.length <= 2) return p || '';
    return `…/${parts.slice(-2).join('/')}`;
  }

  async function api(path, opts = {}) {
    const init = { method: opts.method || 'GET', headers: {} };
    if (init.method !== 'GET') init.headers['X-CodeLedger'] = '1';
    if (opts.json !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.json);
    }
    if (opts.form) init.body = opts.form;
    let resp;
    try {
      resp = await fetch(path, init);
    } catch (e) {
      throw new Error('GUI 서버와 통신하지 못했습니다. 프로그램이 아직 실행 중인지 확인하세요.');
    }
    let data = null;
    try { data = await resp.json(); } catch (e) { data = null; }
    if (!resp.ok) {
      throw new Error((data && data.error) || `요청에 실패했습니다 (HTTP ${resp.status})`);
    }
    return data;
  }

  let toastTimer = null;
  function showToast(msg, type = 'ok') {
    const t = $('toast');
    t.textContent = msg;
    t.className = 'toast ' + (type === 'error' ? 'toast-error' : 'toast-ok');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.add('hidden'), 4200);
  }

  function showCollectError(msg) {
    const box = $('collectError');
    box.textContent = msg;
    box.classList.remove('hidden');
  }

  // ---------------------------------------------------------------------
  // Small view helpers
  // ---------------------------------------------------------------------

  const JUDGE_CLASS = {
    '정상': 'badge-ok',
    '현재 중복': 'badge-danger',
    '과거 이력 중복': 'badge-warn',
    '현재+과거 중복': 'badge-danger',
    '복수 코드': 'badge-warn',
    '삭제됨': 'badge-muted',
    '코드없음': 'badge-muted',
  };

  function judgeBadge(j) {
    return `<span class="badge ${JUDGE_CLASS[j] || 'badge-neutral'}">${esc(j || '-')}</span>`;
  }

  function kindBadge(kind) {
    if (kind === '식별코드') return '<span class="badge badge-info">식별코드</span>';
    if (kind === 'IP') return '<span class="badge badge-neutral">IP</span>';
    return '<span class="badge badge-muted">-</span>';
  }

  function authorText(o) {
    const nick = o.nickname || '-';
    if (o.author_kind === 'IP') return `${nick}(IP ${o.author_display || o.identifier || '-'})`;
    if (o.author_kind === '식별코드') return `${nick}(${o.author_display || o.identifier || '-'})`;
    return nick;
  }

  function commentCell(it) {
    const kind = it.kind === '대댓글'
      ? `<span class="tag tag-reply">대댓글</span> 부모 #${esc(it.parent_no || '-')}`
      : '<span class="tag">댓글</span>';
    return `<div class="cell-main mono strong">#${esc(it.no)}</div><div class="cell-sub">${kind}</div>`;
  }

  function authorCell(it) {
    const shown = it.author_display || it.identifier || '-';
    return `<div class="cell-main strong">${esc(it.nickname || '-')}</div><div class="cell-sub">${kindBadge(it.author_kind)} <span class="mono">${esc(shown)}</span></div>`;
  }

  function historyLine(m) {
    const where = `${esc(m.gallery_id || '-')}/${esc(m.post_no || '-')} 댓글 #${esc(m.comment_no || '-')}`;
    const runs = Number(m.seen_runs) || 1;
    return `<div class="hist-line"><span class="hist-arrow">↩</span><span>${where} · ${esc(authorText(m))} · 작성 ${esc(shortDate(m.date))} · 최초 수집 ${esc(fmtShort(m.first_seen_at))} · ${runs}회 관측</span></div>`;
  }

  function entryItem(e) {
    const href = safeUrl(e.post_url);
    const label = `${esc(e.gallery_id || '-')}/${esc(e.post_no || '-')}`;
    const post = href !== '#'
      ? `<a href="${esc(href)}" target="_blank" rel="noopener noreferrer">${label}</a>`
      : label;
    const kind = e.is_reply ? '대댓글' : '댓글';
    const runs = Number(e.seen_runs) || 1;
    const title = e.post_title ? ` · <span class="muted">${esc(e.post_title)}</span>` : '';
    return `<li class="entry-item">${post} ${kind} <span class="mono">#${esc(e.comment_no || '-')}</span> · ${esc(authorText(e))} · 작성 ${esc(fmtDT(e.date))} · 최초 수집 ${esc(fmtShort(e.first_seen_at))} · ${runs}회 관측${title}</li>`;
  }

  function codeChips(codes, dupCodes) {
    if (!codes || !codes.length) return '<span class="muted">—</span>';
    const dupSet = new Set((dupCodes || []).map((c) => String(c).toUpperCase()));
    return codes.map((c) => {
      const isDup = dupSet.has(String(c).toUpperCase());
      return `<span class="code-chip${isDup ? ' dup' : ''}">${esc(c)}</span>`;
    }).join('');
  }

  function numBadge(n, cls) {
    if (n > 0) return `<span class="badge badge-${cls}">${n}</span>`;
    return '<span class="muted">0</span>';
  }

  function sanctionKindLabel(kind) {
    if (kind === 'code') return '코드';
    if (kind === 'identifier') return '식별자';
    return kind || '-';
  }

  function sanctionKindBadge(kind) {
    if (kind === 'code') return '<span class="badge badge-danger-soft">코드</span>';
    if (kind === 'identifier') return '<span class="badge badge-info">식별자</span>';
    return '<span class="badge badge-neutral">-</span>';
  }

  function sanctionHitLine(h) {
    const recent = h.last_at ? ` · 최근 ${esc(String(h.last_at).slice(0, 10))}` : '';
    return `<div class="sanc-hit"><span class="mini-label sanc">제재 ${esc(sanctionKindLabel(h.target_kind))}</span><span class="mono sanc-target">${esc(h.target || h.target_key || '-')}</span><span class="sanc-meta">${Number(h.count) || 1}회${recent}</span></div>`;
  }

  function sanctionHitsInline(hits) {
    if (!hits || !hits.length) return '';
    return `<div class="sanc-inline">${hits.map(sanctionHitLine).join('')}</div>`;
  }

  // ---------------------------------------------------------------------
  // Rendering
  // ---------------------------------------------------------------------

  function renderAll() {
    const d = state.data;
    if (!d) return;

    const warn = $('warningBar');
    if (d.warning) {
      warn.textContent = d.warning;
      warn.classList.remove('hidden');
    } else {
      warn.classList.add('hidden');
    }
    $('baseDirChip').textContent = shortPath(d.base_dir);
    $('baseDirChip').title = d.base_dir;
    $('footerVersion').textContent = 'CodeLedger v' + d.version;

    const urlInput = $('urlInput');
    if (!urlInput.value.trim()) urlInput.value = d.last_url || d.default_url || '';

    const a = d.analysis;
    if (!a) {
      $('resultArea').classList.add('hidden');
      $('emptyState').classList.remove('hidden');
      renderEmpty();
      $('cntHistory').textContent = String((state.history.stats && state.history.stats.unique_codes) || 0);
      setBusy(state.polling);
      return;
    }

    $('emptyState').classList.add('hidden');
    $('resultArea').classList.remove('hidden');

    renderPost(a);
    renderStats(a);
    renderBanner(a);
    renderSanctionBanner();
    renderTabs(a);
    renderRecords();
    renderGroups();
    renderDups();
    renderHistory();
    renderSanctions();
    renderExports();
    switchTab(state.activeTab, false);
    setBusy(state.polling);
  }

  function renderEmpty() {
    const ledger = state.data.ledger || {};
    const records = Number(ledger.records) || 0;
    $('emptyState').innerHTML = `
      <div class="empty-art" aria-hidden="true">
        <svg viewBox="0 0 48 48" width="38" height="38" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round">
          <rect x="9" y="7" width="30" height="34" rx="6"/>
          <path d="M16 17h16M16 24h16M16 31h9"/>
        </svg>
      </div>
      <h2>아직 수집한 게시글이 없습니다</h2>
      <p>위에 게시글 주소를 붙여넣고 <b>수집 및 분석</b>을 누르면 댓글·대댓글에서 코드를 추출하고, 현재 중복과 과거 수집 이력을 비교해 표로 보여 줍니다.</p>
      <ul class="empty-points">
        <li>댓글·대댓글 전체 수집 (광고 제외)</li>
        <li>현재 중복 + 과거 이력 비교</li>
        <li>전체기록·중복이력 엑셀 저장</li>
      </ul>
      ${records > 0 ? `<div class="empty-note">누적 장부에 기록 ${records.toLocaleString()}건이 있습니다. 게시글을 수집하면 이 이력과 비교합니다.</div>` : ''}
    `;
  }

  function renderPost(a) {
    const p = a.post;
    const s = a.summary;
    $('postGallery').textContent = p.gallery_label || p.gallery_id || '';
    $('postTitle').textContent = p.title || '(제목 없음)';
    const meta = [
      `댓글 ${s.total_comments}건 (일반 ${s.top_level} · 대댓글 ${s.replies} · 삭제 ${s.deleted})`,
      `광고 ${s.ads}건 제외`,
      `API 집계 ${p.total_cnt}건`,
      `수집 ${fmtDT(p.collected_at)}`,
    ];
    $('postMeta').innerHTML = meta.map((m) => `<span>${esc(m)}</span>`).join('<span class="dot">·</span>');
    const link = $('postLink');
    link.href = safeUrl(p.url);
    link.classList.toggle('hidden', link.href === '#');
  }

  function renderStats(a) {
    const s = a.summary;
    const curDup = (s.dup_current || 0) + (s.dup_both || 0);
    const histDup = (s.dup_history || 0) + (s.dup_both || 0);
    const cards = [
      {
        label: '수집 댓글',
        value: s.total_comments,
        sub: `일반 ${s.top_level} · 대댓글 ${s.replies} · 삭제 ${s.deleted}`,
        cls: '',
      },
      {
        label: '고유 코드',
        value: s.unique_codes,
        sub: `추출 ${s.code_occurrences}개 · 코드 댓글 ${s.code_comments}건`,
        cls: '',
      },
      {
        label: '현재 중복',
        value: curDup,
        sub: curDup > 0 ? `현재 글 안에서 겹친 댓글 ${curDup}건` : '현재 글 안 중복 없음',
        cls: curDup > 0 ? 'alert-danger' : 'alert-ok',
      },
      {
        label: '과거 이력 중복',
        value: histDup,
        sub: histDup > 0 ? `이전 수집 이력과 겹친 댓글 ${histDup}건` : '과거 이력과 겹침 없음',
        cls: histDup > 0 ? 'alert-warn' : 'alert-ok',
      },
      {
        label: '복수 코드',
        value: s.multi_code,
        sub: s.multi_code > 0 ? '한 댓글에 서로 다른 코드 2개 이상' : '복수 코드 댓글 없음',
        cls: s.multi_code > 0 ? 'alert-warn' : '',
      },
      {
        label: '식별자',
        value: s.identifiers,
        sub: `1인 1코드 위반 의심 ${s.multi_submit_identifiers}개`,
        cls: s.multi_submit_identifiers > 0 ? 'alert-warn' : '',
      },
      {
        label: '제재 이력 재등장',
        value: s.sanction_hit_comments,
        sub: `제재 대상 ${s.sanction_targets || 0}개 (코드 ${s.sanction_code_targets || 0} · 식별자 ${s.sanction_identifier_targets || 0})`,
        cls: s.sanction_hit_comments > 0 ? 'alert-danger' : (s.sanction_targets > 0 ? 'alert-warn' : ''),
      },
    ];
    $('statGrid').innerHTML = cards.map((c) => `
      <div class="stat ${c.cls}">
        <div class="stat-label">${esc(c.label)}</div>
        <div class="stat-value">${Number(c.value) || 0}</div>
        <div class="stat-sub">${esc(c.sub)}</div>
      </div>`).join('');
  }

  function renderBanner(a) {
    const dups = a.duplicates || [];
    const box = $('dupBanner');
    if (!dups.length) {
      box.innerHTML = `
        <div class="banner ok">
          <span class="banner-ic" aria-hidden="true">✓</span>
          <div>
            <div class="banner-title">현재 스냅샷 기준 중복 코드가 없습니다</div>
            <div class="banner-desc">현재 글 안의 중복도, 과거 수집 이력과 겹치는 코드도 발견되지 않았습니다.</div>
          </div>
        </div>`;
      return;
    }
    const chips = dups.map((d) => {
      const parts = [];
      if (d.current_nos && d.current_nos.length) parts.push(`현재 댓글 ${d.current_nos.map((n) => '#' + n).join(', ')}`);
      if (d.past_count > 0) parts.push(`과거 이력 ${d.past_count}건`);
      return `<span class="banner-chip">${esc(d.code)}<small>${esc(parts.join(' / '))}</small></span>`;
    }).join('');
    box.innerHTML = `
      <div class="banner alert">
        <span class="banner-ic" aria-hidden="true">!</span>
        <div>
          <div class="banner-title">중복 코드 ${dups.length}개가 발견되었습니다</div>
          <div class="banner-desc">같은 코드가 현재 글의 다른 댓글에 있거나, 과거 수집 이력에서 발견되었습니다. 자세한 내용은 [중복이력] 탭에서 확인하세요.</div>
          <div class="banner-chips">${chips}</div>
        </div>
      </div>`;
  }

  function renderSanctionBanner() {
    const box = $('sanctionBanner');
    if (!box) return;
    const targets = ((state.data && state.data.sanctions && state.data.sanctions.targets) || []).filter((t) => t.reappeared);
    if (!targets.length) {
      box.innerHTML = '';
      return;
    }
    const chips = targets.slice(0, 14).map((t) => {
      const refs = (t.current_refs || []).join(', ');
      return `<span class="banner-chip sanc"><span class="sanc-kind">${esc(sanctionKindLabel(t.target_kind))}</span>${esc(t.target || t.target_key)}<small>제재 ${Number(t.count) || 1}회${refs ? ' · 현재 ' + esc(refs) : ''}</small></span>`;
    }).join('');
    const more = targets.length > 14 ? `<span class="banner-more">외 ${targets.length - 14}개 — [제재이력] 탭 참고</span>` : '';
    box.innerHTML = `
      <div class="banner sanction">
        <span class="banner-ic" aria-hidden="true">!</span>
        <div>
          <div class="banner-title">제재 이력이 있는 대상 ${targets.length}개가 다시 나타났습니다</div>
          <div class="banner-desc">이전에 제재(댓글 전체 삭제 등)한 코드 또는 식별자가 현재 게시글에서 발견되었습니다. [전체기록] 탭의 ‘제재 이력’ 열과 [제재이력] 탭에서 자세히 확인하세요.</div>
          <div class="banner-chips">${chips}${more}</div>
        </div>
      </div>`;
  }

  function renderTabs(a) {
    const s = a.summary;
    $('cntRecords').textContent = String(s.total_comments || 0);
    $('cntGroups').textContent = String(s.identifiers || 0);
    $('cntDups').textContent = String(s.dup_rows || 0);
    const hs = state.history.stats || {};
    $('cntHistory').textContent = String(hs.unique_codes || 0);
    const sancTargets = (state.data && state.data.sanctions && state.data.sanctions.targets) || [];
    $('cntSanctions').textContent = String(sancTargets.length);
  }

  // ---- 전체기록 ---------------------------------------------------------

  function recMatchesFilter(it, f) {
    switch (f) {
      case 'dup': return it.dup_current || it.dup_history;
      case 'current': return it.dup_current;
      case 'history': return it.dup_history;
      case 'multi': return it.multi_code;
      case 'sanction': return (it.sanction_hits || []).length > 0;
      case 'normal': return it.judge === '정상';
      case 'nocode': return it.deleted || it.judge === '코드없음';
      default: return true;
    }
  }

  function recHaystack(it) {
    return [
      it.no, it.parent_no, it.kind, it.nickname, it.identifier, it.author_display, it.ip,
      it.date, it.date_raw, it.text, it.judge, (it.codes || []).join(' '),
      (it.current_match_nos || []).join(' '),
      (it.history_matches || []).map((m) => `${m.gallery_id}/${m.post_no} ${m.comment_no} ${m.nickname} ${m.author_display}`).join(' '),
      (it.sanction_hits || []).map((h) => `${h.target_kind} ${h.target} ${h.target_key} ${h.last_note}`).join(' '),
    ].join(' ').toLowerCase();
  }

  function quickRecordTargets(it) {
    const targets = [];
    (it.codes || []).forEach((c) => targets.push({ kind: 'code', key: String(c) }));
    if ((it.author_kind === '식별코드' || it.author_kind === 'IP') && it.author_key) {
      targets.push({ kind: 'identifier', key: it.author_key });
    }
    return targets;
  }

  function quickSanctionDone(it) {
    const targets = quickRecordTargets(it);
    if (!targets.length) return false;
    const hits = it.sanction_hits || [];
    return targets.every((tg) => hits.some((h) => h.quick_recorded
      && h.target_kind === tg.kind
      && String(h.target_key || '').toUpperCase() === tg.key.toUpperCase()));
  }

  function recordSanctionCell(it) {
    const hits = it.sanction_hits || [];
    const canRecord = (it.codes && it.codes.length) || it.author_kind === '식별코드' || it.author_kind === 'IP';
    const button = !canRecord
      ? ''
      : quickSanctionDone(it)
        ? '<span class="badge badge-ok sanc-recorded" title="이 댓글의 코드와 식별자가 이미 제재 이력에 기록되어 있습니다">기록됨</span>'
        : `<button type="button" class="btn ghost small quick-sanction" data-idx="${it.index}" title="이 댓글의 코드와 식별자를 제재 이력에 기록">＋ 제재 기록</button>`;
    const list = hits.length ? hits.map(sanctionHitLine).join('') : '<div class="muted sanc-none">기록 없음</div>';
    return `${list}${button}`;
  }

  function renderRecords() {
    const a = state.data && state.data.analysis;
    if (!a) return;
    const q = $('recSearch').value.trim().toLowerCase();
    const f = $('recFilter').value;
    const items = a.items || [];
    const rows = items.filter((it) => recMatchesFilter(it, f) && (!q || recHaystack(it).includes(q)));
    $('recCount').textContent = `${rows.length}건 표시 / 전체 ${items.length}건`;
    if (!rows.length) {
      $('recBody').innerHTML = '<tr><td colspan="9" class="empty-cell">조건에 맞는 댓글이 없습니다.</td></tr>';
      return;
    }
    $('recBody').innerHTML = rows.map((it) => {
      const cur = (it.current_match_nos || []).length
        ? `<div class="mini-line"><span class="mini-label danger">현재 중복</span>${it.current_match_nos.map((n) => `<span class="mono">#${esc(n)}</span>`).join(', ')}</div>`
        : '';
      const hist = (it.history_matches || []).map(historyLine).join('');
      const dupCell = (cur || hist) ? cur + hist : '<span class="muted">—</span>';
      const hasSanc = (it.sanction_hits || []).length > 0;
      const cls = [];
      if (it.dup_current || it.dup_history) cls.push('row-dup');
      if (hasSanc) cls.push('row-sanction');
      const rowCls = cls.length ? ` class="${cls.join(' ')}"` : '';
      return `<tr${rowCls}>
        <td class="muted">${it.index}</td>
        <td>${commentCell(it)}</td>
        <td>${authorCell(it)}</td>
        <td class="nowrap mono small">${esc(fmtDT(it.date))}</td>
        <td>${codeChips(it.codes, it.dup_codes)}</td>
        <td>${judgeBadge(it.judge)}</td>
        <td class="col-sanction">${recordSanctionCell(it)}</td>
        <td class="col-text"><div class="comment-text${it.deleted ? ' deleted' : ''}">${esc(it.text)}</div></td>
        <td class="col-dup">${dupCell}</td>
      </tr>`;
    }).join('');
  }

  // ---- 식별자별정리 -----------------------------------------------------

  function renderGroups() {
    const a = state.data && state.data.analysis;
    if (!a) return;
    const q = $('grpSearch').value.trim().toLowerCase();
    const noteOnly = $('grpNoteOnly').checked;
    const groups = a.groups || [];
    const rows = groups.filter((g) => {
      if (noteOnly && !g.note) return false;
      if (!q) return true;
      const hay = [g.author_kind, g.identifier, g.display, (g.nicknames || []).join(' '), (g.codes || []).join(' '), g.note].join(' ').toLowerCase();
      return hay.includes(q);
    });
    $('grpCount').textContent = `${rows.length}명 표시 / 전체 ${groups.length}명`;
    if (!rows.length) {
      $('grpBody').innerHTML = '<tr><td colspan="11" class="empty-cell">조건에 맞는 식별자가 없습니다.</td></tr>';
      return;
    }
    $('grpBody').innerHTML = rows.map((g) => {
      const sub = g.author_kind === '식별코드'
        ? `${kindBadge(g.author_kind)} <span class="mono">${esc(g.display || '-')}</span>`
        : kindBadge(g.author_kind);
      const uniq = g.unique_codes >= 2
        ? `<span class="badge badge-warn">${g.unique_codes}</span>`
        : String(g.unique_codes || 0);
      const codes = (g.codes || []).length
        ? g.codes.map((c) => `<span class="code-chip">${esc(c)}</span>`).join('')
        : '<span class="muted">—</span>';
      const noteBase = g.note ? `<span class="note-text">${esc(g.note)}</span>` : '<span class="muted">—</span>';
      const note = noteBase + sanctionHitsInline(g.sanction_hits);
      const suspect = !!g.note || (g.sanction_hits || []).length > 0;
      return `<tr${suspect ? ' class="row-suspect"' : ''}>
        <td><div class="cell-main strong mono">${esc(g.identifier || '-')}</div><div class="cell-sub">${sub}</div></td>
        <td>${esc((g.nicknames || []).join(', ') || '-')}</td>
        <td class="num">${g.total_comments}</td>
        <td class="num">${g.code_comments}</td>
        <td class="num">${uniq}</td>
        <td class="num">${numBadge(g.dup_current, 'danger')}</td>
        <td class="num">${numBadge(g.dup_history, 'warn')}</td>
        <td class="num">${numBadge(g.multi_code_comments, 'warn')}</td>
        <td>${codes}</td>
        <td class="nowrap"><div class="mono small">${esc(fmtDT(g.first_date))}</div><div class="mono small muted">${esc(fmtDT(g.last_date))}</div></td>
        <td>${note}</td>
      </tr>`;
    }).join('');
  }

  // ---- 중복이력 ---------------------------------------------------------

  function renderDups() {
    const a = state.data && state.data.analysis;
    if (!a) return;
    const items = (a.items || []).filter((it) => it.dup_current || it.dup_history);
    const box = $('dupsContent');
    if (!items.length) {
      box.innerHTML = `
        <div class="empty-inline">
          <div class="empty-ic ok">✓</div>
          <h4>중복 이력이 없습니다</h4>
          <p>현재 스냅샷 기준으로 현재 글 안의 중복 코드도, 과거 수집 이력과 겹치는 코드도 발견되지 않았습니다.</p>
        </div>`;
      return;
    }
    const rows = items.map((it) => {
      const codes = (it.dup_codes || []).map((c) => `<span class="code-chip dup">${esc(c)}</span>`).join('');
      const cur = (it.current_match_nos || []).length
        ? it.current_match_nos.map((n) => `<span class="mono">#${esc(n)}</span>`).join(', ')
        : '<span class="muted">—</span>';
      const hist = (it.history_matches || []).length
        ? it.history_matches.map(historyLine).join('')
        : '<span class="muted">—</span>';
      return `<tr class="row-dup">
        <td>${judgeBadge(it.judge)}</td>
        <td>${codes || '<span class="muted">—</span>'}</td>
        <td>${commentCell(it)}</td>
        <td>${authorCell(it)}</td>
        <td class="nowrap mono small">${esc(fmtDT(it.date))}</td>
        <td>${cur}</td>
        <td>${hist}</td>
        <td class="col-text"><div class="comment-text">${esc(it.text)}</div></td>
      </tr>`;
    }).join('');
    box.innerHTML = `
      <div class="dups-note">중복으로 판정된 댓글 <b>${items.length}건</b>입니다. ‘과거 이력 상세’는 과거 수집 시점에 그 코드가 있었던 댓글을 가리킵니다.</div>
      <div class="table-wrap">
        <table class="data-table" id="dupTable">
          <thead><tr>
            <th>유형</th><th>코드</th><th>댓글</th><th>작성자</th><th>작성일시</th>
            <th>현재 중복 상대</th><th>과거 이력 상세</th><th class="col-text">댓글 내용</th>
          </tr></thead>
          <tbody>${rows}</tbody>
        </table>
      </div>`;
  }

  // ---- 코드별이력 -------------------------------------------------------

  function renderHistory() {
    const hist = state.history || { stats: {}, rows: [] };
    const stats = hist.stats || {};
    $('cntHistory').textContent = String(stats.unique_codes || 0);
    $('histLedgerLine').innerHTML = `누적 기록 <b>${Number(stats.records) || 0}</b>건 · 고유 코드 <b>${Number(stats.unique_codes) || 0}</b>개 · 2회 이상 등장한 코드 <b>${Number(stats.dup_codes) || 0}</b>개 · 식별자 <b>${Number(stats.identifiers) || 0}</b>개 · 게시글 <b>${Number(stats.posts) || 0}</b>개`;

    const q = $('histSearch').value.trim().toLowerCase();
    const dupOnly = $('histDupOnly').checked;
    const all = hist.rows || [];
    const rows = all.filter((r) => {
      if (dupOnly && r.count <= 1) return false;
      if (!q) return true;
      const hay = [r.code].concat((r.entries || []).map((e) => `${e.gallery_id}/${e.post_no} ${e.comment_no} ${e.nickname} ${e.author_display} ${e.date} ${e.post_title}`)).join(' ').toLowerCase();
      return hay.includes(q);
    });
    $('histCount').textContent = `${rows.length}개 표시 / 전체 ${all.length}개`;
    if (!rows.length) {
      const msg = all.length === 0
        ? '장부에 기록된 코드가 없습니다. 게시글을 수집하면 여기에 누적 이력이 쌓입니다.'
        : '조건에 맞는 코드가 없습니다.';
      $('histBody').innerHTML = `<tr><td colspan="7" class="empty-cell">${esc(msg)}</td></tr>`;
      return;
    }
    $('histBody').innerHTML = rows.map((r) => {
      const entries = (r.entries || []).map(entryItem).join('');
      const sc = Number(r.sanction_count) || 0;
      return `<tr>
        <td><span class="code-chip${r.count > 1 || sc > 0 ? ' dup' : ''}">${esc(r.code)}</span></td>
        <td class="num">${r.count > 1 ? `<span class="badge badge-danger">${r.count}</span>` : r.count}</td>
        <td class="num">${r.unique_authors}</td>
        <td class="num">${sc > 0 ? `<span class="badge badge-danger">${sc}회</span>` : '<span class="muted">—</span>'}</td>
        <td class="nowrap mono small">${esc(fmtShort(r.first_seen))}</td>
        <td class="nowrap mono small">${esc(fmtShort(r.last_seen))}</td>
        <td class="col-entries"><ul class="entry-list">${entries}</ul></td>
      </tr>`;
    }).join('');
  }

  // ---- 제재이력 ---------------------------------------------------------

  function renderSanctionRounds(rounds) {
    const box = $('sanctionRounds');
    if (!rounds.length) {
      box.innerHTML = '<div class="exports-empty">자동 감지된 댓글 전체 삭제 회차가 없습니다. 수집 시 이전 코드 댓글이 대부분/전부 사라지면 여기에 기록됩니다.</div>';
      return;
    }
    box.innerHTML = rounds.map((r) => {
      const href = safeUrl(r.post_url);
      const postLabel = `${esc(r.gallery_id || '-')}/${esc(r.post_no || '-')}`;
      const post = href !== '#'
        ? `<a href="${esc(href)}" target="_blank" rel="noopener noreferrer">${postLabel}</a>`
        : postLabel;
      const title = r.post_title ? ` · <span class="muted">${esc(r.post_title)}</span>` : '';
      return `<div class="round-card">
        <div class="round-head">
          <div class="round-title"><span class="badge badge-danger">자동 감지</span> <span class="mono">${esc(fmtDT(r.detected_at))}</span></div>
          <button type="button" class="btn ghost small danger-text round-delete" data-round-id="${esc(r.id)}">회차 삭제</button>
        </div>
        <div class="round-desc">${post}${title}</div>
        <div class="round-stats">
          <span class="round-stat">이전 코드 댓글 <b>${Number(r.prev_live_comments) || 0}건</b></span>
          <span class="round-stat">이번 코드 댓글 <b>${Number(r.new_live_comments) || 0}건</b></span>
          <span class="round-stat">사라진 댓글 <b>${Number(r.vanished_comments) || 0}건</b></span>
          <span class="round-stat">자동 기록 <b>${Number(r.entry_count) || 0}건</b> (코드 ${Number(r.vanished_codes) || 0} · 식별자 ${Number(r.vanished_identifiers) || 0})</span>
        </div>
      </div>`;
    }).join('');
  }

  function sanctionTargetKey(t) {
    return `${t.target_kind}|${t.target_key}`;
  }

  function renderSanctionEntries(t) {
    const entries = t.entries || [];
    if (!entries.length) return '<div class="muted sanc-entry-empty">기록 없음</div>';
    const rows = entries.map((e, i) => {
      const auto = e.round_id ? '<span class="badge badge-danger-soft">자동 감지</span>' : '';
      return `<div class="sanc-entry" data-id="${esc(e.id)}">
        <span class="sanc-entry-no muted mono">#${i + 1}</span>
        <span class="sanc-entry-time mono small">${esc(fmtDT(e.created_at))}</span>
        ${auto}
        <input type="text" class="input sanc-entry-input" maxlength="300" value="${esc(e.note || '')}" placeholder="메모 없음" aria-label="제재 기록 메모" autocomplete="off">
        <button type="button" class="btn ghost small sanc-note-save" data-id="${esc(e.id)}">저장</button>
        <button type="button" class="btn ghost small danger-text sanc-entry-delete" data-id="${esc(e.id)}">삭제</button>
        <span class="sanc-entry-id muted mono" title="기록 ID (CLI: codeledger sanction update --id ${esc(e.id)})">${esc(e.id)}</span>
      </div>`;
    }).join('');
    return `<div class="sanc-entries">
      <div class="sanc-entries-head"><span class="strong">개별 기록 ${entries.length}건</span><span class="muted">메모를 고친 뒤 [저장]을 누르세요. [삭제]는 이 기록 1건만 지웁니다.</span></div>
      ${rows}
    </div>`;
  }

  function renderSanctions() {
    const d = state.data;
    const san = (d && d.sanctions) || { total_entries: 0, targets: [], rounds: [] };
    const targets = san.targets || [];
    const rounds = san.rounds || [];
    $('cntSanctions').textContent = String(targets.length);

    // Drop expanded state for targets that no longer exist.
    const alive = new Set(targets.map(sanctionTargetKey));
    Array.from(state.expandedSanctions).forEach((k) => {
      if (!alive.has(k)) state.expandedSanctions.delete(k);
    });

    const q = ($('sancSearch').value || '').trim().toLowerCase();
    const reappOnly = $('sancReappearOnly').checked;
    const rows = targets.filter((t) => {
      if (reappOnly && !t.reappeared) return false;
      if (!q) return true;
      const hay = [t.target_kind, t.target, t.target_key, t.nickname, t.last_note,
        (t.entries || []).map((e) => e.note || '').join(' '),
        (t.current_refs || []).join(' ')].join(' ').toLowerCase();
      return hay.includes(q);
    });
    $('sancCount').textContent = `${rows.length}개 표시 / 전체 ${targets.length}개 · 누적 제재 기록 ${Number(san.total_entries) || 0}건`;

    const body = $('sancBody');
    if (!rows.length) {
      const msg = targets.length === 0
        ? '기록된 제재 이력이 없습니다. 위에서 직접 추가하거나, 게시글을 수집할 때 댓글 전체 삭제가 감지되면 자동으로 기록됩니다.'
        : '조건에 맞는 제재 대상이 없습니다.';
      body.innerHTML = `<tr><td colspan="9" class="empty-cell">${esc(msg)}</td></tr>`;
    } else {
      body.innerHTML = rows.map((t) => {
        const key = sanctionTargetKey(t);
        const expanded = state.expandedSanctions.has(key);
        const count = Number(t.count) || 0;
        const status = t.reappeared
          ? `<span class="badge badge-danger">재등장</span><div class="cell-sub mono">${esc((t.current_refs || []).join(', '))}</div>`
          : '<span class="muted">현재 스냅샷에 없음</span>';
        const roundsText = (t.round_ids || []).length ? `<div class="cell-sub">자동 감지 ${(t.round_ids || []).length}회</div>` : '';
        const row = `<tr${t.reappeared ? ' class="row-sanction"' : ''}>
          <td>${sanctionKindBadge(t.target_kind)}</td>
          <td><div class="cell-main strong mono sanc-target-main">${esc(t.target || t.target_key || '-')}</div>${roundsText}</td>
          <td>${esc(t.nickname || '-')}</td>
          <td class="num"><span class="badge badge-danger">${count}회</span></td>
          <td class="nowrap mono small">${esc(fmtShort(t.first_at))}</td>
          <td class="nowrap mono small">${esc(fmtShort(t.last_at))}</td>
          <td class="col-note">${t.last_note ? esc(t.last_note) : '<span class="muted">—</span>'}</td>
          <td>${status}</td>
          <td><div class="row-actions">
            <button type="button" class="btn ghost small sanc-toggle" data-key="${esc(key)}" aria-expanded="${expanded}">${expanded ? '내역 닫기' : `내역 ${count}`}</button>
            <button type="button" class="btn ghost small danger-text sanc-delete" data-kind="${esc(t.target_kind)}" data-key="${esc(t.target_key)}" data-target="${esc(t.target || t.target_key)}">전체 삭제</button>
          </div></td>
        </tr>`;
        const detail = expanded
          ? `<tr class="sanc-entries-row"><td colspan="9">${renderSanctionEntries(t)}</td></tr>`
          : '';
        return row + detail;
      }).join('');
    }
    renderSanctionRounds(rounds);
  }

  // ---- 내보낸 파일 ------------------------------------------------------

  function renderExports() {
    const files = (state.data && state.data.exports) || [];
    const box = $('exportsList');
    if (!files.length) {
      box.innerHTML = '<div class="exports-empty">아직 내보낸 엑셀 파일이 없습니다. 위의 [전체기록 엑셀 다시 저장] 또는 [중복이력 엑셀만 저장]을 눌러 만들 수 있습니다.</div>';
      return;
    }
    box.innerHTML = files.map((f) => {
      const kind = f.kind === 'full'
        ? '<span class="badge badge-info">전체기록</span>'
        : f.kind === 'dup'
          ? '<span class="badge badge-warn">중복이력</span>'
          : '<span class="badge badge-neutral">엑셀</span>';
      return `<div class="export-item">
        ${kind}
        <div class="export-info">
          <div class="export-name">${esc(f.name)}</div>
          <div class="export-meta">${esc(fmtBytes(f.size))} · ${esc(fmtShort(f.mod_time))}</div>
        </div>
        <a class="btn ghost small" href="${esc(f.url)}" download>다운로드</a>
      </div>`;
    }).join('');
  }

  // ---- 과거이력 검색 ----------------------------------------------------

  function renderCheckResults(results) {
    const box = $('checkResults');
    if (!results || !results.length) {
      box.innerHTML = '';
      return;
    }
    box.innerHTML = results.map((r) => {
      if (!r.found) {
        return `<div class="check-card">
          <div class="check-head"><span class="check-code">${esc(r.code)}</span><span class="badge badge-muted">장부에 이력 없음</span></div>
          <div class="check-sub">누적 장부에 이 코드가 기록된 적이 없습니다. (오타이거나 아직 수집되지 않은 코드일 수 있습니다)</div>
        </div>`;
      }
      const dup = r.count > 1;
      const badge = dup
        ? `<span class="badge badge-danger">중복 이력 있음 · ${r.count}회</span>`
        : '<span class="badge badge-warn">이력 있음 · 1회</span>';
      return `<div class="check-card found">
        <div class="check-head"><span class="check-code">${esc(r.code)}</span>${badge}</div>
        <div class="check-sub">서로 다른 식별자 ${r.unique_authors}명 · 아래는 이 코드가 나온 모든 기록입니다.</div>
        <ul class="entry-list">${(r.entries || []).map(entryItem).join('')}</ul>
      </div>`;
    }).join('');
  }

  // ---------------------------------------------------------------------
  // Tabs
  // ---------------------------------------------------------------------

  function switchTab(tab, scrollTop) {
    if (!tab) return;
    state.activeTab = tab;
    document.querySelectorAll('#tabs .tab').forEach((b) => {
      const active = b.dataset.tab === tab;
      b.classList.toggle('active', active);
      b.setAttribute('aria-selected', active ? 'true' : 'false');
    });
    const panels = ['records', 'groups', 'dups', 'codehistory', 'sanctions', 'search'];
    panels.forEach((name) => {
      const el = $('panel-' + name);
      if (el) el.classList.toggle('hidden', name !== tab);
    });
    if (scrollTop !== false) {
      const card = document.querySelector('.tabs-card');
      if (card && card.getBoundingClientRect().top < 0) {
        card.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }
    }
  }

  // ---------------------------------------------------------------------
  // Collect job and progress
  // ---------------------------------------------------------------------

  function setBusy(busy) {
    const btn = $('btnCollect');
    if (!btn) return;
    btn.disabled = busy;
    $('btnCollectLabel').textContent = busy ? '수집 중...' : '수집 및 분석';
    const hasSnapshot = !!(state.data && state.data.has_snapshot);
    ['btnExportFull', 'btnExportDup'].forEach((id) => {
      const b = $(id);
      if (b) b.disabled = busy || !hasSnapshot;
    });
  }

  function showProgress(job) {
    $('collectError').classList.add('hidden');
    $('progressBox').classList.remove('hidden');
    setBusy(true);
    renderProgress(job);
  }

  function renderProgress(job) {
    const box = $('progressBox');
    const failed = !!job.error;
    const running = !!job.running;
    const stage = Math.max(0, Math.min(4, Number(job.stage) || 0));
    box.classList.toggle('failed', failed);
    box.classList.toggle('done', !failed && !!job.done && !running);

    document.querySelectorAll('#steps li').forEach((li) => {
      const n = Number(li.dataset.step);
      li.classList.remove('active', 'done', 'error');
      if (failed) {
        if (n === stage) li.classList.add('error');
        else if (n < stage) li.classList.add('done');
      } else if (job.done) {
        li.classList.add('done');
      } else if (n < stage) {
        li.classList.add('done');
      } else if (n === stage && running) {
        li.classList.add('active');
      }
      const dot = li.querySelector('.step-dot');
      dot.textContent = li.classList.contains('done') ? '✓' : li.classList.contains('error') ? '!' : String(n);
    });

    const pctByStage = [6, 16, 40, 68, 92];
    let pct;
    if (failed) pct = pctByStage[Math.min(stage, 4)] || 8;
    else if (job.done) pct = 100;
    else pct = pctByStage[Math.min(stage, 4)] || 4;
    $('progressBar').style.width = pct + '%';
    $('progressSpinner').classList.toggle('hidden', !running);

    const msgEl = $('progressMsg');
    let msg;
    if (failed) msg = '오류: ' + job.error;
    else if (job.done) msg = job.message ? ('완료 — ' + job.message) : '완료했습니다.';
    else msg = job.message || job.stage_title || '준비 중...';
    msgEl.textContent = msg;
    msgEl.classList.toggle('error-text', failed);
  }

  function stopPolling() {
    state.polling = false;
    if (state.jobTimer) {
      clearTimeout(state.jobTimer);
      state.jobTimer = null;
    }
  }

  function startPolling() {
    stopPolling();
    state.polling = true;
    const tick = async () => {
      if (!state.polling) return;
      let job;
      try {
        job = await api('/api/job?id=' + encodeURIComponent(state.jobId || ''));
      } catch (e) {
        state.polling = false;
        setBusy(false);
        $('progressBox').classList.add('hidden');
        showCollectError(e.message);
        return;
      }
      renderProgress(job);
      if (job.running) {
        state.jobTimer = setTimeout(tick, 450);
        return;
      }
      state.polling = false;
      await finishJob(job);
    };
    state.jobTimer = setTimeout(tick, 250);
  }

  async function finishJob(job) {
    setBusy(false);
    renderProgress(job);
    if (job.error) {
      // The failed progress box already shows the error message.
      return;
    }
    $('collectError').classList.add('hidden');
    try {
      await loadState();
      const s = state.data && state.data.analysis ? state.data.analysis.summary : null;
      if (job.wipe) {
        showToast(`댓글 전체 삭제 감지 — 제재 이력에 코드 ${job.wipe.code_count}개 · 식별자 ${job.wipe.identifier_count}명을 자동 기록했습니다.`);
      } else if (s) {
        showToast(`수집 완료 — 댓글 ${s.total_comments}건 · 고유 코드 ${s.unique_codes}개 · 중복 ${s.dup_rows}건`);
      } else {
        showToast('수집을 완료했습니다.');
      }
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

  async function onCollectSubmit(ev) {
    ev.preventDefault();
    if (state.polling) return;
    const url = $('urlInput').value.trim();
    if (!url) {
      showCollectError('게시글 주소를 입력하세요.');
      $('urlInput').focus();
      return;
    }
    $('collectError').classList.add('hidden');
    showProgress({ stage: 0, total: 4, running: true, message: '요청을 보내는 중...', logs: [] });
    try {
      const res = await api('/api/collect', {
        method: 'POST',
        json: {
          url,
          sort: $('sortSelect').value,
          code_regex: $('regexInput').value.trim(),
          no_export: !$('exportCheck').checked,
        },
      });
      state.jobId = res.job.id;
      renderProgress(res.job);
      startPolling();
    } catch (e) {
      setBusy(false);
      $('progressBox').classList.add('hidden');
      showCollectError(e.message);
    }
  }

  // ---------------------------------------------------------------------
  // Other actions
  // ---------------------------------------------------------------------

  async function doExport(duplicates, btn) {
    if (!state.data || !state.data.has_snapshot) return;
    const label = btn.textContent;
    btn.disabled = true;
    btn.textContent = '저장 중...';
    try {
      const res = await api('/api/export', { method: 'POST', json: { duplicates } });
      await loadState();
      const info = duplicates
        ? `중복 행 ${res.dup_rows}건`
        : `댓글 ${res.total_items}건 · 코드별 이력 ${res.code_history}건`;
      showToast(`엑셀 저장 완료 — ${res.name} (${info})`);
    } catch (e) {
      showToast(e.message, 'error');
    } finally {
      btn.textContent = label;
      btn.disabled = false;
    }
  }

  async function reveal(target) {
    try {
      await api('/api/reveal', { method: 'POST', json: { target } });
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

  async function onQuit() {
    if (!window.confirm('CodeLedger GUI를 종료할까요?\n\n수집한 데이터와 엑셀 파일은 그대로 유지됩니다.')) return;
    try {
      await api('/api/quit', { method: 'POST', json: {} });
    } catch (e) { /* server may already be shutting down */ }
    stopPolling();
    $('byeOverlay').classList.remove('hidden');
  }

  function autoGrowCheck() {
    const t = $('checkInput');
    t.style.height = 'auto';
    t.style.height = Math.min(Math.max(t.scrollHeight, 46), 150) + 'px';
  }

  async function onCheckSubmit(ev) {
    ev.preventDefault();
    const query = $('checkInput').value.trim();
    if (!query) {
      showToast('조회할 코드 또는 URL을 입력하세요.', 'error');
      $('checkInput').focus();
      return;
    }
    const btn = $('btnCheck');
    btn.disabled = true;
    btn.textContent = '조회 중...';
    try {
      const res = await api('/api/check', { method: 'POST', json: { query } });
      renderCheckResults(res.results);
    } catch (e) {
      $('checkResults').innerHTML = `<div class="alert error">${esc(e.message)}</div>`;
    } finally {
      btn.disabled = false;
      btn.textContent = '이력 조회';
    }
  }

  async function onImportClick() {
    const file = $('importFile').files && $('importFile').files[0];
    if (!file) return;
    const btn = $('btnImport');
    const box = $('importResult');
    btn.disabled = true;
    btn.textContent = '가져오는 중...';
    box.innerHTML = '';
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await api('/api/import', { method: 'POST', form: fd });
      await loadState();
      box.innerHTML = `<div class="import-msg ok">${esc(res.file)}: ${res.rows_read}행 읽음 → 신규 <b>${res.added}</b>건 추가, 이미 있는 기록 ${res.skipped}건 건너뜀 (장부 총 ${res.ledger_total}건)</div>`;
      $('importFile').value = '';
      showToast(res.added > 0 ? `장부에 ${res.added}건을 추가했습니다.` : '새로 추가된 기록이 없습니다. (모두 이미 있는 기록)');
    } catch (e) {
      box.innerHTML = `<div class="import-msg error">${esc(e.message)}</div>`;
    } finally {
      btn.textContent = '장부에 가져오기';
      btn.disabled = !($('importFile').files && $('importFile').files.length);
    }
  }

  // ---- 제재 이력 --------------------------------------------------------

  function autoGrowSanction() {
    const t = $('sanctionTargets');
    if (!t) return;
    t.style.height = 'auto';
    t.style.height = Math.min(Math.max(t.scrollHeight, 42), 130) + 'px';
  }

  function setSanctionMsg(text, ok) {
    $('sanctionFormMsg').innerHTML = text ? `<div class="import-msg ${ok ? 'ok' : 'error'}">${esc(text)}</div>` : '';
  }

  async function onSanctionSubmit(ev) {
    ev.preventDefault();
    const targets = $('sanctionTargets').value.trim();
    if (!targets) {
      setSanctionMsg('제재 이력에 추가할 코드 또는 식별자를 입력하세요.', false);
      $('sanctionTargets').focus();
      return;
    }
    const btn = $('btnSanctionAdd');
    btn.disabled = true;
    btn.textContent = '추가 중...';
    setSanctionMsg('', true);
    try {
      const res = await api('/api/sanction', {
        method: 'POST',
        json: { kind: $('sanctionKind').value, targets, note: $('sanctionNote').value.trim() },
      });
      await loadState();
      const msg = res.message || `제재 이력에 ${res.added}건을 추가했습니다.`;
      setSanctionMsg(msg, true);
      showToast(msg);
      $('sanctionTargets').value = '';
      $('sanctionNote').value = '';
      autoGrowSanction();
    } catch (e) {
      setSanctionMsg(e.message, false);
      showToast(e.message, 'error');
    } finally {
      btn.disabled = false;
      btn.textContent = '제재 이력 추가';
    }
  }

  async function quickSanction(it, btn) {
    const items = [];
    (it.codes || []).forEach((c) => items.push({ target_kind: 'code', target_key: c, target: c }));
    if ((it.author_kind === '식별코드' || it.author_kind === 'IP') && it.author_key) {
      items.push({ target_kind: 'identifier', target_key: it.author_key, target: it.identifier, nickname: it.nickname });
    }
    if (!items.length) {
      showToast('이 댓글에는 제재 이력에 기록할 코드나 식별자가 없습니다.', 'error');
      return;
    }
    btn.disabled = true;
    const label = btn.textContent;
    btn.textContent = '기록 중...';
    try {
      const res = await api('/api/sanction', {
        method: 'POST',
        json: { items, note: `댓글 #${it.no}에서 빠른 기록`, quick_comment: String(it.no) },
      });
      await loadState();
      showToast(res.message || `제재 이력에 ${res.added}건을 추가했습니다.`);
    } catch (e) {
      showToast(e.message, 'error');
      btn.disabled = false;
      btn.textContent = label;
    }
  }

  async function onQuickSanction(ev) {
    const btn = ev.target.closest ? ev.target.closest('.quick-sanction') : null;
    if (!btn) return;
    const idx = Number(btn.dataset.idx);
    const items = (state.data && state.data.analysis && state.data.analysis.items) || [];
    const it = items.find((x) => Number(x.index) === idx);
    if (!it) return;
    await quickSanction(it, btn);
  }

  async function onSanctionDeleteClick(ev) {
    const btn = ev.target.closest ? ev.target.closest('.sanc-delete') : null;
    if (!btn) return;
    const target = btn.dataset.target || btn.dataset.key || '';
    if (!window.confirm(`제재 이력에서 "${target}" 기록을 모두 삭제할까요?\n\n삭제하면 이 대상에 대한 제재 횟수와 재등장 표시가 사라집니다.`)) return;
    btn.disabled = true;
    try {
      const res = await api('/api/sanction/delete', {
        method: 'POST',
        json: { target_kind: btn.dataset.kind, target_key: btn.dataset.key, target },
      });
      await loadState();
      showToast(res.message || '제재 기록을 삭제했습니다.');
    } catch (e) {
      btn.disabled = false;
      showToast(e.message, 'error');
    }
  }

  function sanctionEntryOf(el) {
    return el && el.closest ? el.closest('.sanc-entry') : null;
  }

  async function onSanctionBodyClick(ev) {
    const toggle = ev.target.closest ? ev.target.closest('.sanc-toggle') : null;
    if (toggle) {
      const key = toggle.dataset.key || '';
      if (state.expandedSanctions.has(key)) state.expandedSanctions.delete(key);
      else state.expandedSanctions.add(key);
      renderSanctions();
      return;
    }
    const saveBtn = ev.target.closest ? ev.target.closest('.sanc-note-save') : null;
    if (saveBtn) {
      const row = sanctionEntryOf(saveBtn);
      const input = row ? row.querySelector('.sanc-entry-input') : null;
      if (!input) return;
      saveBtn.disabled = true;
      const label = saveBtn.textContent;
      saveBtn.textContent = '저장 중...';
      try {
        const res = await api('/api/sanction/update', {
          method: 'POST',
          json: { id: saveBtn.dataset.id, note: input.value.trim() },
        });
        await loadState();
        showToast(res.message || '제재 기록 메모를 수정했습니다.');
      } catch (e) {
        saveBtn.disabled = false;
        saveBtn.textContent = label;
        showToast(e.message, 'error');
      }
      return;
    }
    const delBtn = ev.target.closest ? ev.target.closest('.sanc-entry-delete') : null;
    if (delBtn) {
      const row = sanctionEntryOf(delBtn);
      const input = row ? row.querySelector('.sanc-entry-input') : null;
      const note = input ? input.value.trim() : '';
      const memoLine = note ? `\n\n메모: ${note}` : '';
      if (!window.confirm(`이 제재 기록 1건을 삭제할까요?${memoLine}\n\n삭제하면 이 대상의 제재 횟수와 재등장 표시가 줄어듭니다.`)) return;
      delBtn.disabled = true;
      try {
        const res = await api('/api/sanction/delete', { method: 'POST', json: { id: delBtn.dataset.id } });
        await loadState();
        showToast(res.message || '제재 기록 1건을 삭제했습니다.');
      } catch (e) {
        delBtn.disabled = false;
        showToast(e.message, 'error');
      }
    }
  }

  function onSanctionBodyKeydown(ev) {
    if (ev.key !== 'Enter' || ev.isComposing) return;
    const input = ev.target.closest ? ev.target.closest('.sanc-entry-input') : null;
    if (!input) return;
    ev.preventDefault();
    const row = sanctionEntryOf(input);
    const saveBtn = row ? row.querySelector('.sanc-note-save') : null;
    if (saveBtn && !saveBtn.disabled) saveBtn.click();
  }

  async function onSanctionRoundDelete(ev) {
    const btn = ev.target.closest ? ev.target.closest('.round-delete') : null;
    if (!btn) return;
    const id = btn.dataset.roundId;
    const rounds = (state.data && state.data.sanctions && state.data.sanctions.rounds) || [];
    const round = rounds.find((r) => r.id === id);
    const n = round ? round.entry_count : 0;
    if (!window.confirm(`이 자동 감지 회차에서 기록된 제재 이력 ${n}건을 모두 삭제할까요?\n\n잘못 감지된 경우에만 삭제하세요.`)) return;
    btn.disabled = true;
    try {
      const res = await api('/api/sanction/delete', { method: 'POST', json: { round_id: id } });
      await loadState();
      showToast(res.message || '자동 감지 회차를 삭제했습니다.');
    } catch (e) {
      btn.disabled = false;
      showToast(e.message, 'error');
    }
  }

  // ---------------------------------------------------------------------
  // Boot
  // ---------------------------------------------------------------------

  async function loadState() {
    const [st, hist] = await Promise.all([api('/api/state'), api('/api/history')]);
    state.data = st;
    state.history = hist || { stats: {}, rows: [] };
    renderAll();
  }

  function bindEvents() {
    $('collectForm').addEventListener('submit', onCollectSubmit);

    $('tabs').addEventListener('click', (ev) => {
      const btn = ev.target.closest ? ev.target.closest('.tab') : null;
      if (btn && btn.dataset.tab) switchTab(btn.dataset.tab);
    });

    $('recSearch').addEventListener('input', renderRecords);
    $('recFilter').addEventListener('change', renderRecords);
    $('grpSearch').addEventListener('input', renderGroups);
    $('grpNoteOnly').addEventListener('change', renderGroups);
    $('histSearch').addEventListener('input', renderHistory);
    $('histDupOnly').addEventListener('change', renderHistory);

    $('recBody').addEventListener('click', onQuickSanction);
    $('sanctionForm').addEventListener('submit', onSanctionSubmit);
    $('sanctionTargets').addEventListener('input', autoGrowSanction);
    window.addEventListener('resize', autoGrowSanction);
    $('sanctionTargets').addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' && (ev.ctrlKey || ev.metaKey) && !ev.isComposing) {
        ev.preventDefault();
        $('btnSanctionAdd').click();
      }
    });
    $('sancSearch').addEventListener('input', renderSanctions);
    $('sancReappearOnly').addEventListener('change', renderSanctions);
    $('sancBody').addEventListener('click', onSanctionDeleteClick);
    $('sancBody').addEventListener('click', onSanctionBodyClick);
    $('sancBody').addEventListener('keydown', onSanctionBodyKeydown);
    $('sanctionRounds').addEventListener('click', onSanctionRoundDelete);

    $('btnExportFull').addEventListener('click', () => doExport(false, $('btnExportFull')));
    $('btnExportDup').addEventListener('click', () => doExport(true, $('btnExportDup')));
    $('btnReveal').addEventListener('click', () => reveal('exports'));
    $('btnOpenData').addEventListener('click', () => reveal('data'));
    $('btnQuit').addEventListener('click', onQuit);
    $('checkForm').addEventListener('submit', onCheckSubmit);
    $('checkInput').addEventListener('input', autoGrowCheck);
    window.addEventListener('resize', autoGrowCheck);
    $('checkInput').addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' && !ev.shiftKey && !ev.isComposing) {
        ev.preventDefault();
        $('btnCheck').click();
      }
    });

    $('importFile').addEventListener('change', () => {
      const has = !!($('importFile').files && $('importFile').files.length);
      $('btnImport').disabled = !has;
      if (has) $('importResult').innerHTML = '';
    });
    $('btnImport').addEventListener('click', onImportClick);
  }

  async function init() {
    bindEvents();
    try {
      await loadState();
    } catch (e) {
      showToast(e.message, 'error');
      return;
    }
    const job = state.data && state.data.job;
    if (job && job.running) {
      state.jobId = job.id;
      showProgress(job);
      startPolling();
    }
  }

  init();
})();
