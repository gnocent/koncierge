// Cases found by a second cold reading of the tab Replicas of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerReplicas, ReplicaRow, ReplicaSummary } from '../src/lib/api/home';
import { familiesOf, squaresOf } from '../src/pages/broker/replicas/crowd.ts';
import { adviceOf } from '../src/pages/broker/replicas/detail.ts';
import { allSince, lineOf } from '../src/pages/broker/replicas/facts.ts';
import { columns, layRows, LINE } from '../src/pages/broker/replicas/frame.ts';
import { topline, type Words } from '../src/pages/broker/replicas/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, num: String, bytes: (n: number) => `${n}B`, pct: (n: number) => `${n}%`, time: String } as unknown as Words;
const sums: ReplicaSummary = { replicas: 4, topics: 1, leaders: 1, copies: 3, late: 0, moving: 0, bytes: 50, bytes_unknown: 0, stays: 4, closed: 0, offline: 0, closed_now: 0, offline_now: 0 };
const data = (more: Partial<BrokerReplicas> = {}): BrokerReplicas => ({ at: 100, live: true, state: 'up', then: 0, estimated: false, summary: sums, topics: [], ...more });
const top = (d: BrokerReplicas, failedAt?: number) => topline({ data: d, s: d.summary, cmp: null, words, failedAt });
const row = (id: number, more: Partial<ReplicaRow> = {}): ReplicaRow => ({ id, role: 'leader', leader: 1, others: [2], left: 2, size: 10, ...more });

test('after a failed reading nothing is green and nothing is advised; a past date advises nothing', () => {
  const v = top(data(), 100).verdict;
  assert.equal(v.niveau, 'mute');
  assert.match(v.nom, /brep\.top\.unread .*100/);
  assert.deepEqual(adviceOf(data(), false, 1, true).say, []);
});

test('under a directory the answer speaks of it first, then of the late copies elsewhere, in amber', () => {
  const clean = top(data({ whole: sums })).verdict;
  assert.match(clean.nom, /upToDateDir/);
  const other = data({ whole: { ...sums, late: 2 } });
  const v = top(other).verdict;
  assert.equal(v.niveau, 'warn');
  assert.match(v.texte, /lateOtherDir .*"n":"2"/);
  assert.ok(!top(other).items.some((i) => i.id === 'out-of-isr' && i.valeur.includes('noLate')));
  const both = data({ summary: { ...sums, late: 2, late_source: 3 }, whole: { ...sums, late: 4, closed: 1, keep: [5] } });
  assert.match(top(both).verdict.texte, /lateOtherDir .*"n":"2"/);
  const say = adviceOf(both, false, 1).say;
  assert.deepEqual(say.map((s) => s.key), ['brep.side.lateElsewhere', 'brep.side.alsoStop.closed', 'brep.side.keepOne']);
  assert.equal(say[0].n, 2);
});

test('« since » is said only when every late copy is dated', () => {
  assert.equal(allSince([row(0, { out_since: 5 }), row(1, { out_since: 3 })]), 3);
  assert.equal(allSince([row(0, { out_since: 5 }), row(1)]), undefined);
});

test('the heaviest topic keeps its row, with the tiles not drawn counted', () => {
  const many = lineOf({ topic: 'a', family: 'a', replicas: Array.from({ length: 167 }, (_, i) => row(i)) });
  const { rows } = layRows([many, lineOf({ topic: 'b', family: 'b', replicas: [row(0)] })], columns(1100), 'size', 500, (n) => [n]);
  const first = rows[0];
  assert.equal(first.line?.topic.topic, 'a');
  assert.ok(first.h <= 500 && first.leads.length * LINE < first.h);
  assert.equal(first.leads.flat().length + first.moreLeads!, 167);
});

test('a family with a replica not measured says so, and its square too', () => {
  const [f] = familiesOf([{ topic: 'a', family: 'a', replicas: [row(0), row(1, { size: undefined })] }], 'size');
  assert.equal(f.partial.size, true);
  assert.equal(f.partial.growth, true);
  assert.deepEqual(squaresOf(f.leads, 'size', 1).map((s) => !!s.unknown), [false, true]);
});
