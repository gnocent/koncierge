// What the right column says of the object chosen in the list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardRow } from '../src/lib/api/groups.ts';
import type { DetailInput } from '../src/pages/groups/detail.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { detailOf } = await import('../src/pages/groups/detail.ts');

const row = (name: string, more: Partial<BoardRow> = {}): BoardRow => ({ name, members: 3, topics: 1, partitions: 4, lag: 0, ...more }) as BoardRow;
const late = row('billing', { behind: { age: 7_200_000 } as BoardRow['behind'], lag: 1200, read: 40, produced: 100, late_hosts: [{ host: '10.0.0.7' }] });
const words = { t: ((k: string, v?: Record<string, unknown>) => (v ? `${k} ${Object.values(v).join(' ')}` : k)) as never, tn: ((k: string, n: number) => `${k} ${n}`) as never };
const of = (lu: string, more: Partial<DetailInput> = {}) =>
  detailOf({ lu, rows: [late, row('audit', { family: 'audit' })], values: [], nets: [], folded: { late: [], calm: [] }, past: false, mayAlert: true, words, state: () => ({ word: 'slow', tone: 'bad' }), icon: () => 'people', ...more });
const said = (lu: string, more: Partial<DetailInput> = {}) => Object.fromEntries(of(lu, more)!.rows.map((r) => [r.testid!.slice('groups-detail-'.length), r.value]));
const ways = (lu: string, more: Partial<DetailInput> = {}) => of(lu, more)!.ways.map((w) => w.id);

test('a group: its figures, the machine in cause and its ways out', () => {
  const s = said('group:billing');
  assert.deepEqual(Object.keys(s), ['state', 'members', 'topics', 'lag', 'age', 'read', 'produced', 'machine']);
  assert.equal(s.machine, '10.0.0.7');
  assert.deepEqual(ways('group:billing'), ['sheet', 'lag', 'members', 'alert']);
  assert.deepEqual(ways('group:billing', { past: true }), ['sheet', 'lag', 'members']);
});

test('an age known only from below is not « up to date »: just after a start, at least 22 s says nothing', () => {
  const age = (more: object) => said('group:billing', { rows: [row('billing', { lag: 1998, ...more })] }).age;
  assert.equal(age({ behind: { lo: 22_000, open: true, age: 22_000 } }), 'gboard.row.ageUnknown');
  assert.equal(age({ behind: { lo: 0, hi: 3000, age: 3000 } }), 'gboard.row.upToDate');
  assert.equal(age({ behind: undefined }), 'gboard.row.ageUnknown');
  assert.equal(age({ lag: 0, behind: undefined }), 'gboard.row.upToDate');
});

test('a manual group has no members tab, one without a member reads nothing', () => {
  assert.deepEqual(ways('group:billing', { rows: [row('billing', { members: 0, coordination: 'manual' })], mayAlert: false }), ['sheet', 'lag']);
  assert.equal(said('group:billing', { rows: [row('billing', { members: 0 })] }).read, undefined);
});

test('what is gone says nothing', () => {
  assert.equal(of('group:nobody'), null);
  assert.equal(of('fold:late'), null);
  assert.equal(of('family:none'), null);
});

test('a family and a folded line are summed from the rows', () => {
  assert.equal(said('family:billing').late, '1');
  const fold = of('fold:late', { folded: { late: [late], calm: [] } })!;
  assert.deepEqual(fold.names, ['billing']);
  assert.deepEqual(fold.ways[0].params, { as: 'table', sort: 'behind', dir: 'desc' });
});

test('a topic outside the values has its name and its ways only', () => {
  assert.deepEqual(of('topic:orders')!.rows, []);
  assert.deepEqual(ways('topic:orders'), ['topic', 'table']);
  const values = [{ value: 'orders', partitions: 6, late: 2, groups: [{ name: 'billing', of: 1, late_of: 1 }] }];
  assert.deepEqual(of('topic:orders', { values })!.names, ['billing']);
});

test('a subnet counts what the topology says and its late groups', () => {
  const nets = [{ net: '10.0.0.0/24', hosts: 2, members: 5, groups: 3, classes: {} }];
  const values = [{ value: '10.0.0.0/24', partitions: 4, groups: [{ name: 'billing', of: 1, late_of: 1 }] }];
  const s = said('subnet:10.0.0.0/24', { nets, values });
  assert.equal(s.machines, '2');
  assert.equal(s.late, '1');
});

test('a group whose coordinator is lost says which broker', () => {
  assert.equal(said('group:billing', { rows: [row('billing', { coordinator: 3, coordinator_unreachable: true })] }).coordinator, 'group.roles.unreachable 3');
  assert.equal(said('group:billing').coordinator, undefined);
});
