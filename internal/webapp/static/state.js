// The pure part of the app: the list, the queue of operations, and how a
// queue changes a list the way the server will. No DOM, no network, so it can
// be tested alone (state.test.js).

export const MAX_OPS = 100;
export const NO_CATEGORY = 'No category yet';

// A list is { open: [item], bought: [item], noCategory: text }, an item
// { name, quantity, category, categoryId, buyOn, addedBy, boughtBy, private }: category is the display
// name, categoryId a number or null, buyOn 'YYYY-MM-DD' or ''. The categories
// are [{ id, name, aliases }].
export function emptyList() {
  return { open: [], bought: [], noCategory: NO_CATEGORY };
}

function item(it, group) {
  const id = it.category_id ?? group?.category_id ?? null;
  return {
    name: it.name,
    quantity: it.quantity || '',
    category: id === null ? '' : it.category || group?.category || '',
    categoryId: id,
    buyOn: it.buy_on || '',
    addedBy: it.added_by || '',
    boughtBy: it.bought_by || '',
    private: it.private === true,
  };
}

// fromWire reads the answer of the API: open items come in groups.
export function fromWire(wire) {
  const list = emptyList();
  for (const g of wire.open || []) {
    if (g.category_id === undefined || g.category_id === null) list.noCategory = g.category;
    for (const it of g.items || []) list.open.push(item(it, g));
  }
  for (const it of wire.bought || []) list.bought.push(item(it));
  return list;
}

export function categoriesFromWire(wire) {
  return (wire.categories || []).map((c) => ({ id: c.id, name: c.name, aliases: c.aliases || [] }));
}

const clean = (s) => (s || '').trim().replace(/\s+/g, ' ');
const key = (s) => clean(s).toLowerCase();

// resolve finds the category a person typed: an ID, a name or an alias (of the
// language the categories were loaded in). The server knows more languages and
// has the last word; null is "none or not known here".
export function resolve(categories, text) {
  const t = key(text);
  if (t === '') return null;
  return categories.find((c) => String(c.id) === t || key(c.name) === t || c.aliases.some((a) => key(a) === t)) || null;
}

const isDate = (s) => /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(Date.parse(`${s}T00:00:00Z`)) && new Date(`${s}T00:00:00Z`).toISOString().startsWith(s);

// validateName gives a code for why the server would refuse a name, or ''.
export function validateName(name) {
  const n = clean(name);
  if (n === '') return 'name_empty';
  if ([...n].length > 100) return 'name_long';
  return '';
}

export function validateQuantity(q) {
  return [...clean(q)].length > 40 ? 'qty_long' : '';
}

export function validateDate(d) {
  return d === '' || isDate(d) ? '' : 'date_bad';
}

const sameCategory = (a, b) => a.categoryId !== null && a.categoryId === b.categoryId;

// applyOp returns the list after one operation. The app only queues exact
// names, so a name here means exactly that item (ignoring case), where the
// server would also accept a part of one.
export function applyOp(list, op, categories = []) {
  const next = { ...list, open: list.open.map((i) => ({ ...i })), bought: list.bought.map((i) => ({ ...i })) };
  switch (op.type) {
    case 'add':
      for (const it of op.items || []) {
        const name = clean(it.name);
        const quantity = clean(it.quantity);
        const cat = resolve(categories, it.category);
        const existing = next.open.find((o) => key(o.name) === key(name) && o.private === (it.private === true));
        if (existing) {
          if (quantity) existing.quantity = quantity;
          if (cat) Object.assign(existing, { category: cat.name, categoryId: cat.id });
          if (it.buy_on) existing.buyOn = it.buy_on;
          continue;
        }
        next.open.push({
          name, quantity, category: cat ? cat.name : '', categoryId: cat ? cat.id : null, buyOn: it.buy_on || '',
          addedBy: '', boughtBy: '', private: it.private === true,
        });
      }
      break;
    case 'check':
      for (const n of op.names || []) {
        const i = next.open.findIndex((o) => key(o.name) === key(n));
        if (i >= 0) next.bought.push(next.open.splice(i, 1)[0]);
      }
      break;
    case 'uncheck':
      // The last one bought of a name comes back, unless the name is open.
      for (const n of op.names || []) {
        if (next.open.some((o) => key(o.name) === key(n))) continue;
        let i = -1;
        next.bought.forEach((b, j) => { if (key(b.name) === key(n)) i = j; });
        if (i >= 0) next.open.push(next.bought.splice(i, 1)[0]);
      }
      break;
    case 'update': {
      // The fields that are present are set on the open items the names mean;
      // an empty one clears. An unknown category leaves the item as it is, the
      // way the server refuses it.
      const ch = op.changes || {};
      const cat = 'category' in ch ? resolve(categories, ch.category) : null;
      const skip = 'category' in ch && clean(ch.category) !== '' && cat === null;
      for (const n of op.names || []) {
        for (const o of next.open) {
          if (key(o.name) !== key(n) || skip) continue;
          if ('category' in ch) Object.assign(o, cat ? { category: cat.name, categoryId: cat.id } : { category: '', categoryId: null });
          if ('buy_on' in ch) o.buyOn = ch.buy_on || '';
          if ('quantity' in ch) o.quantity = clean(ch.quantity);
        }
      }
      break;
    }
    case 'order': {
      // The named items take, in the new order, the places they hold now, so
      // every other item stays where it is.
      const idx = [];
      for (const n of op.names || []) {
        const i = next.open.findIndex((o) => key(o.name) === key(n));
        if (i >= 0 && !idx.includes(i)) idx.push(i);
      }
      const moved = idx.map((i) => next.open[i]);
      idx.sort((a, b) => a - b).forEach((slot, k) => { next.open[slot] = moved[k]; });
      break;
    }
    case 'remove':
      for (const n of op.names || []) {
        next.open = next.open.filter((o) => key(o.name) !== key(n));
        next.bought = next.bought.filter((o) => key(o.name) !== key(n));
      }
      break;
    case 'clear': {
      const cat = resolve(categories, op.category);
      next.bought = cat ? next.bought.filter((b) => !sameCategory(b, { categoryId: cat.id })) : [];
      break;
    }
  }
  return next;
}

