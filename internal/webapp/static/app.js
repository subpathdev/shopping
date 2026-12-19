import {
  badOperation, categoriesFromWire, chunks, emptyList, fromWire, inTab, limit, MAX_OPS, moveName, neighbour, newOp, sameOrder, settle, shown,
  sortedNames, tabs, today, TODAY, unknownCategories, view, languageOf, ownerKey, pickLanguage, reconcile, showable, signedOut,
} from './state.js';
import { TEXT as ALL_TEXT } from './texts.js';
import { addSheet, pickSheet } from './sheets.js';
import { categoryScreen } from './categories.js';
import { accountScreen, inviteCode, loginURL, redeem } from './account.js';

const STORE = 'shopping.v2';
const TAB_STORE = 'shopping.tab';
const POLL_MS = 30000;
const RETRY_MS = [3000, 10000, 30000, 60000];
// The server falls back to its own default (de) for a language it has no
// category names in.
const LANG_STORE = 'shopping.lang';
const stored = (k) => { try { return localStorage.getItem(k) || ''; } catch { return ''; } };
// The language is the member's own (kept here from /api/v1/me, so the start
// without signal has it), else the phone's, else German.
const LANG = pickLanguage(stored(LANG_STORE), navigator.language);

const TEXT = ALL_TEXT[LANG];

const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
};

// What is kept on the phone: the last list and categories from the server, and
// the queue of changes it has not taken yet.
let state = load();
let tab = localStorage.getItem(TAB_STORE) || 'all';
// The day starts at today every time the app opens: it is for the shop trip.
let filter = TODAY;
let syncing = false;
let retry = 0;
let retryTimer = null;
let lastSync = null;
let categoriesAt = 0;
let needsLogin = false;
// Whether /api/v1/me has said whose copy this is, in this run of the page.
let ownerChecked = false;
// 'select' (pick several items) or 'sort' (the shop route by hand); '' is the plain list.
let mode = '';
const selected = new Set();
let drag = null;
let renderLater = false;
let focusAfter = null;
let pressed = false;

function load() {
  try {
    const s = JSON.parse(localStorage.getItem(STORE));
    if (s && s.server && Array.isArray(s.queue) && Array.isArray(s.categories)) return { owner: '', ...s };
  } catch { /* a broken copy is as good as none */ }
  return { server: emptyList(), categories: [], queue: [], synced: false, owner: '' };
}

function save() {
  try {
    localStorage.setItem(STORE, JSON.stringify(state));
  } catch { /* full or private mode: the app still works in memory */ }
}

function push(type, fields) {
  state.queue.push(newOp(type, fields));
  save();
  render();
  sync();
}

let toastTimer = null;
function toast(msg, action) {
  $('toast-text').textContent = msg;
  const b = $('toast-action');
  b.hidden = !action;
  b.onclick = action ? () => { action.run(); $('toast').classList.remove('show'); } : null;
  b.textContent = action ? action.label : '';
  $('toast').classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('toast').classList.remove('show'), action ? 7000 : 5000);
}

const dateFormat = new Intl.DateTimeFormat(LANG, { weekday: 'short', day: 'numeric', month: 'short' });
function showDate(iso) {
  const [y, m, d] = iso.split('-').map(Number);
  return dateFormat.format(new Date(y, m - 1, d));
}

function setTab(key) {
  tab = key;
  try { localStorage.setItem(TAB_STORE, key); } catch { /* fine */ }
  render();
  $('tabs').querySelector('[aria-selected="true"]')?.scrollIntoView({ inline: 'center', block: 'nearest' });
}

function setFilter(f) {
  filter = f;
  render();
}

function render() {
  // A row being dragged must not be replaced under the finger.
  if (drag) { renderLater = true; return; }
  document.body.classList.toggle('signed-out', needsLogin);
  if (!showable(state, needsLogin)) {
    // Nothing of the list may show: no items, counts, names, tabs or bars.
    for (const id of ['open', 'tabs', 'bought']) $(id).replaceChildren();
    $('bought-section').hidden = true;
    $('selbar').hidden = true;
    document.body.classList.remove('selecting');
    renderStatus();
    return;
  }
  const list = view(state.server, state.queue, state.categories);
  const day = today();
  const lim = limit(filter, day);
  const dayOpen = list.open.filter((i) => lim === '' || i.buyOn === '' || i.buyOn <= lim);
  const tabList = tabs(state.categories, dayOpen, list.open);
  if (!tabList.some((t) => t.key === tab)) tab = 'all';

  renderDays();
  renderTabs(tabList, list);
  renderOpen(list, day);
  renderToolbar(list, day);
  renderBought(list);
  renderStatus();
  addDialog.refresh();
  if (focusAfter) {
    document.querySelector(focusAfter)?.focus();
    focusAfter = null;
  }
}

