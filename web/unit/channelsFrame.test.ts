// The geometry of the drawing of the channels: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { crowd, frame, nothing, thickness, WIDTH_MIN } = await import('../src/pages/alerts/channels/frame.ts');
type Channel = import('../src/pages/alerts/channels/read.ts').Channel;
type Rect = import('../src/pages/alerts/channels/frame.ts').Rect;

const channel = (i: number, more: Partial<Channel> = {}): Channel =>
  ({ id: `c${i}`, tone: 'ok', setting: { min_severity: 'info', reminder_ms: 0 }, alerts: { severe: 2, warn: 40, info: 100 }, ...more }) as Channel;
const channels = (n: number) => Array.from({ length: n }, (_, i) => channel(i, i ? {} : { tone: 'bad', waiting: 9 }));
const inside = (r: Rect, of: Rect, what: string) => assert.ok(r.w > 0 && r.h > 0 && r.x >= of.x - 0.01 && r.y >= of.y - 0.01 && r.x + r.w <= of.x + of.w + 0.01 && r.y + r.h <= of.y + of.h + 0.01, `${what} ${JSON.stringify(r)} in ${JSON.stringify(of)}`);

test('1, 3 and 5 channels at three widths: everything inside, nothing on another', () => {
  for (const n of [1, 3, 5])
    for (const width of [971, 1131, 1611]) {
      const f = frame(channels(n), { width, height: 568, bare: true });
      const all = { x: 0, y: 0, w: f.width, h: f.height };
      assert.equal(f.lanes.length, n);
      for (const r of [...f.rings, ...f.lanes, f.bare!]) inside(r, all, `${n} at ${width}`);
      f.lanes.forEach((l, i) => {
        if (i) assert.ok(l.y >= f.lanes[i - 1].y + f.lanes[i - 1].h, 'lanes apart');
        for (const r of [...l.gates, ...l.reminders, ...l.waiting]) inside(r, l, `${n} at ${width}`);
        for (const g of l.gates) assert.ok(g.h >= 20, `gate ${g.h}`);
        for (const g of l.gates) for (const r of l.reminders) assert.ok(r.x >= g.x + g.w, 'reminders past the gates');
        assert.ok(l.flat!.w > 0);
      });
    }
});

test('a wide screen stretches the ribbons only, a narrow one scrolls', () => {
  const [a, b] = [1131, 1611].map((width) => frame(channels(3), { width, height: 568, bare: false }));
  const at = (f: typeof a) => f.lanes[1].gates.map((g) => [g.x, g.w]);
  assert.deepEqual(at(a), at(b));
  assert.equal(b.lanes[1].flat!.w - a.lanes[1].flat!.w, 480);
  assert.equal(frame(channels(1), { width: 390, height: 568, bare: false }).width, WIDTH_MIN);
});

test('a channel down, a minimum, a reminder of its own, nothing read', () => {
  const f = frame([channel(0, { tone: 'bad', waiting: 9 }), channel(1, { setting: { min_severity: 'warn', reminder_ms: 120_000 } as never }), channel(2, { alerts: null })], { width: 1131, height: 568, bare: false });
  const [down, own, unread] = f.lanes;
  assert.equal(down.waiting.length, 6);
  assert.ok(down.cut && down.flat!.x + down.flat!.w <= down.waiting[5].x);
  assert.deepEqual(own.gates.map((g) => [g.pass, g.least]), [[true, false], [true, true], [false, false]]);
  assert.equal(own.reminders.length, 6);
  assert.equal(unread.flat, null);
  assert.ok(f.ribbons.filter((r) => r.channel === 'c2').every((r) => r.w === 0));
  assert.deepEqual([thickness(0), thickness(1), thickness(1000)], [0, 2.5, 30]);
});

test('6, 13 and 60 channels: a line each, every one inside, none on another', () => {
  for (const n of [6, 13, 60])
    for (const width of [971, 1131, 1611]) {
      const f = crowd(channels(n), { width, height: 484, bare: true });
      const all = { x: 0, y: 0, w: f.width, h: f.height };
      assert.equal(f.lanes.length, n);
      for (const r of [...f.rings, ...f.lanes, f.bare!]) inside(r, all, `${n} at ${width}`);
      f.lanes.forEach((l, i) => {
        if (i) assert.ok(l.y >= f.lanes[i - 1].y + f.lanes[i - 1].h, 'lines apart');
        for (const r of [...l.gates, ...l.reminders]) inside(r, l, `${n} at ${width}`);
        assert.ok(l.reminders[0].x >= l.gates[2].x + l.gates[2].w, 'reminders past the gates');
      });
      for (const r of f.ribbons) {
        const box = f.rings.find((b) => b.gravity === r.gravity)!;
        assert.ok(r.from[1] >= box.y && r.from[1] <= box.y + box.h, `ribbon leaves its box at ${n}`);
      }
    }
});

test('a reminder of its own adds a column to every line, without covering the door', () => {
  const own = channel(1, { setting: { min_severity: 'info', reminder_ms: 120_000 } as never });
  for (const width of [WIDTH_MIN, 1131]) {
    const f = crowd([channel(0), own, ...channels(6).slice(2)], { width, height: 568, bare: false });
    const columns = f.lanes[0].reminders.map((r) => [r.ms, r.x]);
    for (const l of f.lanes) {
      assert.deepEqual(l.reminders.map((r) => [r.ms, r.x]), columns);
      assert.ok(l.reminders[0].x > l.gates[2].x + l.gates[2].w, 'past the door');
    }
    assert.equal(columns.length, 6);
  }
});

test('no channel: three free places inside, a ribbon only for what rings, stopped before them', () => {
  for (const width of [WIDTH_MIN, 1131, 1611]) {
    const f = nothing([1, 5, 0], width);
    const all = { x: 0, y: 0, w: f.width, h: f.height };
    for (const r of [...f.rings, ...f.places]) inside(r, all, `at ${width}`);
    assert.equal(f.ribbons.length, 2);
    for (const r of f.ribbons) assert.ok(r.to[0] < f.places[0].x);
    assert.ok(f.fields + f.fieldWidth < f.seen.x && f.seen.w > 180);
  }
});

// The drawing is 971 px wide on a screen of 1280, 1131 on one of 1440.
test('the reminder blocks end 12 px before the edge of the channel, clear of the gates and of one another, 5 or 6 of them', () => {
  for (const reminder_ms of [0, 123_456])
    for (const width of [971, 1131, 1611]) {
      const f = frame([channel(0, { setting: { min_severity: 'info', reminder_ms } as Channel['setting'] })], { width, height: 568, bare: false });
      const l = f.lanes[0];
      assert.equal(l.reminders.length, reminder_ms ? 6 : 5);
      const last = l.reminders.at(-1)!;
      assert.ok(Math.abs(l.x + l.w - (last.x + last.w) - 12) < 0.01, `${reminder_ms} at ${width}: ${l.x + l.w - (last.x + last.w)}`);
      assert.ok(l.reminders[0].x > l.gates[0].x + l.gates[0].w, `${reminder_ms} at ${width}: over the gates`);
      l.reminders.forEach((b, i) => i && assert.ok(b.x >= l.reminders[i - 1].x + l.reminders[i - 1].w, `${reminder_ms} at ${width}: block ${i} covers the one before`));
    }
});
