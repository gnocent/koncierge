// The seven days of the channels follow the clock the person chose: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { read } from '../src/pages/alerts/channels/read.ts';
import type { AlertList } from '../src/lib/api/alerts.ts';

const list = { channel_settings: [{ channel: 'webhook' }] } as unknown as AlertList;
const out = { counted_since: 0, scope: { clusters: 1 }, channels: [{ id: 'webhook', days: [], sent: 0 }] } as never;

test('the choice of UTC puts the seven days on UTC midnights', () => {
  const at = Date.UTC(2026, 9, 25, 22, 30);
  const froms = read({ list, out, teams: null, at, offsetAt: () => 0 }).channels[0].days!.map((d) => d.from);
  assert.equal(froms.length, 7);
  assert.equal(froms[6], Date.UTC(2026, 9, 25));
  assert.equal(froms[0], Date.UTC(2026, 9, 19));
});

test('a clock that changes inside the week gives each midnight its own offset', () => {
  // Paris, 2026: the clock goes back on 25 October at 01:00 UTC.
  const change = Date.UTC(2026, 9, 25, 1);
  const paris = (ms: number) => (ms < change ? 2 : 1) * 3_600_000;
  const at = Date.UTC(2026, 9, 26, 10);
  const froms = read({ list, out, teams: null, at, offsetAt: paris }).channels[0].days!.map((d) => d.from);
  assert.equal(froms[6], Date.UTC(2026, 9, 25, 23));
  assert.equal(froms[5], Date.UTC(2026, 9, 24, 22));
});
