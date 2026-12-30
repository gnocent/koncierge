// The head of the tab Restarts of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerRuns } from '../src/lib/api/home';
import type { RestartReady } from '../src/lib/api/operations';
import { topline, type Input, type Words } from '../src/pages/broker/restarts/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, reason: (c: string) => c, num: String, short: String, duration: String, since: String, clock: String, date: String } as unknown as Words;
const ready = (more: Partial<RestartReady> = {}, verdict: RestartReady['ready']['verdict'] = 'yes'): RestartReady => ({
  unit: '3', kind: 'broker', brokers: [3], at: 9, ready: { verdict, reasons: [], quorum: 'kept', counts: { partitions: 5, leaders: 2 } }, groups: 1, unread: 7, ...more,
});
const runs = (more: Partial<BrokerRuns> = {}): BrokerRuns => ({ at: 9, live: true, state: 'live', from: 1, items: [], ...more });
const read = (more: Partial<Input> = {}) => topline({ id: 3, by: 'broker', ready: ready(), runs: runs(), failed: false, lost: false, words, ...more });

test('ready, then the active controller goes last', () => {
  const got = read()!;
  assert.match(got.verdict.nom, /yes\.broker/);
  assert.deepEqual(got.items.map((i) => i.id), ['leaders', 'groups', 'unread', 'usual']);
  assert.match(read({ ready: ready({ last: true }) })!.verdict.nom, /butLast/);
});

test('what is not known is never a yes', () => {
  assert.equal(read({ ready: undefined }), null);
  assert.equal(read({ ready: undefined, failed: true })!.verdict.niveau, 'mute');
  assert.equal(read({ ready: ready({}, 'unknown') })!.verdict.niveau, 'mute');
  const quorum = { voters: [1, 2, 3], left: [1], unknown: [2], need: 2 };
  assert.equal(read({ by: 'rack', ready: ready({ quorum }) })!.verdict.niveau, 'mute');
  const items = read({ ready: ready({ groups: undefined, unread: undefined }), runs: undefined })!.items;
  assert.deepEqual(items.filter((i) => i.indisponible).map((i) => i.valeur), ['—', '—', '—']);
});

test('wait names the broker stopped, else the late one, dated or not', () => {
  const late = [{ broker: 5, partitions: 2, first: 'a/0' }];
  assert.match(read({ ready: ready({ late }, 'wait') })!.verdict.texte, /^brst\.top\.late /);
  assert.match(read({ ready: ready({ late, stopped: [{ broker: 4 }] }, 'wait') })!.verdict.nom, /stopped .*4/);
});

test('away and catching up come before the answer of the server', () => {
  const gone = read({ runs: runs({ now: { phase: 'away', left_at: 100, in_sync: 0, partitions: 5 }, usual: { down_ms: 50, runs: 3, of: 'self' } }) })!;
  assert.match(gone.verdict.nom, /awaySince/);
  assert.match(gone.verdict.texte, /150/);
  assert.ok(!gone.items.some((i) => i.id === 'leaders'));
  const back = read({ runs: runs({ now: { phase: 'catching', in_sync: 1, partitions: 5 } }) })!;
  assert.match(back.verdict.nom, /catching/);
  assert.equal(back.items[0].valeur, '1/5');
});

test('controllers nobody places: yes if none runs there, after what a single copy costs', () => {
  const quorum = { voters: [1, 2, 3], left: [], unknown: [1, 2, 3], need: 2 };
  const got = (counts = {}, verdict: RestartReady['ready']['verdict'] = 'yes_but') =>
    read({ by: 'rack', ready: ready({ quorum, ready: { verdict, reasons: ['quorum_unplaced'], quorum: 'unknown', counts } }) })!.verdict;
  assert.deepEqual([got().niveau, /top\.unplaced /.test(got().nom), /unplacedCount .*3/.test(got().texte)], ['warn', true, true]);
  assert.match(got({ at_mercy: 2 }).texte, /mercyParts.* ; brst\.top\.unplacedCount/);
  assert.match(got({ acks_all_refused: 2 }).texte, /refused.* ; brst\.top\.unplacedCount/);
  assert.match(got({}, 'no').nom, /no\.rack/);
  assert.equal(got({}, 'unknown').niveau, 'mute');
});

test('a quorum not read, that may hide controllers, is not a plain yes', () => {
  const got = read({ by: 'rack', ready: ready({ quorum: undefined, ready: { verdict: 'yes_but', reasons: ['quorum_unplaced'], quorum: 'unknown', counts: {} } }) })!.verdict;
  assert.deepEqual([got.niveau, /top\.unplaced /.test(got.nom), /quorumUnread/.test(got.texte)], ['warn', true, true]);
});

test('departures not followed are never « never stopped »', () => {
  const usual = read({ runs: runs({ state: 'denied', items: [], from: 1, usual: undefined }) })!.items.find((i) => i.id === 'usual')!;
  assert.deepEqual([usual.valeur, usual.indisponible, /notFollowed/.test(usual.bulle!)], ['—', true, true]);
});

test('under three stops nothing is a habit: the figure says where it comes from', () => {
  const label = (usual: object) => read({ runs: runs({ usual: { down_ms: 50, ...usual } as never }) })!.items.find((i) => i.id === 'usual')!.libelle;
  assert.match(label({ runs: 1, of: 'self' }), /brst\.top\.last \{/);
  assert.match(label({ runs: 2, of: 'self' }), /brst\.top\.lastTwo/);
  assert.match(label({ runs: 1, of: 'others' }), /brst\.top\.lastOthers/);
  assert.match(label({ runs: 3, of: 'self' }), /brst\.top\.usual \{/);
});

test('under three stops no return is announced', () => {
  const said = (runsSeen: number) => read({ runs: runs({ now: { phase: 'away', left_at: 100, in_sync: 0, partitions: 5 }, usual: { down_ms: 50, runs: runsSeen, of: 'self' } }) })!.verdict.texte;
  assert.equal(said(1), '');
  assert.match(said(3), /brst\.top\.expected/);
});

test('the leaders without a taker are not to elect, and are said', () => {
  const r = ready();
  r.ready.counts = { partitions: 5, leaders: 4, leaders_stuck: 2 };
  const item = read({ ready: r })!.items.find((i) => i.id === 'leaders')!;
  assert.equal(item.valeur, '2');
  assert.match(item.libelle, /leadersStuck/);
  assert.equal(read({ ready: ready() })!.items.find((i) => i.id === 'leaders')!.libelle, 'brst.top.leaders {}');
});
