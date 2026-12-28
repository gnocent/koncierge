// The boxes of the settings on the Configuration tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Setting, SettingsFacts } from '../src/pages/topic/settings/facts.ts';
import { boxesFrame, sketchOf } from '../src/pages/topic/settings/boxes.ts';

const set = (key: string, mine = false, over: Partial<Setting> = {}) => ({ key, value: '1', source: '', mine, same: false, origin: 'kafka', ok: true, level: null, ...over }) as Setting;
const facts = (settings: Setting[], over: Partial<SettingsFacts> = {}) =>
  ({ settings, mine: settings.filter((s) => s.mine), rest: settings.filter((s) => !s.mine), partitions: [], replication: 3, compact: false, refused: false, ...over }) as SettingsFacts;
const measure = (s: string) => s.length * 7;
const value = () => 'v';
const seven = [set('retention.ms', true), set('retention.bytes', true), set('min.insync.replicas'), set('segment.bytes', true), set('cleanup.policy'), set('compression.type'), set('max.message.bytes')];
const frame = (w: number, list = seven, over: { only?: 'set' | 'default'; all?: boolean; refused?: boolean } = {}) =>
  boxesFrame({ facts: facts(list, { refused: !!over.refused }), w, only: over.only, all: over.all, value, measure });

test('three, four or five boxes by the width; this topic, the copies and the policy first', () => {
  assert.deepEqual([970, 1130, 1610].map((w) => frame(w).boxes.length), [3, 4, 5]);
  assert.deepEqual(frame(1130).boxes.map((b) => b.s.key), ['retention.ms', 'retention.bytes', 'min.insync.replicas', 'segment.bytes']);
  assert.deepEqual(frame(1130).chips.map((c) => c.s.key), ['cleanup.policy', 'compression.type', 'max.message.bytes']);
});

test('chips wrap and the block grows with them', () => {
  const f = frame(400);
  assert.ok(new Set(f.chips.map((c) => c.y)).size > 1);
  assert.ok(f.height > Math.max(...f.chips.map((c) => c.y)) + 23);
  assert.ok(f.chips.every((c) => c.x + c.w <= 400 - 14));
});

test('past twelve settings the rest is counted, until asked', () => {
  const many = [...seven, ...Array.from({ length: 20 }, (_, i) => set(`k${i}`))];
  assert.equal(frame(1130, many).chips.length, 1);
  assert.equal(frame(1130, many).hidden, 22);
  assert.equal(frame(1130, many, { all: true }).hidden, 0);
});

test('a filter keeps one side; refused: no box', () => {
  assert.ok(frame(1130, seven, { only: 'default' }).boxes.every((b) => !b.s.mine));
  assert.equal(frame(1130, seven, { only: 'set' }).boxes.length, 3);
  assert.equal(frame(1130, seven, { refused: true }).boxes.length, 0);
});

test('the small drawing says more than the value, or nothing', () => {
  const f = facts([], { replication: 3 });
  assert.deepEqual(sketchOf(set('min.insync.replicas', false, { value: '2' }), f), { kind: 'copies', needed: 2, copies: 3 });
  assert.equal(sketchOf(set('max.message.bytes', false, { value: 'x' }), f), null);
  const s = set('segment.ms', true, { value: '2', default: { name: 'n', value: '4', source: '' } });
  assert.deepEqual(sketchOf(s, f), { kind: 'against', value: 2 / 4.2, def: 4 / 4.2 });
});