function renderDays() {
  for (const b of $('days').querySelectorAll('button')) {
    b.setAttribute('aria-pressed', String(b.dataset.day === filter.mode));
    if (b.dataset.day !== 'date') b.textContent = TEXT[b.dataset.day];
  }
  $('day-date').textContent = filter.mode === 'date' ? `${TEXT.until} ${showDate(filter.date)}` : TEXT.date;
}

function renderTabs(tabList, list) {
  const label = (t) => (t.key === 'all' ? TEXT.all : t.key === 'none' ? TEXT.none : t.name);
  const buttons = tabList.map((t) => {
    const b = el('button', t.total === 0 ? 'zero' : '');
    b.type = 'button';
    b.setAttribute('role', 'tab');
    b.setAttribute('aria-selected', String(t.key === tab));
    b.append(el('span', 'label', label(t)), el('span', 'n', t.total > t.count ? `${t.count}/${t.total}` : String(t.count)));
    b.addEventListener('click', () => setTab(t.key));
    return b;
  });
  $('tabs').replaceChildren(...buttons);
  $('tabs').querySelector('[aria-selected="true"]')?.scrollIntoView({ inline: 'nearest', block: 'nearest' });
  currentTabs = tabList;
  void list;
}
let currentTabs = [];

function renderOpen(list, day) {
  const open = $('open');
  open.replaceChildren();
  const { groups, hidden } = shown(list, filter, tab, day);
  const opened = new Set(list.open.map((i) => i.name));
  for (const n of [...selected]) if (!opened.has(n)) selected.delete(n);
  if (groups.length === 0) {
    if (state.synced && hidden > 0) {
      // Items exist, the day filter only keeps them out: say so, loudly.
      const day = filter.mode === 'date' ? `${TEXT.until} ${showDate(filter.date)}` : TEXT[filter.mode].toLowerCase();
      const box = el('div', 'empty hidden-items');
      box.append(el('p', '', `${TEXT.nothingFor(day)} ${TEXT.laterShort(hidden)}`));
      const all = el('button', 'primary', TEXT.showAll);
      all.type = 'button';
      all.addEventListener('click', () => setFilter({ mode: 'all', date: '' }));
      box.append(all);
      open.append(box);
    } else {
      open.append(el('p', 'empty', !state.synced ? TEXT.noList : tab !== 'all' ? TEXT.nothingHere : TEXT.nothing));
    }
  }
  for (const g of groups) {
    const section = el('section', 'group');
    // On a category tab the tab says it already.
    if (tab === 'all') section.append(el('h2', '', g.category));
    const ul = el('ul');
    g.items.forEach((it, i) => ul.append(mode === 'sort' ? sortRow(it, i, g.items) : mode === 'select' ? selectRow(it) : openRow(it)));
    section.append(ul);
    open.append(section);
  }
  if (hidden > 0 && groups.length > 0) {
    const p = el('p', 'later', `${TEXT.later(hidden)} `);
    const b = el('button', '', TEXT.showAll);
    b.type = 'button';
    b.addEventListener('click', () => setFilter({ mode: 'all', date: '' }));
    p.append(b);
    open.append(p);
  }
  currentGroups = groups;
  currentHidden = hidden;
}
let currentGroups = [];
let currentHidden = 0;

function meta(it) {
  const m = el('span', 'meta');
  if (it.private) m.append(Object.assign(el('span', 'lock', '🔒'), { title: TEXT.privateMark }));
  if (it.quantity) m.append(el('span', 'qty', it.quantity));
  if (it.buyOn) m.append(el('span', it.overdue ? 'date overdue' : 'date', showDate(it.buyOn)));
  return m;
}

