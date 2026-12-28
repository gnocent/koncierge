// The line of each rule on its threshold: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ClusterRulesView } from '../src/lib/api/alerts.ts';
import { type LaneWords, folded, lanes, trimDuration, WEEK, week } from '../src/pages/alerts/rules/lanes.ts';

const said = (k: string, v?: object) => `${k}${v ? ` ${JSON.stringify(v)}` : ''}`;
const words = {
  t: said as never,
  tn: ((k: string, n: number) => `${k} ${n}`) as never,
  day: (ms: number) => `d${ms}`,
  hour: (ms: number) => `h${ms}`,
  value: (unit: string, v: number) => `${v}${unit}`,
  duration: (ms: number) => `${ms}ms`,
  short: (n: number) => `~${n}`,
  signed: (n: number) => `${n}%`,
  name: (kind: string) => kind,
} satisfies LaneWords;

const NOW = 100 * WEEK;
const rule = (name: string, state?: object, more: object = {}) => ({ name, kind: 'threshold', metric: 'group.lag_messages', op: '>', value: 5, unit: 'count', for: 0, severity: 'warn', state_now: state, ...more });
const run = (o: object) => lanes({ items: [], shipped: [], thresholds: [], ...o } as unknown as ClusterRulesView, NOW, words);

test('seven days: what is not read is missing, never calm', () => {
  assert.deepEqual(week([{ start: NOW - WEEK / 2 }, { start: 0, end: 1 }], NOW), { segments: [[0.5, 1]], missing: [] });
  assert.deepEqual(week([], NOW, { from: NOW - WEEK / 4 }), { segments: [], missing: [[0, 0.75]] });
  assert.deepEqual(week([{ start: NOW - WEEK / 2, end: NOW }], NOW, { truncated: true }).missing, [[0, 0.5]]);
});

test('only an evaluated rule under its threshold gets a tick', () => {
  const { mine } = run({
    items: [
      rule('a-calm', { state: 'calm', measured: 2, objects: 0, waiting: 0, calm: [{ name: 'g', value: 3 }], spread: [1, 0, 2, 0] }),
      rule('b-never', { state: 'unmeasured', why: 'no_agent', measured: 0 }),
      rule('c-stale', { state: 'unknown' }),
      rule('d-off', undefined, { active: false }),
      rule('e-ringing', { state: 'crossed', since: 7, objects: 3, over: [{ name: 'g', value: 9 }] }),
      rule('f-past', { state: 'past', waiting: 1, over: [{ name: 'g', value: 9 }] }),
    ],
  });
  assert.deepEqual(mine.map((r) => [r.id.slice(5), r.sign]), [['e-ringing', 'bell'], ['f-past', 'past'], ['b-never', 'dash'], ['c-stale', 'dash'], ['a-calm', 'tick'], ['d-off', 'hush']]);
  const [ringing, past, never, stale, calm] = mine;
  assert.deepEqual(ringing.over, { name: 'g', value: '9count', more: 2 });
  assert.equal(past.sub, 'rboard.lane.notRung');
  assert.equal(never.sub, 'rboard.lane.never');
  assert.equal(stale.note, '');
  // What goes well leads, the name of the rule comes under it.
  assert.equal(calm.sub, 'a-calm');
  assert.ok(calm.title.startsWith('rboard.lane.labelled'));
  assert.deepEqual(calm.calm, { marks: [0.125, 0.625] });
});

test('a rule on events never rings, and is calm only with its history', () => {
  const event = (replay?: object) => run({ items: [{ name: 'e', kind: 'event', types: ['x'], severity: 'warn', replay }] }).mine[0];
  assert.equal(event().sign, 'dash');
  assert.equal(event({ state: 'ok', to: NOW, from: NOW - 2 * WEEK, episodes: [] }).title, 'rboard.lane.quietWeek');
  assert.equal(event({ state: 'ok', to: NOW, episodes: [{ start: NOW - 10 }] }).title, `rboard.lane.quietSince {"d":"d${NOW - 10}"}`);
});

