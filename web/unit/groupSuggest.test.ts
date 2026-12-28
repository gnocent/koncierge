// The proposals of the filter field of a large consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { matching } from '../src/lib/groupFilter.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';
import { suggest } from '../src/lib/groupSuggest.ts';

interface T { name: string; family: string | null; late?: number; behind?: number; produced?: number; open?: boolean }
interface M { id: string; client: string; host: string; late?: number; behind?: number; produced?: number }

/** Each topic has two partitions, held in turn by the members; the figures of the sums are given. */
function model(topics: T[], members: M[], past = false): GroupModel {
  const rows = topics.flatMap((t, i) =>
    [0, 1].map((p) => {
      const m = members[(i * 2 + p) % members.length];
      return { topic: t.name, partition: p, member: m.id, client: m.client, host: m.host };
    }),
  );
  const figures = (s: { late?: number; behind?: number; produced?: number }) => ({ late: s.late ?? 0, behind: s.behind ?? 0, open: false, produced: s.produced ?? 1 });
  return {
    past,
    rows,
    topics: topics.map((t) => ({ name: t.name, family: t.family, partitions: 2, ...figures(t), open: !!t.open, ...(past ? { late: 0, behind: null } : {}) })),
    members: members.map((m) => ({ id: m.id, client: m.client, host: m.host, partitions: rows.filter((r) => r.member === m.id).length, instance: null, label: m.client, ...figures(m) })),
    machines: [...new Set(members.map((m) => m.host))].map((host) => {
      const own = members.filter((m) => m.host === host);
      return { host, members: own, partitions: rows.filter((r) => r.host === host).length, ...figures({ late: own.reduce((a, m) => a + (m.late ?? 0), 0), behind: Math.max(...own.map((m) => m.behind ?? 0)), produced: own.length }) };
    }),
  } as unknown as GroupModel;
}

const MEMBERS: M[] = [
  { id: 'c-0001', client: 'sink', host: '10.0.0.1' },
  { id: 'c-0002', client: 'sink', host: '10.0.0.2', late: 3, behind: 900 },
  { id: 'c-0003', client: 'pay-sink', host: '10.0.0.2', late: 1, behind: 90 },
  { id: 'c-0004', client: 'sink', host: '10.0.0.3', late: 1, behind: 4000 },
];
const pay = (n: string, more: Partial<T> = {}): T => ({ name: `cdc.payments.${n}`, family: 'cdc.payments', ...more });
const TOPICS: T[] = [
  pay('a', { produced: 2 }),
  pay('b', { late: 1, behind: 100, produced: 1 }),
  pay('c', { late: 2, behind: 7000, open: true }),
  pay('d', { produced: 9 }),
  pay('e', { late: 1, behind: 100, produced: 5 }),
  pay('f'),
  pay('g'),
  { name: 'cdc.orders.a', family: 'cdc.orders', late: 1, behind: 9000 },
  { name: 'alone', family: 'alone' },
];
const brief = (s: ReturnType<typeof suggest>) => s.found.map((f) => `${f.kind} ${f.value}`);

test('families, then machines and members, then topics, six lines at most, the most late first', () => {
  const s = suggest(model(TOPICS, MEMBERS), ' PAY ');
  assert.deepEqual(brief(s), ['family cdc.payments', 'member pay-sink · 0003', 'topic cdc.payments.c', 'topic cdc.payments.e', 'topic cdc.payments.b', 'topic cdc.payments.d']);
  assert.equal(s.more, 3);
  assert.deepEqual(s.found[0], { kind: 'family', value: 'cdc.payments', topics: 7, partitions: 14, members: 4, host: null, late: 4, behind: 7000, open: true, produced: 20 });
  assert.deepEqual(s.found[2], { kind: 'topic', value: 'cdc.payments.c', topics: 1, partitions: 2, members: 2, host: null, late: 2, behind: 7000, open: true, produced: 1 });
  assert.equal(s.found[1].host, '10.0.0.2');
});

test('two machines and members at most, each keeping exactly its own', () => {
  const m = model(TOPICS, MEMBERS);
  const s = suggest(m, '10.0.0');
  assert.deepEqual(brief(s), ['host 10.0.0.3', 'host 10.0.0.2']);
  assert.deepEqual([s.found[1].members, s.found[1].late, s.found[1].behind], [2, 4, 900]);
  for (const found of [...s.found, ...suggest(m, 'sink').found]) assert.equal(matching(m, found.value)?.size, found.partitions, found.value);
});

test('a family of one topic of the same name is not proposed twice', () => {
  assert.deepEqual(brief(suggest(model(TOPICS, MEMBERS), 'alone')), ['topic alone']);
});

test('nothing found', () => {
  assert.deepEqual(suggest(model(TOPICS, MEMBERS), 'zzz'), { found: [], more: 0 });
});

test('no text: the three families and the two machines the most late; nothing when nobody is late', () => {
  const s = suggest(model(TOPICS, MEMBERS), '  ');
  assert.deepEqual(brief(s), ['family cdc.orders', 'family cdc.payments', 'host 10.0.0.3', 'host 10.0.0.2']);
  assert.equal(s.more, 0);
  assert.deepEqual(suggest(model([pay('a'), pay('b')], [MEMBERS[0]]), ''), { found: [], more: 0 });
});

test('at a past date of a large group, families and topics say neither late nor age: by what is produced, then the name', () => {
  const s = suggest(model(TOPICS, MEMBERS, true), 'payments');
  assert.deepEqual(brief(s).slice(0, 4), ['family cdc.payments', 'topic cdc.payments.d', 'topic cdc.payments.e', 'topic cdc.payments.a']);
  assert.deepEqual([s.found[0].late, s.found[0].behind, s.found[1].late, s.found[1].behind], [null, null, null, null]);
});
