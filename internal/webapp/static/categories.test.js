import test from 'node:test';
import assert from 'node:assert/strict';
import { rows } from './categories.js';

test('rows shows names of the chosen language and marks the others', () => {
  const cats = [
    { id: 1, name: 'Supermarkt', language: 'de', aliases: ['Aldi'] },
    { id: 2, name: 'pharmacy', language: 'en' },
  ];
  assert.deepEqual(rows(cats, 'de'), [
    { id: 1, has: true, names: ['Supermarkt', 'Aldi'], fallback: '' },
    { id: 2, has: false, names: [], fallback: 'pharmacy' },
  ]);
});
