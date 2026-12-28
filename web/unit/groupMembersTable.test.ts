// The lines of the table of the Members tab: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupModel, Machine, Member, Row } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { table } = await import('../src/pages/group/members/table.ts');

type M = { id: string; host: string; partitions?: number; produced?: number | null; read?: number | null; lag?: number | null; late?: number; rack?: string; cells?: (number | null)[] };

function build(list: M[], o: { rows?: number; late?: boolean } = {}) {
  const members = list.map((m) => ({ partitions: 1, produced: 10, read: 10, lag: 0, late: 0, rack: 'a', ...m, lagCells: m.cells ?? [] })) as unknown as Member[];
  const sum = (l: Member[], k: 'produced' | 'read' | 'lag') => (l.some((m) => m[k] === null) ? null : l.reduce((a, m) => a + m[k]!, 0));
  const of = (l: Member[]) => ({ partitions: l.reduce((a, m) => a + m.partitions, 0), produced: sum(l, 'produced'), read: sum(l, 'read'), lag: sum(l, 'lag'), late: l.reduce((a, m) => a + m.late, 0) });
  const machines = [...new Set(members.map((m) => m.host))].map((host) => {
    const own = members.filter((m) => m.host === host);
    return { ...of(own), host, rack: own[0].rack, members: own };
  }) as unknown as Machine[];
  const model = { members, machines, total: of(members), rows: Array.from({ length: o.rows ?? of(members).partitions }, () => ({}) as Row) } as unknown as GroupModel;
  return table(model);
}
const hosts = (t: ReturnType<typeof table>) => t.lines.filter((l) => l.kind === 'host');
const lines = (t: ReturnType<typeof table>) => t.lines.filter((l) => l.kind === 'member');

test('a line per machine, then its members, in the order of the model', () => {
  const t = build([{ id: 'a', host: 'h2' }, { id: 'b', host: 'h1' }, { id: 'c', host: 'h2' }]);
  assert.deepEqual(t.lines.map((l) => l.key), ['host:h2', 'a', 'c', 'host:h1', 'b']);
});

test('the parts of a machine; under 1 % is said so; not measured is not zero', () => {
  const t = build([{ id: 'a', host: 'h1', produced: 30, read: null, lag: 9999, late: 1 }, { id: 'b', host: 'h2', produced: 10, lag: 1 }]);
  const [h1, h2] = hosts(t);
  assert.deepEqual(h1.produced, { percent: 75, little: false });
  assert.deepEqual(h1.read, { percent: null, little: false });
  assert.deepEqual(h1.lag, { percent: 99.99, little: false });
  assert.equal(h2.lag.little, true);
  assert.equal(lines(t)[0].read.value, null);
});

test('the bars, the fair share, and the mark of the lag only when the group is late', () => {
  const late = build([{ id: 'a', host: 'h', partitions: 3, produced: 30, read: 5, lag: 4000, late: 1 }, { id: 'b', host: 'h', produced: 10, lag: 0 }]);
  const [a, b] = lines(late);
  assert.deepEqual([a.partitions.fraction, b.partitions.fraction, a.partitions.fair], [1, 1 / 3, 2 / 3]);
  assert.deepEqual([a.produced.fraction, a.read.fraction, a.produced.fair, a.read.fair], [1, 5 / 30, 20 / 30, null]);
  assert.deepEqual([a.lag.fraction, a.lag.fair], [1, 0.5]);
  assert.equal(lines(build([{ id: 'a', host: 'h', lag: 3 }]))[0].lag.fair, null);
});

test('one scale for the 24 hours, never under 1 000; small lags fill a small part of their bar', () => {
  assert.equal(build([{ id: 'a', host: 'h', cells: [null, 2] }]).peak, 1000);
  assert.equal(build([{ id: 'a', host: 'h', cells: [null, 5000] }, { id: 'b', host: 'h', cells: [7000] }]).peak, 7000);
  assert.equal(lines(build([{ id: 'a', host: 'h', lag: 10 }]))[0].lag.fraction, 0.01);
});

test('a machine whose members declare several racks says how many', () => {
  assert.equal(hosts(build([{ id: 'a', host: 'h', rack: 'a' }, { id: 'b', host: 'h', rack: 'b' }]))[0].racks, 2);
});

test('a position past the end of the log is not « nothing unread »', async () => {
  const { pastOnly } = await import('../src/lib/groupModel.ts');
  assert.equal(pastOnly({ lag: 0, rows: [{ past: 0 }, { past: 12 }] }), true);
  assert.equal(pastOnly({ lag: 0, rows: [{ past: 0 }] }), false);
  assert.equal(pastOnly({ lag: 5, rows: [{ past: 12 }] }), false);
  assert.equal(pastOnly({ lag: null, rows: [{ past: 12 }] }), false);
});
