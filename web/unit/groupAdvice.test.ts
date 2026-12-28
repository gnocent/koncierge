// Unit tests of what « Que faire ? » says of a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail, GroupMember, Position } from '../src/lib/api/groups.ts';
import { advice, LATE_MS, type RebalanceEvent } from '../src/lib/groupFacts.ts';
import { groupConseils, type AdviceOpts } from '../src/lib/groupAdvice.ts';
import { en as factsEn, fr as facts } from '../src/lib/i18n/groupFacts.ts';
import { en as groupsEn, fr as groups } from '../src/lib/i18n/groups.ts';

const catalogue: Record<string, string> = { ...groups, ...facts };
const catalogueEn: Record<string, string> = { ...groupsEn, ...factsEn };
const fill = (key: string, vars: Record<string, string | number> = {}, words = catalogue) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), words[key] ?? `?${key}`);
const tr: AdviceOpts['tr'] = {
  t: (key, vars) => fill(key, vars),
  tn: (key, n, vars = {}) => fill(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }),
  num: (n) => `${n}`,
  since: (ms) => `@${ms}`,
  lang: 'fr',
};

const skipped: [string, number[]][] = [];
const opts = (over: Partial<AdviceOpts> = {}): AdviceOpts => ({ href: (view) => `/g?view=${view}`, skip: (topic, partitions) => void skipped.push([topic, partitions]), at: undefined, tr, ...over });

const member = (id: string, host: string, partitions: number[] = [0]): GroupMember => ({ id, client_id: `c-${id}`, client_host: host, assigned: partitions.length ? { t: partitions } : {} });
const pos = (partition: number, m: string | undefined, over: Partial<Position> = {}): Position => ({ topic: 't', partition, member: m, rate: 10, produced: 10, behind: 0, ...over });
function group(positions: Position[], members: GroupMember[], summary: Record<string, unknown> = {}, extra: Record<string, unknown> = {}): GroupDetail {
  return {
    summary: { name: 'g', state: 'Stable', members: members.length, ...summary },
    group: { name: 'g', state: 'Stable', members },
    positions,
    positions_total: positions.length,
    topics: [{ topic: 't', partitions: positions.length, lag: 0 }],
    balance: { state: 'balanced' },
    ...extra,
  } as unknown as GroupDetail;
}
const two = [member('a', 'h1', [0]), member('b', 'h2', [1])];
const calm = () => [pos(0, 'a'), pos(1, 'b')];
const late = { behind: LATE_MS, lag: 100 };
const blocked = { blocked: [{ topic: 't', partition: 1, others: [3], lag: 5, since: 1000 }] };

/** One case per code of `advice`: the group that gives it, the tab that shows its cause. */
const cases: [string, GroupDetail, string | null, RebalanceEvent[]?][] = [
  ['stuck', group(calm(), two, blocked), 'topics'],
  ['retention', group(calm(), two, { verdict: { name: 'retention' } }), 'topics'],
  ['coordNoLeader', group(calm(), two, {}, { coord_lost: { cause: 'no_leader', since: 1, broker: 2 } }), 'description'],
  ['coordAside', group(calm(), two, {}, { coord_lost: { cause: 'aside', since: 1, broker: 2 } }), 'description'],
  ['manualStopped', group([], [], { coordination: 'manual', active: 'inactive', lag: 3 }), 'topics'],
  ['manualIndiscernible', group([], [], { coordination: 'manual', active: 'inactive', lag: 1, indiscernible: true }), 'topics'],
  ['staticGone', group(calm(), two, {}, { static_gone: [{ instance: 'i-1', partitions: [2, 3], last_commit: 1, not_before: 2 }] }), 'members'],
  ['noMember', group([], []), 'members'],
  ['noMemberLost', group([], [], { lost: 12 }), 'topics'],
  ['past', group([pos(0, 'a', { beyond_end: 7 })], [member('a', 'h1')]), 'topics'],
  ['catchingUp', group([pos(0, 'a', { ...late, rate: 20 }), pos(1, 'b', { ...late, rate: 20 })], two), 'topics'],
  ['keepingPace', group([pos(0, 'a', { ...late, rate: 10 }), pos(1, 'b', { ...late, rate: 10 })], two), 'members'],
  ['addMembers', group([pos(0, 'a', { ...late, rate: 5 }), pos(1, 'b', { ...late, rate: 5 })], two, {}, { positions_total: 12, members_need: { members: 2, need: 5, cap: 12, by: 'partitions', percent: 50 } }), 'members'],
  ['addMembersCapped', group([pos(0, 'a', { ...late, rate: 5 }), pos(1, 'b', { ...late, rate: 5 })], two, {}, { members_need: { members: 2, need: 4, cap: 4, by: 'partitions', capped: true, percent: 50 } }), 'members'],
  ['slowMachine', group([pos(0, 'a', { ...late, rate: 2 }), pos(1, 'b')], two), 'members'],
  ['slowMachineHalf', group([pos(0, 'a', { ...late, rate: 5 }), pos(1, 'b')], two), 'members'],
  ['slowMachineQuiet', group([pos(0, 'a', { ...late, produced: 0 }), pos(1, 'b')], two), 'members'],
  ['holder', group(calm(), [{ ...two[0], to_give_up: { t: [3, 4] } } as GroupMember, two[1]]), 'members'],
  ['flapping', group(calm(), two), 'activity', [1, 2].map((ts_hi) => ({ type: 'group_rebalanced', ts_hi, details: { left: ['a'], counted: true } }))],
  ['churnMost', group(calm(), two, { rebalances: { over: true, count: 90, longest_ms: 0, source: 'stream', top_member: 'a', top_member_moves: 40 } }), 'activity'],
  ['churnUnnamed', group(calm(), two, { rebalances: { over: true, count: 120, longest_ms: 0, source: 'epoch' } }), 'activity'],
  ['churn', group(calm(), two, { rebalances: { over: true, count: 12, longest_ms: 0, source: 'captures' } }), 'activity'],
  ['range', group(calm(), [two[0], member('b', 'h2', [])], {}, { summary: { protocol: 'range' } }), 'members'],
  ['hotPartitions', group([pos(0, 'a', { produced: 100 }), pos(1, 'b'), pos(2, 'a')], two, {}, { balance: { state: 'unbalanced' } }), 'topics'],
  ['unbalanced', group(calm(), two, {}, { balance: { state: 'unbalanced' } }), 'members'],
  ['evenShare', group(calm(), two, {}, { balance: { state: 'unbalanced', cause: 'partitions', members: [{ id: 'a', partitions: 2 }, { id: 'b', partitions: 1 }], even: { partitions: 4, members: [1, 3] } } }), 'members'],
  ['bestShare', group(calm(), two, {}, { balance: { state: 'unbalanced', cause: 'partitions', members: [{ id: 'a', partitions: 2 }, { id: 'b', partitions: 1 }] } }), 'members'],
  ['none', group(calm(), two), null],
];

