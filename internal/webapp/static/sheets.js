// The two sheets of the list: the one for adding items (it stays open, so
// several can be entered in a row with the same settings) and the small one
// that picks a date or a category for the selected items. They draw
// themselves and call back; the list, the queue and the sync stay in app.js.
import { addDays, chunks, parseNames, validateDate, validateName, validateQuantity } from './state.js';

const LAST_CATEGORY = 'shopping.lastCategory';
const LAST_DATE = 'shopping.lastDate';
const MAX_ITEMS = 50; // per add operation, as on the server

export const TEXT = {
  de: {
    title: 'Artikel hinzufügen', done: 'Fertig', name: 'Artikel', namePlaceholder: 'Artikel (mehrere: Zeilen oder Kommas)', qty: 'Menge',
    category: 'Kategorie', noCategory: 'Keine Kategorie', today: 'Heute', tomorrow: 'Morgen', pick: 'Datum', none: 'Egal', private: 'Nur für mich',
    add: 'Hinzufügen', added: (n, names) => (n === 1 ? `Hinzugefügt: ${names[0]}` : `${n} hinzugefügt: ${names.join(', ')}`),
    several: 'Mehrere Artikel: Die Menge gilt nur für einen einzelnen.', enterName: 'Name eingeben.', nameLong: (n) => `Zu lang: ${n}`,
    qtyLong: 'Die Menge ist zu lang.', badDate: 'Das Datum muss JJJJ-MM-TT sein.', cancel: 'Abbrechen', date: 'Datum', day: 'Kaufen am',
  },
  en: {
    title: 'Add items', done: 'Done', name: 'Item', namePlaceholder: 'Item (several: lines or commas)', qty: 'Quantity',
    category: 'Category', noCategory: 'No category', today: 'Today', tomorrow: 'Tomorrow', pick: 'Date', none: 'Any day', private: 'Only for me',
    add: 'Add', added: (n, names) => (n === 1 ? `Added: ${names[0]}` : `${n} added: ${names.join(', ')}`),
    several: 'Several items: the quantity only applies to a single one.', enterName: 'Enter a name.', nameLong: (n) => `Too long: ${n}`,
    qtyLong: 'The quantity is too long.', badDate: 'The date must be YYYY-MM-DD.', cancel: 'Cancel', date: 'Date', day: 'Buy on',
  },
};

const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
};

function remember(key, value) {
  try { localStorage.setItem(key, value); } catch { /* fine */ }
}
function recall(key) {
  try { return localStorage.getItem(key) || ''; } catch { return ''; }
}

// defaults gives what a freshly opened add sheet starts with: the category of
// the open tab (else the last one used), the day of the day filter (else the
// last one used, if it is not past). Pure, so it can be tested.
export function defaults({ tab, filter, today, categories, lastCategory, lastDate }) {
  const known = (id) => categories.some((c) => String(c.id) === String(id));
  let category = '';
  if (/^\d+$/.test(tab) && known(tab)) category = tab;
  else if (known(lastCategory)) category = String(lastCategory);
  let date = '';
  if (filter.mode === 'today') date = today;
  else if (filter.mode === 'tomorrow') date = addDays(today, 1);
  else if (filter.mode === 'date' && filter.date) date = filter.date;
  else if (lastDate && lastDate >= today) date = lastDate;
  return { category, date };
}

// items turns what was typed into the items to add, or a code for what is
// wrong. All of them get the same category, date and private flag; the
// quantity only goes to a single item.
export function items(form) {
  const names = parseNames(form.name);
  if (names.length === 0) return { problem: 'enterName' };
  const long = names.find((n) => validateName(n) !== '');
  if (long !== undefined) return { problem: 'nameLong', name: long };
  if (names.length === 1 && validateQuantity(form.quantity) !== '') return { problem: 'qtyLong' };
  if (validateDate(form.date) !== '') return { problem: 'badDate' };
  return {
    names,
    items: names.map((name) => ({
      name, quantity: names.length === 1 ? form.quantity : '', category: form.category, buy_on: form.date, private: form.private,
    })),
  };
}

// fitToKeyboard makes a sheet no taller than the room above the on-screen
// keyboard and keeps it sitting on the keyboard: with the visual viewport
// smaller than the layout viewport (Chrome that does not resize the page for
// the keyboard) its bottom edge is moved up by the difference.
export function fitToKeyboard(dlg) {
  const vv = window.visualViewport;
  const fit = () => {
    if (!dlg.open) return;
    const h = vv ? vv.height : window.innerHeight;
    const inset = vv ? Math.max(0, window.innerHeight - vv.height - vv.offsetTop) : 0;
    dlg.style.setProperty('--sheet-max', `${Math.floor(h)}px`);
    dlg.style.marginBottom = `${Math.round(inset)}px`;
  };
  if (vv) {
    vv.addEventListener('resize', fit);
    vv.addEventListener('scroll', fit);
  }
  window.addEventListener('resize', fit);
  dlg.addEventListener('toggle', fit);
  new MutationObserver(fit).observe(dlg, { attributes: true, attributeFilter: ['open'] });
}

