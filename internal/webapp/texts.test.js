// Run with: node --test internal/webapp/texts.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { TEXT } from './static/texts.js';
import { TEXT as ACCOUNT } from './static/account.js';
import { TEXT as CATEGORIES } from './static/categories.js';
import { TEXT as ADD_SHEET, PICK_TEXT as PICK_SHEET } from './static/sheets.js';

// Every string of one language must exist in the other, of the same kind.
for (const [name, t] of Object.entries({ list: TEXT, account: ACCOUNT, categories: CATEGORIES, 'add sheet': ADD_SHEET, 'pick sheet': PICK_SHEET })) {
  test(`${name}: German and English have the same texts`, () => {
    assert.deepEqual(Object.keys(t.de).sort(), Object.keys(t.en).sort());
    for (const k of Object.keys(t.de)) assert.equal(typeof t.de[k], typeof t.en[k], k);
  });
}
