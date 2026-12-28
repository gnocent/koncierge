// What watches a consumer group, one state of a rule after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readdirSync, readFileSync } from 'node:fs';
import type { ClusterRulesView, StoredEvent } from '../src/lib/api/alerts.ts';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { DayStory } from '../src/lib/groupDay.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';
import { watch } from '../src/pages/group/settings/watch.ts';

const NOW = 1_000_000;
const STEP = 900;
const COLS = 96;
const FROM = NOW - COLS * STEP;

type Shipped = NonNullable<ClusterRulesView['coverage']>['shipped'][number];
const rule = (kind: string, o: Partial<Shipped> = {}): Shipped => ({ kind, active: true, excluded: false, crossed: false, state: 'calm', ...o });
/** `behind`: the age of the oldest unread message at a column, s. */
type O = {
  shipped?: Shipped[]; rules?: object[]; items?: object[]; silences?: object[]; members?: number; behind?: (i: number) => number | null; lag?: number | null;
  summary?: object; group?: object; detail?: object; events?: StoredEvent[]; advanced?: number | null; spell?: DayStory['spell']; startedAt?: number; holdMs?: number; commits?: { t: number; v: number }[] | null; noEvents?: boolean; eventsSince?: number | null;
};
function run(o: O = {}) {
  const members = Array.from({ length: o.members ?? 2 }, (_, i) => ({ id: `m${i}` }));
  const rows = [0, 1].map(() => ({ commit: 5, lastAdvance: o.advanced === undefined ? NOW - 2 : o.advanced }));
  const model = {
    now: NOW, win: { from: FROM, step: STEP, cols: COLS }, rows,
    total: { partitions: 2, lag: o.lag === undefined ? 100 : o.lag, lost: null, produced: 3, read: 2, behind: 30, lagCells: [], behindCells: Array.from({ length: COLS }, (_, i) => (o.behind ? o.behind(i) : 0)) },
  } as unknown as GroupModel;
  const view = { items: o.items ?? [], coverage: { group: 'g', rules: o.rules ?? [], shipped: o.shipped ?? [], silences: o.silences ?? [] } } as unknown as ClusterRulesView;
  const group = { summary: { type: 'classic', ...o.summary }, group: { type: 'classic', coordinator: 11, members, ...o.group }, balance: { state: 'balanced', worst_x: 1.2, fair_rate: 4, members: [{ rate: 4 }] }, ...o.detail } as unknown as GroupDetail;
  return watch({ view, model, story: { spell: o.spell ?? null } as DayStory, group, events: o.events ?? [], commits: o.commits === undefined ? [{ t: NOW - 300, v: 72 }] : o.commits, startedAt: o.startedAt, holdMs: o.holdMs, noEvents: o.noEvents, eventsSince: o.eventsSince, now: NOW });
}
const kinds = (l: { kind: string }[]) => l.map((r) => r.kind);
const rebalanced = (at: number) => ({ type: 'group_rebalanced', ts_hi: at * 1000, details: { counted: true } }) as unknown as StoredEvent;

test('ringing: the oldest first, the unknown start last, and the time lost since the lag began', () => {
  const f = run({
    shipped: [rule('retention_risk', { crossed: true, state: 'crossed', episode: 4 }), rule('growing_lag', { crossed: true, since: (NOW - 100) * 1000, episode: 3 })],
    rules: [{ name: 'mine', metric: 'group.lag_seconds', value: 10, crossed: true, since: (NOW - 50) * 1000, episode: 8 }], items: [{ name: 'mine', state_now: { since: (NOW - 900) * 1000 } }],
    spell: { since: NOW - 1000, open: false, peak: 1, most: 1 },
  });
  assert.deepEqual(kinds(f.ringing), ['growing_lag', 'rule:mine', 'retention_risk']);
  assert.deepEqual([f.began, f.wait, f.ringing[0].episode, f.ringing[2].since], [NOW - 1000, 900, 3, null]);
  // The start is that of its alert, not that of the rule, which other objects may have crossed before.
  assert.deepEqual([f.created[0].state, f.created[0].since, f.created[0].episode], ['ringing', NOW - 50, 8]);
});

