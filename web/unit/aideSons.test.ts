import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Sons } from '../src/lib/aide/sons.ts';

const attend = (ms: number) => new Promise((r) => setTimeout(r, ms));

test('sons: a sound that arrived is kept by text and language, and not asked again', async () => {
  let n = 0;
  const s = new Sons(async (t, l) => `${l}:${t}:${++n}`, 60, 2, 1);
  assert.equal(await s.obtenir('a', 'fr'), 'fr:a:1');
  assert.equal(await s.obtenir('a', 'fr'), 'fr:a:1');
  assert.equal(await s.obtenir('a', 'en'), 'en:a:2');
  assert.equal(n, 2);
});

test('sons: the same text asked twice at once is one call', async () => {
  let n = 0;
  const s = new Sons(async () => (await attend(5), ++n), 60, 2, 1);
  const [a, b] = await Promise.all([s.obtenir('a', 'fr'), s.obtenir('a', 'fr')]);
  assert.equal(a, b);
  assert.equal(n, 1);
});

test('sons: sixty at most, the oldest leaves', async () => {
  let n = 0;
  const s = new Sons(async () => ++n, 3, 2, 1);
  for (const t of ['a', 'b', 'c', 'd']) await s.obtenir(t, 'fr');
  assert.equal(s.taille, 3);
  await s.obtenir('d', 'fr');
  assert.equal(n, 4);
  await s.obtenir('a', 'fr'); // gone: asked again
  assert.equal(n, 5);
});

test('sons: one call at a time, in the order asked', async () => {
  let en = 0;
  let pic = 0;
  const ordre: string[] = [];
  const s = new Sons(async (t) => (ordre.push(t), pic = Math.max(pic, ++en), await attend(10), en--, 1));
  await Promise.all(['a', 'b', 'c', 'd', 'e'].map((t) => s.obtenir(t, 'fr')));
  assert.equal(pic, 1);
  assert.deepEqual(ordre, ['a', 'b', 'c', 'd', 'e']);
});

test('sons: a failure is asked once more, then it is not kept', async () => {
  let n = 0;
  const s = new Sons(async () => { n++; throw new Error('x'); }, 60, 2, 1);
  await assert.rejects(s.obtenir('a', 'fr'));
  assert.equal(n, 2);
  await assert.rejects(s.obtenir('a', 'fr'));
  assert.equal(n, 4);
  assert.equal(s.taille, 0);
});

test('sons: a failure then a success gives the sound', async () => {
  let n = 0;
  const s = new Sons(async () => { if (++n === 1) throw new Error('x'); return 'ok'; }, 60, 2, 1);
  assert.equal(await s.obtenir('a', 'fr'), 'ok');
  assert.equal(n, 2);
});

test('sons: cutting gives up what has not arrived and keeps what has', async () => {
  const s = new Sons((_t, _l, signal) => new Promise<string>((ok, ko) => {
    signal.addEventListener('abort', () => ko(new DOMException('a', 'AbortError')));
    setTimeout(() => ok('v'), 30);
  }), 60, 2, 1);
  assert.equal(await s.obtenir('fait', 'fr'), 'v');
  const p = s.obtenir('en-vol', 'fr');
  s.couper();
  await assert.rejects(p);
  assert.equal(s.taille, 1);
  assert.equal(await s.obtenir('fait', 'fr'), 'v');
});

test('sons: what the next reading begins with is not given up', async () => {
  let n = 0;
  const s = new Sons((_t, _l, signal) => new Promise<string>((ok, ko) => {
    n++;
    signal.addEventListener('abort', () => ko(new DOMException('a', 'AbortError')));
    setTimeout(() => ok('v'), 20);
  }), 60, 1, 1);
  const suite = s.obtenir('suite', 'fr');
  const autre = s.obtenir('autre', 'fr');
  await attend(2); // the first is on its way, the other waits its turn
  s.couper(['suite'], 'fr');
  await assert.rejects(autre);
  assert.equal(await s.obtenir('suite', 'fr'), 'v');
  assert.equal(await suite, 'v');
  assert.equal(n, 1);
});

test('sons: the one to play goes before what is prepared', async () => {
  const ordre: string[] = [];
  const s = new Sons(async (t) => (ordre.push(t), await attend(5), 1));
  await Promise.all([s.obtenir('a', 'fr'), s.obtenir('b', 'fr'), s.obtenir('c', 'fr'), s.obtenir('tour', 'fr', true)]);
  assert.deepEqual(ordre, ['a', 'tour', 'b', 'c']);
});
