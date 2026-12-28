import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The reset of the offsets of a group to a date, with the axis of time of its topic (OffsetsAction.svelte,
// MovePreview.svelte, TimeStrip.svelte). Everything runs on `atelier`, the one cluster open to actions;
// the groups are made for each test, standing where `analytics` stopped (167 of 500 on the 6 partitions
// of orders). Only the preview is asked: nothing is run.
const base = '/c/atelier';
const stamp = Date.now().toString(36);
let serial = 0;

test.beforeEach(async ({ page }) => {
  await login(page);
});

async function newGroup(page: Page) {
  const group = `axe-${stamp}-${serial++}`;
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  return group;
}

/** The form of a reset to a date, on the one topic of the group. */
async function open(page: Page, group: string, range?: string) {
  await page.goto(`${base}/g/${group}`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-date').click();
  if (range) await page.getByTestId(`offsets-range-${range}`).click();
}

const axis = (page: Page) => page.getByTestId('offsets-axis');

/** What a preview says, partition by partition, and how: the same whichever strip draws it. */
async function previewed(page: Page) {
  const summary = await page.getByTestId('move-summary').textContent();
  const moves: [number, number][] = [];
  for (let p = 0; p < 6; p++) {
    const old = await page.getByTestId(`move-old-${p}`).getAttribute('data-offset');
    const now = await page.getByTestId(`move-new-${p}`).getAttribute('data-offset');
    moves.push([Number(old), Number(now)]);
  }
  return { summary, moves };
}

/** The bodies of the plans asked for. */
function plans(page: Page) {
  const asked: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) asked.push(r.postDataJSON());
  });
  return asked;
}

/** The place of the aggregate lane where the data are: the middle of what the axis has read. */
async function inData(page: Page) {
  const lane = (await page.getByTestId('time-aggregate').boundingBox())!;
  const missing = page.getByTestId('time-missing');
  const gone = (await missing.count()) ? (await missing.boundingBox())!.width / lane.width : 0;
  return { x: lane.x + lane.width * (gone + (1 - gone) * 0.6), y: lane.y + lane.height / 2 };
}

