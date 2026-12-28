// The third state of Activity and Description: not measured, coordinator lost, caught up just now: `npm run test:unit`.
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
const { memberShare } = await import('../src/lib/memberShare.ts');
const activity = await import('../src/pages/group/activity/top.ts');
const description = await import('../src/pages/group/description/top.ts');
const facts = await import('../src/pages/group/activity/facts.ts');

const say = (key: string, vars: object = {}) => `${key}${JSON.stringify(vars)}`;
const words = { t: say, tn: (key: string, n: number, vars: object = {}) => say(key, { n, ...vars }) } as never;
const AT = 2_000_000;

interface Over { members?: number; position?: object; positions?: object[]; extra?: object; events?: object[]; since?: number; spell?: boolean }
function build({ members = 2, position = {}, positions, extra = {}, events = [], since }: Over = {}) {
  const list = Array.from({ length: members }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.${i}.1`, assigned: {} }));
  const rows = (positions ?? [{}, position]).map((p, j) => ({ topic: 't', partition: j, member: members ? `m${j % members}` : undefined, leader: 1, lag: 0, rate: 4, produced: 5, behind: 0, ...p }));
  const detail = { at: AT * 1000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members: list }, positions: rows, positions_total: rows.length, topics: [{ topic: 't', partitions: rows.length, lag: 0 }], brokers: [], roles: {}, ...extra } as unknown as GroupDetail;
  const model = groupModel({ detail, grids: {}, at: AT * 1000 });
  const day = facts.dayStory(model, events as never);
  return {
    model, day,
    act: activity.topline({ model, story: day, detail, at: undefined, words, since }),
    desc: description.topline({ model, share: memberShare(detail), group: detail, at: undefined, narrow: false, words }),
  };
}

test('unread of an age not known: grey, counted, never « keeps up »', () => {
  const { act, desc } = build({ position: { lag: 12, behind: null } });
  for (const v of [act.verdict, desc.verdict]) assert.equal(v.niveau, 'mute');
  assert.match(act.verdict.nom, /top\.undated\{"n":1\}/);
  assert.match(desc.verdict.nom, /top\.undated\{"n":1\}/);
});

test('coordinator lost: grey, members unknown, no 0 and no red', () => {
  const { act, desc } = build({ members: 0, position: { lag: 3 }, extra: { coord_lost: { since: 0, cause: 'x' } } });
  assert.equal(act.verdict.niveau, 'mute');
  for (const items of [act.items, desc.items]) {
    assert.ok(items.some((i) => /membersUnknown/.test(i.valeur)));
    assert.ok(items.every((i) => i.niveau !== 'bad' && !/^0(\s|$)/.test(i.valeur)));
  }
});

test('nothing late now and a stretch without end: caught up in the last column, and said', () => {
  const { model } = build();
  model.spell = { since: AT - 10_800, open: false };
  model.total.behindCells = model.total.behindCells.map(() => 600);
  const day = facts.dayStory(model, []);
  assert.equal(day.spell?.until, model.now);
  const top = activity.topline({ model, story: day, detail: { summary: {} } as GroupDetail, at: undefined, words });
  assert.match(top.verdict.nom, /top\.caughtUp/);
});

test('past the end of the log: every position, and a rate that is known', () => {
  const past = { beyond_end: 9, rate: 0 };
  assert.equal(facts.unreadTopics(build({ positions: [past, past] }).model).length, 1);
  assert.equal(facts.unreadTopics(build({ positions: [past, {}] }).model).length, 0);
  assert.equal(facts.unreadTopics(build({ positions: [{ beyond_end: 9, rate: undefined }] }).model).length, 0);
  assert.doesNotMatch(build({ positions: [{ beyond_end: 9, rate: undefined }, {}] }).desc.verdict.nom, /noTopic|top\.dead/);
  // Without its readings, nothing is said of how long.
  assert.match(build({ positions: [past, past] }).act.verdict.texte, /topic\.past/);
});

test('nothing to read only when every produced rate is known and 0', () => {
  assert.equal(facts.nothingProduced([{ produced: 0 }, { produced: null }] as never), false);
  assert.equal(facts.nothingProduced([{ produced: 0 }] as never), true);
});

test('a quiet topic with nothing unread is not at fault', () => {
  const quiet = { produced: 0, rate: 0, last_advance: (AT - 3600) * 1000 };
  const extra = { summary: { name: 'g', reprocess_reason: 'idle' } };
  const tile = (lag: number) => build({ positions: [{ ...quiet, lag }], extra }).desc.items.find((i) => i.id === 'reprocess')!;
  assert.equal(tile(0).niveau, undefined);
  assert.match(tile(0).libelle, /readNothing/);
  assert.equal(tile(5).niveau, 'bad');
});

test('readable messages leave the erased ones out', () => {
  assert.equal(facts.readable({ lag: 100, lost: 40 }), 60);
  assert.equal(facts.readable({ lag: null, lost: 40 }), null);
});

test('events not read since the start of the period: « at least »', () => {
  const events = [{ type: 'group_rebalanced', ts_hi: (AT - 60) * 1000, details: { counted: true } }];
  const { model } = build();
  model.restless = true;
  const day = facts.dayStory(model, events);
  const top = (since: number | null) => activity.topline({ model, story: day, detail: { summary: {} } as GroupDetail, at: undefined, words, since });
  assert.match(top(AT - 3600).verdict.nom, /rebalancesAtLeast/);
  assert.doesNotMatch(top(null).verdict.nom, /AtLeast/);
});
