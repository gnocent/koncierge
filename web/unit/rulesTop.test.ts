// The head of the rules of a cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ClusterRulesView } from '../src/lib/api/alerts.ts';
import { todo, topline } from '../src/pages/alerts/rules/top.ts';

const t = ((k: string, v?: Record<string, unknown>) => `${k}${v ? ` ${JSON.stringify(v)}` : ''}`) as never;
const tn = ((k: string, n: number, v?: object) => `${k} ${JSON.stringify({ n, ...v })}`) as never;
const words = { t, tn, day: (ms: number) => `d${ms}`, hour: (ms: number) => `h${ms}` };
const shipped = (state: string, o: object = {}) => ({ kind: 'k', active: true, state, ...o });
const mine = (state: string, o: object = {}) => ({ name: 'r', kind: 'threshold', state_now: { state, measured_at: 1, ...o } });
const run = (o: object) => topline({ view: { items: [], shipped: [], thresholds: [], ...o } as unknown as ClusterRulesView, words });
const figures = (s: ReturnType<typeof run>) => s.items.map((i) => [i.valeur, i.libelle, i.niveau]);

test('not read: no figure is a zero', () => {
  const s = topline({ view: null, words });
  assert.equal(s.verdict.nom, 'rboard.top.unread');
  assert.deepEqual(s.items.map((i) => [i.valeur, i.indisponible]), [['–', true], ['–', true], ['–', true], ['–', true]]);
  assert.equal(run({ shipped: [shipped('unknown')] }).verdict.nom, 'rboard.top.unread');
});

test('nothing judged is not a calm', () => {
  const s = run({ shipped: [shipped('idle'), shipped('covered'), shipped('unmeasured')] });
  assert.deepEqual([s.verdict.niveau, s.verdict.nom], ['mute', 'rboard.top.idle']);
});

test('calm: what is evaluated watches, a rule on events too', () => {
  const s = run({ items: [{ name: 'e', kind: 'event' }, mine('calm')], shipped: [shipped('calm'), shipped('idle'), shipped('covered')] });
  assert.deepEqual([s.verdict.niveau, s.verdict.nom, s.verdict.texte], ['ok', 'rboard.top.calm', 'rboard.top.watch {"n":3}']);
});

test('ringing comes first, with the oldest start known; a cluster gone silent before all', () => {
  const o = { items: [mine('crossed', { since: 50, began: 20 })], shipped: [shipped('crossed', { since: 30 }), shipped('past')] };
  const s = run(o);
  assert.deepEqual([s.verdict.niveau, s.verdict.nom, s.verdict.texte], ['bad', 'rboard.top.rings {"n":2,"m":3}', 'rboard.top.since {"d":"d20"}']);
  assert.equal(run({ shipped: [shipped('crossed')] }).verdict.texte, '');
  assert.equal(run({ ...o, silent_since: 7 }).verdict.nom, 'rboard.top.stale {"d":"d7"}');
});

test('past: when it rings, or that it has not', () => {
  assert.equal(run({ items: [mine('past', { rings_at: 90 })] }).verdict.texte, 'rboard.top.ringsAt {"h":"h90"}');
  assert.equal(run({ shipped: [shipped('past')] }).verdict.texte, 'rboard.top.notRung');
});

test('figures: never evaluated, muted and over, channels', () => {
  const off = shipped('crossed', { active: false });
  const s = run({ items: [mine('unmeasured', { measured_at: undefined })], shipped: [shipped('calm'), off], channels: [] });
  assert.deepEqual(figures(s), [
    ['rboard.top.mine {"n":1}', 'rboard.top.never {"n":1}', 'warn'],
    ['rboard.top.shipped {"n":2}', 'rboard.top.watching {"n":1}', undefined],
    ['rboard.top.muted {"n":1}', 'rboard.top.hot {"n":1}', 'warn'],
    ['rboard.top.noChannel', 'rboard.top.nobody', 'warn'],
  ]);
  assert.equal(run({}).items[3].indisponible, true);
  assert.deepEqual(figures(run({ channels: [{ failing: true }, { failing: false }] }))[3], ['rboard.top.channels {"n":2}', 'rboard.top.failing {"n":1}', 'bad']);
});

test('what to do: the first case that applies, nothing when nothing was judged', () => {
  const ask = (o: object) => todo({ view: { items: [], shipped: [], thresholds: [], ...o } as unknown as ClusterRulesView, words, name: (k) => k });
  assert.equal(ask({ shipped: [shipped('unknown'), shipped('covered')] }), null);
  assert.equal(ask({ shipped: [shipped('calm')] })?.text, 'rboard.todo.none');
  assert.equal(ask({ shipped: [shipped('crossed')], channels: [] })?.channel, true);
  assert.equal(ask({ items: [mine('unmeasured', { measured_at: undefined, why: 'no_agent' })], shipped: [shipped('crossed')], channels: [] })?.text, 'rboard.todo.never {"x":"r"}');
  assert.equal(ask({ channels: [{ channel: 'ops', failing: true }] })?.text, 'rboard.todo.channel {"x":"ops"}');
  assert.equal(ask({ channels: [{ channel: 'ops', failing: true }] })?.name, 'ops');
});

const advised = (o: object) => todo({ view: { items: [], shipped: [], thresholds: [], ...o } as unknown as ClusterRulesView, words, name: (k) => k })?.text;

test('rules that lost their measure are counted and take the green away', () => {
  const lost = mine('unmeasured', { measured_at: 5, why: 'no_value' });
  const s = run({ items: [lost, lost, mine('unknown'), mine('calm')], channels: [] });
  assert.deepEqual([s.verdict.niveau, s.verdict.nom], ['mute', 'rboard.top.blindRules {"n":3}']);
  assert.deepEqual([s.items[0].libelle, s.items[0].niveau], ['rboard.top.blind {"n":3}', 'warn']);
  assert.equal(advised({ items: [lost, mine('calm')], channels: [] }), 'rboard.todo.blind {"n":1}');
});

test('an agent is advised only for a rule that lacks one', () => {
  const blank = (why: string) => mine('unmeasured', { measured_at: undefined, why });
  assert.equal(advised({ items: [blank('not_read')], shipped: [shipped('calm')] }), 'rboard.todo.blind {"n":1}');
  assert.equal(advised({ items: [blank('no_object')], shipped: [shipped('calm')] }), 'rboard.todo.noObject {"x":"r"}');
});
