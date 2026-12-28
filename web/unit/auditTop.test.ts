// The head of the Audit of every cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AuditGestures } from '../src/lib/api/platform';
import { topline, type Words } from '../src/pages/audit/top.ts';

// The keys and what they are given: the sentences themselves are those of the catalogue.
const words = { t: (k: string, p?: object) => (p ? `${k}${JSON.stringify(p)}` : k), tn: (k: string, n: number) => `${k}:${n}`, about: String, count: String, hour: String } as unknown as Words;

const answer = (more: Partial<AuditGestures>): AuditGestures => ({
  from: 0, to: 86_400_000, step_ms: 360_000, total: 20, natures: { gesture: 9 }, people: 4, rows: [], scope: 'all', own_logins: 1,
  logins: { total: 5, people: 4 }, rights: { total: 0, entries: [] }, known_days: 90, off: { entries: 0, people: 0 }, ...more,
});
const ids = (a: AuditGestures) => topline(a, words)!.items.map((i) => i.id);

test('only the connections of who reads: nothing to draw', () => {
  assert.equal(topline(answer({ total: 1 }), words), null);
});

test('calm: no refusal, nobody outside its hours', () => {
  const top = topline(answer({}), words)!;
  assert.equal(top.verdict.niveau, 'ok');
  assert.deepEqual(ids(answer({})), ['gestures', 'rights', 'logins']);
  assert.equal(top.advice, 'aub.todo.fine');
});

test('a refusal alone does not change the verdict', () => {
  const top = topline(answer({ natures: { denied: 1 } }), words)!;
  assert.equal(top.verdict.niveau, 'ok');
  assert.equal(top.advice, 'aub.todo.refused');
});

test('outside the hours without a moment is amber', () => {
  assert.equal(topline(answer({ off: { entries: 3, people: 2 } }), words)!.verdict.niveau, 'warn');
});

test('the unusual moment leads, and names who to ask', () => {
  const a = answer({ off: { entries: 3, people: 2 }, moment: { from: 0, to: 1, actor: 'secours', new: true, refused: 5, entered: { entry: 1, at: 0 }, gives: { entry: 2, at: 1, to: 'bob', by: 'cli' }, links: [], others: 0 } });
  const top = topline(a, words)!;
  assert.equal(top.verdict.niveau, 'bad');
  assert.equal(top.verdict.nom, 'aub.top.entered:5');
  assert.ok(top.advice.startsWith('aub.todo.moment.right'));
  assert.deepEqual(ids(a), ['off', 'rights', 'logins']);
});

test('what is not read or not judged is left out, never zero', () => {
  const a = answer({ logins: null, rights: null, off: null, habits: 'computing' });
  assert.deepEqual(ids(a), ['gestures', 'habits']);
  assert.equal(topline(a, words)!.advice, 'aub.todo.unjudged');
});

test('nobody judged is not calm, and the accounts said at their hours are the judged ones', () => {
  const none = topline(answer({ off: null, known_days: 6 }), words)!;
  assert.equal(none.verdict.niveau, 'mute');
  assert.equal(none.verdict.texte, 'aub.top.unjudged.days{"days":6}');
  assert.equal(topline(answer({ off: { entries: 0, people: 0, judged: 1 } }), words)!.verdict.texte, 'aub.top.calm.hours:1');
});

test('not all read: floors, and no green', () => {
  const top = topline(answer({ partial: true }), words)!;
  assert.equal(top.verdict.niveau, 'mute');
  assert.equal(top.items[0].valeur, 'aub.atLeast{"what":"aub.top.gestures:9"}');
});

test('some accounts judged only: no green, and it says how many', () => {
  const top = topline(answer({ people: 40, off: { entries: 0, people: 0, judged: 1 } }), words)!;
  assert.equal(top.verdict.niveau, 'mute');
  assert.match(top.verdict.nom, /aub\.top\.some\.of:1\b/);
  assert.equal(top.advice, 'aub.todo.some');
});

test('a partial scope knows only its own clusters', () => {
  const moment = { from: 0, to: 1, actor: 'secours', new: true, refused: 0, entered: { entry: 1, at: 0 }, links: [], others: 0 };
  for (const scope of ['part', 'clusters'] as const) {
    const top = topline(answer({ scope, moment }), words)!;
    assert.match(top.verdict.nom, /aub\.top\.unused\.yours/);
    assert.match(top.verdict.texte, /aub\.top\.never\.yours/);
    assert.match(topline(answer({ scope, moment: { ...moment, entered: undefined } }), words)!.verdict.nom, /aub\.top\.first\.yours/);
  }
});
