// Unit tests of the geometry of the lanes of the mails: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lanes, ROW_MIN, type Lanes } from '../src/pages/mails/lanes.ts';
import { linesByGenre, linesByRecipient } from '../src/pages/mails/read.ts';
import { alert, channel, mail, outgoing } from './mailsData.ts';

const DAY = 86_400_000;
const to = 100 * DAY + 12 * 3_600_000;
const offset = () => 0;

/** `n` channels, of which `bad` have something to look at, with an alert and a mail beyond each end of the period. */
function reading(n: number, bad: number) {
  const ids = Array.from({ length: n }, (_, i) => `team:${i}`);
  return outgoing({
    channels: ids.map((id, i) => channel(id, { state: i < bad ? 'failing' : 'ok', sent: 3, days: [[to - 30 * DAY, 1], [to, 2]] })),
    alerts: ids.flatMap((id, i) => [alert(i, { channel: id, first: to - 40 * DAY, last: to + DAY }), alert(n + i, { channel: id, first: to + DAY, last: to + DAY, error: 'dns' })]),
    mails: [mail(1, { at: 0, channels: ids }), mail(2, { at: 2 * to, channels: ids })],
  });
}

function inside(d: Lanes, width: number) {
  const box = (x: number, w: number, y: number, h: number) => assert.ok(x >= 0 && w >= 0 && x + w <= width + 0.01 && y >= 0 && y + h <= d.height + 0.01, `out: ${x} ${w} ${y} ${h} of ${width} ${d.height}`);
  for (const r of d.rows) {
    box(d.x0, d.x1 - d.x0, r.y, r.h);
    assert.ok(r.h >= ROW_MIN);
    for (const b of [...r.bars, ...(r.columns ?? [])]) assert.ok(b.x >= d.x0 && b.w >= 0 && b.x + b.w <= d.x1 + 0.01);
    for (const m of r.mails) assert.ok(m.x >= d.x0 + 11 && m.x <= d.x1 - 11);
  }
  d.rows.forEach((r, i) => i && assert.ok(r.y >= d.rows[i - 1].y + d.rows[i - 1].h - 0.01));
  for (const c of d.cells) {
    box(c.x, c.w, c.y, c.h);
    for (const day of c.days) assert.ok(day.x >= c.x && day.w > 0 && day.x + day.w <= c.x + c.w);
  }
}

for (const [n, bad] of [[1, 0], [12, 2], [60, 3], [60, 60], [60, 0]] as const) {
  for (const width of [900, 1600]) {
    for (const span of [1, 7, 30]) {
      test(`${n} channels, ${bad} failing, ${width} wide, ${span} days: nothing out, nothing lost`, () => {
        const lines = linesByRecipient(reading(n, bad));
        const d = lanes({ lines, by: 'to', width, height: 500, from: to - span * DAY, to, offset });
        inside(d, width);
        assert.deepEqual([...d.rows, ...d.cells].map((r) => r.line.key).sort(), lines.map((l) => l.key).sort());
        assert.equal(d.rows.length, n > 14 ? bad : n);
        for (const r of d.rows) assert.equal(r.bars.length + r.mails.length, r.line.items.length);
        // Every send of the channel stands on one of its days.
        for (const c of d.cells) assert.equal(c.days.reduce((s, x) => s + x.n!, 0), 3);
      });
    }
  }
}

test('before the count, a day without a send is not a zero', () => {
  const lines = linesByRecipient(outgoing({ channels: Array.from({ length: 15 }, (_, i) => channel(`c${i}`)) }));
  const d = lanes({ lines, by: 'to', width: 900, height: 500, from: to - 7 * DAY, to, offset, counted: to - 2 * DAY });
  assert.deepEqual(d.cells[0].days.map((x) => x.n), [null, null, null, null, null, 0, 0, 0]);
  assert.ok(d.uncounted!.w > 0 && d.uncounted!.x + d.uncounted!.w <= d.x1);
});

test('too many alerts for a row are counted in columns, all of them', () => {
  const lines = linesByGenre(outgoing({ alerts: Array.from({ length: 200 }, (_, i) => alert(i, { first: to - (i % 7) * DAY, sent: 2 })) }));
  const d = lanes({ lines, by: 'genre', width: 1200, height: 500, from: to - 7 * DAY, to, offset });
  inside(d, 1200);
  assert.equal(d.rows[0].bars.length, 0);
  assert.equal(d.rows[0].columns!.reduce((s, c) => s + c.n, 0), 400);
});

test('in a crowd, a channel that holds mails back or makes some wait keeps its named row', () => {
  const lines = linesByRecipient(outgoing({ channels: Array.from({ length: 20 }, (_, i) => channel(`c${i}`, i === 3 ? { held: 12 } : i === 7 ? { waiting: 1 } : {})) }));
  const d = lanes({ lines, by: 'to', width: 900, height: 500, from: to - 7 * DAY, to, offset });
  assert.deepEqual(d.rows.map((r) => r.line.key).sort(), ['c3', 'c7']);
  assert.equal(d.cells.length, 18);
});