test('calm, unknown, without a measure: only a measured calm rule watches', () => {
  const f = run({ shipped: [rule('stopped_with_lag'), rule('group_coordinator_lost', { state: 'unknown' }), rule('group_stuck')], commits: null });
  assert.deepEqual([kinds(f.watching), kinds(f.unmeasured)], [['stopped_with_lag'], ['group_coordinator_lost', 'group_stuck']]);
  assert.equal(f.unmeasured[1].measure, null);
  assert.deepEqual(run({ shipped: [rule('group_stuck')] }).watching[0].measure, { type: 'commits', perMinute: 144, points: [{ t: NOW - 300, v: 72 }] });
  assert.deepEqual(kinds(run({ shipped: [rule('retention_risk')], lag: null }).unmeasured), ['retention_risk']);
});

test('no member: the rules that read progress have nothing to measure, unless the coordinator is lost', () => {
  const shipped = [rule('growing_lag'), rule('group_stuck')];
  assert.deepEqual(kinds(run({ shipped, members: 0 }).idle), ['growing_lag', 'group_stuck']);
  const lost = run({ shipped: [...shipped, rule('stopped_with_lag')], members: 0, detail: { coord_lost: {} } });
  assert.deepEqual([lost.idle.length, kinds(lost.unmeasured)], [0, ['stopped_with_lag']]);
});

test('late: the measure of the growing lag, nothing to measure without a member', () => {
  const [late] = run({ shipped: [rule('group_late')] }).watching;
  assert.deepEqual([late.kind, late.measure?.type], ['group_late', 'lag']);
  assert.deepEqual(kinds(run({ shipped: [rule('group_late')], members: 0 }).idle), ['group_late']);
});

test('cut here: excluded or cut by the environment, and true at this moment', () => {
  const f = run({ shipped: [rule('members_unbalanced', { active: false, crossed: true, state: 'crossed' }), rule('group_emptied', { active: false, excluded: true })] });
  assert.deepEqual(f.off.map((r) => [r.kind, r.true, r.cut]), [['members_unbalanced', true, 'environment'], ['group_emptied', false, 'excluded']]);
  assert.deepEqual(f.ringing, []);
  assert.deepEqual(f.off[0].measure, { type: 'shares', shares: [4], fair: 4, worst: 1.2 });
});

test('silences: the cluster and the group cover all, a kind only its own', () => {
  const shipped = [rule('growing_lag', { crossed: true, episode: 1 }), rule('stopped_with_lag', { crossed: true, episode: 2 })];
  const f = run({ shipped, silences: [{ id: 1, until: 5, scope: 'kind', object: 'growing_lag' }] });
  assert.deepEqual(f.ringing.map((r) => r.silence?.id ?? null), [1, null]);
  assert.deepEqual(run({ shipped, silences: [{ id: 2, until: 5, scope: 'group' }] }).ringing.map((r) => r.silence?.id), [2, 2]);
});

test('past its threshold and not rung: the rebalances over a sliding hour, what holds it back', () => {
  const events = [rebalanced(NOW - 7200), rebalanced(NOW - 100), rebalanced(NOW - 50)];
  const o = { shipped: [rule('group_rebalancing')], summary: { rebalances: { count: 6, threshold: 5, longest_ms: 48_000, over: true, source: 'stream' } }, events, holdMs: 120_000 };
  const f = run({ ...o, startedAt: (NOW - 60) * 1000 });
  const [o1] = f.over;
  assert.deepEqual([o1.loop?.count, o1.loop?.threshold, o1.loop?.often, o1.loop?.longest, o1.hold, o1.started], [6, 5, true, 48, 120, NOW - 60]);
  assert.deepEqual([f.watching, o1.loop?.hourly.at(-1)?.count, f.proposed], [[], 2, null]);
  assert.deepEqual([run(o).over[0].started, run({ ...o, holdMs: undefined }).over[0].hold], [null, null]);
});

