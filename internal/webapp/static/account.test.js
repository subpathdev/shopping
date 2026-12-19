import test from 'node:test';
import assert from 'node:assert/strict';

// account.js touches the DOM only inside accountScreen, so the helpers import cleanly.
const { inviteCode, loginURL, signOut } = await import('./account.js');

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

test('signOut counts only when the server confirms it', async () => {
  let seen;
  const ok = await signOut(async (method, path, body) => { seen = { method, path, body }; return { status: 204, ok: true }; });
  assert.equal(ok, true);
  assert.deepEqual(seen, { method: 'POST', path: '/auth/logout', body: {} }, 'a JSON body, or the server refuses it with 415');
  assert.equal(await signOut(async () => ({ status: 415, ok: false })), false, 'refused: not signed out');
  assert.equal(await signOut(async () => ({ status: 500, ok: false })), false);
  assert.equal(await signOut(async () => { throw new Error('offline'); }), false, 'no network: not signed out');
});
