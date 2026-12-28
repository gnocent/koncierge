// Unit tests of the layout of the form events: `npm run test:unit`. Fixed dates, no clock.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ChronicleItem } from '../src/lib/api/chronicle.ts';
import type { DashboardEvents } from '../src/lib/api/dashboard.ts';
import { DAY, EVENTS_LANES, eventsMode, eventsTicks, HOUR, itemSpanOf, layoutEvents, lengthWord, markDate, MIN_BAR, pileTipOf, placeLabels, placeLabelsRoom, ruleOf, settleLabels, thinTicks, tipOf, windowOf, zoneOffset, type TipWords } from '../src/lib/dashboardEvents.ts';

const FROM = Date.UTC(2026, 11, 19, 0, 0);
const TO = FROM + DAY;
const SIZE = { width: 900, height: 309, cols: 8, rows: 3 };
const obj = { kind: 'broker', name: '7' };

const item = (o: Partial<ChronicleItem>): ChronicleItem => ({ source: 'annotation', ts: FROM + 12 * HOUR, object: obj, ...o });
const events = (lanes: Partial<Record<(typeof EVENTS_LANES)[number], ChronicleItem[]>>, extra: Partial<DashboardEvents> = {}): DashboardEvents => ({
  from: FROM,
  to: TO,
  lanes: EVENTS_LANES.map((key) => ({ key, items: lanes[key] ?? [] })),
  partial: false,
  ...extra,
});
const lane = (l: ReturnType<typeof layoutEvents>, key: (typeof EVENTS_LANES)[number]) => l.lanes.find((x) => x.key === key)!;

test('modes by cells: 6x2 mini, 8x3 default, 12x4 maxi', () => {
  assert.equal(eventsMode(6, 2), 'mini');
  assert.equal(eventsMode(8, 3), 'default');
  assert.equal(eventsMode(12, 4), 'maxi');
  assert.equal(eventsMode(12, 3), 'default');
});

test('an item with ts_lo is a segment, bounded to the window', () => {
  const l = layoutEvents(events({ alerts: [item({ source: 'episode', type: 'under_replicated', ts_lo: FROM - 6 * HOUR, ts: FROM + 6 * HOUR })] }), SIZE);
  const s = lane(l, 'alerts').segments[0];
  assert.equal(s.genre, 'alert');
  assert.equal(s.look, 'bar');
  assert.equal(s.x0, l.x0);
  assert.equal(s.cutLeft, true);
  assert.ok(Math.abs(s.x1 - (l.x0 + (l.x1 - l.x0) / 4)) < 1e-6);
  assert.equal(l.empty, false);
});

test('an instant is a diamond at its date', () => {
  const l = layoutEvents(events({ notes: [item({})] }), SIZE);
  const n = lane(l, 'notes');
  assert.equal(n.segments.length, 0);
  assert.equal(n.instants.length, 1);
  assert.equal(n.instants[0].genre, 'note');
  assert.ok(Math.abs(n.instants[0].x - (l.x0 + l.x1) / 2) < 1e-6);
});

test('a stop of broker goes from ts - down_ms to ts, hatched', () => {
  const ts = FROM + 10 * HOUR;
  const l = layoutEvents(events({ brokers: [item({ source: 'event', type: 'broker_restarted', ts, details: { down_ms: 2 * HOUR } })] }), SIZE);
  const s = lane(l, 'brokers').segments[0];
  assert.equal(s.look, 'stop');
  const w = (l.x1 - l.x0) / 24;
  assert.ok(Math.abs(s.x1 - s.x0 - 2 * w) < 1e-6);
  assert.ok(Math.abs(s.x1 - (l.x0 + 10 * w)) < 1e-6);
  // Without down_ms it is an instant.
  const i = layoutEvents(events({ brokers: [item({ source: 'event', type: 'broker_restarted', ts })] }), SIZE);
  assert.equal(lane(i, 'brokers').instants.length, 1);
});

test('an ongoing item runs to the right edge', () => {
  const l = layoutEvents(events({ operations: [item({ source: 'operation', ts_lo: FROM + 20 * HOUR, ts: TO, ongoing: true })] }), SIZE);
  const s = lane(l, 'operations').segments[0];
  assert.equal(s.x1, l.x1);
  assert.equal(s.cutRight, true);
});

test('three marks close together make one pile of three', () => {
  const at = FROM + 12 * HOUR;
  const l = layoutEvents(events({ topics: [at, at + 60_000, at + 120_000].map((ts, i) => item({ source: 'event', type: 'topic_created', ts, ref: i })) }), SIZE);
  const t = lane(l, 'topics');
  assert.equal(t.instants.length, 0);
  assert.equal(t.piles.length, 1);
  assert.equal(t.piles[0].items.length, 3);
  assert.equal(t.piles[0].genre, 'change');
});