function openRow(it) {
  const li = el('li');
  li.dataset.name = it.name;
  const tick = el('button', 'tick');
  tick.type = 'button';
  tick.setAttribute('aria-label', TEXT.tick(it.name));
  tick.append(el('span', 'box'), el('span', 'name', it.name));
  const m = meta(it);
  if (m.childNodes.length > 0) tick.append(m);
  // A long press starts selecting, with this item picked.
  let timer = null;
  let from = null;
  const stop = () => { clearTimeout(timer); timer = null; };
  tick.addEventListener('pointerdown', (e) => {
    pressed = false;
    from = { x: e.clientX, y: e.clientY };
    stop();
    timer = setTimeout(() => { pressed = true; startSelecting(it.name); }, 550);
  });
  tick.addEventListener('pointermove', (e) => {
    if (timer && from && Math.hypot(e.clientX - from.x, e.clientY - from.y) > 10) stop();
  });
  for (const ev of ['pointerup', 'pointercancel', 'pointerleave']) tick.addEventListener(ev, stop);
  tick.addEventListener('contextmenu', (e) => e.preventDefault());
  tick.addEventListener('click', () => {
    if (pressed) { pressed = false; return; }
    push('check', { names: [it.name] });
    toast(TEXT.boughtOne(it.name), { label: TEXT.undo, run: () => push('uncheck', { names: [it.name] }) });
  });
  const del = el('button', 'del', '×');
  del.type = 'button';
  del.setAttribute('aria-label', TEXT.remove(it.name));
  del.addEventListener('click', () => {
    push('remove', { names: [it.name] });
    toast(TEXT.removedOne(it.name), { label: TEXT.undo, run: () => push('add', { items: [asNew(it)] }) });
  });
  li.append(tick, del);
  return li;
}

const asNew = (it) => ({ name: it.name, quantity: it.quantity, category: it.categoryId === null ? '' : String(it.categoryId), buy_on: it.buyOn, private: it.private });

// A row in select mode: tapping picks it, the whole row is the target.
function selectRow(it) {
  const li = el('li', selected.has(it.name) ? 'selected' : '');
  li.dataset.name = it.name;
  const row = el('button', 'pick');
  row.type = 'button';
  row.setAttribute('aria-pressed', String(selected.has(it.name)));
  row.append(el('span', 'check', selected.has(it.name) ? '✓' : ''), el('span', 'name', it.name));
  const m = meta(it);
  if (m.childNodes.length > 0) row.append(m);
  row.addEventListener('click', () => {
    if (selected.has(it.name)) selected.delete(it.name); else selected.add(it.name);
    render();
  });
  li.append(row);
  return li;
}

// A row in sort mode: a handle to drag, and up/down for touch and keyboards.
function sortRow(it, i, items) {
  const li = el('li');
  li.dataset.name = it.name;
  const handle = el('button', 'handle', '☰');
  handle.type = 'button';
  handle.setAttribute('aria-label', TEXT.handle(it.name));
  handle.addEventListener('pointerdown', (e) => startDrag(e, li, handle));
  const name = el('span', 'sortname');
  name.append(el('span', 'name', it.name));
  const sub = [it.quantity, it.buyOn ? showDate(it.buyOn) : ''].filter(Boolean).join(' · ');
  if (sub) name.append(el('span', 'sub', sub));
  const step = (dir) => {
    const names = items.map((x) => x.name);
    focusAfter = `li[data-name="${CSS.escape(it.name)}"] .${dir < 0 ? 'up' : 'down'}`;
    pushOrder(moveName(names, it.name, dir));
  };
  const up = el('button', 'move up', '▲');
  up.type = 'button';
  up.disabled = i === 0;
  up.setAttribute('aria-label', TEXT.up(it.name));
  up.addEventListener('click', () => step(-1));
  const down = el('button', 'move down', '▼');
  down.type = 'button';
  down.disabled = i === items.length - 1;
  down.setAttribute('aria-label', TEXT.down(it.name));
  down.addEventListener('click', () => step(1));
  li.append(handle, name, up, down);
  return li;
}

