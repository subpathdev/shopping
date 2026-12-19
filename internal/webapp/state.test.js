// Run with: node --test internal/webapp/state.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  addDays, applyOp, badOperation, categoriesFromWire, dayFilter, emptyList, fromWire, inTab, limit, neighbour, newId, newOp, resolve, settle, shown, tabs, today, TODAY, languageOf, ownerKey, pickLanguage, reconcile, showable, signedOut, chunks, moveName, parseNames, sameOrder, sortedNames,
  unknownCategories, validateDate, validateName, validateQuantity, view,
} from './static/state.js';

const cats = categoriesFromWire({
  categories: [
    { id: 1, name: 'Supermarkt', aliases: ['Aldi', 'Rewe'] },
    { id: 3, name: 'Möbelhaus', aliases: ['Ikea'] },
  ],
});
const item = (name, quantity = '', category = '', categoryId = null, buyOn = '', extra = {}) => ({
  name, quantity, category, categoryId, buyOn, addedBy: '', boughtBy: '', private: false, ...extra,
});
const list = (open = [], bought = []) => ({ ...emptyList(), noCategory: 'ohne Kategorie', open, bought });
const names = (items) => items.map((i) => i.name);

test('fromWire flattens the groups and keeps category and date', () => {
  const l = fromWire({
    open: [
      { category_id: 1, category: 'Supermarkt', items: [{ name: 'milk', quantity: '1 l', buy_on: '2026-12-19' }, { name: 'butter' }] },
      { category: 'ohne Kategorie', items: [{ name: 'nutmeg' }] },
    ],
    bought: [{ name: 'salt', quantity: '1 kg', category_id: 3, category: 'Möbelhaus' }],
  });
  assert.deepEqual(l.open, [item('milk', '1 l', 'Supermarkt', 1, '2026-12-19'), item('butter', '', 'Supermarkt', 1), item('nutmeg')]);
  assert.deepEqual(l.bought, [item('salt', '1 kg', 'Möbelhaus', 3)]);
  assert.equal(l.noCategory, 'ohne Kategorie');
  assert.deepEqual(fromWire({ open: [] }), emptyList());
});

test('resolve finds a category by ID, name or alias, ignoring case', () => {
  assert.equal(resolve(cats, 'supermarkt').id, 1);
  assert.equal(resolve(cats, ' ALDI ').id, 1);
  assert.equal(resolve(cats, '3').id, 3);
  assert.equal(resolve(cats, 'ikea').name, 'Möbelhaus');
  assert.equal(resolve(cats, 'Tankstelle'), null);
  assert.equal(resolve(cats, ''), null);
});

test('add: new, duplicate, quantity, category and date replaced, unknown category', () => {
  let l = applyOp(list(), { type: 'add', items: [{ name: ' Oat   milk ', quantity: '2', category: 'Aldi', buy_on: '2026-12-19' }, { name: 'salt' }, { name: 'tape', category: 'Tankstelle' }] }, cats);
  assert.deepEqual(l.open, [item('Oat milk', '2', 'Supermarkt', 1, '2026-12-19'), item('salt'), item('tape')]);
  l = applyOp(l, { type: 'add', items: [{ name: 'OAT MILK' }, { name: 'salt', category: 'Ikea', buy_on: '2026-12-22' }] }, cats);
  assert.deepEqual(l.open[0], item('Oat milk', '2', 'Supermarkt', 1, '2026-12-19'), 'nothing passed, nothing replaced');
  assert.deepEqual(l.open[1], item('salt', '', 'Möbelhaus', 3, '2026-12-22'));
  l = applyOp(l, { type: 'add', items: [{ name: 'oat milk', quantity: '3' }] }, cats);
  assert.equal(l.open[0].quantity, '3');
});