// view is what the person sees: the last list from the server with every
// queued operation on top, so a tap shows at once and survives being offline.
export function view(server, queue, categories = []) {
  return queue.reduce((l, op) => applyOp(l, op, categories), server);
}

// today is the device's date as YYYY-MM-DD.
export function today(now = new Date()) {
  const p = (n) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

// addDays moves a YYYY-MM-DD date by n days.
export function addDays(iso, n) {
  const d = new Date(`${iso}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

// The day filter: { mode: 'today' | 'tomorrow' | 'date' | 'all', date }.
// A day shows what is due up to it, overdue included, and everything undated,
// as list_items does with on_or_before; 'all' shows everything.
export const TODAY = { mode: 'today', date: '' };

// limit is the last day the filter shows, or '' for no limit.
export function limit(filter, day = today()) {
  switch (filter.mode) {
    case 'today': return day;
    case 'tomorrow': return addDays(day, 1);
    case 'date': return filter.date;
    default: return '';
  }
}

export function dayFilter(item, lim) {
  return lim === '' || item.buyOn === '' || item.buyOn <= lim;
}

const tabOf = (item) => (item.categoryId === null ? 'none' : String(item.categoryId));

// tabs are one per category in the order of the category IDs (those the phone
// knows and those only items use), with 'all' first and 'none' last, each with
// how many open items it holds. items are the open items after the day filter.
// count is what the day filter lets through, total is all open items of the
// tab, so a tab that looks empty today still says what waits for later.
export function tabs(categories, items, allItems = items) {
  const count = (k) => (k === 'all' ? items.length : items.filter((i) => tabOf(i) === k).length);
  const total = (k) => (k === 'all' ? allItems.length : allItems.filter((i) => tabOf(i) === k).length);
  const byId = new Map(categories.map((c) => [String(c.id), c.name]));
  for (const i of items) if (i.categoryId !== null && !byId.has(String(i.categoryId))) byId.set(String(i.categoryId), i.category);
  for (const i of allItems) if (i.categoryId !== null && !byId.has(String(i.categoryId))) byId.set(String(i.categoryId), i.category);
  const ids = [...byId.keys()].sort((a, b) => Number(a) - Number(b));
  return [
    { key: 'all', count: count('all'), total: total('all') },
    ...ids.map((k) => ({ key: k, name: byId.get(k), count: count(k), total: total(k) })),
    { key: 'none', count: count('none'), total: total('none') },
  ];
}

export function inTab(item, tab) {
  return tab === 'all' || tabOf(item) === tab;
}

// shown lays out one tab: the open items due within the day filter, grouped
// by category (one group when a category tab is open), in the household's
// order inside a group, overdue marked; hidden is how many open items of the
// tab the day filter keeps out.
export function shown(list, filter, tab, day = today()) {
  const lim = limit(filter, day);
  const open = list.open.filter((i) => inTab(i, tab));
  const visible = open.filter((i) => dayFilter(i, lim));
  const out = [];
  for (const it of visible) {
    let g = out.find((x) => x.categoryId === it.categoryId);
    if (!g) {
      g = { categoryId: it.categoryId, category: it.categoryId === null ? list.noCategory : it.category, items: [] };
      out.push(g);
    }
    g.items.push({ ...it, overdue: it.buyOn !== '' && it.buyOn < day });
  }
  // Groups follow the categories; inside a group the list keeps the order of
  // the household (set by hand, new items last), not the date.
  out.sort((a, b) => (a.categoryId ?? Infinity) - (b.categoryId ?? Infinity));
  return { groups: out, hidden: open.length - visible.length };
}

// neighbour is the tab one step left or right, or the same at the ends.
export function neighbour(tabList, current, step) {
  const i = tabList.findIndex((t) => t.key === current);
  const j = Math.min(Math.max(i + step, 0), tabList.length - 1);
  return tabList[i < 0 ? 0 : j].key;
}

// newId makes an operation ID the server accepts (8 to 64 of A-Z a-z 0-9 - _).
export function newId(cryptoObj = globalThis.crypto) {
  const bytes = new Uint8Array(16);
  cryptoObj.getRandomValues(bytes);
  return 'op-' + Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

export function newOp(type, fields, id = newId()) {
  return { id, type, ...fields };
}

// settle drops the operations the server has answered from the queue; the
// ones queued meanwhile stay.
export function settle(queue, sentIds) {
  const sent = new Set(sentIds);
  return queue.filter((op) => !sent.has(op.id));
}

// badOperation reads which operation (0-based) a 400 answer names, or -1.
export function badOperation(message) {
  const m = /^operation (\d+):/.exec(message || '');
  return m ? Number(m[1]) - 1 : -1;
}

// unknownCategories lists the categories the server did not know in the
// results of a sync.
export function unknownCategories(results) {
  return (results || []).flatMap((r) => (r.added || []).map((a) => a.unknown_category).filter(Boolean));
}

// parseNames splits what was typed or pasted into names: lines, commas and
// semicolons separate them. Empty ones go, and so does a repeat of a name.
export function parseNames(text) {
  const seen = new Set();
  const out = [];
  for (const part of String(text || '').split(/[\n\r,;]+/)) {
    const n = clean(part);
    if (n === '' || seen.has(key(n))) continue;
    seen.add(key(n));
    out.push(n);
  }
  return out;
}

// chunks cuts a list into parts of at most n, as the server takes at most 50
// names or items in one operation.
export function chunks(list, n) {
  const out = [];
  for (let i = 0; i < list.length; i += n) out.push(list.slice(i, i + n));
  return out;
}

// moveName moves one name one step up (-1) or down (+1) in a list of names,
// or returns the list as it was at the ends.
export function moveName(names, name, step) {
  const i = names.indexOf(name);
  const j = i + step;
  if (i < 0 || j < 0 || j >= names.length) return names;
  const out = names.slice();
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

// sortedNames orders names alphabetically, ignoring case and accents the way
// the language does.
export function sortedNames(names, lang) {
  return names.slice().sort((a, b) => a.localeCompare(b, lang, { sensitivity: 'base' }));
}

// sameOrder reports whether two lists hold the same names in the same order.
export function sameOrder(a, b) {
  return a.length === b.length && a.every((n, i) => n === b[i]);
}

// pickLanguage chooses the language of the screen: the member's saved one
// first, then the phone's, then German. Only de and en exist.
export function pickLanguage(saved, browser) {
  if (saved === 'de' || saved === 'en') return saved;
  return String(browser || 'de').toLowerCase().startsWith('en') ? 'en' : 'de';
}

// ownerKey names the account a local copy belongs to: the subject and the
// household of /api/v1/me (0 for an account that is in none).
export function ownerKey(me) {
  return `${me.subject}|${me.household ? me.household.id : 0}`;
}

// What the phone keeps is { server, categories, queue, synced, owner }.
// signedOut is the state after the server said 401, or after signing out: the
// list and the categories are gone, so there is nothing to show to anyone. The
// queue stays (it is never displayed while signed out) and so does owner, to
// tell the same account from another one at the next sign-in.
export function signedOut(state) {
  return { ...state, server: emptyList(), categories: [], synced: false };
}

// reconcile checks a local copy against the account that is signed in now. A
// copy of another account, or of one nobody knows (made before accounts were
// recorded), is dropped; the queue of another account is dropped too, while a
// queue without a known owner is kept, as it was made by the one person who
// used this browser before.
export function reconcile(state, key) {
  if (state.owner === key) return { state, wiped: false };
  const sameUnknown = state.owner === '' || state.owner === undefined;
  return {
    state: { ...signedOut(state), queue: sameUnknown ? state.queue : [], owner: key },
    wiped: true,
  };
}

// showable says whether the list may be drawn: never while signed out, and not
// from a copy whose account is not known yet.
export function showable(state, needsLogin) {
  if (needsLogin) return false;
  return !state.synced || (state.owner !== undefined && state.owner !== '');
}

// languageOf is the language the server says the account uses: the member's
// own, else the household's. Empty only for an account with no household yet.
// Once it is not empty the phone's language plays no part.
export function languageOf(me) {
  return (me && (me.language || (me.household && me.household.default_language))) || '';
}