test('the date of the reset is the time under the cursor, and the preview is the one of date:<ms> typed by hand', async ({ page }) => {
  const group = await newGroup(page);
  const asked = plans(page);
  await open(page, group, '1h');
  await expect(page.getByTestId('offsets-axis')).toBeVisible();
  await expect(page.getByTestId('offsets-range-1h')).toHaveAttribute('aria-pressed', 'true');
  // The axis has read the cluster since it started: a capture or two are enough for a hover.
  await expect(page.getByTestId('time-area')).toHaveAttribute('d', /^M/, { timeout: 25_000 });
  // The two clocks are said, where the date is chosen.
  await expect(page.getByTestId('offsets-clocks')).toContainText('Deux horloges');
  await expect(page.getByTestId('offsets-clocks')).toContainText('fait foi');
  // What the data lack is said inside the panel, never past its edge.
  const gone = axis(page).getByTestId('time-missing').locator('b');
  if (await gone.count()) {
    const [text, panel] = [(await gone.boundingBox())!, (await page.getByTestId('action-panel').boundingBox())!];
    expect(text.x + text.width).toBeLessThanOrEqual(panel.x + panel.width);
  }

  // The date under the cursor, to the second: this is what a click takes.
  // The chart is drawn again by a collect: under a pointer that does not move it gets no pointermove, so the pointer leaves and comes back (the place is taken again each time, the axis moves with each reading) until the date shows.
  const label = page.getByTestId('time-cursor-date');
  let at = await inData(page);
  await expect(async () => {
    await page.mouse.move(0, 0);
    at = await inData(page);
    await page.mouse.move(at.x, at.y);
    await expect(label).toBeVisible({ timeout: 1500 });
  }).toPass({ timeout: 15000 });
  const ms = Number(await label.getAttribute('data-at'));
  expect(ms % 1000).toBe(0);
  await page.mouse.click(at.x, at.y);

  // The field says it, to the second; the axis marks it as the date of the reset.
  const field = page.getByTestId('offsets-date');
  await expect(field).toHaveValue(/T\d\d:\d\d:\d\d$/);
  const typed = await field.inputValue();
  expect(new Date(typed).getTime()).toBe(ms);
  await expect(axis(page).getByTestId('time-fixed')).toHaveAttribute('data-at', String(ms));
  await expect(axis(page).locator('.lab.f')).toContainText('reset :');

  // The preview came by itself, for that date, and no other.
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  // The words of the preview on the axis: read again at each date, how many partitions, which way, how many messages.
  const said = page.getByTestId('move-axis-summary');
  await expect(said).toContainText('relu à chaque date');
  await expect(said).toContainText('6 partitions affichées sur 6');
  await expect(said).toContainText(/toutes (reculent|avancent)/);
  await expect(said).toContainText(/messages? (relus?|sautés?)/);
  expect(asked.length).toBeGreaterThan(0);
  expect(asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${ms}` });
  // On the axis, partition by partition: from where the group stands to where the date sends it.
  await expect(page.getByTestId('move-block-' + group + '-orders').getByTestId('time-strip')).toBeVisible();
  await expect(page.getByTestId('move-block-' + group + '-orders').getByTestId('time-fixed')).toHaveAttribute('data-at', String(ms));
  const clicked = await previewed(page);
  for (const [old] of clicked.moves) expect(old).toBe(167);

  // The same date typed by hand, on a form without axis: the same request, the same preview.
  const body = asked.at(-1);
  await open(page, group);
  await page.getByTestId('offsets-date').fill(typed);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  // The preview of the axis came by itself and tries nothing on the cluster; the button tries.
  expect(body).toMatchObject({ no_try: true });
  expect({ ...asked.at(-1), no_try: true }).toEqual(body);
  expect(asked.at(-1)).not.toHaveProperty('no_try');
  expect(await previewed(page)).toEqual(clicked);
});

test('a date typed by hand moves the mark of the reset on the axis, and a new range keeps the date', async ({ page }) => {
  const group = await newGroup(page);
  const asked = plans(page);
  await open(page, group, '6h');
  await expect(axis(page).getByTestId('time-strip')).toBeVisible();
  // No date yet: no preview, no mark.
  await expect(axis(page).getByTestId('time-fixed')).toHaveCount(0);
  await expect(page.getByTestId('move-summary')).toHaveCount(0);

  const ms = Math.floor((Date.now() - 20 * 60_000) / 1000) * 1000;
  await page.getByTestId('offsets-date').fill(toLocal(ms));
  await expect(axis(page).getByTestId('time-fixed')).toHaveAttribute('data-at', String(ms));
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  expect(asked.at(-1)).toMatchObject({ to: `date:${ms}` });

  // Another range: the date stays, the preview is read again for it and drawn on the new axis.
  await page.getByTestId('offsets-range-24h').click();
  await expect(axis(page).getByTestId('time-strip')).toHaveAttribute('data-step', '360');
  await expect(axis(page).getByTestId('time-fixed')).toHaveAttribute('data-at', String(ms));
  await expect(page.getByTestId('move-block-' + group + '-orders').getByTestId('time-strip')).toHaveAttribute('data-step', '360');
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  expect(asked.at(-1)).toMatchObject({ to: `date:${ms}` });
});

test('without a range the preview is the strip of offsets, and choosing partitions still narrows the reset', async ({ page }) => {
  const group = await newGroup(page);
  await open(page, group);
  await expect(page.getByTestId('offsets-range-all')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('offsets-axis')).toHaveCount(0);
  await page.getByTestId('offsets-date').fill(toLocal(Date.now() - 600_000));
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('log-strip')).toBeVisible();
  await expect(page.getByTestId('move-block-' + group + '-orders').getByTestId('time-strip')).toHaveCount(0);

  // With a range, two partitions only: the axis counts them, the preview has them alone.
  await page.getByTestId('offsets-range-1h').click();
  await expect(page.getByTestId('offsets-axis')).toContainText('(6)');
  await page.getByTestId('offsets-parts-none').click();
  await page.getByTestId('offsets-parts-1').click();
  await page.getByTestId('offsets-parts-4').click();
  await expect(page.getByTestId('offsets-axis')).toContainText('(2)');
  await expect(page.getByTestId('move-summary')).toContainText('2 partitions');
  await expect(page.getByTestId('move-new-1')).toBeVisible();
  await expect(page.getByTestId('move-new-4')).toBeVisible();
  await expect(page.getByTestId('move-new-0')).toHaveCount(0);

  // The range goes with the way of the reset: the other targets have no axis.
  await page.getByTestId('offsets-to-latest').click();
  await expect(page.getByTestId('offsets-axis')).toHaveCount(0);
  await expect(page.getByTestId('offsets-range-1h')).toHaveCount(0);
});

/** The local date of a datetime-local field, to the second. */
function toLocal(ms: number) {
  const d = new Date(ms);
  return new Date(ms - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
}

// The label of the cursor and the date of the plan come from the same function of the axis, so they cannot tell a layer
// of the pointer that is not on the lines. The date is computed here from the scale of the axis (data-from, data-to)
// and the place of the pointer on the line, and compared with the `date:<ms>` that the plan was asked for.
test('the date of the plan is the scale of the axis read where the pointer is on the line', async ({ page }) => {
  const group = await newGroup(page);
  const asked = plans(page);
  await open(page, group, '1h');
  await expect(page.getByTestId('time-area')).toHaveAttribute('d', /^M/, { timeout: 25_000 });
  const strip = axis(page).getByTestId('time-strip');
  const [from, to, step] = await Promise.all(['data-from', 'data-to', 'data-step'].map(async (a) => Number(await strip.getAttribute(a))));
  expect(to - from).toBe(3_600_000);
  const lane = (await axis(page).getByTestId('time-aggregate').boundingBox())!;
  const at = await inData(page);
  const want = from + ((at.x - lane.x) / lane.width) * (to - from);
  await page.mouse.move(at.x, at.y);
  await expect(page.getByTestId('time-cursor-date')).toBeVisible();
  await page.mouse.click(at.x, at.y);
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  const planned = Number(String(asked.at(-1)!.to).replace('date:', ''));
  expect(Math.abs(planned - want)).toBeLessThanOrEqual(step * 1000);
});

// The hours under the strip and the axis of the preview fix the date as the strip does: the same date under the
// pointer, the same `date:<ms>`.
test('the row of the hours under the strip sets the date, and so does the axis of the preview', async ({ page }) => {
  const group = await newGroup(page);
  const asked = plans(page);
  await open(page, group, '1h');
  await expect(page.getByTestId('time-area')).toHaveAttribute('d', /^M/, { timeout: 25_000 });
  const field = page.getByTestId('offsets-date');
  const label = page.getByTestId('time-cursor-date');

  // On the row of the hours of the form.
  let at = await inData(page);
  let hours = (await axis(page).locator('.ax').boundingBox())!;
  // What the page reads around the axis may still move it: the pointer follows.
  await expect(async () => {
    // The foot is fixed over the bottom of the window and the page keeps no room of its own under the content (v35): the row is brought
    // above it, as a reader scrolls to it, before the pointer is posed there.
    await axis(page).locator('.ax').evaluate((el) => el.scrollIntoView({ block: 'center' }));
    at = await inData(page);
    hours = (await axis(page).locator('.ax').boundingBox())!;
    await page.mouse.move(at.x, hours.y + hours.height / 2);
    await expect(label).toBeVisible({ timeout: 500 });
  }).toPass();
  const ms = Number(await label.getAttribute('data-at'));
  await page.mouse.click(at.x, hours.y + hours.height / 2);
  expect(new Date(await field.inputValue()).getTime()).toBe(ms);
  await expect(axis(page).getByTestId('time-fixed')).toHaveAttribute('data-at', String(ms));
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  expect(asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${ms}` });

  // On the axis of the preview, further along: another date, taken the same way.
  const strip = page.getByTestId('move-block-' + group + '-orders').getByTestId('time-strip');
  await expect(strip).toBeVisible();
  // The foot is fixed over the bottom of the window, as above: the row is brought to the middle before the pointer is posed there.
  await strip.locator('.ax').evaluate((el) => el.scrollIntoView({ block: 'center' }));
  const lane = (await strip.getByTestId('time-line-0').boundingBox())!;
  const axisBox = (await strip.locator('.ax').boundingBox())!;
  // Where the data are: the axis has read little, the rest of it is hatched.
  const missing = strip.getByTestId('time-missing');
  const gone = (await missing.count()) ? (await missing.boundingBox())!.width / lane.width : 0;
  const x = lane.x + lane.width * (gone + (1 - gone) * 0.9);
  await page.mouse.move(x, axisBox.y + axisBox.height / 2);
  const cursor = strip.getByTestId('time-cursor-date');
  await expect(cursor).toBeVisible();
  const next = Number(await cursor.getAttribute('data-at'));
  expect(next).toBeGreaterThan(ms);
  await page.mouse.click(x, axisBox.y + axisBox.height / 2);
  expect(new Date(await field.inputValue()).getTime()).toBe(next);
  await expect(axis(page).getByTestId('time-fixed')).toHaveAttribute('data-at', String(next));
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${next}` });
  await expect(page.getByTestId('move-block-' + group + '-orders').getByTestId('time-fixed')).toHaveAttribute('data-at', String(next));
});

// The clock of the browser changes at night: an hour is read twice, or not at all. Paris, 2026: forward on 29 March
// at 02:00, back on 25 October at 03:00.
test.describe('the night the clock changes', () => {
  test.use({ timezoneId: 'Europe/Paris' });

  test('a date is read on the clock of the browser: the first of a repeated hour, none for a missing one, the offset said', async ({ page }) => {
    const group = await newGroup(page);
    const asked = plans(page);
    await open(page, group);
    const field = page.getByTestId('offsets-date');
    const see = page.getByTestId('action-preview-button');
    const zone = page.getByTestId('offsets-zone');

    // An ordinary hour, in summer then in winter time: the offset is said beside the field.
    await field.fill('2026-10-24T12:00');
    await expect(zone).toHaveText('UTC+02:00');
    await expect(page.getByTestId('offsets-gap')).toHaveCount(0);
    await expect(page.getByTestId('offsets-twice')).toHaveCount(0);
    await field.fill('2026-10-26T12:00');
    await expect(zone).toHaveText('UTC+01:00');
    await see.click();
    await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
    expect(asked.at(-1)).toMatchObject({ to: `date:${Date.UTC(2026, 9, 26, 11)}` });

    // 02:30 on 25 October is read twice: the first (UTC+02:00, 00:30 UTC), and it is said.
    await field.fill('2026-10-25T02:30');
    await expect(zone).toHaveText('UTC+02:00');
    await expect(page.getByTestId('offsets-twice')).toContainText('lue deux fois');
    await expect(page.getByTestId('offsets-twice')).toContainText('UTC+02:00');
    await see.click();
    await expect.poll(() => asked.at(-1)).toMatchObject({ to: `date:${Date.UTC(2026, 9, 25, 0, 30)}` });

    // 02:30 on 29 March does not exist: refused, with a message, and nothing is asked.
    const before = asked.length;
    await field.fill('2026-03-29T02:30');
    await expect(page.getByTestId('offsets-gap')).toContainText('n’existe pas');
    await expect(zone).toHaveCount(0);
    await expect(see).toBeDisabled();
    expect(asked.length).toBe(before);
    // Past the skipped hour, it reads again.
    await field.fill('2026-03-29T03:30');
    await expect(page.getByTestId('offsets-gap')).toHaveCount(0);
    await expect(zone).toHaveText('UTC+02:00');
    await expect(see).toBeEnabled();
  });
});
