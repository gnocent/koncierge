import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { zoneWhereHourIs } from './zone';
import { eventsList } from './exploitation-helpers';

// Midnight on purpose (v33, T0a step 2). The suite runs in a zone chosen to be far from midnight (zone.ts), so the format that dates
// an hour that is not today's (timeOfDay: "29/11 23:59" against "23:59") would no longer be seen by the other specs. This one puts
// the browser in the zone where it is 00:00 to 01:00 at the start of the test: the hours of yesterday must be dated, those of today
// not, on the graduations of the frieze of the operations and on the note of a gap of the list of events. Everything is computed
// from the zone, never from the clock of the machine.
// The zone is chosen once, at the load of the file: a pass of the UTC hour while the tests run would take them out of their first hour.
// So the load waits for the next hour when fewer than two minutes of this one are left (the spec lasts seconds).
const toNextHour = () => 3_600_000 - (Date.now() % 3_600_000);
if (toNextHour() < 120_000) Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, toNextHour() + 1000);
const zone = zoneWhereHourIs(0);
test.use({ timezoneId: zone });

const parts = (ms: number) => {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-GB', { timeZone: zone, day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' })
      .formatToParts(ms)
      .map((x) => [x.type, x.value]),
  );
  return { day: `${p.day}/${p.month}`, hm: `${p.hour}:${p.minute}`, hms: `${p.hour}:${p.minute}:${p.second}`, sinceMidnight: (Number(p.hour) * 3600 + Number(p.minute) * 60 + Number(p.second)) * 1000 };
};
const MIN = 60_000;

test('the frieze of the operations dates the graduations of yesterday and not those of today', async ({ page }) => {
  const at = Date.now();
  const today = parts(at);
  expect(today.hm < '01:00' || today.hm.startsWith('00'), `the zone ${zone} is not in its first hour: ${today.hm}`).toBe(true);
  const yesterday = parts(at - today.sinceMidnight - MIN).day;
  await login(page);
  await page.goto('/c/maintenance/operations?block=history&win=24h');
  const frieze = page.getByTestId('operation-gantt');
  await expect(frieze).toBeVisible();
  const labels = (await frieze.locator('g[text-anchor="middle"] text').allTextContents()).map((s) => s.trim());
  expect(labels.length).toBeGreaterThanOrEqual(5);
  const dated = labels.filter((l) => /^\d\d\/\d\d \d\d:\d\d$/.test(l));
  const plain = labels.filter((l) => /^\d\d:\d\d$/.test(l));
  expect(dated.length + plain.length, `unexpected graduations: ${labels.join(' | ')}`).toBe(labels.length);
  // The window is the 24 hours that end now, 00:00 to 01:00 in the zone: all but at most one graduation (the one of the first hour) are yesterday's.
  expect(dated.length).toBeGreaterThanOrEqual(labels.length - 1);
  for (const l of dated) expect(l.startsWith(`${yesterday} `), l).toBe(true);
  for (const l of plain) expect(l < '01:00', `${l} is not an hour of today`).toBe(true);
});

test('a gap of the list of events dates yesterday’s hour and not today’s', async ({ page }) => {
  const now = Date.now();
  const since = parts(now).sinceMidnight;
  const midnight = now - since;
  const gap = (lo: number, hi: number) => ({ type: 'metadata_log_gap', subject: '', ts_lo: lo, ts_hi: hi, count: 1, details: { from_offset: 1, to_offset: 2 } });
  const before = gap(midnight - 40 * MIN, midnight - 30 * MIN);
  const after = gap(midnight + Math.floor(since / 4), midnight + Math.floor(since / 2));
  await page.route('**/api/v1/clusters/meta/events/groups?*', (route) => route.fulfill({ json: { items: [after, before] } }));
  await login(page);
  await page.goto('/c/meta/events?win=6h');
  await eventsList(page);
  const notes = page.getByTestId('events-gap');
  await expect(notes).toHaveCount(2);
  const yesterday = parts(midnight - MIN).day;
  const text = (g: { ts_lo: number; ts_hi: number }) => `de ${yesterday} ${parts(g.ts_lo).hms} à ${yesterday} ${parts(g.ts_hi).hms}`;
  await expect(notes.nth(1)).toContainText(text(before));
  await expect(notes.nth(0)).toContainText(`de ${parts(after.ts_lo).hms} à ${parts(after.ts_hi).hms}`);
});
