import { registerHooks } from 'node:module';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { GroupModel, Machine, Member, Row } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte')) return { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { holderLines, lateTone } = await import('../src/lib/groupHolder.ts');
const { fr } = await import('../src/lib/i18n/groupFilter.ts');

const t = ((key: string, args: Record<string, string> = {}) => Object.entries(args).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), (fr as Record<string, string>)[key] ?? key)) as never;
const row = (topic: string, partition: number, over: Partial<Row> = {}): Row => ({ topic, partition, late: false, lag: 0, behind: 0, read: 10, produced: 10, ...over }) as Row;
const sums = (rows: Row[]) => ({
  rows,
  partitions: rows.length,
  late: rows.filter((r) => r.late).length,
  lag: rows.reduce((n, r) => n + (r.lag ?? 0), 0),
  read: rows.reduce((n, r) => n + (r.read ?? 0), 0),
  produced: rows.reduce((n, r) => n + (r.produced ?? 0), 0),
  behind: Math.max(...rows.map((r) => r.behind ?? 0)),
  open: false,
});
const member = (id: string, rows: Row[]) => ({ ...sums(rows), id, label: id, host: `host-${id}`, rack: 'r1' }) as unknown as Member;
const machine = (host: string, members: Member[]) => ({ ...sums(members.flatMap((m) => m.rows)), host, rack: 'r1', members }) as unknown as Machine;
function group(members: Member[], over: Partial<GroupModel> = {}): GroupModel {
  const rows = members.flatMap((m) => m.rows);
  return { rows, members, machines: members.map((m) => machine(m.host as string, [m])), total: sums(rows), crowd: false, ...over } as unknown as GroupModel;
}
const late = (over: Partial<Row> = {}) => ({ late: true, lag: 1000, behind: 90, ...over });

test('the ink of what is late: amber under five minutes, red from there on, none when nothing is late', () => {
  assert.equal(lateTone({ late: 0, behind: 900 }), undefined);
  assert.equal(lateTone({ late: false, behind: null }), undefined);
  assert.equal(lateTone({ late: 2, behind: 60 }), 'warn');
  assert.equal(lateTone({ late: true, behind: 299 }), 'warn');
  assert.equal(lateTone({ late: true, behind: 300 }), 'bad');
});

test('a member and a machine say the same lines in the same order', () => {
  const a = member('a', [row('orders', 0, late()), row('orders', 1)]);
  const g = group([a, member('b', [row('orders', 2)])]);
  const ids = (of: Member | Machine) => holderLines(of, g, { t }).map((l) => l.id);
  assert.deepEqual(ids(a), ['machine', 'rack', 'partitions', 'late', 'read', 'produced', 'lag', 'oldest', 'shareLoad', 'shareLag']);
  assert.deepEqual(ids(g.machines[0]), ['rack', 'members', ...ids(a).slice(2)]);
});

test('up to date, nothing is said of a lag but how many wait, and nothing is coloured', () => {
  const a = member('a', [row('orders', 0), row('orders', 1)]);
  const lines = holderLines(a, group([a, member('b', [row('orders', 2)])]), { t });
  assert.deepEqual(lines.map((l) => l.id), ['machine', 'rack', 'partitions', 'read', 'produced', 'lag', 'shareLoad']);
  assert.ok(lines.every((l) => l.tone === undefined));
});

test('a few partitions of one topic are named, many are counted and named in the bubble', () => {
  const few = member('a', [row('orders', 0, late()), row('orders', 4)]);
  const line = (of: Member, id: string, g = group([of, member('b', [row('orders', 9)])])) => holderLines(of, g, { t }).find((l) => l.id === id)!;
  assert.equal(line(few, 'partitions').value, 'p0 et p4');
  assert.equal(line(few, 'late').value, 'p0');
  const many = member('a', Array.from({ length: 7 }, (_, i) => row('orders', i)));
  assert.equal(line(many, 'partitions').value, '7');
  assert.equal(line(many, 'partitions').title, 'p0, p1, p2, p3, p4, p5, p6');
  const two = member('a', [row('orders', 0), row('payments', 0)]);
  assert.equal(line(two, 'partitions').value, '2');
  assert.equal(line(two, 'partitions').title, 'orders: p0\npayments: p0');
});

test('a rate under what is produced takes the colour of the lag, never without a lag', () => {
  const slow = member('a', [row('orders', 0, late({ behind: 900, read: 5 }))]);
  const calm = member('b', [row('orders', 1, { read: 5 })]);
  const g = group([slow, calm]);
  const tone = (of: Member) => holderLines(of, g, { t }).find((l) => l.id === 'read')!.tone;
  assert.equal(tone(slow), 'bad');
  assert.equal(tone(calm), undefined);
});

test('what is not measured is a dash that says why, and the shares go when the group holds one of them or is large', () => {
  const a = member('a', [row('orders', 0, { read: null, lag: null })]);
  Object.assign(a, { read: null, lag: null });
  const lines = holderLines(a, group([a]), { t });
  for (const id of ['read', 'lag']) {
    const l = lines.find((x) => x.id === id)!;
    assert.equal(l.value, '–');
    assert.ok(l.title);
  }
  assert.ok(!lines.some((l) => l.id.startsWith('share')));
  const b = member('b', [row('orders', 1, late())]);
  assert.ok(!holderLines(b, group([a, b], { crowd: true }), { t }).some((l) => l.id.startsWith('share')));
});

test('after a rebalance within the window of the rates, what a member and a machine read says that it was read in part before it', () => {
  const a = member('a', [row('orders', 0)]);
  const title = (over: Partial<GroupModel>, of: (g: GroupModel) => Member | Machine) => {
    const g = group([a], over);
    return holderLines(of(g), g, { t }).filter((l) => l.title).map((l) => [l.id, l.title]);
  };
  const turned = Date.UTC(2026, 11, 25, 14, 5) / 1000;
  assert.deepEqual(title({ turned }, () => a), [['read', 'En partie lu avant le rééquilibrage de 14:05']]);
  assert.deepEqual(title({ turned }, (g) => g.machines[0]), [['read', 'En partie lu avant le rééquilibrage de 14:05']]);
  assert.deepEqual(title({}, () => a), []);
});
