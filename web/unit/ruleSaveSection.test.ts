// The saving of a section of the settings, by the code of the answer: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const stub = (code: string) => `data:text/javascript,${encodeURIComponent(code)}`;
const STUBS: Record<string, string> = {
  './api': stub('export class ApiError extends Error { constructor(status, body) { super(); this.status = status; this.body = body; this.code = body?.code; } }'),
  './settings': stub('export const problemOf = (e) => (e?.body?.code ? e.body : null); export const settingsApi = { save: (key, body) => globalThis.save(key, body) };'),
  './format': stub('export const num = String;'),
  './i18n': stub('export const t = (k) => k; export const tk = (k) => k;'),
};
registerHooks({
  resolve: (specifier, context, next) => (context.parentURL?.endsWith('/lib/ruleSave.ts') && STUBS[specifier] ? { url: STUBS[specifier], shortCircuit: true } : next(specifier, context)),
});
const { writeAlerts, writeSection } = await import('../src/lib/ruleSave.ts');
const { ApiError } = (await import(STUBS['./api'])) as { ApiError: new (status: number, body: unknown) => Error };

const doc = (read_only = false) => ({ section: { read_only } as never, base: 7 });
const global = globalThis as unknown as { save: (key: string, body: unknown) => Promise<unknown> };
const write = () => writeSection('teams', doc(), [], 'why');

test('the value goes to its section with the version it was read at', async () => {
  let got: unknown[] = [];
  global.save = async (key, body) => ((got = [key, body]), { status: 'saved', applies: 'hot', version: { id: 8 } });
  assert.deepEqual(await write(), { kind: 'saved', version: 8, hot: true, unchanged: false });
  assert.deepEqual(got, ['teams', { base_version: 7, comment: 'why', value: [] }]);
});

test('saved and not put in force, or at the next start', async () => {
  global.save = async () => ({ status: 'saved', applies: 'failed', version: { id: 8 } });
  assert.deepEqual(await write(), { kind: 'not_applied', version: 8 });
  global.save = async () => ({ status: 'saved', applies: 'restart', version: { id: 8 } });
  assert.deepEqual(await write(), { kind: 'saved', version: 8, hot: false, unchanged: false });
});

test('a refusal is told by its code, never by its status', async () => {
  const cases: [string, string][] = [['version_conflict', 'conflict'], ['from_yaml', 'repair'], ['repair_mode', 'repair'], ['kept_in_file', 'file'], ['confirm_weaker', 'error'], ['something_else', 'error']];
  for (const [code, kind] of cases) {
    global.save = async () => Promise.reject(new ApiError(409, { code }));
    assert.equal((await write()).kind, kind, code);
  }
});

test('a section the file keeps is not sent', async () => {
  global.save = async () => assert.fail('sent');
  assert.deepEqual(await writeSection('teams', doc(true), [], 'why'), { kind: 'file' });
});

test('the alerts are written to their section', async () => {
  let key = '';
  global.save = async (k) => ((key = k), { status: 'unchanged', applies: 'none' });
  assert.deepEqual(await writeAlerts({ ...doc(), value: {} }, {}, 'why'), { kind: 'saved', version: undefined, hot: false, unchanged: true });
  assert.equal(key, 'alerts');
});