test('check keeps the fields; remove takes both sections; clear by category or all', () => {
  const l0 = list([item('milk', '1 l', 'Supermarkt', 1, '2026-12-19'), item('salt')], [item('milk'), item('lamp', '', 'Möbelhaus', 3)]);
  const l1 = applyOp(l0, { type: 'check', names: ['MILK', 'bread'] }, cats);
  assert.deepEqual(names(l1.open), ['salt']);
  assert.deepEqual(l1.bought[2], item('milk', '1 l', 'Supermarkt', 1, '2026-12-19'));
  const l2 = applyOp(l0, { type: 'remove', names: ['milk'] }, cats);
  assert.deepEqual(names(l2.open), ['salt']);
  assert.deepEqual(names(l2.bought), ['lamp']);
  assert.deepEqual(names(applyOp(l1, { type: 'clear', category: 'Ikea' }, cats).bought), ['milk', 'milk']);
  assert.deepEqual(applyOp(l1, { type: 'clear' }, cats).bought, []);
});

test('applyOp does not change its input', () => {
  const l = list([item('milk')]);
  const copy = JSON.stringify(l);
  applyOp(l, { type: 'check', names: ['milk'] }, cats);
  applyOp(l, { type: 'add', items: [{ name: 'milk', quantity: '9', category: 'Aldi' }] }, cats);
  assert.equal(JSON.stringify(l), copy);
});

test('view lays the queue over the server list, in order', () => {
  const q = [newOp('add', { items: [{ name: 'tea' }] }), newOp('check', { names: ['tea'] }), newOp('add', { items: [{ name: 'jam', category: 'Rewe' }] })];
  const v = view(list([item('milk')]), q, cats);
  assert.deepEqual(names(v.open), ['milk', 'jam']);
  assert.deepEqual(names(v.bought), ['tea']);
  assert.equal(v.open[1].categoryId, 1);
});

test('today is the device date', () => {
  assert.equal(today(new Date(2026, 11, 7, 23, 59)), '2026-12-07');
});

test('operation ids fit what the server accepts, and differ', () => {
  const a = newId();
  assert.match(a, /^[A-Za-z0-9_-]{8,64}$/);
  assert.notEqual(a, newId());
});

test('settle drops only the sent operations', () => {
  const [a, b, c] = ['x1', 'x2', 'x3'].map((id) => newOp('clear', {}, id));
  assert.deepEqual(settle([a, b, c], ['x1', 'x2']), [c]);
});

test('names, quantities and dates are checked like the server does', () => {
  assert.equal(validateName('milk (1 l)'), '', 'brackets are fine now');
  assert.equal(validateName(''), 'name_empty');
  for (const bad of ['', '  ', 'x'.repeat(101)]) assert.notEqual(validateName(bad), '', bad);
  assert.equal(validateQuantity('1 kg'), '');
  assert.notEqual(validateQuantity('1'.repeat(41)), '');
  assert.equal(validateDate(''), '');
  assert.equal(validateDate('2026-12-19'), '');
  for (const bad of ['19.12.2026', '2026-13-01', '2026-02-30', 'soon']) assert.notEqual(validateDate(bad), '', bad);
});

test('badOperation reads the index out of a 400 answer; unknownCategories out of results', () => {
  assert.equal(badOperation('operation 3: invalid input: an item needs a name'), 2);
  assert.equal(badOperation('bad request: x'), -1);
  assert.equal(badOperation(undefined), -1);
  assert.deepEqual(unknownCategories([{ added: [{ unknown_category: 'Tankstelle' }, {}] }, { matched: [] }]), ['Tankstelle']);
});

test('uncheck puts the last bought of a name back, keeps its fields, and does nothing for an open name', () => {
  const l0 = list([item('salt')], [item('milk', '1 l', 'Supermarkt', 1, '2026-12-19'), item('lamp', '', 'Möbelhaus', 3), item('milk', '2')]);
  const l1 = applyOp(l0, { type: 'uncheck', names: ['MILK', 'bread', 'salt'] }, cats);
  assert.deepEqual(names(l1.open), ['salt', 'milk']);
  assert.equal(l1.open[1].quantity, '2', 'the last one bought comes back');
  assert.deepEqual(names(l1.bought), ['milk', 'lamp']);
  assert.deepEqual(applyOp(l1, { type: 'uncheck', names: ['milk'] }, cats).open, l1.open, 'repeating changes nothing');
  assert.deepEqual(view(list([item('a')]), [newOp('check', { names: ['a'] }), newOp('uncheck', { names: ['a'] }), newOp('check', { names: ['a'] })]).bought.map((i) => i.name), ['a']);
});

