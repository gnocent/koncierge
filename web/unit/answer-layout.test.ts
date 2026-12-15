// The order and the fold of an answer with a chart. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { arrange, fold } from '../src/lib/answer-layout.ts';
import type { Segment } from '../src/lib/assistant.svelte.ts';

const md = (html: string): Segment => ({ kind: 'md', html });
const chart = (id: string): Segment => ({ kind: 'chart', chart: { id } as never });
const kinds = (p: Segment[]) => p.map((s) => (s.kind === 'md' ? s.html : `#${(s as { chart: { id: string } }).chart.id}`));

test('the first chart comes first, the others stay in place', () => {
  const out = arrange([md('<p>Intro.</p>'), chart('a'), md('<p>Suite.</p>'), chart('b'), md('<p>Fin.</p>')]);
  assert.deepEqual(kinds(out), ['#a', '<p>Intro.</p>', '<p>Suite.</p>', '#b', '<p>Fin.</p>']);
});

test('the line that only announces the chart is removed', () => {
  assert.deepEqual(kinds(arrange([md('<p>Voici la courbe :</p>'), chart('a'), md('<p>Suite.</p>')])), ['#a', '<p>Suite.</p>']);
  assert.deepEqual(kinds(arrange([md('<p>Intro.</p><p>Here is the chart:</p>'), chart('a')])), ['#a', '<p>Intro.</p>']);
  assert.deepEqual(kinds(arrange([md('<p>Intro.<br>Voici :</p>'), chart('a')])), ['#a', '<p>Intro.</p>']);
});

test('a line that is too long, or without a colon, is kept', () => {
  const long = `<p>${'x'.repeat(61)} :</p>`;
  assert.deepEqual(kinds(arrange([md(long), chart('a')])), ['#a', long]);
  assert.deepEqual(kinds(arrange([md('<p>Voici la courbe.</p>'), chart('a')])), ['#a', '<p>Voici la courbe.</p>']);
});

test('an answer without a chart is unchanged and not folded', () => {
  const p = [md('<p>Un.</p><p>Deux.</p>')];
  assert.equal(arrange(p), p);
  assert.deepEqual(fold(p), { shown: p, hidden: [] });
});

test('one paragraph: nothing to fold', () => {
  const f = fold(arrange([chart('a'), md('<p>Seul.</p>')]));
  assert.equal(f.hidden.length, 0);
  assert.deepEqual(kinds(f.shown), ['#a', '<p>Seul.</p>']);
});

test('several paragraphs: the first is shown, the rest and the later parts are folded', () => {
  const f = fold(arrange([chart('a'), md('<p>Un.</p>\n<p>Deux.</p>'), chart('b'), md('<p>Fin.</p>')]));
  assert.deepEqual(kinds(f.shown), ['#a', '<p>Un.</p>']);
  assert.deepEqual(kinds(f.hidden), ['<p>Deux.</p>', '#b', '<p>Fin.</p>']);
});

test('an announce line with a figure is a conclusion and is kept', () => {
  const h = '<p>Le broker 3 porte 26 leaders, répartis ainsi :</p>';
  assert.deepEqual(kinds(arrange([md(h), chart('a')])), ['#a', h]);
});

test('a table is folded with its wrapper, without an orphan tag', () => {
  const table = '<div class="table"><table><tr><td>1</td></tr></table></div>';
  const out = fold([chart('a'), md(`${table}<p>Suite.</p>`)]);
  assert.deepEqual(kinds(out.shown), ['#a', table]);
  assert.deepEqual(kinds(out.hidden), ['<p>Suite.</p>']);
});

test('a first block that is only a heading stays visible with the next one', () => {
  let out = fold([chart('a'), md('<h3>Détail</h3><p>Un.</p><p>Deux.</p>')]);
  assert.deepEqual(kinds(out.shown), ['#a', '<h3>Détail</h3><p>Un.</p>']);
  assert.deepEqual(kinds(out.hidden), ['<p>Deux.</p>']);
  out = fold([chart('a'), md('<p><strong>Résumé</strong></p><p>Un.</p><p>Deux.</p>')]);
  assert.deepEqual(kinds(out.shown), ['#a', '<p><strong>Résumé</strong></p><p>Un.</p>']);
});
