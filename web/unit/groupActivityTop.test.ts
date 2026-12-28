// The answer and the five figures of Activity, and the object at fault: `npm run test:unit`.
import { partsSaid } from '../src/pages/group/activity/facts.ts';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { story } = await import('../src/lib/groupDay.ts');
const { topline } = await import('../src/pages/group/activity/top.ts');
const { atFault, readChoice, writeChoice } = await import('../src/lib/groupChoice.ts');

// The words are their keys and variables.
const say = (key: string, vars: object = {}) => `${key}${JSON.stringify(vars)}`;
const words = { t: say, tn: (key: string, n: number, vars: object = {}) => say(key, { n, ...vars }) } as never;

const range = (n: number) => Array.from({ length: n }, (_, i) => i);
const AT = 2_000_000;

interface Over { members?: number; late?: number[]; past?: boolean; lost?: number; idle?: number }
function build({ members = 2, late = [], past = false, lost, idle = 0 }: Over = {}) {
  const list = range(members).map((i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.${i}.1` }));
  const positions = range(4).map((p) => ({
    topic: 't', partition: p, member: members && p < 4 - idle ? list[p % members].id : undefined,
    lag: late.includes(p) ? 100 * (p + 1) : 0, rate: 4, produced: 5, behind: late.includes(p) ? 600_000 : 0,
    beyond_end: past ? 10 : undefined, lost: lost && p === 0 ? lost : undefined,
  }));
  const detail = { at: AT * 1000, summary: { name: 'g', behind: { lo: 600_000, age: 600_000 } }, group: { name: 'g', state: 'Stable', members: list }, positions, positions_total: 4, topics: [{ topic: 't', partitions: 4, lag: 0 }], brokers: [], roles: {} } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  return { model, detail, top: topline({ model, story: story(model, []), detail, at: undefined, words }) };
}

test('the five figures, always the same and in the same order', () => {
  for (const over of [{}, { members: 0, late: [0] }, { past: true }]) {
    const { items } = build(over).top;
    assert.deepEqual(items.map((i) => i.id), ['read', 'share', 'age', 'lag', 'members']);
    assert.deepEqual(items.map((i) => i.valeurTestid), [undefined, 'group-catchup', 'group-behind', 'group-lag', undefined]);
  }
});

test('the answer: the first that holds wins', () => {
  assert.match(build({ members: 0, late: [0] }).top.verdict.nom, /top\.silent/);
  assert.match(build({ past: true }).top.verdict.nom, /top\.unread\{"topic":"t"\}/);
  const slow = build({ late: [0, 2] }).top.verdict;
  assert.equal(slow.niveau, 'bad');
  assert.match(slow.texte, /top\.oneMachine/);
  assert.doesNotMatch(build({ late: [0, 1] }).top.verdict.texte, /oneMachine/);
  // The pill of the consumer group is amber under 5 min: so are its answer and the age.
  const { model, detail } = build({ late: [0, 2] });
  const amber = topline({ model, story: story(model, []), detail: { ...detail, summary: { ...detail.summary, level: { state: 'warn' } } } as GroupDetail, at: undefined, words });
  assert.deepEqual([amber.verdict.niveau, amber.items.find((i) => i.id === 'age')?.niveau], ['warn', 'warn']);
  assert.equal(build({ idle: 1 }).top.verdict.niveau, 'warn');
  assert.equal(build().top.verdict.nom, 'gactivity.top.keeps{}');
});

test('the bytes that are read are an estimate, a floor when a topic has no known size, and a real 0', () => {
  const read = (summary: object, over: Over = {}) => {
    const { model, detail } = build(over);
    return topline({ model, story: story(model, []), detail: { ...detail, summary: { ...detail.summary, ...summary } } as GroupDetail, at: undefined, words }).items[0].valeur?.replaceAll('\u00a0', ' ').replaceAll('\u202f', ' ');
  };
  assert.equal(read({ read_bytes: 2048 }), '≈ 2 Kio/s');
  assert.equal(read({ read_bytes: 2048, bytes_partial: true }), '≥ 2 Kio/s');
  assert.equal(read({ read_bytes: 0 }), '0 o/s');
  assert.equal(read({}, { members: 0 }), '0 o/s');
});

test('what is not known is a dash with its reason, never 0', () => {
  const read = build().top.items[0];
  assert.equal(read.valeur, '–');
  assert.equal(read.indisponible, true);
  assert.ok(read.bulle);
});

test('erased messages: what is still readable, and what was lost', () => {
  const items = build({ members: 0, late: [0], lost: 40 }).top.items;
  assert.equal(items[3].valeur, '60');
  assert.equal(items[4].valeur, '40');
});

test('the choice of the address, and the older link that names a topic', () => {
  const { model } = build({ late: [1] });
  assert.deepEqual(readChoice('t', model), { kind: 'topic', key: 't' });
  assert.deepEqual(readChoice('partition:t/2', model), { kind: 'partition', key: 't/2' });
  assert.deepEqual(readChoice('host:10.0.1.1', model), { kind: 'host', key: '10.0.1.1' });
  assert.equal(readChoice('host:gone', model), null);
  assert.equal(readChoice(null, model), null);
  assert.equal(writeChoice({ kind: 'member', key: 'm0' }), 'member:m0');
});

test('the object at fault', () => {
  assert.deepEqual(atFault(build({ members: 0, late: [0, 3] }).model), { kind: 'partition', key: 't/3' });
  assert.deepEqual(atFault(build({ past: true }).model), { kind: 'topic', key: 't' });
  assert.deepEqual(atFault(build({ late: [1] }).model), { kind: 'host', key: '10.0.1.1' });
  assert.equal(atFault(build({ members: 1 }).model), null);
});

test('at a past date a figure that does not exist goes, the others stay', () => {
  const { model, detail } = build({ late: [0] });
  const items = topline({ model, story: story(model, []), detail, at: AT * 1000, words }).items;
  assert.deepEqual(items.map((i) => i.id), ['share', 'age', 'lag', 'members']);
});

test('at a date long past: the answer and the figures come from the readings and the total', () => {
  const past = (readings: object[], points: number[]) => {
    const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members: [{ id: 'm0', client_id: 'app', client_host: '10.0.0.1' }] }, positions: null, positions_total: 0, readings, brokers: [], roles: {} } as unknown as GroupDetail;
    const model = groupModel({ detail, grids: {}, at: AT * 1000, total: points.map((v, i) => ({ t: AT - 3600 * (points.length - i), v })), period: { from: (AT - 86400) * 1000, to: AT * 1000, cols: 96 } });
    return topline({ model, story: story(model, []), detail, at: AT * 1000, words });
  };
  const late = past([{ topic: 't', rate: 3323, lag: 900, behind: { age: 7_800_000 } }], [100, 1_600_000, 900]);
  assert.match(late.verdict.nom, /top\.lateAt/);
  assert.match(late.verdict.texte, /top\.mostUnread\{"n":"1,6 M"/);
  assert.deepEqual(late.items.map((i) => i.id), ['share', 'age', 'lag']);
  const up = past([{ topic: 't', rate: 3034, lag: 0, behind: { age: 0 } }], [0, 0]);
  assert.match(up.verdict.nom, /top\.upAt/);
  assert.equal(up.verdict.texte, '');
});

test('at a date long past: green says up to date and nothing else', () => {
  const level = (age: number | null, lag: number) => {
    const readings = [{ topic: 't', rate: 1, lag, behind: age === null ? undefined : { age } }];
    const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members: [] }, positions: null, positions_total: 0, readings, brokers: [], roles: {} } as unknown as GroupDetail;
    const model = groupModel({ detail, grids: {}, at: AT * 1000 });
    return topline({ model, story: story(model, []), detail, at: AT * 1000, words }).verdict.niveau;
  };
  assert.equal(level(0, 0), 'ok'); // up to date
  assert.equal(level(null, 0), 'ok'); // nothing waits
  assert.equal(level(null, 900), 'mute'); // waits, since when is not known
  assert.equal(level(59_000, 900), 'ok');
  assert.equal(level(60_000, 900), 'warn');
  assert.equal(level(299_000, 900), 'warn');
  assert.equal(level(300_000, 900), 'bad');
});

test('a manual group: the number of members is not known, and the sentence on how it is judged goes in the bubble', () => {
  const of = (over: object) => {
    const { detail } = build({ members: 0 });
    Object.assign(detail.summary, { coordination: 'manual' }, over);
    const model = groupModel({ detail, grids: {}, at: AT * 1000 });
    return topline({ model, story: story(model, []), detail, at: undefined, words });
  };
  const running = of({ active: 'active', active_source: 'stream' });
  const last = running.items.at(-1)!;
  assert.deepEqual([last.id, last.valeur, last.libelle, last.to], ['members', say('gactivity.top.unknown'), say('gactivity.top.memberCount'), 'flow']);
  assert.equal(running.verdict.bulle, say('group.manual.active'));
  assert.equal(of({ active: 'active', active_source: 'captures' }).verdict.bulle, say('group.manual.activePositions'));
  const unsure = of({ active: 'unknown' }).verdict;
  assert.deepEqual([unsure.niveau, unsure.bulle], ['mute', say('group.manual.unknown')]);
  const pending = of({}).verdict;
  assert.deepEqual([pending.niveau, pending.bulle], ['mute', say('group.manual.pending')]);
  // Judged stopped: nobody reads, as for any group.
  const stopped = of({ active: 'inactive' });
  assert.equal(stopped.verdict.niveau, 'bad');
  assert.equal(stopped.verdict.bulle, undefined);
});

test('nobody listed and a verdict the server could not give: its word, and no red', () => {
  const { model, detail } = build({ members: 0, late: [0] });
  const summary = { ...detail.summary, verdict: { name: 'unknown', proofs: [] } };
  const top = topline({ model, story: story(model, []), detail: { ...detail, summary } as unknown as GroupDetail, at: undefined, words });
  assert.deepEqual([top.verdict.niveau, top.verdict.nom], ['mute', 'verdict.unknown{}']);
  assert.deepEqual(top.items.filter((i) => ['read', 'age'].includes(i.id)).map((i) => i.niveau), [undefined, undefined]);
});

test('the gap between members says how many times, and the verdict where it was read', () => {
  const { detail } = build();
  const uneven = { ...detail, positions: detail.positions!.map((p) => ({ ...p, rate: p.partition % 2 ? 4 : 12 })), summary: { ...detail.summary, verdict: { name: 'slow', proofs: [] } } } as GroupDetail;
  const model = groupModel({ detail: uneven, grids: {}, at: AT * 1000 });
  const { verdict, items } = topline({ model, story: story(model, []), detail: uneven, at: undefined, words });
  const tile = items.find((i) => i.id === 'members')!;
  assert.match(tile.libelle, /top\.times\{.*"x":"3"/);
  assert.match(verdict.bulle!, /verdict\.source\.captures/);
  assert.equal(build().top.verdict.bulle, undefined);
});

test('a late group says the word of the server, not « slow » under a pill that says blocked', () => {
  const { model, detail } = build({ late: [0, 2] });
  const said = (name: string) => topline({ model, story: story(model, []), detail: { ...detail, summary: { ...detail.summary, verdict: { name, proofs: [] } } } as GroupDetail, at: undefined, words }).verdict.nom;
  assert.equal(said('stuck'), 'verdict.stuck{}');
  assert.equal(said('retention'), 'verdict.retention{}');
  assert.doesNotMatch(said('slow'), /verdict\./);
});

test('a folded line names the topic of its partitions when the group reads several', () => {
  const rows = [{ topic: 'a', partition: 0 }, { topic: 'b', partition: 2 }, { topic: 'a', partition: 1 }];
  assert.equal(partsSaid(rows, true), 'a p0, p1 · b p2');
  assert.equal(partsSaid(rows.slice(0, 1), false), 'p0');
});

test('no member and nothing late: « idle », grey, and no figure in red', () => {
  const { model, detail } = build({ members: 0 });
  const summary = { name: 'g', verdict: { name: 'idle', proofs: [] } };
  const { verdict, items } = topline({ model, story: story(model, []), detail: { ...detail, summary } as never, at: undefined, words });
  assert.deepEqual([verdict.niveau, verdict.nom], ['mute', 'verdict.idle{}']);
  assert.deepEqual(items.filter((i) => i.niveau === 'bad'), []);
});

test('3. the rebalances said are those that count, not every one drawn', () => {
  const { model, detail } = build();
  const restless = { ...model, restless: true };
  const ev = (at: number, counted: boolean) => ({ type: 'group_rebalanced', ts_hi: (AT - at) * 1000, details: { counted, left: ['m1'], joined: ['m2'] } });
  const s = story(restless, [ev(100, true), ev(200, false), ev(300, false)] as never);
  const r = topline({ model: restless, story: s, detail, at: undefined, words });
  assert.match(r.verdict.nom, /top\.rebalances\{"n":1,/);
});

test('the share read says its bytes in its bubble, after the long words when the short ones are shown', () => {
  const { model, detail } = build();
  const of = (short: boolean, volume = (read: number | null, produced: number | null): string | undefined => `${read} of ${produced} B/s`) =>
    topline({ model, story: story(model, []), detail, at: undefined, words, short, volume }).items.find((i) => i.id === 'share')!;
  assert.equal(of(false).bulle, '16 of 20 B/s');
  assert.match(of(true).bulle!, /^gactivity\.top\.readShare\{.*\} · 16 of 20 B\/s$/);
  assert.equal(of(false, () => undefined).bulle, undefined);
});
