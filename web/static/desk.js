(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  // text that could not be saved is put back into its form
  const forms = $$('form[data-keep]'), bad = $('.flash.bad'), at = f => 'keep:' + f.getAttribute('action');
  const areas = f => $$('textarea,input:not([type=hidden]):not([type=checkbox])', f).filter(x => x.name);
  for (const f of forms) {
    const k = at(f), old = sessionStorage.getItem(k); sessionStorage.removeItem(k);
    if (old && bad) { const v = JSON.parse(old); for (const x of areas(f)) if (x.name in v) x.value = v[x.name]; const d = f.closest('details'); if (d) d.open = true; f.dataset.dirty = 1; }
    f.addEventListener('input', () => { f.dataset.dirty = 1; });
    addEventListener('submit', e => { if (e.target !== f || e.defaultPrevented) return; const v = {}; for (const x of areas(f)) v[x.name] = x.value; try { sessionStorage.setItem(k, JSON.stringify(v)); } catch { /* full */ } delete f.dataset.dirty; });
  }
  const dirty = () => forms.some(f => f.dataset.dirty);
  addEventListener('beforeunload', e => { if (dirty()) e.preventDefault(); });
  // counting, the way the server does it
  const seg = window.Intl && Intl.Segmenter ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : null;
  const chars = s => seg ? [...seg.segment(s)].length : [...s].length;
  const words = s => (s.match(/[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Thai}]|(?:(?![\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Thai}])[\p{L}\p{N}\p{M}])+(?:['’.,:@\/&-](?:(?![\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Thai}])[\p{L}\p{N}\p{M}])+)*/gu) || []).length;
  for (const t of $$('textarea[data-count]')) {
    const out = $('.count', t.form), unit = t.dataset.count, most = +t.dataset.most;
    const show = () => { const n = unit === 'characters' ? chars(t.value) : words(t.value); out.textContent = n + (most ? ' of ' + most : '') + ' ' + unit; out.classList.toggle('over', most > 0 && n > most); };
    t.addEventListener('input', show); show();
    t.addEventListener('keydown', e => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); t.form.requestSubmit($('.btn:not([formaction])', t.form)); } if (e.key === 'Escape') { const d = t.closest('details'); if (d && !t.form.dataset.dirty) d.open = false; } });
  }
  for (const s of $$('.partpick')) s.addEventListener('change', () => { const t = $('textarea', s.form); if (s.value) t.setRangeText('[[' + s.value + ']]', t.selectionStart, t.selectionEnd, 'end'); s.value = ''; t.dispatchEvent(new Event('input', { bubbles: true })); t.focus(); });
  // a click on the text opens it
  for (const d of $$('details.ed')) {
    const box = d.parentElement, txt = $('.txt', box);
    d.addEventListener('toggle', () => { box.classList.toggle('editing', d.open); if (d.open) { const t = $('textarea', d); t.style.height = Math.max(120, Math.min(560, t.scrollHeight + 4)) + 'px'; t.focus(); } });
    if (txt) txt.addEventListener('click', () => { if (!String(getSelection())) d.open = true; });
  }
  // moving blocks
  const sheet = $('#sheet'), order = $('#order');
  if (sheet && order) {
    let held = null; const before = $$('.blk', sheet).map(b => b.dataset.id).join();
    for (const g of $$('.grip', sheet)) {
      const b = g.closest('.blk'); g.draggable = true;
      g.addEventListener('dragstart', e => { held = b; b.classList.add('held'); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', b.dataset.id); e.dataTransfer.setDragImage(b, 20, 20); });
      g.addEventListener('dragend', () => { b.classList.remove('held'); held = null; const now = $$('.blk', sheet).map(x => x.dataset.id).join(); if (now !== before) { order.elements.blocks.value = now; order.submit(); } });
    }
    sheet.addEventListener('dragover', e => { if (!held) return; e.preventDefault(); const o = e.target.closest('.blk'); if (!o || o === held) return; const r = o.getBoundingClientRect(); if (e.clientY < r.top + r.height / 2) o.before(held); else o.after(held); });
    sheet.addEventListener('drop', e => e.preventDefault());
  }
  // news from other people and from the model
  const p = $('#piece'), bar = $('#live');
  if (p && window.live) {
    let wait = 0;
    window.live.addEventListener('piece', e => {
      const d = JSON.parse(e.data); if (String(d.id) !== p.dataset.id) return;
      if (dirty() || $$('details.ed[open],details.say[open]').length) { bar.hidden = false; $('span', bar).textContent = d.what === 'job' ? 'The model has written something.' : d.name + ': ' + d.what + '.'; return; }
      clearTimeout(wait); wait = setTimeout(() => location.reload(), 500);
    });
    $('button', bar).addEventListener('click', () => location.reload());
  }
  // on a phone the week begins at today
  const now = $('.weekwrap .now'); if (now) { const w = now.closest('.weekwrap'); if (w.scrollWidth > w.clientWidth) w.scrollLeft = now.offsetLeft - 124; }
  for (const o of $$('.oncev')) o.addEventListener('focus', () => o.select());
})();
