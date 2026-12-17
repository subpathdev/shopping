// The pure part of the app: the list, the queue of operations, and how a
// queue changes a list the way the server will. No DOM, no network, so it can
// be tested alone (state.test.js).

export const MAX_OPS = 100;
export const NO_CATEGORY = 'No category yet';

// A list is { open: [item], bought: [item], noCategory: text }, an item
// { name, quantity, category, categoryId, buyOn }: category is the display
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

// validateName gives the reason a name is refused by the server, or ''.
export function validateName(name) {
  const n = clean(name);
  if (n === '') return 'Enter a name.';
  if ([...n].length > 100) return 'The name is too long.';
  return '';
}

export function validateQuantity(q) {
  return [...clean(q)].length > 40 ? 'The quantity is too long.' : '';
}

export function validateDate(d) {
  return d === '' || isDate(d) ? '' : 'The date must be YYYY-MM-DD.';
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
        const existing = next.open.find((o) => key(o.name) === key(name));
        if (existing) {
          if (quantity) existing.quantity = quantity;
          if (cat) Object.assign(existing, { category: cat.name, categoryId: cat.id });
          if (it.buy_on) existing.buyOn = it.buy_on;
          continue;
        }
        next.open.push({ name, quantity, category: cat ? cat.name : '', categoryId: cat ? cat.id : null, buyOn: it.buy_on || '' });
      }
      break;
    case 'check':
      for (const n of op.names || []) {
        const i = next.open.findIndex((o) => key(o.name) === key(n));
        if (i >= 0) next.bought.push(next.open.splice(i, 1)[0]);
      }
      break;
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

// groups lists the open items by category in the order of the category IDs,
// the items without one last; inside a group by buy-on date, the undated last.
export function groups(list, day = today()) {
  const out = [];
  for (const it of list.open) {
    let g = out.find((x) => x.categoryId === it.categoryId);
    if (!g) {
      g = { categoryId: it.categoryId, category: it.categoryId === null ? list.noCategory : it.category, items: [] };
      out.push(g);
    }
    g.items.push({ ...it, overdue: it.buyOn !== '' && it.buyOn < day });
  }
  out.sort((a, b) => (a.categoryId ?? Infinity) - (b.categoryId ?? Infinity));
  for (const g of out) g.items.sort((a, b) => (a.buyOn || '9999-99-99').localeCompare(b.buyOn || '9999-99-99'));
  return out;
}

// choices are the names and aliases to offer when typing a category.
export function choices(categories) {
  return categories.flatMap((c) => [c.name, ...c.aliases]);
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
