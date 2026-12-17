// Run with: node --test internal/webapp/state.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  applyOp, badOperation, categoriesFromWire, choices, emptyList, fromWire, groups, newId, newOp, resolve, settle, today,
  unknownCategories, validateDate, validateName, validateQuantity, view,
} from './static/state.js';

const cats = categoriesFromWire({
  categories: [
    { id: 1, name: 'Supermarkt', aliases: ['Aldi', 'Rewe'] },
    { id: 3, name: 'Möbelhaus', aliases: ['Ikea'] },
  ],
});
const item = (name, quantity = '', category = '', categoryId = null, buyOn = '') => ({ name, quantity, category, categoryId, buyOn });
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
  assert.deepEqual(choices(cats), ['Supermarkt', 'Aldi', 'Rewe', 'Möbelhaus', 'Ikea']);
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

test('groups: by category ID with none last, by date with the undated last, overdue marked', () => {
  const l = list([
    item('lamp', '', 'Möbelhaus', 3), item('milk', '', 'Supermarkt', 1), item('nutmeg'),
    item('juice', '', 'Supermarkt', 1, '2026-12-22'), item('soap', '', 'Supermarkt', 1, '2026-12-16'), item('tea', '', 'Supermarkt', 1, '2026-12-19'),
  ]);
  const g = groups(l, '2026-12-17');
  assert.deepEqual(g.map((x) => [x.category, names(x.items)]), [
    ['Supermarkt', ['soap', 'tea', 'juice', 'milk']], ['Möbelhaus', ['lamp']], ['ohne Kategorie', ['nutmeg']],
  ]);
  assert.deepEqual(g[0].items.map((i) => i.overdue), [true, false, false, false]);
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