// pushOrder queues the new order of the names of one group. Taps that follow
// each other on the same names replace the order not sent yet.
function pushOrder(names) {
  const last = state.queue[state.queue.length - 1];
  if (!syncing && last && last.type === 'order' && last.names.length === names.length && [...last.names].sort().join('\n') === [...names].sort().join('\n')) {
    last.names = names;
    save();
    render();
    return;
  }
  push('order', { names });
}

// Dragging: the row follows the finger by moving in its list; on release the
// order of the list is the new order.
function startDrag(e, li, handle) {
  if (e.button !== undefined && e.button !== 0) return;
  e.preventDefault();
  const ul = li.parentElement;
  drag = { li, ul, start: [...ul.children].map((x) => x.dataset.name) };
  handle.setPointerCapture(e.pointerId);
  li.classList.add('dragging');
  const move = (ev) => {
    if (ev.pointerType === 'mouse' && ev.buttons === 0) { end(); return; }
    const y = ev.clientY;
    if (y < 80) window.scrollBy(0, -12);
    else if (y > window.innerHeight - 80) window.scrollBy(0, 12);
    for (const other of ul.children) {
      if (other === li) continue;
      const r = other.getBoundingClientRect();
      if (y > r.top && y < r.bottom) {
        if (li.compareDocumentPosition(other) & Node.DOCUMENT_POSITION_FOLLOWING) other.after(li); else other.before(li);
        break;
      }
    }
  };
  // The drop can arrive at the handle, at the window or as a lost capture;
  // whichever comes first ends the drag, once.
  const events = ['pointerup', 'pointercancel', 'lostpointercapture'];
  const end = () => {
    handle.removeEventListener('pointermove', move);
    for (const ev of events) { handle.removeEventListener(ev, end); window.removeEventListener(ev, end); }
    window.removeEventListener('blur', end);
    const d = drag;
    if (!d) return;
    drag = null;
    const names = [...d.ul.children].map((x) => x.dataset.name);
    d.li.classList.remove('dragging');
    renderLater = false;
    if (!sameOrder(names, d.start)) pushOrder(names); else render();
  };
  handle.addEventListener('pointermove', move);
  for (const ev of events) { handle.addEventListener(ev, end); window.addEventListener(ev, end); }
  window.addEventListener('blur', end);
}

// A bought item goes back on the list with a tap (the undo of a tick).
function renderBought(list) {
  const items = list.bought.filter((i) => inTab(i, tab));
  $('bought-section').hidden = items.length === 0;
  $('bought-summary').textContent = TEXT.bought(items.length);
  $('bought').replaceChildren(...items.map((it) => {
    const li = el('li');
    const again = el('button', 'tick');
    again.type = 'button';
    again.setAttribute('aria-label', TEXT.back(it.name));
    again.append(el('span', 'box'), el('span', 'name', it.name));
    if (it.quantity) again.append(el('span', 'meta', it.quantity));
    again.addEventListener('click', () => push('uncheck', { names: [it.name] }));
    li.append(again);
    return li;
  }));
  // "Clear" works on one category or on all; "none" can't be named.
  $('clear').hidden = tab === 'none';
  $('clear').textContent = TEXT.clear;
}

function renderToolbar(list, day) {
  void list; void day;
  const n = currentGroups.reduce((sum, g) => sum + g.items.length, 0);
  $('count').textContent = mode === 'select' ? '' : currentHidden > 0 ? TEXT.openLater(n, currentHidden) : TEXT.open(n);
  $('select-toggle').setAttribute('aria-pressed', String(mode === 'select'));
  $('sort-toggle').setAttribute('aria-pressed', String(mode === 'sort'));
  $('az').hidden = mode !== 'sort';
  $('selbar').hidden = mode !== 'select';
  document.body.classList.toggle('selecting', mode === 'select');
  if (mode === 'select') {
    $('sel-count').textContent = TEXT.selected(selected.size);
    for (const id of ['sel-date', 'sel-category', 'sel-bought', 'sel-delete']) $(id).disabled = selected.size === 0;
  }
}

function setMode(m) {
  mode = mode === m ? '' : m;
  selected.clear();
  render();
}

function startSelecting(name) {
  mode = 'select';
  selected.clear();
  selected.add(name);
  render();
}

// The items the selection means, as they are on the list now.
function chosen() {
  const list = view(state.server, state.queue, state.categories);
  return list.open.filter((i) => selected.has(i.name));
}