/** Up to date, then the age grows from column 60 by 600 s a column. */
const late = (i: number) => (i < 60 ? 0 : (i - 59) * 600);

test('the rule proposed: 15 min held 10 min, only when it would have rung before what rang', () => {
  const at = Math.round((FROM + 61.5 * STEP) / 60) * 60 + 600;
  assert.deepEqual(run({ behind: late }).proposed, { seconds: 900, holdS: 600, at, drawn: true });
  const rang = (since: number) => run({ behind: late, shipped: [rule('growing_lag', { crossed: true, since: since * 1000, episode: 1 })] }).proposed;
  assert.equal(rang(at + 1)?.at, at);
  assert.equal(rang(at - 1), null);
  assert.equal(run({ behind: late, shipped: [rule('growing_lag', { crossed: true, episode: 1 })] }).proposed, null);
  assert.equal(run({ behind: late, rules: [{ name: 'mine', metric: 'group.lag_messages', value: 1, crossed: false }] }).proposed, null);
});

test('the rule proposed: 5 min where 15 never came, none where neither did', () => {
  assert.equal(run({ behind: (i) => (i >= 60 && i < 64 ? 600 : 0) }).proposed?.seconds, 300);
  assert.equal(run({ behind: () => 0 }).proposed, null);
  assert.equal(run({ behind: () => null }).proposed, null);
});

test('the rule proposed without a member: 25 min after the last reading', () => {
  const f = run({ members: 0, advanced: NOW - 9000 });
  assert.deepEqual([f.proposed?.at, f.proposed?.seconds, f.lastRead], [NOW - 7500, 900, NOW - 9000]);
  assert.equal(run({ members: 0, advanced: null }).proposed, null);
  assert.equal(run({ members: 0, advanced: NOW - 60 }).proposed, null);
  assert.equal(run({ members: 0, advanced: NOW - 9000, lag: 0 }).proposed, null);
});

test('measures of the moment: members, margin, positions, coordinator, epoch', () => {
  const all = ['stopped_with_lag', 'retention_risk', 'group_no_position', 'group_coordinator_lost', 'group_member_lagging', 'eager_rebalances'];
  const f = run({ shipped: all.map((k) => rule(k)), summary: { retention_left: { ms: 5, retention_ms: 9 } } });
  assert.deepEqual(f.watching.map((r) => r.measure?.type), ['members', 'margin', 'positions', 'coordinator']);
  // Nothing to measure in a classic group: not among those that watch.
  assert.deepEqual(kinds(f.idle), ['group_member_lagging']);
  assert.deepEqual(kinds(f.unmeasured), ['eager_rebalances']);
  const kip = run({ shipped: [rule('group_member_lagging')], group: { type: 'consumer', epoch: 4, members: [{ member_epoch: 4 }, { member_epoch: 3 }] } });
  assert.deepEqual(kip.watching[0].measure, { type: 'epoch', epoch: 4, at: [true, false] });
  assert.equal((run({ shipped: [rule('retention_risk')], lag: 0 }).watching[0].measure as { allRead: boolean }).allRead, true);
  // Deleted already, with nothing said of the time left: the measure is what is deleted.
  assert.equal((run({ shipped: [rule('retention_risk', { crossed: true, episode: 4 })], summary: { lost: 40 } }).ringing[0].measure as { lost: number }).lost, 40);
});

test('crossed with no alert open: past its threshold, not ringing; an open alert rings', () => {
  const o = { shipped: [rule('growing_lag', { crossed: true, state: 'crossed' }), rule('group_rebalancing', { crossed: true, state: 'crossed' })] };
  const f = run(o);
  assert.deepEqual([f.ringing, kinds(f.over.map((v) => v.rule)), f.watching], [[], ['group_rebalancing', 'growing_lag'], []]);
  assert.equal(f.over[1].loop, null);
  assert.deepEqual(kinds(run({ shipped: [rule('growing_lag', { crossed: true, episode: 7 })] }).ringing), ['growing_lag']);
});