test('addDays and the day filter', () => {
  assert.equal(addDays('2026-12-31', 1), '2027-01-01');
  assert.equal(addDays('2026-03-01', -1), '2026-02-28');
  assert.equal(limit(TODAY, '2026-12-17'), '2026-12-17');
  assert.equal(limit({ mode: 'tomorrow', date: '' }, '2026-12-17'), '2026-12-18');
  assert.equal(limit({ mode: 'date', date: '2026-12-24' }, '2026-12-17'), '2026-12-24');
  assert.equal(limit({ mode: 'all', date: '' }, '2026-12-17'), '');
  assert.ok(dayFilter(item('a'), '2026-12-17'), 'undated always counts');
  assert.ok(dayFilter(item('a', '', '', null, '2026-12-01'), '2026-12-17'), 'overdue counts');
  assert.ok(dayFilter(item('a', '', '', null, '2026-12-17'), '2026-12-17'));
  assert.ok(!dayFilter(item('a', '', '', null, '2026-12-22'), '2026-12-17'), 'a date in 5 days is out');
  assert.ok(dayFilter(item('a', '', '', null, '2026-12-22'), ''), 'all');
});

const shop = () => list([
  item('lamp', '', 'Möbelhaus', 3), item('milk', '', 'Supermarkt', 1), item('nutmeg'),
  item('juice', '', 'Supermarkt', 1, '2026-12-22'), item('soap', '', 'Supermarkt', 1, '2026-12-16'), item('tea', '', 'Supermarkt', 1, '2026-12-19'),
]);

test('shown: grouped by category with none last, in the household order, overdue marked, later ones counted', () => {
  const day = '2026-12-17';
  const all = shown(shop(), { mode: 'all', date: '' }, 'all', day);
  assert.deepEqual(all.groups.map((x) => [x.category, names(x.items)]), [
    ['Supermarkt', ['milk', 'juice', 'soap', 'tea']], ['Möbelhaus', ['lamp']], ['ohne Kategorie', ['nutmeg']],
  ]);
  assert.deepEqual(all.groups[0].items.map((i) => i.overdue), [false, false, true, false]);
  const today1 = shown(shop(), TODAY, 'all', day);
  assert.deepEqual(today1.groups.map((x) => names(x.items)), [['milk', 'soap'], ['lamp'], ['nutmeg']]);
  assert.equal(today1.hidden, 2);
  const week = shown(shop(), { mode: 'date', date: '2026-12-20' }, '1', day);
  assert.deepEqual(week.groups.map((x) => names(x.items)), [['milk', 'soap', 'tea']]);
  assert.equal(week.hidden, 1, 'the day filter hides juice; other tabs do not count');
  assert.deepEqual(shown(shop(), TODAY, 'none', day).groups.map((x) => names(x.items)), [['nutmeg']]);
});

test('tabs: all first, a tab per category by ID, none last, with counts of what the day shows', () => {
  const visible = shop().open.filter((i) => dayFilter(i, '2026-12-17'));
  const t = tabs(cats, visible);
  assert.deepEqual(t.map((x) => [x.key, x.name, x.count]), [
    ['all', undefined, 4], ['1', 'Supermarkt', 2], ['3', 'Möbelhaus', 1], ['none', undefined, 1],
  ]);
  const odd = tabs(cats, [item('x', '', 'Neu', 9)]);
  assert.deepEqual(odd.map((x) => x.key), ['all', '1', '3', '9', 'none'], 'a category only items know still gets a tab');
  assert.ok(inTab(item('x', '', '', null), 'none') && inTab(item('x', '', 'A', 1), '1') && !inTab(item('x', '', 'A', 1), '3') && inTab(item('x'), 'all'));
});

test('neighbour moves one tab and stops at the ends', () => {
  const t = [{ key: 'all' }, { key: '1' }, { key: 'none' }];
  assert.equal(neighbour(t, 'all', 1), '1');
  assert.equal(neighbour(t, '1', 1), 'none');
  assert.equal(neighbour(t, 'none', 1), 'none');
  assert.equal(neighbour(t, 'all', -1), 'all');
  assert.equal(neighbour(t, 'gone', 1), 'all');
});