// bulk queues one operation per 50 names, as the server takes no more.
function bulk(type, names, fields = {}) {
  for (const part of chunks(names, 50)) push(type, { names: part, ...fields });
}

function renderStatus() {
  const b = $('status');
  const n = state.queue.length;
  b.classList.toggle('pending', n > 0);
  if (n > 0) b.textContent = TEXT.toSync(n);
  else if (!state.synced) b.textContent = TEXT.notSynced;
  else b.textContent = lastSync ? `${TEXT.synced} ${lastSync.toLocaleTimeString(LANG, { hour: '2-digit', minute: '2-digit', hour12: false })}` : TEXT.synced;
  if (needsLogin) b.textContent = TEXT.signIn;
  b.title = TEXT.syncNow;
}

async function loadCategories() {
  const res = await fetch(`/api/v1/categories?language=${LANG}`, { cache: 'no-store' });
  if (res.ok) state.categories = categoriesFromWire(await res.json());
}

// leave is what a 401, or signing out, does: the list and the categories are
// wiped from the phone at once and only the sign-in screen is left, whatever
// was open (the add sheet, the pickers, select and sort mode). The queue
// stays, unseen, and is sent after the next sign-in (if it is the same
// account); caches of the service worker never held API data, and any that
// did are emptied.
function leave() {
  state = signedOut(state);
  needsLogin = true;
  ownerChecked = false;
  forget();
  save();
  render();
  if (globalThis.caches) {
    caches.keys().then((keys) => Promise.all(keys.map(async (k) => {
      const c = await caches.open(k);
      for (const r of await c.keys()) if (new URL(r.url).pathname.startsWith('/api/')) await c.delete(r);
    }))).catch(() => { /* nothing to clean */ });
  }
}

// forget drops what the screens keep besides the list: the selection, the
// modes, open sheets and the last category and day used in the add sheet.
function forget() {
  mode = '';
  selected.clear();
  for (const k of ['shopping.lastCategory', 'shopping.lastDate']) {
    try { localStorage.removeItem(k); } catch { /* fine */ }
  }
  for (const d of document.querySelectorAll('dialog[open]')) d.close();
}

// checkOwner asks who is signed in, drops a copy that belongs to someone
// else, and takes over the language of the account. False if nothing more
// should happen now (signed out).
async function checkOwner() {
  const res = await fetch('/api/v1/me', { cache: 'no-store' });
  if (res.status === 401) { leave(); return false; }
  if (!res.ok) throw new Error(`status ${res.status}`);
  const me = await res.json();
  needsLogin = false;
  useLanguage(languageOf(me));
  const r = reconcile(state, ownerKey(me));
  state = r.state;
  if (r.wiped) forget();
  ownerChecked = true;
  save();
  render();
  return true;
}

// useLanguage keeps the member's own language for the next start, and
// reloads the page once if it is not the one on screen.
function useLanguage(lang) {
  try {
    if (lang) localStorage.setItem(LANG_STORE, lang); else localStorage.removeItem(LANG_STORE);
  } catch { /* fine */ }
  // No reload if the phone will not keep the choice: it would loop.
  if (lang && stored(LANG_STORE) !== lang) return;
  if (pickLanguage(lang, navigator.language) !== LANG) {
    // The category names on the phone are in the old language.
    state.categories = [];
    save();
    location.reload();
  }
}