for (const [code, detail, view, events] of cases) {
  test(`the advice ${code}: its sentence, filled, and the tab of its cause`, () => {
    const found = advice(detail, events).findIndex((a) => a.code === code);
    assert.ok(found >= 0, `advice does not give ${code}`);
    const c = groupConseils(detail, events ?? [], opts())[found];
    assert.equal(c.texteTestid, code === 'stuck' ? 'group-advice-blocked' : code === 'retention' ? 'group-advice-retention' : `group-advice-do-${code}`);
    assert.doesNotMatch(c.texte, /[{}?]\w|undefined/, c.texte);
    assert.equal(c.href, view === null ? undefined : `/g?view=${view}`);
    assert.equal(c.voir === undefined, view === null);
  });
}

test('the values are written as the sentence asks: lists of partitions, plural forms, dates', () => {
  const holder = group(calm(), [{ ...two[0], to_give_up: { t: [3, 4] } } as GroupMember, two[1]]);
  assert.match(groupConseils(holder, [], opts())[0].texte, /rendu p3 et p4, personne ne les lit/);
  const events = [1000, 2000].map((ts_hi) => ({ type: 'group_rebalanced', ts_hi, details: { left: ['a'], counted: true } }));
  assert.match(groupConseils(group(calm(), two), events, opts())[0].texte, /depuis @1000\./);
});

test('a share that the partitions do not allow to better: the sentences, in French and in English', () => {
  const held = [{ id: 'a', partitions: 2 }, { id: 'b', partitions: 1 }];
  const d = (even?: { partitions: number; members?: number[] }) => group(calm(), two, {}, { balance: { state: 'unbalanced', cause: 'partitions', members: held, even } });
  const en: AdviceOpts['tr'] = { ...tr, t: (key, vars) => fill(key, vars, catalogueEn), tn: (key, n, vars = {}) => fill(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }, catalogueEn), lang: 'en' };
  const say = (detail: GroupDetail, words = tr) => groupConseils(detail, [], opts({ tr: words }))[0].texte;
  const full = d({ partitions: 4, members: [1, 3] });
  assert.equal(say(full), 'Rien d’urgent : personne n’est en retard. 3 partitions ne se partagent pas également entre 2 membres. Pour l’égalité : 4 partitions sur le topic t ou 1 ou 3 membres.');
  assert.equal(say(full, en), 'Nothing urgent: no one is late. 3 partitions cannot be shared equally between 2 members. For an even share: 4 partitions on the topic t or 1 or 3 members.');
  assert.match(say(d({ partitions: 0, members: [3] })), /Pour l’égalité : 3 membres\.$/);
  assert.match(say({ ...d({ partitions: 4 }), topics: [] }), /Pour l’égalité : 4 partitions en tout\.$/);
  assert.equal(say(d()), 'Rien d’urgent : personne n’est en retard. Ces 3 partitions ne peuvent pas être mieux partagées entre 2 membres.');
  assert.equal(say(d(), en), 'Nothing urgent: no one is late. These 3 partitions cannot be shared better between 2 members.');
});

