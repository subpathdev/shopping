// The pure part of the app: the list, the queue of operations, and how a
// queue changes a list the way the server will. No DOM, no network, so it can
// be tested alone (state.test.js).

export const OTHER = 'Other';
export const MAX_OPS = 100;

// A list is { open: [{name, quantity, category}], bought: [{name, quantity}] }.
export function emptyList() {
  return { open: [], bought: [] };
}

// fromWire reads the answer of the API: open items come in groups.
export function fromWire(wire) {
  const list = emptyList();
  for (const g of wire.open || []) {
    for (const it of g.items || []) {
      list.open.push({ name: it.name, quantity: it.quantity || '', category: g.category });
    }
  }
  for (const it of wire.bought || []) {
    list.bought.push({ name: it.name, quantity: it.quantity || '' });
  }
  return list;
}

const key = (name) => name.trim().replace(/\s+/g, ' ').toLowerCase();

// validateName gives the reason a name is refused by the server, or ''.
export function validateName(name) {
  const n = name.trim();
  if (n === '') return 'Enter a name.';
  if (/[()[\]]/.test(n)) return 'The name must not contain ( ) [ ]; put an amount in Qty.';
  if ([...n].length > 100) return 'The name is too long.';
  return '';
}

export function validateQuantity(q) {
  if (/[()[\]]/.test(q)) return 'The quantity must not contain ( ) [ ].';
  if ([...q.trim()].length > 40) return 'The quantity is too long.';
  return '';
}

const clean = (s) => s.trim().replace(/\s+/g, ' ');

// applyOp returns the list after one operation. The app only queues exact
// names, so a name here means exactly that item (ignoring case), where the
// server would also accept a part of one.
export function applyOp(list, op) {
  const next = { open: list.open.map((i) => ({ ...i })), bought: list.bought.map((i) => ({ ...i })) };
  switch (op.type) {
    case 'add':
      for (const it of op.items || []) {
        const name = clean(it.name);
        const quantity = clean(it.quantity || '');
        const existing = next.open.find((o) => key(o.name) === key(name));
        if (existing) {
          if (quantity) existing.quantity = quantity;
          continue;
        }
        const wanted = clean(it.category || '') || OTHER;
        const known = next.open.find((o) => key(o.category) === key(wanted));
        next.open.push({ name, quantity, category: known ? known.category : wanted });
      }
      break;
    case 'check':
      for (const n of op.names || []) {
        const i = next.open.findIndex((o) => key(o.name) === key(n));
        if (i >= 0) {
          const [it] = next.open.splice(i, 1);
          next.bought.push({ name: it.name, quantity: it.quantity });
        }
      }
      break;
    case 'remove':
      for (const n of op.names || []) {
        next.open = next.open.filter((o) => key(o.name) !== key(n));
        next.bought = next.bought.filter((o) => key(o.name) !== key(n));
      }
      break;
    case 'clear':
      next.bought = [];
      break;
  }
  return next;
}

// view is what the person sees: the last list from the server with every
// queued operation on top, so a tap shows at once and survives being offline.
export function view(server, queue) {
  return queue.reduce(applyOp, server);
}

// groups lists the open items by category, in the order the categories first
// appear.
export function groups(list) {
  const out = [];
  for (const it of list.open) {
    let g = out.find((x) => key(x.category) === key(it.category));
    if (!g) out.push((g = { category: it.category, items: [] }));
    g.items.push(it);
  }
  return out;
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