// addSheet builds the dialog. ctx() says what the list shows right now;
// onAdd(items) queues them (at most 50 at a time).
export function addSheet(lang, { ctx, onAdd }) {
  const t = TEXT[lang];
  const dlg = el('dialog', 'sheet');
  dlg.id = 'add-sheet';
  dlg.setAttribute('aria-label', t.title);

  const form = el('form');
  form.autocomplete = 'off';
  const head = el('div', 'sheet-head');
  head.append(el('h2', '', t.title));
  const done = el('button', 'text', t.done);
  done.type = 'button';
  head.append(done);

  const nameLabel = el('label', 'sr', t.name);
  nameLabel.htmlFor = 'add-name';
  const name = el('textarea');
  name.id = 'add-name';
  name.rows = 2;
  name.placeholder = t.namePlaceholder;
  name.setAttribute('enterkeyhint', 'done');
  name.maxLength = 5000;
  const hint = el('p', 'hint', t.several);
  hint.hidden = true;

  const qtyLabel = el('label', 'sr', t.qty);
  qtyLabel.htmlFor = 'add-qty';
  const qty = el('input');
  qty.id = 'add-qty';
  qty.placeholder = t.qty;
  qty.maxLength = 40;
  const catLabel = el('label', 'sr', t.category);
  catLabel.htmlFor = 'add-cat';
  const cat = el('select');
  cat.id = 'add-cat';
  const row = el('div', 'row');
  row.append(qty, cat);

  const days = el('div', 'chips');
  days.setAttribute('role', 'group');
  days.setAttribute('aria-label', t.day);
  const chip = (key, label) => {
    const b = el('button', 'chip', label);
    b.type = 'button';
    b.dataset.d = key;
    return b;
  };
  const cToday = chip('today', t.today);
  const cTomorrow = chip('tomorrow', t.tomorrow);
  const cPick = chip('pick', t.pick);
  const cNone = chip('none', t.none);
  days.append(cToday, cTomorrow, cPick, cNone);
  const picker = el('input');
  picker.type = 'date';
  picker.className = 'sr';
  picker.tabIndex = -1;
  picker.setAttribute('aria-label', t.date);

  const priv = el('input');
  priv.type = 'checkbox';
  priv.id = 'add-private';
  const privLabel = el('label', 'check');
  privLabel.append(priv, el('span', '', t.private));

  const status = el('p', 'status');
  status.setAttribute('role', 'status');
  status.setAttribute('aria-live', 'polite');
  const submit = el('button', 'primary', t.add);
  submit.type = 'submit';

  // The middle scrolls; the head (Done) and the foot (Add) always stay in view.
  const body = el('div', 'sheet-body');
  body.append(nameLabel, name, hint, qtyLabel, catLabel, row, days, picker, privLabel);
  const foot = el('div', 'sheet-foot');
  foot.append(status, submit);
  form.append(head, body, foot);
  dlg.append(form);
  document.body.append(dlg);
  fitToKeyboard(dlg);
  // A field that gets focus (the keyboard opens) is scrolled into the visible part.
  form.addEventListener('focusin', (e) => {
    const f = e.target;
    setTimeout(() => f.scrollIntoView?.({ block: 'nearest' }), 250);
  });

  let date = '';
  const dayOf = (d) => new Intl.DateTimeFormat(lang, { weekday: 'short', day: 'numeric', month: 'short' }).format(new Date(`${d}T00:00:00`));

  function paintDays() {
    const { today } = ctx();
    const tomorrow = addDays(today, 1);
    cToday.setAttribute('aria-pressed', String(date === today));
    cTomorrow.setAttribute('aria-pressed', String(date === tomorrow));
    const other = date !== '' && date !== today && date !== tomorrow;
    cPick.setAttribute('aria-pressed', String(other));
    cPick.textContent = other ? dayOf(date) : t.pick;
    cNone.setAttribute('aria-pressed', String(date === ''));
  }

  function fillCategories(keep) {
    const c = ctx();
    cat.replaceChildren(Object.assign(el('option', '', t.noCategory), { value: '' }),
      ...c.categories.map((x) => Object.assign(el('option', '', x.name), { value: String(x.id) })));
    cat.value = keep;
  }

  days.addEventListener('click', (e) => {
    const b = e.target.closest('button');
    if (!b) return;
    const { today } = ctx();
    if (b.dataset.d === 'today') date = today;
    else if (b.dataset.d === 'tomorrow') date = addDays(today, 1);
    else if (b.dataset.d === 'none') date = '';
    else {
      picker.value = date || today;
      if (picker.showPicker) picker.showPicker(); else picker.click();
      return;
    }
    paintDays();
  });
  picker.addEventListener('change', () => {
    if (picker.value) date = picker.value;
    paintDays();
  });
  name.addEventListener('input', () => { hint.hidden = parseNames(name.value).length < 2; });
  // Enter adds; a new line is for pasting (or Shift+Enter). Phone keyboards
  // often send no usable keydown, so the line break itself is caught, too.
  name.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      form.requestSubmit();
    }
  });
  name.addEventListener('beforeinput', (e) => {
    if (e.inputType === 'insertLineBreak') {
      e.preventDefault();
      form.requestSubmit();
    }
  });
  // Enter in the quantity field adds as well (a form with a button does that by itself).
  done.addEventListener('click', () => dlg.close());

  form.addEventListener('submit', (e) => {
    e.preventDefault();
    const r = items({ name: name.value, quantity: qty.value, category: cat.value, date, private: priv.checked });
    if (r.problem) {
      status.textContent = { enterName: t.enterName, nameLong: t.nameLong(r.name), qtyLong: t.qtyLong, badDate: t.badDate }[r.problem];
      status.className = 'status bad';
      name.focus();
      return;
    }
    for (const part of chunks(r.items, MAX_ITEMS)) onAdd(part);
    remember(LAST_CATEGORY, cat.value);
    remember(LAST_DATE, date);
    // Category, day and the private flag stay for the next item; name and quantity go.
    status.textContent = t.added(r.names.length, r.names);
    status.className = 'status';
    name.value = '';
    qty.value = '';
    hint.hidden = true;
    name.focus();
  });

  return {
    open() {
      const c = ctx();
      const d = defaults({ ...c, lastCategory: recall(LAST_CATEGORY), lastDate: recall(LAST_DATE) });
      fillCategories(d.category);
      date = d.date;
      priv.checked = false;
      name.value = '';
      qty.value = '';
      hint.hidden = true;
      status.textContent = '';
      status.className = 'status';
      paintDays();
      dlg.showModal();
      name.focus();
    },
    refresh() { if (dlg.open) fillCategories(cat.value); },
    element: dlg,
  };
}