test('shipped: only what rings or is about to; no number is made up', () => {
  const shipped = (kind: string, state: string, more: object = {}) => ({ kind, family: 'disk', state, active: true, ...more });
  const { shipped: rows } = run({ shipped: [shipped('a', 'calm'), shipped('disk_full', 'crossed', { items: [{ name: '3' }] }), shipped('b', 'crossed', { active: false })] });
  assert.deepEqual(rows.map((r) => r.id), ['shipped:disk_full']);
  assert.equal(rows[0].pill, 'rboard.pill.unknown {"n":"","d":""}');
  assert.equal(rows[0].over?.name, 'rboard.lane.broker {"id":"3"}');
});

test('a duration drops its empty minutes and hours', () => {
  assert.deepEqual(['1 h 00', '2 j 0 h', '1 h 05', '15 min'].map(trimDuration), ['1 h', '2 j', '1 h 05', '15 min']);
});

test('a shipped rule without its episodes is not said quiet', () => {
  const r = { kind: 'disk_full', family: 'disk', state: 'past', active: true, days: [] };
  assert.deepEqual(run({ shipped: [r] }).shipped[0].week, { segments: [], missing: [[0, 1]] });
  assert.deepEqual(run({ shipped: [{ ...r, episodes: [] }] }).shipped[0].week, { segments: [], missing: [] });
});

test('a cut list of episodes and one still open: unknown before the oldest, ringing up to now', () => {
  const replay = { state: 'ok', count: 80, from: NOW - 3 * WEEK, to: NOW, episodes: [{ start: NOW - WEEK / 4 }] };
  const [row] = run({ items: [rule('r', { state: 'crossed', objects: 1, measured: 1 }, { replay })] }).mine;
  assert.deepEqual(row.week, { segments: [[0.75, 1]], missing: [[0, 0.75]] });
});

test('a journal younger than the week is not a quiet week', () => {
  const event = (replay: object) => run({ items: [{ name: 'e', kind: 'event', types: ['x'], severity: 'warn', replay }] }).mine[0];
  assert.equal(event({ state: 'ok', to: NOW, from: NOW - WEEK / 7, episodes: [] }).title, `rboard.lane.quietJournal {"d":"d${NOW - WEEK / 7}"}`);
  assert.equal(event({ state: 'ok', to: NOW, episodes: [] }).tone, 'unknown');
});

test('an object not read again since a restart has no value', () => {
  const [row] = run({ items: [rule('r', { state: 'crossed', objects: 1, over: [{ name: 'g', unread: true }] })] }).mine;
  assert.equal(row.over?.value, 'rboard.lane.notReread');
});

test('a group folds past twelve lines, never over the chosen one', () => {
  const rows = run({ items: Array.from({ length: 15 }, (_, i) => rule(`r${i + 10}`, { state: 'crossed', objects: 1 })) }).mine;
  assert.deepEqual([folded(rows, false, null).rows.length, folded(rows, false, null).more], [12, 3]);
  assert.equal(folded(rows, true, null).more, 0);
  assert.equal(folded(rows, false, rows[14].lu).rows.length, 15);
});

test('unread messages are said short on the line', () => {
  const over = { kind: 'k', family: 'consumers', state: 'crossed', active: true, objects: 1, items: [{ name: 'g', measure: { what: 'unread', value: 1_680_173, unit: 'messages' } }] };
  const [row] = run({ shipped: [over] }).shipped;
  assert.equal(row.over?.value, 'rboard.lane.pill.unread {"v":"~1680173"}');
});

test('millions of messages over a rule of one’s own are said short too', () => {
  const [row] = run({ items: [rule('r', { state: 'crossed', objects: 1, over: [{ name: 'g', value: 4_790_573_855 }] })] }).mine;
  assert.equal(row.over?.value, '~4790573855');
});

test('a rule already crossed at the first reading rang from before that date, unless an older start is known', () => {
  const sub = (state: object) => run({ items: [rule('r', { state: 'crossed', objects: 1, since: 7000, since_before: true, ...state })] }).mine[0].sub;
  assert.match(sub({}), /^rboard\.lane\.ringingBefore /);
  assert.match(sub({ began: 7000 }), /^rboard\.lane\.ringingBefore /);
  assert.match(sub({ began: 10 }), /^rboard\.lane\.ringingSince /);
  assert.match(sub({ since_before: false }), /^rboard\.lane\.ringingSince /);
});