test('private items are kept apart from public ones of the same name', () => {
  const l = fromWire({ open: [{ category: 'x', items: [{ name: 'gift', private: true, added_by: 'Jan' }, { name: 'milk', bought_by: '' }] }] });
  assert.deepEqual(l.open[0], item('gift', '', '', null, '', { addedBy: 'Jan', private: true }));
  const next = applyOp(l, { type: 'add', items: [{ name: 'Gift', private: false }] }, cats);
  assert.deepEqual(names(next.open), ['gift', 'milk', 'Gift']);
  assert.equal(applyOp(l, { type: 'add', items: [{ name: 'GIFT', private: true, quantity: '2' }] }, cats).open[0].quantity, '2');
});

test('order: the named items take their own places in the new order, the others stay', () => {
  const l = list([item('a'), item('x'), item('b'), item('y'), item('c')]);
  const next = applyOp(l, { type: 'order', names: ['c', 'a', 'b'] });
  assert.deepEqual(names(next.open), ['c', 'x', 'a', 'y', 'b']);
  assert.deepEqual(names(applyOp(next, { type: 'order', names: ['c', 'a', 'b'] }).open), ['c', 'x', 'a', 'y', 'b'], 'twice is the same');
  assert.deepEqual(names(applyOp(l, { type: 'order', names: ['nope', 'b', 'a'] }).open), ['b', 'x', 'a', 'y', 'c'], 'unknown names are skipped');
});

test('add goes to the end of its group; the date does not sort', () => {
  let l = list([item('a', '', 'Supermarkt', 1, '2026-12-30'), item('b', '', 'Supermarkt', 1)]);
  l = applyOp(l, { type: 'add', items: [{ name: 'c', category: '1', buy_on: '2026-12-01' }] }, cats);
  assert.deepEqual(shown(l, { mode: 'all', date: '' }, 'all', '2026-12-17').groups[0].items.map((i) => i.name), ['a', 'b', 'c']);
});

test('update sets fields on several items, an empty one clears, an unknown category changes nothing', () => {
  const l = list([item('a', '1', 'Supermarkt', 1, '2026-12-30'), item('b'), item('c')]);
  let n = applyOp(l, { type: 'update', names: ['a', 'b'], changes: { buy_on: '2026-12-20', category: 'Ikea' } }, cats);
  assert.deepEqual(n.open.map((i) => [i.buyOn, i.category, i.categoryId]), [['2026-12-20', 'Möbelhaus', 3], ['2026-12-20', 'Möbelhaus', 3], ['', '', null]]);
  n = applyOp(n, { type: 'update', names: ['a'], changes: { buy_on: '', category: '', quantity: '' } }, cats);
  assert.deepEqual([n.open[0].buyOn, n.open[0].categoryId, n.open[0].quantity], ['', null, '']);
  n = applyOp(l, { type: 'update', names: ['a'], changes: { category: 'Nowhere' } }, cats);
  assert.equal(n.open[0].categoryId, 1);
});

test('parseNames splits lines, commas and semicolons and drops empty and repeated names', () => {
  assert.deepEqual(parseNames('milk, bread\n\n butter ;Milk,  '), ['milk', 'bread', 'butter']);
  assert.deepEqual(parseNames('  '), []);
  assert.deepEqual(parseNames('2 l milk'), ['2 l milk']);
});

test('chunks, moveName, sortedNames, sameOrder', () => {
  assert.deepEqual(chunks([1, 2, 3, 4, 5], 2), [[1, 2], [3, 4], [5]]);
  assert.deepEqual(moveName(['a', 'b', 'c'], 'b', -1), ['b', 'a', 'c']);
  assert.deepEqual(moveName(['a', 'b', 'c'], 'a', -1), ['a', 'b', 'c']);
  assert.deepEqual(moveName(['a', 'b', 'c'], 'c', 1), ['a', 'b', 'c']);
  assert.deepEqual(sortedNames(['cheese', 'butter', 'Äpfel', 'Bread'], 'de'), ['Äpfel', 'Bread', 'butter', 'cheese']);
  assert.ok(sameOrder(['a', 'b'], ['a', 'b']) && !sameOrder(['a', 'b'], ['b', 'a']));
});

