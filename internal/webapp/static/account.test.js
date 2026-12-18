import test from 'node:test';
import assert from 'node:assert/strict';

// account.js touches the DOM only inside accountScreen, so the helpers import cleanly.
const { inviteCode, loginURL } = await import('./account.js');

test('inviteCode reads only invite paths', () => {
  const code = 'A'.repeat(43);
  assert.equal(inviteCode(`/invite/${code}`), code);
  assert.equal(inviteCode(`/invite/${code}/`), code);
  assert.equal(inviteCode('/'), '');
  assert.equal(inviteCode('/invite/short'), '');
  assert.equal(inviteCode(`/x/invite/${code}`), '');
});

test('loginURL escapes the return address', () => {
  assert.equal(loginURL('/a?b=c&d'), '/auth/login?return_to=%2Fa%3Fb%3Dc%26d');
});
