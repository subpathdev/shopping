import {
  badOperation, categoriesFromWire, choices, emptyList, fromWire, groups, MAX_OPS, newOp, settle, today, unknownCategories,
  validateDate, validateName, validateQuantity, view,
} from './state.js';

const STORE = 'shopping.v2';
const RETRY_MS = [3000, 10000, 30000, 60000];
// The names of the categories come in the language of the phone; the server
// falls back to its own for a language it has no names in.
const LANG = encodeURIComponent((navigator.language || 'de').split('-')[0].toLowerCase());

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
let syncing = false;
let retry = 0;
let retryTimer = null;
let lastSync = null;

function load() {
  try {
    const s = JSON.parse(localStorage.getItem(STORE));
    if (s && s.server && Array.isArray(s.queue) && Array.isArray(s.categories)) return s;
  } catch { /* a broken copy is as good as none */ }
  return { server: emptyList(), categories: [], queue: [], synced: false };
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
function toast(msg) {
  const t = $('toast');
  t.textContent = msg;
  t.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove('show'), 5000);
}

const dateFormat = new Intl.DateTimeFormat(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
function showDate(iso) {
  const [y, m, d] = iso.split('-').map(Number);
  return dateFormat.format(new Date(y, m - 1, d));
}

function render() {
  const list = view(state.server, state.queue, state.categories);
  const open = $('open');
  open.replaceChildren();
  const gs = groups(list, today());
  if (gs.length === 0) {
    open.append(el('p', 'empty', state.synced ? 'Nothing to buy.' : 'No list yet. Connect once to load it.'));
  }
  for (const g of gs) {
    const section = el('section', 'group');
    section.append(el('h2', '', g.category));
    const ul = el('ul');
    for (const it of g.items) ul.append(openRow(it));
    section.append(ul);
    open.append(section);
  }
  const bought = $('bought');
  bought.replaceChildren(...list.bought.map(boughtRow));
  $('bought-section').hidden = list.bought.length === 0;
  $('categories').replaceChildren(...choices(state.categories).map((c) => Object.assign(el('option'), { value: c })));
  renderStatus();
}

function detail(tick, it) {
  if (it.buyOn) tick.append(el('span', it.overdue ? 'date overdue' : 'date', showDate(it.buyOn)));
  if (it.quantity) tick.append(el('span', 'qty', it.quantity));
}

function openRow(it) {
  const li = el('li');
  const tick = el('button', 'tick');
  tick.type = 'button';
  tick.setAttribute('aria-label', `Bought: ${it.name}`);
  tick.append(el('span', 'box'), el('span', 'name', it.name));
  detail(tick, it);
  tick.addEventListener('click', () => push('check', { names: [it.name] }));
  const del = el('button', 'del', '×');
  del.type = 'button';
  del.setAttribute('aria-label', `Remove ${it.name}`);
  del.addEventListener('click', () => push('remove', { names: [it.name] }));
  li.append(tick, del);
  return li;
}

// A bought item can be put back on the list with a tap, for a tap by mistake.
function boughtRow(it) {
  const li = el('li');
  const again = el('button', 'tick');
  again.type = 'button';
  again.setAttribute('aria-label', `Put back on the list: ${it.name}`);
  again.append(el('span', 'box'), el('span', 'name', it.name));
  if (it.quantity) again.append(el('span', 'qty', it.quantity));
  again.addEventListener('click', () => push('add', {
    items: [{ name: it.name, quantity: it.quantity, category: it.categoryId === null ? '' : String(it.categoryId), buy_on: it.buyOn }],
  }));
  li.append(again);
  return li;
}

function renderStatus() {
  const b = $('status');
  const n = state.queue.length;
  b.classList.toggle('pending', n > 0);
  if (n > 0) b.textContent = `${n} to sync`;
  else if (!state.synced) b.textContent = 'Not synced yet';
  else b.textContent = lastSync ? `Synced ${lastSync.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}` : 'Synced';
  b.title = 'Tap to sync now';
}

async function loadCategories() {
  const res = await fetch(`/api/v1/categories?language=${LANG}`, { cache: 'no-store' });
  if (res.ok) state.categories = categoriesFromWire(await res.json());
}

// sync sends the queue (or just asks for the list if it is empty) and takes
// the server's list back. Without signal it keeps the queue and tries again
// later; an operation the server refuses for good is dropped.
async function sync() {
  if (syncing) return;
  syncing = true;
  clearTimeout(retryTimer);
  try {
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
        toast(`Dropped a change the server refused: ${error.replace(/^operation \d+: /, '')}`);
        state.queue = settle(state.queue, [sent[i].id]);
        save(); render();
        syncing = false;
        return sync();
      }
    }
    if (!res.ok) throw new Error(`status ${res.status}`);
    const body = await res.json();
    if (sent.length > 0) {
      const rejected = body.results.filter((r) => r.status === 'rejected').length;
      if (rejected > 0) toast(`${rejected} change${rejected > 1 ? 's were' : ' was'} refused by the server.`);
      const unknown = unknownCategories(body.results);
      if (unknown.length > 0) toast(`Unknown category: ${unknown.join(', ')}. The item has none.`);
      state.queue = settle(state.queue, sent.map((o) => o.id));
    }
    state.server = fromWire(sent.length > 0 ? body.list : body);
    state.synced = true;
    lastSync = new Date();
    retry = 0;
    save(); render();
    syncing = false;
    // The categories change rarely: take them when there are none yet, and
    // after a change that might have used one the phone does not know.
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
let categoriesAt = 0;

$('add').addEventListener('submit', (e) => {
  e.preventDefault();
  const f = e.target;
  const problem = validateName(f.name.value) || validateQuantity(f.quantity.value) || validateDate(f.buy_on.value);
  if (problem) {
    toast(problem);
    return;
  }
  push('add', { items: [{ name: f.name.value, quantity: f.quantity.value, category: f.category.value, buy_on: f.buy_on.value }] });
  f.name.value = '';
  f.quantity.value = '';
  f.name.focus();
});
$('clear').addEventListener('click', () => push('clear', {}));
$('status').addEventListener('click', () => { retry = 0; sync(); });
window.addEventListener('online', () => { retry = 0; sync(); });
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') sync(); });

if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('/sw.js').catch(() => { /* the app works without it, only not offline from cold */ });
}

render();
sync();
