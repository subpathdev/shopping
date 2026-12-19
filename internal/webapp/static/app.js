import {
  badOperation, categoriesFromWire, emptyList, fromWire, inTab, limit, MAX_OPS, neighbour, newOp, settle, shown, tabs, today,
  TODAY, unknownCategories, validateDate, validateName, validateQuantity, view, ownerKey, pickLanguage, reconcile, showable, signedOut,
} from './state.js';
import { TEXT as ALL_TEXT } from './texts.js';
import { categoryScreen } from './categories.js';
import { accountScreen, inviteCode, loginURL, redeem } from './account.js';

const STORE = 'shopping.v2';
const TAB_STORE = 'shopping.tab';
const POLL_MS = 30000;
const RETRY_MS = [3000, 10000, 30000, 60000];
const LANG_STORE = 'shopping.lang';
const stored = (k) => { try { return localStorage.getItem(k) || ''; } catch { return ''; } };
// The language is the member's own (kept here from /api/v1/me, so the start
// without signal has it), else the phone's, else German; the server falls
// back to its own default (de) for a language it has no category names in.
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
  const signedIn = showable(state, needsLogin);
  document.body.classList.toggle('signed-out', needsLogin);
  if (!signedIn) {
    // Nothing of the list may show: no items, counts, names or tabs.
    for (const id of ['open', 'tabs', 'bought']) $(id).replaceChildren();
    $('bought-section').hidden = true;
    renderStatus();
    return;
  }
  const list = view(state.server, state.queue, state.categories);
  const day = today();
  const lim = limit(filter, day);
  const dayOpen = list.open.filter((i) => lim === '' || i.buyOn === '' || i.buyOn <= lim);
  const tabList = tabs(state.categories, dayOpen);
  if (!tabList.some((t) => t.key === tab)) tab = 'all';

  renderDays();
  renderTabs(tabList, list);
  renderOpen(list, day);
  renderBought(list);
  renderCategorySelect();
  renderStatus();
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
    const b = el('button', t.count === 0 ? 'zero' : '');
    b.type = 'button';
    b.setAttribute('role', 'tab');
    b.setAttribute('aria-selected', String(t.key === tab));
    b.append(el('span', 'label', label(t)), el('span', 'n', String(t.count)));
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
  if (groups.length === 0) {
    const empty = !state.synced ? TEXT.noList : hidden > 0 || tab !== 'all' ? TEXT.nothingHere : TEXT.nothing;
    open.append(el('p', 'empty', empty));
  }
  for (const g of groups) {
    const section = el('section', 'group');
    // On a category tab the tab says it already.
    if (tab === 'all') section.append(el('h2', '', g.category));
    const ul = el('ul');
    for (const it of g.items) ul.append(openRow(it));
    section.append(ul);
    open.append(section);
  }
  if (hidden > 0) {
    const p = el('p', 'later', `${TEXT.later(hidden)} `);
    const b = el('button', '', TEXT.showAll);
    b.type = 'button';
    b.addEventListener('click', () => setFilter({ mode: 'all', date: '' }));
    p.append(b);
    open.append(p);
  }
}