test('a rule created for it, past its threshold for less than the time it waits, is not calm', () => {
  const state = (value: number, o: O = {}) => run({ rules: [{ name: 'mine', metric: 'group.lag_seconds', value, crossed: false }], ...o }).created[0].state;
  assert.deepEqual([state(10), state(30), state(60)], ['past', 'calm', 'calm']); // 30 s behind
});

test('a share group: what reads positions or members one by one has nothing to judge, and says why', () => {
  const shipped = ['group_stuck', 'group_no_position', 'group_rebalancing', 'eager_rebalances', 'members_unbalanced', 'group_member_lagging', 'growing_lag'].map((k) => rule(k));
  const f = run({ shipped, summary: { type: 'share', rebalances: { count: 9, threshold: 5, over: true } }, group: { type: 'share' } });
  assert.deepEqual(kinds(f.idle), ['group_stuck', 'group_no_position', 'group_rebalancing', 'eager_rebalances', 'members_unbalanced', 'group_member_lagging']);
  assert.ok(f.idle.every((r) => r.measure?.type === 'none' && r.measure.why === 'share'));
  assert.deepEqual([kinds(f.watching), f.over], [['growing_lag'], []]);
});

test('without a member, a covered rule that reads the members says that there is none', () => {
  const f = run({ shipped: [rule('growing_lag', { state: 'covered', covered_by: 'stopped_with_lag' })], members: 0 });
  assert.deepEqual([kinds(f.covered), f.idle.map((r) => [r.kind, r.measure?.type])], [[], [['growing_lag', 'members']]]);
});

test('covered, idle, unmeasured: never among those that watch, and a covered rule says by which', () => {
  const f = run({ shipped: [rule('growing_lag', { state: 'covered', covered_by: 'stopped_with_lag' }), rule('eager_rebalances', { state: 'idle' }), rule('group_coordinator_lost', { state: 'unmeasured' })] });
  assert.deepEqual(f.watching, []);
  assert.deepEqual(f.covered.map((r) => [r.kind, r.by, r.measure]), [['growing_lag', 'stopped_with_lag', null]]);
  assert.deepEqual([kinds(f.idle), kinds(f.unmeasured)], [['eager_rebalances'], ['group_coordinator_lost']]);
  // What the server does not know is not drawn with the figure of the moment.
  assert.equal(f.unmeasured[0].measure, null);
});

test('a manual group: the rules on its members have nothing to measure, those on its progress watch', () => {
  const shipped = ['stopped_with_lag', 'group_member_lagging', 'growing_lag', 'group_stuck'].map((k) => rule(k));
  const off = rule('members_unbalanced', { active: false });
  const f = run({ shipped: [...shipped, off], members: 0, summary: { coordination: 'manual', active: 'active' } });
  assert.deepEqual([kinds(f.idle), kinds(f.watching)], [['stopped_with_lag', 'group_member_lagging'], ['growing_lag', 'group_stuck']]);
  assert.ok([...f.idle, ...f.off].every((r) => r.measure?.type === 'none' && r.measure.why === 'manual'));
  assert.equal(f.lastRead, null);
  // The server judges a manual group on its commits: the rule of the stopped one still rings.
  const stopped = run({ shipped: [rule('stopped_with_lag', { crossed: true, episode: 2 })], members: 0, summary: { coordination: 'manual', active: 'inactive' } });
  assert.deepEqual(kinds(stopped.ringing), ['stopped_with_lag']);
});

test('a manual group: no rebalance to watch, Kafka shares nothing out', () => {
  const f = run({ shipped: [rule('group_rebalancing'), rule('growing_lag')], members: 0, summary: { coordination: 'manual', active: 'active', rebalances: { count: 0, threshold: 5 } } });
  assert.deepEqual([kinds(f.watching), kinds(f.idle)], [['growing_lag'], ['group_rebalancing']]);
});