test('a hole of the collection is a hatched gap; an unknown source takes the neutral genre', () => {
  const l = layoutEvents(events({ operations: [item({ source: 'gap', relation: 'gap', ts_lo: FROM + HOUR, ts: FROM + 3 * HOUR }), item({ source: 'zzz', ts: FROM + 18 * HOUR })] }), SIZE);
  const o = lane(l, 'operations');
  assert.equal(o.segments[0].look, 'gap');
  assert.equal(o.segments[0].genre, 'other');
  assert.equal(o.instants[0].genre, 'other');
});

test('an empty window: five lanes stay, empty is true', () => {
  const l = layoutEvents(events({}), SIZE);
  assert.equal(l.empty, true);
  assert.deepEqual(l.lanes.map((x) => x.key), EVENTS_LANES);
  assert.ok(l.lanes.every((x) => x.h > 0));
});

test('items outside the window are left out', () => {
  const l = layoutEvents(events({ notes: [item({ ts: FROM - HOUR }), item({ ts: TO + HOUR })] }), SIZE);
  assert.equal(l.empty, true);
});

test('graduations: every 6 h over 24 h, each day over 7 days, every 3 days over 15', () => {
  const h = eventsTicks(FROM + 30 * 60_000, FROM + DAY + 30 * 60_000, 0);
  assert.deepEqual(h.map((t) => (t.at - FROM) / HOUR), [6, 12, 18, 24]);
  assert.ok(h.every((t) => t.kind === 'hour'));
  const d = eventsTicks(FROM + 12 * HOUR, FROM + 7 * DAY + 12 * HOUR, 0);
  assert.equal(d.length, 7);
  assert.ok(d.every((t) => t.kind === 'day' && (t.at - FROM) % DAY === 0));
  const d15 = eventsTicks(FROM, FROM + 15 * DAY, 0);
  assert.ok(d15.length >= 5 && d15.every((t, i) => i === 0 || t.at - d15[i - 1].at === 3 * DAY));
  // With a zone two hours east of UTC, the hours move: local midnight is 22:00 UTC the day before.
  const z = eventsTicks(FROM + 12 * HOUR, FROM + 7 * DAY + 12 * HOUR, 120);
  assert.ok(z.every((t) => (t.at - FROM + 2 * HOUR) % DAY === 0));
  assert.deepEqual(eventsTicks(TO, FROM, 0), []);
});

test('a null width gives no negative size', () => {
  const ev = events({ alerts: [item({ source: 'episode', ts_lo: FROM + HOUR, ts: FROM + 2 * HOUR })], notes: [item({})] });
  for (const size of [{ width: 0, height: 0, cols: 8, rows: 3 }, { width: -5, height: 10, cols: 6, rows: 2 }]) {
    const l = layoutEvents(ev, size);
    assert.ok(l.x0 >= 0 && l.x1 >= l.x0 && l.axisY >= 0);
    for (const ln of l.lanes) {
      assert.ok(ln.h >= 0 && ln.y >= 0);
      for (const s of ln.segments) assert.ok(s.x1 >= s.x0 && s.x0 >= 0);
      for (const i of ln.instants) assert.ok(i.x >= 0);
    }
  }
  assert.ok(MIN_BAR > 0);
});

test('labels: inside if it fits, else right, else left, else none', () => {
  assert.deepEqual(placeLabels([{ x0: 100, x1: 300, w: 80, bar: true }], 0, 900), ['inside']);
  assert.deepEqual(placeLabels([{ x0: 100, x1: 120, w: 80, bar: true }], 0, 900), ['right']);
  assert.deepEqual(placeLabels([{ x0: 840, x1: 860, w: 80, bar: true }], 0, 900), ['left']);
  assert.deepEqual(placeLabels([{ x0: 10, x1: 30, w: 500, bar: true }], 0, 100), ['none']);
  // A diamond never holds its label inside; a neighbour on its right sends the label to the left.
  assert.deepEqual(placeLabels([{ x0: 193, x1: 207, w: 40, bar: false }, { x0: 215, x1: 229, w: 10, bar: false }], 0, 900), ['left', 'right']);
});

const words: TipWords = { name: (it) => `${it.object.name}:${it.type ?? ''}`, time: (ms) => `T${(ms - FROM) / HOUR}h`, dur: (ms) => `${ms / HOUR}h`, ongoing: 'ongoing', more: (n) => `and ${n} others` };

