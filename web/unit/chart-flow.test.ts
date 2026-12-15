// The subtitle and the description of a flow card. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { flowDescribe, flowTopics, type Tr } from '../src/lib/chart-flow.ts';
import { fr } from '../src/lib/i18n/platform.ts';
import type { Chart } from '../src/lib/chart.ts';

const dict = fr as Record<string, string>;
const fill = (s: string, v?: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (_, k) => String(v?.[k]));
const tr: Tr = {
  t: (k, v) => fill(dict[k], v),
  tn: (k, n, v) => fill(dict[`${k}.${n === 1 ? 'one' : 'other'}`], { n, ...v }),
};
const flow = {
  type: 'flow',
  measure: 'leaders_by_topic',
  cluster: 'demo',
  unit: 'leaders',
  total: 14,
  others: 2,
  items: [
    { label: 'orders', value: 6 },
    { label: 'payments', value: 4 },
    { label: 'clicks', value: 1 },
  ],
} as unknown as Chart;

test('the subtitle of a flow counts its topics, bands and others, not the bands against the total', () => {
  assert.equal(flowTopics(flow, tr), '5 topics');
  assert.equal(flowTopics({ ...flow, others: 0, items: [{ label: 'a', value: 1 }] } as unknown as Chart, tr), '1 topic');
});

test('the description of a flow says each topic, the rest and the total', () => {
  assert.equal(flowDescribe(flow, tr, (v) => `${v} leaders`), 'orders 6 leaders, payments 4 leaders, clicks 1 leaders, 2 autres topics 3 leaders, total 14 leaders');
});
