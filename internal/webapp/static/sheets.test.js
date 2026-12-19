// Run with: node --test internal/webapp/static/sheets.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { defaults, items } from './sheets.js';

const categories = [{ id: 1, name: 'Supermarkt', aliases: [] }, { id: 3, name: 'Möbelhaus', aliases: [] }];
const base = { tab: 'all', filter: { mode: 'all', date: '' }, today: '2026-12-19', categories, lastCategory: '', lastDate: '' };

test('defaults: the open category tab wins, then the last one used', () => {
  assert.equal(defaults({ ...base, tab: '3', lastCategory: '1' }).category, '3');
  assert.equal(defaults({ ...base, lastCategory: '1' }).category, '1');
  assert.equal(defaults({ ...base, lastCategory: '9' }).category, '', 'a category that is gone is not used');
  assert.equal(defaults({ ...base, tab: 'none' }).category, '');
});

test('defaults: the day of the day filter wins, then the last one used if it is not past', () => {
  assert.equal(defaults({ ...base, filter: { mode: 'today', date: '' } }).date, '2026-12-19');
  assert.equal(defaults({ ...base, filter: { mode: 'tomorrow', date: '' } }).date, '2026-12-20');
  assert.equal(defaults({ ...base, filter: { mode: 'date', date: '2026-12-24' } }).date, '2026-12-24');
  assert.equal(defaults({ ...base, lastDate: '2026-12-22' }).date, '2026-12-22');
  assert.equal(defaults({ ...base, lastDate: '2026-12-01' }).date, '', 'a day that is past is not kept');
});

test('items: several names share the settings, the quantity only goes to a single item', () => {
  const form = { name: 'milk, bread\nbutter', quantity: '2', category: '1', date: '2026-12-20', private: true };
  const r = items(form);
  assert.deepEqual(r.names, ['milk', 'bread', 'butter']);
  assert.deepEqual(r.items.map((i) => [i.quantity, i.category, i.buy_on, i.private]), Array(3).fill(['', '1', '2026-12-20', true]));
  const one = items({ ...form, name: ' milk ' });
  assert.deepEqual(one.items, [{ name: 'milk', quantity: '2', category: '1', buy_on: '2026-12-20', private: true }]);
});

test('items: what the server would refuse is named before anything is queued', () => {
  const ok = { name: 'milk', quantity: '', category: '', date: '', private: false };
  assert.equal(items({ ...ok, name: ' ,, \n' }).problem, 'enterName');
  assert.deepEqual(items({ ...ok, name: `milk, ${'x'.repeat(101)}` }), { problem: 'nameLong', name: 'x'.repeat(101) });
  assert.equal(items({ ...ok, quantity: 'x'.repeat(41) }).problem, 'qtyLong');
  assert.equal(items({ ...ok, date: '2026-13-40' }).problem, 'badDate');
  // A long quantity is no problem when it is not used.
  assert.ok(items({ ...ok, name: 'a, b', quantity: 'x'.repeat(41) }).items);
});