test('tip of a segment: name, start, length; ongoing says so; an instant has no length', () => {
  const ep = item({ source: 'episode', type: 'under_replicated', ts_lo: FROM + 2 * HOUR, ts: FROM + 5 * HOUR });
  assert.equal(tipOf(ep, words), '7:under_replicated · T2h · 3h');
  assert.equal(tipOf({ ...ep, ongoing: true }, words), '7:under_replicated · T2h · ongoing');
  assert.equal(tipOf(item({ type: 'x' }), words), '7:x · T12h');
  const stop = item({ source: 'event', type: 'broker_restarted', ts: FROM + 10 * HOUR, details: { down_ms: 2 * HOUR } });
  assert.deepEqual(itemSpanOf(stop), { start: FROM + 8 * HOUR, ms: 2 * HOUR });
});

test('tip of a pile: capped, then « and N others »; the click asks for the earliest date', () => {
  const items = Array.from({ length: 9 }, (_, i) => item({ type: `t${i}`, ts: FROM + (i + 1) * HOUR }));
  const lines = pileTipOf(items, words).split('\n');
  assert.equal(lines.length, 7);
  assert.equal(lines[0], 'T1h · 7:t0');
  assert.equal(lines[6], 'and 3 others');
  assert.equal(pileTipOf(items.slice(0, 2), words).split('\n').length, 2);
  assert.equal(markDate(items.slice().reverse()), FROM + HOUR);
});

test('mini: the hours stay from 100 px of height, and leave under it; the lanes fill the body', () => {
  for (const [height, timed, axisY] of [[130, true, 124], [90, false, 90]] as const) {
    const l = layoutEvents(events({ notes: [item({})] }), { width: 400, height, cols: 6, rows: 2 });
    assert.equal(l.mode, 'mini');
    assert.equal(l.timed, timed);
    assert.equal(l.axisY, axisY);
    assert.ok(l.lanes.every((x) => x.h > 0 && x.y + x.h <= height - (timed ? 20 : 0)));
  }
});

test('a short segment keeps its minimal width, against the right edge too', () => {
  const short = (ts: number) => item({ source: 'episode', type: 'lag', ts_lo: ts - 31_000, ts });
  const l = layoutEvents(events({ alerts: [short(FROM + HOUR), short(TO)] }), SIZE);
  const segs = lane(l, 'alerts').segments;
  assert.equal(segs.length, 2);
  for (const s of segs) {
    assert.ok(s.x1 - s.x0 >= MIN_BAR, `width ${s.x1 - s.x0}`);
    assert.ok(s.x0 >= l.x0 && s.x1 <= l.x1);
  }
});