function openRow(it) {
  const li = el('li');
  const tick = el('button', 'tick');
  tick.type = 'button';
  tick.setAttribute('aria-label', TEXT.tick(it.name));
  tick.append(el('span', 'box'), el('span', 'name', it.name));
  const meta = el('span', 'meta');
  if (it.private) meta.append(Object.assign(el('span', 'lock', '🔒'), { title: TEXT.privateMark }));
  if (it.quantity) meta.append(el('span', 'qty', it.quantity));
  if (it.buyOn) meta.append(el('span', it.overdue ? 'date overdue' : 'date', showDate(it.buyOn)));
  if (meta.childNodes.length > 0) tick.append(meta);
  tick.addEventListener('click', () => {
    push('check', { names: [it.name] });
    toast(TEXT.boughtOne(it.name), { label: TEXT.undo, run: () => push('uncheck', { names: [it.name] }) });
  });
  const del = el('button', 'del', '×');
  del.type = 'button';
  del.setAttribute('aria-label', TEXT.remove(it.name));
  del.addEventListener('click', () => {
    push('remove', { names: [it.name] });
    toast(TEXT.removedOne(it.name), {
      label: TEXT.undo,
      run: () => push('add', { items: [{ name: it.name, quantity: it.quantity, category: it.categoryId === null ? '' : String(it.categoryId), buy_on: it.buyOn, private: it.private }] }),
    });
  });
  li.append(tick, del);
  return li;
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

function renderCategorySelect() {
  const sel = $('category');
  const keep = sel.value;
  sel.replaceChildren(Object.assign(el('option', '', TEXT.noCategory), { value: '' }),
    ...state.categories.map((c) => Object.assign(el('option', '', c.name), { value: String(c.id) })));
  sel.value = [...sel.options].some((o) => o.value === keep) ? keep : '';
}

function renderStatus() {
  const b = $('status');
  const n = state.queue.length;
  b.classList.toggle('pending', n > 0);
  if (n > 0) b.textContent = TEXT.toSync(n);
  else if (!state.synced) b.textContent = TEXT.notSynced;
  else b.textContent = lastSync ? `${TEXT.synced} ${lastSync.toLocaleTimeString(LANG, { hour: '2-digit', minute: '2-digit' })}` : TEXT.synced;
  if (needsLogin) b.textContent = TEXT.signIn;
  b.title = TEXT.syncNow;
}

async function loadCategories() {
  const res = await fetch(`/api/v1/categories?language=${LANG}`, { cache: 'no-store' });
  if (res.ok) state.categories = categoriesFromWire(await res.json());
}

// leave is what a 401, or signing out, does: the list and the categories are
// wiped from the phone at once and only the sign-in screen is left. The
// queue stays, unseen, and is sent after the next sign-in (if it is the same
// account); caches of the service worker never held API data, and any that
// did are emptied.
function leave() {
  state = signedOut(state);
  needsLogin = true;
  ownerChecked = false;
  save();
  render();
  if (globalThis.caches) {
    caches.keys().then((keys) => Promise.all(keys.map(async (k) => {
      const c = await caches.open(k);
      for (const r of await c.keys()) if (new URL(r.url).pathname.startsWith('/api/')) await c.delete(r);
    }))).catch(() => { /* nothing to clean */ });
  }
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
  useLanguage(me.language || '');
  const r = reconcile(state, ownerKey(me));
  state = r.state;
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
main.addEventListener('touchstart', (e) => { touch = { x: e.touches[0].clientX, y: e.touches[0].clientY }; }, { passive: true });
main.addEventListener('touchend', (e) => {
  if (!touch) return;
  const dx = e.changedTouches[0].clientX - touch.x;
  const dy = e.changedTouches[0].clientY - touch.y;
  touch = null;
  if (Math.abs(dx) > 70 && Math.abs(dx) > 2 * Math.abs(dy)) setTab(neighbour(currentTabs, tab, dx < 0 ? 1 : -1));
}, { passive: true });

// Adding
$('toggle').addEventListener('click', () => {
  const more = $('more');
  more.hidden = !more.hidden;
  $('toggle').setAttribute('aria-expanded', String(!more.hidden));
  // On a category tab new items start in that category.
  if (!more.hidden && /^\d+$/.test(tab)) $('category').value = tab;
});
$('add').addEventListener('submit', (e) => {
  e.preventDefault();
  const f = e.target;
  const problem = [validateName(f.name.value), validateQuantity(f.quantity.value), validateDate(f.buy_on.value)].find((p) => p !== '');
  if (problem) {
    toast({ name_empty: TEXT.enterName, name_long: TEXT.nameLong, qty_long: TEXT.qtyLong, date_bad: TEXT.badDate }[problem]);
    return;
  }
  const category = f.category.value || (/^\d+$/.test(tab) && $('more').hidden ? tab : '');
  push('add', { items: [{ name: f.name.value, quantity: f.quantity.value, category, buy_on: f.buy_on.value, private: f.private.checked }] });
  f.name.value = '';
  f.quantity.value = '';
  f.buy_on.value = '';
  f.private.checked = false;
  f.name.focus();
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
  navigator.serviceWorker.register('/sw.js').catch(() => { /* the app works without it, only not offline from cold */ });
}

document.documentElement.lang = LANG;
$('private-text').textContent = TEXT.private;
$('title').textContent = TEXT.title;
$('signin-title').textContent = TEXT.signInTitle;
$('signin-text').textContent = TEXT.signInText;
$('signin').textContent = TEXT.signIn;
if (LANG === 'en') {
  $('name').placeholder = 'Add an item';
  $('quantity').placeholder = 'Quantity';
  $('toggle').setAttribute('aria-label', 'More');
}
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
