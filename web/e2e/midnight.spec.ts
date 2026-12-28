import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { zoneWhereHourIs } from './zone';
import { eventsList } from './exploitation-helpers';

// Midnight on purpose (v33, T0a step 2). The suite runs in a zone chosen to be far from midnight (zone.ts), so the format that dates
// an hour that is not today's (timeOfDay: "29/11 23:59" against "23:59") would no longer be seen by the other specs. This one puts
// the browser in the zone where it is 00:00 to 01:00 at the start of the test: the hours of yesterday must be dated, those of today
// not, on the restarts of the frieze of the operations and on the note of a gap of the list of events. Everything is computed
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

test('the frieze of the operations dates a restart of yesterday and not one of today, its graduations being hours under 26 h', async ({ page }) => {
  const at = Date.now();
  const today = parts(at);
  expect(today.hm < '01:00' || today.hm.startsWith('00'), `the zone ${zone} is not in its first hour: ${today.hm}`).toBe(true);
  await login(page);
  const read = page.waitForResponse((r) => /\/clusters\/maintenance\/operations\?/.test(r.url()));
  await page.goto('/c/maintenance/operations?block=history&win=24h');
  const seen: { from: number }[] = (await (await read).json()).seen ?? [];
  expect(seen.length).toBeGreaterThanOrEqual(1);
  const frieze = page.getByTestId('lanes');
  await expect(frieze).toBeVisible();
  // The restarts the simulator ran: each says its hour, with its day when that day is not today's in the zone.
  for (const { from } of seen) {
    const when = parts(from);
    const said = when.day === today.day ? when.hm : `le ${when.day} à ${when.hm}`;
    await expect(frieze.getByRole('button', { name: new RegExp(`^Redémarrage, [^,]+, ${said},`) })).toBeVisible();
  }
  // A window of 24 hours writes its graduations as hours alone, midnight included (a date past 26 h only).
  const labels = (await frieze.locator('text[text-anchor="middle"]').allTextContents()).map((s) => s.trim()).filter((l) => /\d\d:\d\d$/.test(l));
  expect(labels.filter((l) => /^\d\d:\d\d$/.test(l)).length).toBeGreaterThanOrEqual(5);
  expect(labels.filter((l) => /\d\d\/\d\d/.test(l))).toEqual([]);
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
  const text = (g: { ts_lo: number; ts_hi: number }) => `le ${yesterday} de ${parts(g.ts_lo).hms} à ${parts(g.ts_hi).hms}`;
  await expect(notes.nth(1)).toContainText(text(before));
  await expect(notes.nth(0)).toContainText(`de ${parts(after.ts_lo).hms} à ${parts(after.ts_hi).hms}`);
});