test('graduations over a change of hour: each one is at a local midnight (Europe/Paris, 25 October 2026, the clocks go back)', () => {
  const from = Date.UTC(2026, 9, 22, 12);
  const ticks = eventsTicks(from, from + 7 * DAY, 'Europe/Paris');
  assert.equal(ticks.length, 7);
  const hm = new Intl.DateTimeFormat('en-GB', { timeZone: 'Europe/Paris', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  for (const t of ticks) assert.equal(hm.format(t.at), '00:00');
  // Before the change Paris is two hours east, after it one hour: the gap between two graduations is 24 h, then 25 h.
  assert.deepEqual([zoneOffset(from, 'Europe/Paris'), zoneOffset(from + 6 * DAY, 'Europe/Paris')], [120, 60]);
  assert.ok(ticks.some((t, i) => i && t.at - ticks[i - 1].at === 25 * HOUR));
  // The spring: 29 March 2026, 23 h between two midnights.
  const sp = Date.UTC(2026, 2, 26, 12);
  const k = eventsTicks(sp, sp + 7 * DAY, 'Europe/Paris');
  for (const t of k) assert.equal(hm.format(t.at), '00:00');
  assert.ok(k.some((t, i) => i && t.at - k[i - 1].at === 23 * HOUR));
  assert.equal(zoneOffset(from, 'UTC'), 0);
});

test('graduations too close are thinned: one in N, and none under the room of « now »', () => {
  const narrow = layoutEvents(events({}, { from: FROM, to: FROM + 7 * DAY }), { width: 412, height: 309, cols: 8, rows: 3 });
  assert.ok(narrow.ticks.length >= 2 && narrow.ticks.length < 7);
  for (let i = 1; i < narrow.ticks.length; i++) assert.ok(narrow.ticks[i].x - narrow.ticks[i - 1].x >= 46);
  assert.ok(narrow.ticks.every((t) => t.x <= narrow.x1 - 60));
  const wide = layoutEvents(events({}, { from: FROM, to: FROM + 7 * DAY }), { width: 1400, height: 309, cols: 12, rows: 4 });
  assert.ok(wide.ticks.length >= 6);
  assert.deepEqual(thinTicks([{ x: 0 }, { x: 10 }, { x: 50 }, { x: 99 }], 40, 90).map((t) => t.x), [0, 50]);
});

test('a label never leaves the drawing: a mark at the right edge with a long label is cut or left out', () => {
  // The mark touches the right limit (900): no room on its right; on its left there is room for the whole text.
  assert.deepEqual(placeLabelsRoom([{ x0: 880, x1: 900, w: 200, bar: true }], 100, 900), [{ side: 'left', room: 200 }]);
  // Too long for the left too: cut to the room of the left, never past the limits.
  const r = placeLabelsRoom([{ x0: 880, x1: 900, w: 1200, bar: true }], 100, 900)[0];
  assert.equal(r.side, 'left');
  assert.ok(r.room <= 880 - 6 - 100 && r.room >= 80);
  // A neighbour at the left leaves less than 56 px: left out.
  assert.deepEqual(placeLabelsRoom([{ x0: 880, x1: 900, w: 300, bar: true }, { x0: 840, x1: 870, w: 0, bar: false }], 100, 900)[0], { side: 'none', room: 0 });
  for (const s of placeLabels([{ x0: 880, x1: 900, w: 1200, bar: true }], 100, 900)) assert.notEqual(s, 'right');
});

test('the length of an episode follows its label, « ongoing » when it is not over; a rule is named', () => {
  const ep = item({ source: 'episode', type: 'under_replicated', ts_lo: FROM + 2 * HOUR, ts: FROM + 5 * HOUR });
  assert.equal(lengthWord(ep, words), '3h');
  assert.equal(lengthWord({ ...ep, ongoing: true }, words), 'ongoing');
  assert.equal(lengthWord(item({}), words), '');
  assert.equal(ruleOf(item({ source: 'episode', type: 'rule_crossed:disk-over-80' })), 'disk-over-80');
  assert.equal(ruleOf(item({ source: 'episode', type: 'under_replicated' })), '');
  assert.equal(windowOf(FROM, FROM + DAY), '24h');
  assert.equal(windowOf(FROM, FROM + 7 * DAY), '7d');
  assert.equal(windowOf(FROM, FROM + 15 * DAY), '15d');
});

test('a segment is « wide » only when it is longer than MIN_BAR before the widening (a pastille has no length in its label)', () => {
  const l = layoutEvents(events({ alerts: [
    item({ source: 'episode', type: 'under_replicated', ts_lo: FROM + 10 * HOUR, ts: FROM + 10 * HOUR + 55_000 }),
    item({ source: 'episode', type: 'under_replicated', ts_lo: FROM + 2 * HOUR, ts: FROM + 8 * HOUR }),
  ] }), SIZE);
  const [a, b] = lane(l, 'alerts').segments.sort((p, q) => p.x0 - q.x0);
  assert.equal(a.wide, true);
  assert.equal(b.wide, false);
  assert.ok(b.x1 - b.x0 >= MIN_BAR);
});

test('labels stay inside their lane (2 px margin) and two of a line never overlap: the second moves a line, or is left out', () => {
  const spot = (a: number, b: number, y: number) => ({ a, b, y, shown: true });
  // A label too high or too low is brought back in the lane (top 100, height 40: the middle of a line is between 109 and 131).
  const one = settleLabels([spot(0, 50, 90), spot(100, 150, 200)], 100, 40);
  assert.deepEqual(one.map((r) => r.y), [109, 131]);
  // Two labels that touch, in a lane with the room of two lines: the second goes under the first.
  const two = settleLabels([spot(0, 100, 130), spot(98, 200, 130)], 100, 60);
  assert.equal(two[0].shown && two[1].shown, true);
  assert.ok(Math.abs(two[0].y - two[1].y) >= 14);
  assert.ok(two.every((r) => r.y >= 109 && r.y <= 151));
  // A low lane has no room for two lines: the later label is left out.
  const low = settleLabels([spot(0, 100, 110), spot(98, 200, 110)], 100, 24);
  assert.deepEqual(low.map((r) => r.shown), [true, false]);
  // Apart in x, they share the line; an unshown label stays unshown.
  const apart = settleLabels([spot(0, 100, 110), spot(120, 200, 110), { a: 0, b: 1, y: 110, shown: false }], 100, 24);
  assert.deepEqual(apart.map((r) => r.shown), [true, true, false]);
  // A lane lower than a line: the label is centred, never negative.
  assert.equal(settleLabels([spot(0, 10, 0)], 100, 10)[0].y, 105);
});