test('every metric written by hand in the Settings tab is one the server knows', () => {
  const server = [...readFileSync(new URL('../../internal/rules/rules.go', import.meta.url), 'utf8').matchAll(/"(group\.[a-z_]+)"/g)].map((m) => m[1]);
  const dir = new URL('../src/pages/group/settings/', import.meta.url);
  const written = readdirSync(dir).flatMap((f) => [...readFileSync(new URL(f, dir), 'utf8').matchAll(/['"](group\.[a-z_]+)['"]/g)].map((m) => m[1]));
  assert.ok(written.includes('group.lag_messages'));
  assert.deepEqual(written.filter((m) => !server.includes(m)), []);
});

const own = (o: object) => ({ name: 'mine', metric: 'group.lag_messages', op: '>', value: 50, for: 120_000, crossed: false, ...o });

test('a created rule: its comparison, what the server judged of the conditions, past and unmeasured counted with the shipped', () => {
  const past = run({ rules: [own({})] });
  assert.deepEqual([past.created[0].state, kinds(past.over.map((v) => v.rule)), past.over[0].hold], ['past', ['rule:mine'], 120]);
  assert.equal(run({ rules: [own({ op: '<' })] }).created[0].state, 'calm'); // 100 unread
  assert.equal(run({ rules: [own({ op: '<', value: 500 })] }).created[0].state, 'past');
  assert.deepEqual(kinds(run({ rules: [own({})], lag: null }).unmeasured), ['rule:mine']);
  const and = (state_now?: object) => run({ rules: [own({})], items: [{ name: 'mine', and: [{}], state_now }] }).created[0];
  assert.deepEqual([and().state, and().unjudged], ['unmeasured', true]);
  assert.equal(and({ over: [{ name: 'g' }] }).state, 'past');
  assert.equal(and({ calm: [{ name: 'g' }] }).state, 'calm');
});

test('rebalances: by the epochs over an hour, at least where the events are cut, nothing where they are not read', () => {
  const shipped = [rule('group_rebalancing')];
  const measure = (o: O) => run({ shipped, ...o }).watching[0]?.measure as { count: number; hour?: boolean; since?: number | null } | undefined;
  const epoch = measure({ summary: { rebalances: { count: 12, restarts: 6, threshold: 5, source: 'epoch' } }, noEvents: true })!;
  assert.deepEqual([epoch.count, epoch.hour], [6, true]);
  const stream = { rebalances: { count: 1, restarts: 1, threshold: 5, source: 'stream' } };
  assert.deepEqual(kinds(run({ shipped, summary: stream, noEvents: true }).unmeasured), ['group_rebalancing']);
  const cut = measure({ summary: stream, events: [rebalanced(NOW - 100)], eventsSince: NOW - 7200 })!;
  assert.deepEqual([cut.count, cut.since], [1, NOW - 7200]);
  assert.deepEqual(kinds(run({ shipped, summary: stream, eventsSince: NOW - 7200 }).unmeasured), ['group_rebalancing']);
  const loop = (o: O) => run({ shipped: [rule('group_rebalancing', { crossed: true, state: 'crossed' })], ...o }).over[0].loop!;
  const over = { rebalances: { count: 12, restarts: 6, threshold: 5, over: true, source: 'stream' } };
  assert.deepEqual(loop({ summary: over, noEvents: true }).hourly, []);
  const l = loop({ summary: over, events: [rebalanced(NOW - 100)], eventsSince: NOW - 7200 });
  assert.deepEqual([l.since, l.hourly[0].count, l.hourly.at(-1)!.count], [NOW - 7200, null, 1]);
});

test('rebalances: the count of the server is the last hour, and the dates of the window stay', () => {
  const shipped = [rule('group_rebalancing')];
  const stream = { rebalances: { count: 0, restarts: 0, threshold: 5, source: 'stream' } };
  const m = run({ shipped, summary: stream, events: [rebalanced(NOW - 36000)] }).watching[0]?.measure as { count: number; hour?: boolean; times: number[] };
  assert.deepEqual([m.count, m.hour, m.times.length], [0, true, 1]);
});