// sync sends the queue (or just asks for the list if it is empty) and takes
// the server's list back. Without signal it keeps the queue and tries again
// later; an operation the server refuses for good is dropped.
async function sync() {
  if (syncing) return;
  syncing = true;
  clearTimeout(retryTimer);
  try {
    // Nothing is sent, and no list is taken, before it is known whose copy
    // this is: a copy of another account is dropped first.
    if (!ownerChecked && !(await checkOwner())) { syncing = false; return; }
    const sent = state.queue.slice(0, MAX_OPS);
    let res;
    if (sent.length > 0) {
      res = await fetch(`/api/v1/sync?language=${LANG}`, {
        method: 'POST', cache: 'no-store', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ operations: sent }),
      });
    } else {
      res = await fetch(`/api/v1/list?include_bought=true&language=${LANG}`, { cache: 'no-store' });
    }
    if (res.status === 400 && sent.length > 0) {
      const { error } = await res.json().catch(() => ({ error: '' }));
      const i = badOperation(error);
      if (i >= 0 && i < sent.length) {
        toast(TEXT.dropped(error.replace(/^operation \d+: /, '')));
        state.queue = settle(state.queue, [sent[i].id]);
        save(); render();
        syncing = false;
        return sync();
      }
      // A 400 that names no operation (a body the server cannot read at all)
      // would block the queue for ever: drop the first operation and go on.
      toast(TEXT.dropped(error || 'bad request'));
      state.queue = settle(state.queue, [sent[0].id]);
      save(); render();
      syncing = false;
      return sync();
    }
    if (res.status === 401) {
      syncing = false;
      leave();
      return;
    }
    if (res.status === 403) {
      // Signed in but in no household: an invite link is needed.
      syncing = false;
      toast(TEXT.noHousehold);
      return;
    }
    needsLogin = false;
    if (!res.ok) throw new Error(`status ${res.status}`);
    const body = await res.json();
    if (sent.length > 0) {
      const rejected = body.results.filter((r) => r.status === 'rejected').length;
      if (rejected > 0) toast(TEXT.refused(rejected));
      const unknown = unknownCategories(body.results);
      if (unknown.length > 0) toast(TEXT.unknownCat(unknown.join(', ')));
      state.queue = settle(state.queue, sent.map((o) => o.id));
    }
    state.server = fromWire(sent.length > 0 ? body.list : body);
    state.synced = true;
    lastSync = new Date();
    retry = 0;
    save(); render();
    syncing = false;
    // The categories change rarely: take them when there are none yet, and now and then.
    if (state.categories.length === 0 || lastSync - categoriesAt > 10 * 60 * 1000) {
      categoriesAt = lastSync;
      loadCategories().then(() => { save(); render(); }).catch(() => { /* the next sync tries again */ });
    }
    if (state.queue.length > 0) return sync();
  } catch {
    syncing = false;
    if (state.queue.length > 0 || !state.synced) {
      retryTimer = setTimeout(sync, RETRY_MS[Math.min(retry++, RETRY_MS.length - 1)]);
    }
    renderStatus();
  }
}

// Day filter
$('days').addEventListener('click', (e) => {
  const b = e.target.closest('button');
  if (!b) return;
  if (b.dataset.day === 'date') {
    const p = $('day-picker');
    p.value = filter.date || today();
    if (p.showPicker) p.showPicker(); else p.click();
    return;
  }
  setFilter({ mode: b.dataset.day, date: '' });
});
$('day-picker').addEventListener('change', (e) => {
  if (e.target.value) setFilter({ mode: 'date', date: e.target.value });
});

// Swiping the list changes the tab, the way a thumb moves.
let touch = null;
const main = $('open');
main.addEventListener('touchstart', (e) => { if (mode === 'sort' || drag) return; touch = { x: e.touches[0].clientX, y: e.touches[0].clientY }; }, { passive: true });
main.addEventListener('touchend', (e) => {
  if (!touch) return;
  const dx = e.changedTouches[0].clientX - touch.x;
  const dy = e.changedTouches[0].clientY - touch.y;
  touch = null;
  if (Math.abs(dx) > 70 && Math.abs(dx) > 2 * Math.abs(dy)) setTab(neighbour(currentTabs, tab, dx < 0 ? 1 : -1));
}, { passive: true });

// Adding: the sheet behind the + stays open for several items in a row
const addDialog = addSheet(LANG, {
  ctx: () => ({ tab, filter, today: today(), categories: state.categories }),
  onAdd: (items) => push('add', { items }),
});
const picker = pickSheet(LANG, { ctx: () => ({ today: today(), categories: state.categories }) });
$('add-open').addEventListener('click', () => addDialog.open());

