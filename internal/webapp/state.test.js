// Run with: node --test internal/webapp/state.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { applyOp, badOperation, emptyList, fromWire, groups, newId, newOp, settle, validateName, validateQuantity, view } from './static/state.js';

const item = (name, quantity = '', category = 'Other') => ({ name, quantity, category });
const list = (open = [], bought = []) => ({ open, bought });
const names = (items) => items.map((i) => i.name);

test('fromWire flattens the groups', () => {
  const l = fromWire({
    open: [{ category: 'Dairy', items: [{ name: 'milk', quantity: '1 l' }, { name: 'butter' }] }, { category: 'Other', items: [{ name: 'nutmeg' }] }],
    bought: [{ name: 'salt', quantity: '1 kg' }],
  });
  assert.deepEqual(l.open, [item('milk', '1 l', 'Dairy'), item('butter', '', 'Dairy'), item('nutmeg')]);
  assert.deepEqual(l.bought, [{ name: 'salt', quantity: '1 kg' }]);
  assert.deepEqual(fromWire({ open: [] }), emptyList());
});

test('add: new, duplicate, quantity replaced, category spelling kept', () => {
  let l = applyOp(list(), { type: 'add', items: [{ name: ' Oat   milk ', quantity: '2', category: 'Dairy' }, { name: 'salt' }] });
  assert.deepEqual(l.open, [item('Oat milk', '2', 'Dairy'), item('salt')]);
  l = applyOp(l, { type: 'add', items: [{ name: 'OAT MILK' }, { name: 'cheese', category: 'dairy' }] });
  assert.deepEqual(l.open, [item('Oat milk', '2', 'Dairy'), item('salt'), item('cheese', '', 'Dairy')]);
  l = applyOp(l, { type: 'add', items: [{ name: 'oat milk', quantity: '3' }] });
  assert.equal(l.open[0].quantity, '3');
});

test('check moves to bought without category; remove takes both sections', () => {
  const l0 = list([item('milk', '1 l', 'Dairy'), item('salt')], [{ name: 'milk', quantity: '' }]);
  const l1 = applyOp(l0, { type: 'check', names: ['MILK', 'bread'] });
  assert.deepEqual(names(l1.open), ['salt']);
  assert.deepEqual(l1.bought, [{ name: 'milk', quantity: '' }, { name: 'milk', quantity: '1 l' }]);
  const l2 = applyOp(l0, { type: 'remove', names: ['milk'] });
  assert.deepEqual(names(l2.open), ['salt']);
  assert.deepEqual(l2.bought, []);
  assert.deepEqual(applyOp(l1, { type: 'clear' }).bought, []);
});

test('applyOp does not change its input', () => {
  const l = list([item('milk')]);
  const copy = JSON.stringify(l);
  applyOp(l, { type: 'check', names: ['milk'] });
  applyOp(l, { type: 'add', items: [{ name: 'milk', quantity: '9' }] });
  assert.equal(JSON.stringify(l), copy);
});

test('view lays the queue over the server list, in order', () => {
  const q = [newOp('add', { items: [{ name: 'tea' }] }), newOp('check', { names: ['tea'] }), newOp('add', { items: [{ name: 'jam' }] })];
  const v = view(list([item('milk')]), q);
  assert.deepEqual(names(v.open), ['milk', 'jam']);
  assert.deepEqual(names(v.bought), ['tea']);
});

test('groups keep the order the categories first appear', () => {
  const g = groups(list([item('a', '', 'Dairy'), item('b'), item('c', '', 'dairy')]));
  assert.deepEqual(g.map((x) => [x.category, names(x.items)]), [['Dairy', ['a', 'c']], ['Other', ['b']]]);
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

test('names and quantities are checked like the server does', () => {
  assert.equal(validateName('milk'), '');
  for (const bad of ['', '  ', 'milk (1 l)', '[ ] milk', 'a]b', 'x'.repeat(101)]) assert.notEqual(validateName(bad), '', bad);
  assert.equal(validateQuantity(''), '');
  assert.equal(validateQuantity('1 kg'), '');
  assert.notEqual(validateQuantity('1 (kg)'), '');
  assert.notEqual(validateQuantity('1'.repeat(41)), '');
});

test('badOperation reads the index out of a 400 answer', () => {
  assert.equal(badOperation('operation 3: invalid input: an item needs a name'), 2);
  assert.equal(badOperation('bad request: x'), -1);
  assert.equal(badOperation(undefined), -1);
});
