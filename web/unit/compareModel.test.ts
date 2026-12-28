import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerLot, DiffFigure, TopologyDiff } from '../src/lib/api';
import { changes, delta, emptied, exchanged, model, totals, sideOf, neighbourMean, tableRows, unread, outside } from '../src/pages/compare/model.ts';
import { answer, type Facts } from '../src/pages/compare/verdict.ts';

const held = (replicas: number, leaders = 0) => ({ replicas, leaders });
const broker = (id: number, more: Partial<DiffFigure> = {}): DiffFigure => ({ id, host: `h${id}`, rack: 'a', was: held(10, 3), is: held(10, 3), ...more });
const list = <T>(...items: T[]) => ({ total: items.length, items });
const diff = (more: Partial<TopologyDiff> = {}): TopologyDiff => ({
  figures: [broker(1), broker(2)], topics: list(), brokers_joined: list(), brokers_left: list(), topics_created: list(), topics_deleted: list(), topic_configs: list(), topic_partitions: list(),
  partitions: list(), leaders: 0, isrs: 0, replicas: 0, groups_created: list(), groups_deleted: list(), group_states: list(), ...more,
});
const moved = (n: number) => ({ total: n });
const words = { say: (k: string, p: Record<string, string | number> = {}, n?: number) => `${k}${n === undefined ? '' : `#${n}`}${Object.keys(p).length ? JSON.stringify(p) : ''}`, num: String, when: (ms: number) => `@${ms}` };
const facts = (more: Partial<Facts> = {}): Facts => ({ order: false, noData: false, failed: false, diff: diff(), lot: null, ...more });
const ask = (more: Partial<Facts> = {}) => answer(facts(more), words);

test('a side that is absent or mute is not compared', () => {
  const m = model(diff({ figures: [broker(1, { is: undefined }), broker(2, { was: undefined }), broker(3, { stale_since: 5 }), broker(4, { is: held(12, 3) })] }));
  const [gone, fresh, mute, more] = m.racks[0].lines;
  assert.deepEqual([gone.gone, fresh.fresh, delta(gone, 'replicas'), delta(fresh, 'replicas'), delta(mute, 'replicas'), delta(more, 'replicas')], [true, true, null, null, null, 2]);
  assert.equal(sideOf([broker(1, { is: undefined })], 'is').length, 0);
});

test('lines by rack and broker, arcs without the replicas that have no counterpart', () => {
  const m = model(diff({ figures: [broker(2, { rack: 'b' }), broker(1)], moves: [{ from: 1, to: 2, count: 4 }, { from: -1, to: 2, count: 1 }] }));
  assert.deepEqual([m.crowd, m.racks.map((r) => r.rack), m.moves], [false, ['a', 'b'], [{ from: 'b1', to: 'b2', count: 4 }]]);
});

test('a crowd is by machine, its unchanged machines folded, never one an arc reaches', () => {
  const figures = Array.from({ length: 28 }, (_, i) => broker(i + 1, { host: `m${Math.floor(i / 4)}` }));
  const m = model(diff({ figures, moves: [{ from: 1, to: 5, count: 2 }, { from: 2, to: 6, count: 3 }, { from: 1, to: 2, count: 7 }] }));
  assert.equal(m.crowd, true);
  assert.deepEqual(m.moves, [{ from: 'mm0', to: 'mm1', count: 5 }]);
  const lines = m.racks[0].lines;
  assert.deepEqual(lines.map((l) => l.key), ['mm0', 'mm1', 'ra']);
  assert.deepEqual([lines[2].rest?.length, lines[2].brokers.length, lines[2].was], [5, 20, held(200, 60)]);
});

test('a machine that lost one of its brokers is not compared', () => {
  const figures = Array.from({ length: 26 }, (_, i) => broker(i + 1, { host: `m${Math.floor(i / 2)}`, is: i ? held(10, 3) : undefined }));
  const l = model(diff({ figures })).racks[0].lines.find((x) => x.key === 'mm0')!;
  assert.deepEqual([l.partial, l.gone, delta(l, 'replicas')], [true, false, null]);
});

test('the changes counted, the brokers emptied', () => {
  assert.equal(changes(diff({ partitions: moved(47), group_states: list({ name: 'g', from: 'Stable', to: 'Empty' }) })), 48);
  const d = diff({ figures: [broker(5, { is: held(20) }), broker(7, { is: held(0) })], moves: [{ from: 7, to: 5, count: 10 }] });
  assert.deepEqual(emptied(d), [{ id: 7, rack: 'a', replicas: 10, to: 5 }]);
  assert.equal(emptied({ ...d, moves: [{ from: 7, to: 5, count: 9 }] })[0].to, null);
});

test('what could not be read is said, never « nothing changed »', () => {
  for (const [more, pill] of [[{ order: true }, 'order'], [{ noData: true }, 'noData'], [{ failed: true }, 'failed']] as const) {
    const a = ask(more);
    assert.deepEqual([a.pill.niveau, a.pill.court, a.head], ['mute', `comparep.pill.${pill}`, null]);
  }
  const mute = ask({ diff: diff({ figures: [broker(7, { stale_since: 9, values_at: 8 })] }) });
  assert.deepEqual([mute.head?.niveau, mute.pill.court], ['mute', 'comparep.pill.mute']);
  assert.match(mute.head!.texte, /@8/);
});

test('nothing changed: ok, no figure', () => {
  const a = ask();
  assert.deepEqual([a.head?.niveau, a.head?.nom, a.figures, a.advice.map((x) => x.texteTestid)], ['ok', 'comparep.same', [], ['compare-advice-same']]);
});

test('one broker gone: when, its partitions without a leader, restart it', () => {
  const b = { id: 7, host: 'h7', rack: 'a' };
  const a = ask({ diff: diff({ figures: [broker(7, { is: undefined, left_ms: 3 })], brokers_left: list(b), leaders: 14, losses: [{ ...b, replicas: 47, held_now: 47, leaders: 14, offline: 0, under_min: 2, lost: list() }] }) });
  assert.equal(a.head?.niveau, 'bad');
  assert.match(a.head!.nom, /gone\.at.*"id":7,"at":"@3"/);
  assert.deepEqual(a.figures.map((x) => [x.id, x.value]), [['left', '1'], ['offline', '0'], ['underMin', '2'], ['held', '47'], ['leaders', '14']]);
  assert.deepEqual(a.advice.map((x) => x.texteTestid), ['compare-advice-left-7']);
});

test('several brokers gone: no count of partitions, which would be counted twice', () => {
  const l = [1, 2].map((id) => ({ id, host: 'h', rack: 'a', replicas: 5, held_now: 5, leaders: 1, offline: 3, under_min: 3, lost: list<never>() }));
  const a = ask({ diff: diff({ brokers_left: list(...l), losses: l }) });
  assert.deepEqual([a.figures.map((x) => x.id), a.head?.texte], [['left', 'held'], 'comparep.gone.offlineSome']);
});

test('an emptied broker: rebalancing advised only on the word of the comparison of the brokers', () => {
  const d = diff({ figures: [broker(5, { is: held(20) }), broker(7, { is: held(0) })], moves: [{ from: 7, to: 5, count: 10 }], partitions: moved(10), replicas: 10 });
  const alone = ask({ diff: d });
  assert.deepEqual([alone.head?.niveau, alone.advice[0].texteTestid], ['note', 'compare-advice-none']);
  assert.match(alone.head!.texte, /emptied\.to#10/);
  const lot = { brokers: [{ id: 7, rack: 'a', state: 'empty', cells: {} }] } as unknown as BrokerLot;
  const advised = ask({ diff: d, lot }).advice[0];
  assert.deepEqual([advised.texteTestid, advised.to], ['compare-advice-rebalance', 'moves']);
  const drained = { brokers: [{ id: 7, rack: 'a', state: 'empty', drained_at: 1, cells: {} }] } as unknown as BrokerLot;
  assert.equal(ask({ diff: d, lot: drained }).advice[0].to, undefined);
});

test('topics only, then anything else: how many changes', () => {
  const only = ask({ diff: diff({ topics_created: list('a', 'b'), topics_deleted: list('c') }) });
  assert.equal(only.head?.texte, 'comparep.topicsOnly');
  assert.deepEqual(only.figures.map((x) => [x.id, x.value]), [['topics', '3']]);
  const other = ask({ diff: diff({ partitions: moved(2), isrs: 2 }) });
  assert.deepEqual([other.head?.nom, other.figures.map((x) => x.id)], ['comparep.pill.changes#2{"n":"2"}', ['isrs']]);
});

test('the table puts the partitions whose leader changed first, and sorts by name both ways', () => {
  const p = (topic: string, partition: number, from: number, to: number) => ({ topic, partition, leader_from: from, leader_to: to, isr_from: null, isr_to: null, replicas_from: null, replicas_to: null });
  const list = [p('b', 2, 1, 1), p('a', 10, 1, 1), p('b', 1, 7, 5), p('a', 2, 1, 1)];
  const said = (sort: 'leader' | 'partition', down: boolean) => tableRows(list, sort, down).map((r) => `${r.topic}${r.partition}`);
  assert.deepEqual(said('leader', true), ['b1', 'a2', 'a10', 'b2']);
  assert.deepEqual(said('leader', false), ['a2', 'a10', 'b2', 'b1']);
  assert.deepEqual(said('partition', false), ['a2', 'a10', 'b1', 'b2']);
  assert.deepEqual(said('partition', true), ['b2', 'b1', 'a10', 'a2']);
});

test('the neighbours of a machine are the other machines of its rack, and none leaves no average', () => {
  const line = (host: string, rack: string, replicas: number | null) => ({ key: `m${host}`, host, rack, brokers: [1], was: null, is: replicas === null ? null : { replicas, leaders: 0 }, gone: false, fresh: false, partial: false, mute: false, touched: false });
  const m = { crowd: true, brokers: 4, moves: [], leads: [], racks: [{ rack: 'a', lines: [line('h1', 'a', 100), line('h2', 'a', 10), line('h3', 'a', 30), line('h4', 'a', null)] }] };
  assert.equal(neighbourMean(m, 'h1'), 20);
  assert.equal(neighbourMean({ ...m, racks: [{ rack: 'a', lines: [line('h1', 'a', 100)] }] }, 'h1'), null);
});

test('the folded machines count one by one among the neighbours', () => {
  const line = (host: string, replicas: number) => ({ key: `m${host}`, host, rack: 'a', brokers: [1], was: null, is: { replicas, leaders: 0 }, gone: false, fresh: false, partial: false, mute: false, touched: false });
  const rest = { ...line('', 60), key: 'ra', rest: [line('h2', 20), line('h3', 40)] };
  assert.equal(neighbourMean({ crowd: true, brokers: 3, moves: [], leads: [], racks: [{ rack: 'a', lines: [line('h1', 1), rest] }] }, 'h1'), 30);
});

test('totals: both dates of every line, a broker gone counting at the first only, a mute source said', () => {
  const figure = (id: number, was: number, now: number | null, stale?: number) => ({ id, rack: 'a', host: `h${id}`, was: { replicas: was, leaders: 1 }, is: now === null ? undefined : { replicas: now, leaders: 1 }, stale_since: stale });
  const lines = (figures: ReturnType<typeof figure>[]) => model({ figures }).racks[0].lines;
  assert.deepEqual(totals(lines([figure(1, 10, 12), figure(2, 8, null)]), 'replicas'), { was: 18, is: 12, mute: false });
  assert.equal(totals(lines([figure(1, 10, 10, 5)]), 'replicas').mute, true);
});

test('a reading more than three collections before the date asked is not that date, never « nothing changed »', () => {
  const d = diff({ from_at: 58, to_at: 58, every_ms: 30 });
  assert.equal(unread(d, 100, 148), null);
  assert.deepEqual(unread(d, 100, 149), { asked: 149, at: 58 });
  assert.equal(unread(diff(), 100, 1000), null);
  const a = ask({ diff: null, far: { asked: 149, at: 58 } });
  assert.deepEqual([a.pill.niveau, a.pill.court, a.head, a.figures, a.advice], ['mute', 'comparep.pill.noData', null, [], []]);
  assert.equal(a.pill.texte, 'comparep.far{"asked":"@149","at":"@58"}');
});

test('a gesture is advised only at present, and only for a broker that held replicas', () => {
  const [b, empty] = [{ id: 7, host: 'h7', rack: 'a' }, { id: 8, host: 'h8', rack: 'a' }];
  const loss = (of: typeof b, replicas: number) => ({ ...of, replicas, held_now: replicas, leaders: 0, offline: 0, under_min: 0, lost: list<never>() });
  const gone = diff({ brokers_left: list(b), losses: [loss(b, 47)], figures: [broker(7, { is: undefined, left_ms: 3 })] });
  assert.deepEqual(ask({ diff: gone, past: true }).advice, []);
  const removed = ask({ diff: diff({ brokers_left: list(empty), losses: [loss(empty, 0)], figures: [broker(8, { was: held(0), is: undefined, left_ms: 3 })] }) });
  assert.deepEqual([removed.advice, removed.head?.niveau, removed.pill.court], [[], 'warn', 'comparep.pill.left#1{"n":"1"}']);
  assert.match(removed.head!.nom, /^comparep\.gone\.one/);
  assert.equal(removed.head!.texte, 'comparep.gone.empty#1');
  const both = ask({ diff: diff({ brokers_left: list(b, empty), losses: [loss(b, 47), loss(empty, 0)] }) });
  assert.deepEqual(both.advice.map((x) => x.texteTestid), ['compare-advice-left-7']);
  const bare = diff({ figures: [broker(5, { is: held(20) }), broker(7, { is: held(0) })], moves: [{ from: 7, to: 5, count: 10 }], partitions: moved(10), replicas: 10 });
  assert.deepEqual(ask({ diff: bare, past: true }).advice, []);
});

test('a broker gone is restarted only while partitions still name it', () => {
  const b = { id: 12, host: 'h12', rack: 'a' };
  const emptied = { ...b, replicas: 47, held_now: 0, leaders: 0, offline: 0, under_min: 0, lost: list<never>() };
  const a = ask({ diff: diff({ brokers_left: list(b), losses: [emptied], figures: [broker(12, { is: undefined, left_ms: 3 })] }) });
  assert.deepEqual(a.advice.map((x) => [x.texteTestid, x.texte]), [['compare-advice-bare-12', 'comparep.advice.bare{"id":12}']]);
});

test('a whole machine arrived in a crowd is named, with what its brokers hold', () => {
  const figures = Array.from({ length: 28 }, (_, i) => broker(i + 1, { host: `m${Math.floor(i / 4)}`, is: held(10), ...(i > 23 ? { was: undefined } : {}) }));
  const came = figures.slice(24).map((f) => ({ id: f.id, host: f.host, rack: f.rack }));
  const a = ask({ diff: diff({ figures, brokers_joined: list(...came) }) });
  assert.deepEqual([a.head?.nom, a.head?.texte], ['comparep.joined.machine{"host":"m6"}', 'comparep.joined.machineHolds#40{"brokers":"4","n":"40"}']);
});

const crowdDiff = (over: Partial<TopologyDiff> = {}) => {
  const figures = Array.from({ length: 28 }, (_, i) => broker(i + 1, { host: `m${Math.floor(i / 4)}`, is: held(i > 23 ? 2 : 10), ...(i > 23 ? { was: undefined } : {}) }));
  return diff({ figures, brokers_joined: list(...figures.slice(24).map((f) => ({ id: f.id, host: f.host, rack: f.rack }))), ...over });
};

test('a crowd figures how much changed and what is outside the brokers', () => {
  const groups = list({ name: 'g', from: 'Stable', to: 'Empty' });
  const a = ask({ diff: crowdDiff({ replicas: 8, topics_created: list('a', 'b'), topics_deleted: list('c'), topic_configs: list({ name: 't', changes: [] }), group_states: groups }) });
  assert.deepEqual(a.figures.map((x) => [x.id, x.value]).slice(2, 3), [['topics', '+2 −1']]);
  assert.deepEqual(a.figures.map((x) => x.id), ['changes', 'replicas', 'topics', 'settings', 'groups']);
  assert.match(a.figures[4].label, /groupsEmptied/);
});

test('a machine arrived far from the others is said so, with its sheet', () => {
  const [advice] = ask({ diff: crowdDiff() }).advice;
  assert.deepEqual([advice.texte, advice.machine], ['comparep.advice.machineFar{"host":"m6"}', 'm6']);
});

test('the counts outside the brokers', () => {
  assert.deepEqual(outside(diff({ topics_created: list('a') })).map((r) => [r.id, r.n]), [['created', 1], ['deleted', 0], ['settings', 0], ['groups', 0]]);
});

test('a broker emptied before it left is not red', () => {
  const b = { id: 12, host: 'h12', rack: 'a' };
  const a = ask({ diff: diff({ brokers_left: list(b), losses: [{ ...b, replicas: 47, held_now: 0, leaders: 0, offline: 0, under_min: 0, lost: list<never>() }], figures: [broker(12, { is: undefined, left_ms: 3 })] }) });
  assert.deepEqual([a.head?.niveau, a.pill.niveau, a.figures[0].level], ['note', 'mute', undefined]);
});

test('a machine whose brokers traded replicas is touched, and what has no arc is counted', () => {
  const figures = Array.from({ length: 28 }, (_, i) => broker(i + 1, { host: `m${Math.floor(i / 4)}`, is: held(i === 0 ? 0 : i === 1 ? 20 : 10, 3) }));
  const m = model(diff({ figures, moves: [{ from: 1, to: 2, count: 10 }, { from: -1, to: 9, count: 2 }, { from: 13, to: -1, count: 1 }] }));
  const lines = m.racks[0].lines;
  assert.deepEqual(lines.filter((l) => l.touched).map((l) => l.key), ['mm0', 'mm2', 'mm3']);
  assert.deepEqual([m.inside, m.added, m.removed], [10, 2, 1]);
  const swapped = figures.map((f) => broker(f.id, { host: f.host, is: held(f.id === 21 ? 9 : f.id === 22 ? 11 : 10, 3) }));
  assert.equal(model(diff({ figures: swapped })).racks[0].lines.find((l) => l.key === 'mm5')?.touched, true);
});

test('many brokers gone: three restarts advised at most, the headline counts them all', () => {
  const gone = [1, 2, 3, 4, 5].map((id) => ({ id, host: 'h', rack: 'a' }));
  const a = ask({ diff: diff({ brokers_left: list(...gone), losses: gone.map((b) => ({ ...b, replicas: 1, held_now: 1, leaders: 0, offline: 0, under_min: 0, lost: list<never>() })) }) });
  assert.deepEqual(a.advice.map((x) => x.texteTestid), ['compare-advice-left-1', 'compare-advice-left-2', 'compare-advice-left-3']);
  assert.equal(a.head?.nom, 'comparep.gone.many#5{"n":"5"}');
});

test('a mute broker is named in the advice, and « nothing changed » is not advised', () => {
  const a = ask({ diff: diff({ figures: [broker(7, { stale_since: 9 }), broker(8, { stale_since: 9 })] }) });
  assert.deepEqual(a.advice.map((x) => [x.texteTestid, x.texte]), [['compare-advice-mute', 'comparep.advice.mute#2{"ids":"7, 8"}']]);
});

test('a cluster watched since today says the hour, not the day', async () => {
  const { answer } = await import('../src/pages/compare/verdict.ts');
  const say = (key: string, params: Record<string, string | number> = {}) => `${key} ${Object.values(params).join(' ')}`.trim();
  const of = (since: { day: string } | { time: string }) => answer({ noData: true, since } as never, { say, num: String, when: String } as never).advice[0].texte;
  assert.equal(of({ time: '17:48' }), 'comparep.advice.noDataSince.today 17:48');
  assert.equal(of({ day: '24 déc.' }), 'comparep.advice.noDataSince 24 déc.');
});

test('a broker received and ceded replicas: the totals of the moves that end or start at it', () => {
  const moves = [{ from: 1, to: 2, count: 30 }, { from: 3, to: 2, count: 4 }, { from: 2, to: 1, count: 12 }];
  assert.deepEqual(exchanged(moves, 2), { received: 34, ceded: 12 });
  assert.deepEqual(exchanged(undefined, 2), { received: 0, ceded: 0 });
});