test('many partitions: the first ones and the count of the others; of several topics, their count', () => {
  const holds = (to_give_up: Record<string, number[]>) => groupConseils(group(calm(), [{ ...two[0], to_give_up } as GroupMember, two[1]]), [], opts())[0].texte;
  assert.match(holds({ t: [1, 2, 3, 4] }), /rendu p1, p2, p3 et p4, /);
  assert.match(holds({ t: [1, 2, 3, 4, 5, 6] }), /rendu p1, p2, p3 et 3 autres, /);
  assert.match(holds({ t: [0, 1], u: [0] }), /rendu 3 partitions, /);
});

test('the retention: its own view of the tab Lag, and no link once there', () => {
  const [, detail] = cases.find(([code]) => code === 'retention')!;
  const seen: (Record<string, string | undefined> | undefined)[] = [];
  const href: AdviceOpts['href'] = (view, extra) => (seen.push(extra), `/g?view=${view}`);
  assert.equal(groupConseils(detail, [], opts({ href }))[0].testid, 'group-advice-retention-link');
  assert.deepEqual(seen, [{ sub: 'retention' }]);
  assert.equal(groupConseils(detail, [], opts({ here: 'topics' }))[0].href, undefined);
});

test('nothing asked: one sentence, no link', () => {
  const out = groupConseils(group(calm(), two), [], opts());
  assert.deepEqual(out.map((c) => [c.texte, c.href, c.action]), [['Rien. Aucune partition ne demande d’action.', undefined, undefined]]);
});

test('a stuck partition says since when and how much is left, and nothing of what is not known', () => {
  const say = (b: object) => groupConseils(group(calm(), [], { blocked: [{ topic: 't', partition: 1, ...b }] }), [], opts())[0].texte;
  assert.match(say({ lag: 5, since: 1000 }), / Arrêtée depuis @1000\. Retard : 5\.$/);
  assert.match(say({ since: 1000, no_commit: true }), / Arrêtée depuis @1000 au moins\.$/);
  assert.doesNotMatch(say({}), /Arrêtée|Retard/);
});

test('the jump over the blocking message comes first, with every stuck partition; without it, the link alone', () => {
  const detail = group(calm(), [], blocked);
  const out = groupConseils(detail, [], opts());
  assert.deepEqual(out.map((c) => c.texteTestid), ['group-advice-blocked', 'group-advice-do-noMember']);
  assert.equal(out[0].action?.texte, 'Sauter les 2 messages bloquants…');
  assert.match(out[0].texte, / La partition p3 est figée aussi\.$/);
  assert.equal(out[0].testid, 'group-advice-blocked-skip');
  skipped.length = 0;
  out[0].action!.run();
  assert.deepEqual(skipped, [['t', [1, 3]]]);
  const shut = groupConseils(detail, [], opts({ skip: undefined }))[0];
  assert.equal(shut.action, undefined);
  assert.equal(shut.testid, 'group-advice-blocked-see');
  assert.equal(shut.href, '/g?view=topics');
});

test('on the tab that shows the cause, the sentence alone: a link would lead where the reader already is', () => {
  const [, detail] = cases.find(([code]) => code === 'slowMachine')!;
  assert.equal(groupConseils(detail, [], opts({ here: 'members' }))[0].href, undefined);
  assert.equal(groupConseils(detail, [], opts({ here: 'flow' }))[0].href, '/g?view=members');
});

test('at a past date: no advice', () => {
  assert.deepEqual(groupConseils(group(calm(), two, blocked), [], opts({ at: 1000 })), []);
});

test('a member the rebalance waits for is named with since when, once, with a link', () => {
  const members = [{ ...two[0], to_give_up: { t: [3, 4] } } as GroupMember, two[1]];
  const said = groupConseils(group(calm(), members, {}, { lagging: { a: 5000 } }), [], opts());
  assert.equal(said.filter((c) => c.texte.includes('c-a')).length, 1);
  assert.match(said[0].texte, /c-a depuis @5000\. .*t 3, t 4/);
  assert.equal(said[0].href, '/g?view=members');
});

test('the holder of a hot partition is named with its machine', () => {
  const hot = { name: 'ok', proofs: [{ code: 'hot_partition', values: { member: 'a', client_id: 'c-a', host: 'h1' } }] };
  const detail = group([pos(0, 'a', { produced: 100 }), pos(1, 'b'), pos(2, 'a')], two, { verdict: hot }, { balance: { state: 'unbalanced' } });
  const said = groupConseils(detail, [], opts()).find((c) => c.texteTestid === 'group-advice-do-hotPartitions');
  assert.match(said?.texte ?? '', /c-a sur h1\./);
});