// Select and sort
$('select-toggle').addEventListener('click', () => setMode('select'));
$('sort-toggle').addEventListener('click', () => setMode('sort'));
$('sel-cancel').addEventListener('click', () => setMode('select'));
$('sel-all').addEventListener('click', () => {
  const all = currentGroups.flatMap((g) => g.items.map((i) => i.name));
  if (all.every((n) => selected.has(n))) for (const n of all) selected.delete(n); else for (const n of all) selected.add(n);
  render();
});
$('az').addEventListener('click', () => {
  for (const g of currentGroups) {
    const names = g.items.map((i) => i.name);
    const sorted = sortedNames(names, LANG);
    if (!sameOrder(names, sorted)) pushOrder(sorted);
  }
});
async function setField(kind) {
  const names = chosen().map((i) => i.name);
  if (names.length === 0) return;
  const changes = await picker.pick(kind);
  if (!changes) return;
  bulk('update', names, { changes });
  toast(TEXT.changed(names.length));
  setMode('select');
}
$('sel-date').addEventListener('click', () => setField('date'));
$('sel-category').addEventListener('click', () => setField('category'));
$('sel-bought').addEventListener('click', () => {
  const names = chosen().map((i) => i.name);
  if (names.length === 0) return;
  bulk('check', names);
  toast(TEXT.boughtMany(names.length), { label: TEXT.undo, run: () => bulk('uncheck', names) });
  setMode('select');
});
$('sel-delete').addEventListener('click', () => {
  const items = chosen();
  if (items.length === 0) return;
  bulk('remove', items.map((i) => i.name));
  toast(TEXT.removedMany(items.length), { label: TEXT.undo, run: () => { for (const part of chunks(items.map(asNew), 50)) push('add', { items: part }); } });
  setMode('select');
});
$('clear').addEventListener('click', () => push('clear', /^\d+$/.test(tab) ? { category: tab } : {}));
$('signin').addEventListener('click', () => { location.href = loginURL('/'); });
$('status').addEventListener('click', () => {
  if (needsLogin) { location.href = loginURL('/'); return; }
  retry = 0; sync();
});
window.addEventListener('online', () => { retry = 0; sync(); });
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') sync(); });
// Other members change the same list: while the app is open and visible, ask now and then.
setInterval(() => { if (document.visibilityState === 'visible' && navigator.onLine && !needsLogin) sync(); }, POLL_MS);

if ('serviceWorker' in navigator) {
  // The shell on screen may be the one the phone had cached: when a newer
  // service worker takes over, load the new files once.
  const hadController = !!navigator.serviceWorker.controller;
  navigator.serviceWorker.addEventListener('controllerchange', () => { if (hadController) location.reload(); });
  navigator.serviceWorker.register('/sw.js').catch(() => { /* the app works without it, only not offline from cold */ });
}

document.documentElement.lang = LANG;
$('title').textContent = TEXT.title;
$('signin-title').textContent = TEXT.signInTitle;
$('signin-text').textContent = TEXT.signInText;
$('signin').textContent = TEXT.signIn;
$('add-open').setAttribute('aria-label', TEXT.addItem);
$('select-toggle').textContent = TEXT.select;
$('sort-toggle').textContent = TEXT.sort;
$('az').textContent = TEXT.az;
$('sel-cancel').setAttribute('aria-label', TEXT.cancel);
$('sel-all').textContent = TEXT.selectAll;
$('sel-date').textContent = TEXT.setDate;
$('sel-category').textContent = TEXT.setCategory;
$('sel-bought').textContent = TEXT.setBought;
$('sel-delete').textContent = TEXT.setDelete;
const cats = categoryScreen(LANG, { onChange: () => { loadCategories().then(() => { save(); sync(); }); } });
const account = accountScreen(LANG, { onCategories: () => cats.open(), onLanguage: (lang) => useLanguage(lang), onGone: (why) => {
  if (why === 'signout') { leave(); return; }
  state = { server: emptyList(), categories: [], queue: [], synced: false, owner: '' };
  localStorage.removeItem(STORE);
  location.href = '/';
} });
$('account-open').textContent = '👤';
$('account-open').setAttribute('aria-label', TEXT.account);
$('account-open').addEventListener('click', () => account.open());

// An invite link joins the household once the person is signed in.
const code = inviteCode(location.pathname);
if (code) {
  redeem(code, LANG).then((r) => {
    if (r.signIn) { location.href = loginURL(location.pathname); return; }
    toast(r.message);
    history.replaceState(null, '', '/');
    sync();
  });
}
render();
sync();
