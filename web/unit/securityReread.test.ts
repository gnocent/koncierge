// The rights of an account, read in two steps and held between readings: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { failedReading, heldRights, readRights } from '../src/pages/security/reread.ts';
import { quotaValue } from '../src/pages/security/accounts/quota.ts';
import type { SecurityAccess } from '../src/lib/api/security.ts';

const rights = (more: Partial<SecurityAccess> = {}) => ({ state: 'ok', principal: { principal: 'User:a' }, ...more }) as SecurityAccess;
const touches = { from: 1 } as unknown as SecurityAccess['touches'];

/** What is shown, in order: the usage-free reading then the full one, each a value or a failure. */
async function read(held: SecurityAccess | null, first: SecurityAccess | Error, full: SecurityAccess | Error = new Error('slow')) {
  const shown: [SecurityAccess, boolean][] = [];
  const give = (v: SecurityAccess | Error) => (v instanceof Error ? Promise.reject(v) : Promise.resolve(v));
  await readRights((t) => give(t === 0 ? first : full), held, (a, stale) => shown.push([a, stale]), () => false);
  return shown;
}

test('a failed reading keeps what was read, told as stale; without any it says the failure', () => {
  assert.deepEqual(failedReading(rights(), 'x'), { access: rights(), stale: true });
  assert.deepEqual(failedReading(null, 'x'), { access: { state: 'error', message: 'x' }, stale: false });
  assert.deepEqual(failedReading({ state: 'error', message: 'y' } as SecurityAccess, 'x').stale, false);
});

test('the first reading succeeds and the second fails: nothing is from an earlier one, the usage alone is not read', async () => {
  for (const held of [null, rights({ touches })]) {
    const [access, stale] = (await read(held, rights())).at(-1)!;
    assert.equal(stale, false);
    assert.equal(access.touches, undefined);
    assert.equal(access.touches_absent, 'unread');
  }
});

test('the first reading fails: the rights held stay, stale', async () => {
  assert.deepEqual(await read(rights(), new Error('down')), [[rights(), true]]);
});

test('the usage held stays while the new one is read', async () => {
  const shown = await read(rights({ touches }), rights(), rights());
  assert.deepEqual(shown, [[rights({ touches, touches_absent: undefined }), false], [rights(), false]]);
});

test('nothing of an account passes to another cluster or account', () => {
  assert.equal(heldRights(rights(), 'a', 'a', 'User:a')?.state, 'ok');
  assert.equal(heldRights(rights(), 'a', 'b', 'User:a'), null);
  assert.equal(heldRights(rights(), 'a', 'a', 'User:b'), null);
});

test('a limit says whose it is unless it is the account’s own', () => {
  const words = () => 'client-id app';
  const own = { entity: [{ type: 'user', name: 'a' }], default: false };
  assert.equal(quotaValue('1 MiB/s', own as never, 'a', words, 'défaut'), '1 MiB/s');
  assert.equal(quotaValue('1 MiB/s', own as never, 'b', words, 'défaut'), '1 MiB/s, client-id app');
  assert.equal(quotaValue('1 MiB/s', { ...own, default: true } as never, 'a', words, 'défaut'), '1 MiB/s, défaut');
});