export const PICK_TEXT = {
  de: { date: 'Datum setzen', category: 'Kategorie setzen', today: 'Heute', tomorrow: 'Morgen', pick: 'Datum wählen', none: 'Kein Datum', noCategory: 'Keine Kategorie', cancel: 'Abbrechen' },
  en: { date: 'Set date', category: 'Set category', today: 'Today', tomorrow: 'Tomorrow', pick: 'Pick a date', none: 'No date', noCategory: 'No category', cancel: 'Cancel' },
};

// pickSheet is the small sheet for the selected items: pick('date' | 'category')
// asks and resolves with { buy_on } or { category } (empty clears), or null.
export function pickSheet(lang, { ctx }) {
  const t = PICK_TEXT[lang];
  const dlg = el('dialog', 'sheet');
  dlg.id = 'pick-sheet';
  document.body.append(dlg);
  fitToKeyboard(dlg);
  let settle = null;
  const close = (value) => {
    const s = settle;
    settle = null;
    if (dlg.open) dlg.close();
    if (s) s(value);
  };
  dlg.addEventListener('cancel', () => close(null));
  dlg.addEventListener('click', (e) => { if (e.target === dlg) close(null); });

  const choice = (label, value) => {
    const b = el('button', 'choice', label);
    b.type = 'button';
    b.addEventListener('click', () => close(value));
    return b;
  };
  const cancel = () => {
    const b = el('button', 'text', t.cancel);
    b.type = 'button';
    b.addEventListener('click', () => close(null));
    return b;
  };

  return {
    pick(kind) {
      const c = ctx();
      dlg.replaceChildren();
      dlg.setAttribute('aria-label', kind === 'date' ? t.date : t.category);
      dlg.append(el('h2', '', kind === 'date' ? t.date : t.category));
      const list = el('div', 'choices');
      if (kind === 'date') {
        const picker = el('input');
        picker.type = 'date';
        picker.className = 'sr';
        picker.tabIndex = -1;
        picker.addEventListener('change', () => { if (picker.value) close({ buy_on: picker.value }); });
        const pick = el('button', 'choice', t.pick);
        pick.type = 'button';
        pick.addEventListener('click', () => {
          picker.value = c.today;
          if (picker.showPicker) picker.showPicker(); else picker.click();
        });
        list.append(choice(t.today, { buy_on: c.today }), choice(t.tomorrow, { buy_on: addDays(c.today, 1) }), pick, choice(t.none, { buy_on: '' }), picker);
      } else {
        list.append(...c.categories.map((x) => choice(x.name, { category: String(x.id) })), choice(t.noCategory, { category: '' }));
      }
      dlg.append(list, cancel());
      dlg.showModal();
      return new Promise((resolve) => { settle = resolve; });
    },
  };
}
