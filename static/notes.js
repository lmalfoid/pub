// Notes: when a reader selects words inside one paragraph, offer a "Note"
// button; it hands "paraID|words" to the page's Start action (notes.go).
// Only the browser knows the selection.
(() => {
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'note-float';
  btn.textContent = 'Note';
  btn.hidden = true;
  document.body.append(btn);

  const elOf = n => (n.nodeType === 1 ? n : n.parentElement);
  let picked = null;

  const pick = () => {
    const s = getSelection();
    if (!s || s.isCollapsed || !s.rangeCount || !document.getElementById('note-start')) return null;
    const r = s.getRangeAt(0);
    const a = elOf(r.startContainer)?.closest('.chapter .para > p');
    if (!a || a !== elOf(r.endContainer)?.closest('.chapter .para > p')) return null;
    const words = s.toString().replace(/\s+/g, ' ').trim();
    if (words.length < 2 || words.length > 300) return null;
    return { para: a.parentElement.id.slice(2), words, rect: r.getBoundingClientRect() };
  };

  const place = () => {
    picked = pick();
    if (!picked) { btn.hidden = true; return; }
    btn.hidden = false;
    const r = picked.rect, w = btn.offsetWidth;
    const left = Math.max(8, Math.min(scrollX + r.left + r.width / 2 - w / 2, document.documentElement.clientWidth - w - 8));
    btn.style.top = scrollY + r.bottom + 10 + 'px';
    btn.style.left = left + 'px';
  };

  let t;
  document.addEventListener('selectionchange', () => { clearTimeout(t); t = setTimeout(place, 200); });
  btn.addEventListener('pointerdown', e => e.preventDefault()); // keep the selection
  btn.addEventListener('click', () => {
    if (!picked) return;
    const sel = document.getElementById('note-sel');
    sel.value = picked.para + '|' + picked.words;
    sel.dispatchEvent(new Event('input', { bubbles: true }));
    document.getElementById('note-start').click();
    getSelection().removeAllRanges();
    btn.hidden = true;
  });
})();

// Live notes: the page's live #notes-ver (NotesPulse) carries the chapter's
// notes version; past the one the page rendered with (#note-bridge), run the
// page's Refresh action. The server re-renders; nothing is built here.
(() => {
  let t;
  const check = () => {
    clearTimeout(t); // a patch that caught up cancels a pending refresh
    const v = document.getElementById('notes-ver'), b = document.getElementById('note-bridge');
    if (!v || !b || +v.dataset.v <= +b.dataset.v) return;
    t = setTimeout(() => document.getElementById('note-refresh')?.click(), 300);
  };
  new MutationObserver(check).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-v'] });
})();
