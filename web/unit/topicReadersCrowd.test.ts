// The crowd of the readers of a topic: the filter, and who goes in the lines and in the sheaf: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Facts, Kind, Reader } from '../src/pages/topic/readers/facts.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { shownFacts } = await import('../src/pages/topic/readers/table.ts');
const { readFrame } = await import('../src/pages/topic/readers/frame.ts');

const reader = (kind: Kind, i: number): Reader => ({ group: `${kind}-${i}`, kind, word: 'ok', tone: 'ok', since: null, age: kind === 'ok' ? 0 : 600, atLeast: false, rows: null, from: { group: `${kind}-${i}`, members: 1, ...(i ? {} : { team: 'Payments' }) } as Reader['from'] });
const kinds: Kind[] = [...Array<Kind>(4).fill('late'), 'unmeasured', 'unmeasured', ...Array<Kind>(6).fill('ok')];
const facts: Facts = { at: 0, readers: kinds.map(reader), crowd: true, counts: { late: 4, stopped: 0, unmeasured: 2, ok: 6 }, worst: 600, limit: null, endless: false, unsaid: null };

test('the two not measured stand on their own lines, out of the sheaf', () => {
  const g = readFrame({ facts, width: 1131, height: 568 });
  assert.deepEqual(g.lines.filter((l) => l.kind === 'unmeasured').map((l) => l.reader?.group), ['unmeasured-4', 'unmeasured-5']);
  assert.ok(g.sheaf!.readers.every((r) => r.kind === 'ok'));
});

test('a filter keeps the order; five or less are drawn as usual', () => {
  assert.equal(shownFacts(facts, '', undefined), facts);
  const few = shownFacts(facts, '', 'late');
  assert.deepEqual([few.readers.length, few.crowd, few.worst], [4, false, 600]);
  assert.deepEqual(shownFacts(facts, 'paym', undefined).readers.map((r) => r.group), ['late-0']);
  assert.equal(shownFacts(facts, 'nothing', undefined).readers.length, 0);
});

test('ten lines at least, and a stopped reader is always named among them', () => {
  const late = Array.from({ length: 20 }, (_, i) => reader(i === 19 ? 'stopped' : 'late', i));
  const g = readFrame({ facts: { ...facts, readers: late, counts: { late: 19, stopped: 1, unmeasured: 0, ok: 0 } }, width: 1131, height: 420 });
  assert.equal(g.lines.length, 10);
  assert.equal(g.lines.at(-2)!.reader?.group, 'stopped-19');
  assert.equal(g.lines.at(-1)!.reader, null);
  assert.deepEqual(g.lines.at(-1)!.more.map((r) => r.group), late.slice(10, 19).map((r) => r.group));
});

test('two not measured keep a line each, beside the ten behind', () => {
  const list = [...Array.from({ length: 12 }, (_, i) => reader('late', i)), reader('unmeasured', 12), reader('unmeasured', 13)];
  const g = readFrame({ facts: { ...facts, readers: list, counts: { late: 12, stopped: 0, unmeasured: 2, ok: 0 } }, width: 1131, height: 420 });
  assert.deepEqual(g.lines.filter((l) => l.kind === 'unmeasured').map((l) => l.reader?.group), ['unmeasured-12', 'unmeasured-13']);
  assert.equal(g.lines.filter((l) => l.kind === 'behind' && l.reader).length, 10);
});