test('language: the member\'s saved one wins over the phone, then the phone, then German', () => {
  assert.equal(pickLanguage('de', 'en-US'), 'de', 'saved de overrides an English browser');
  assert.equal(pickLanguage('en', 'de-DE'), 'en');
  assert.equal(pickLanguage('', 'en-GB'), 'en');
  assert.equal(pickLanguage('', 'fr'), 'de');
  assert.equal(pickLanguage('', ''), 'de');
  assert.equal(pickLanguage(undefined, undefined), 'de');
  assert.equal(pickLanguage('fr', 'en'), 'en', 'a language the app has no texts in is ignored');
});

const kept = () => ({
  server: list([item('milk')], [item('salt')]), categories: cats, queue: [newOp('add', { items: [{ name: 'secret gift' }] }, 'op-00000001')], synced: true, owner: 'jan|1',
});

test('signedOut: no list, no categories, nothing to show; the queue and the owner stay', () => {
  const s = signedOut(kept());
  assert.deepEqual(s.server, emptyList());
  assert.deepEqual(s.categories, []);
  assert.equal(s.synced, false);
  assert.equal(s.queue.length, 1);
  assert.equal(s.owner, 'jan|1');
  assert.equal(JSON.stringify(s).includes('milk'), false, 'no item name is left in what is stored');
  assert.equal(JSON.stringify({ ...s, queue: [] }).includes('salt'), false);
});

test('reconcile: the same account keeps its copy', () => {
  const r = reconcile(kept(), 'jan|1');
  assert.equal(r.wiped, false);
  assert.deepEqual(names(r.state.server.open), ['milk']);
});

test('reconcile: another account, or another household, gets none of the copy and none of the queue', () => {
  for (const key of ['eve|1', 'jan|2']) {
    const r = reconcile(kept(), key);
    assert.equal(r.wiped, true);
    assert.deepEqual(r.state.server, emptyList());
    assert.deepEqual(r.state.categories, []);
    assert.deepEqual(r.state.queue, []);
    assert.equal(r.state.owner, key);
    assert.equal(r.state.synced, false);
  }
});

test('reconcile: a copy made before accounts were recorded loses its list but keeps its queue', () => {
  const old = { ...kept(), owner: '' };
  const r = reconcile(old, 'jan|1');
  assert.equal(r.wiped, true);
  assert.deepEqual(r.state.server, emptyList());
  assert.equal(r.state.queue.length, 1);
  assert.equal(r.state.owner, 'jan|1');
});

test('ownerKey: subject and household; none is 0', () => {
  assert.equal(ownerKey({ subject: 'abc', household: { id: 7 } }), 'abc|7');
  assert.equal(ownerKey({ subject: 'abc' }), 'abc|0');
});

test('showable: never when signed out, not from an unrecorded copy, yes from a known one or an empty one', () => {
  assert.equal(showable(kept(), true), false);
  assert.equal(showable({ ...kept(), owner: '' }, false), false);
  assert.equal(showable(kept(), false), true);
  assert.equal(showable(signedOut(kept()), false), true, 'nothing in it, so nothing to hide');
});

test('language: a member with none of their own gets the household\'s, whatever the phone says', () => {
  // What /api/v1/me answers for a member who never chose: no language, but the household's.
  const me = { subject: 'jan', member: true, household: { id: 1, default_language: 'de' } };
  assert.equal(languageOf(me), 'de');
  assert.equal(pickLanguage(languageOf(me), 'en-US'), 'de', 'an English phone does not decide once the server says de');
  assert.equal(languageOf({ ...me, language: 'en' }), 'en', 'the member\'s own wins over the household\'s');
  assert.equal(languageOf({ subject: 'x', member: false }), '', 'no household yet: the phone decides');
  assert.equal(languageOf(null), '');
});

test('tabs: a tab the day filter empties still says how many wait', () => {
  const all = [item('a', '', 'Supermarkt', 1, '2026-12-30'), item('b', '', 'Supermarkt', 1, '2026-12-31'), item('c')];
  const t = tabs(cats, [], all);
  assert.deepEqual([t[0].count, t[0].total], [0, 3]);
  const sm = t.find((x) => x.key === '1');
  assert.deepEqual([sm.count, sm.total], [0, 2]);
  const same = tabs(cats, all);
  assert.deepEqual([same[0].count, same[0].total], [3, 3], 'without a filter both are the same');
});
