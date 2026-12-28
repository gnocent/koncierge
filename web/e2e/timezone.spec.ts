import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { prefs, timeline } from './frame-helpers';
import { topicAct } from './donnees-helpers';
import { chooseHow, openPiece } from './messages-ask';

// The zone of the hours (v29, S0 step 10, TRV-4): the clock of the browser, or UTC, chosen in the header, kept in the browser.
// The browser is in Paris: 15 January 2026 at 12:00 UTC is 13:00 on its clock (UTC+01:00).
test.use({ timezoneId: 'Europe/Paris' });

const AT = Date.UTC(2026, 0, 15, 12);

test('the header says the zone of the hours, and a click moves every hour written to UTC, kept after a reload', async ({ page }) => {
  await login(page);
  await page.goto(`/c/atelier/org?at=${AT}`);
  await timeline(page);
  const shown = page.getByTestId('time-band').locator('strong');
  const local = page.getByTestId('zone-local');
  const utc = page.getByTestId('zone-utc');

  await prefs(page).openZone();
  // Local by default, and the offset is the label of the block: said once, in the header.
  await expect(local).toHaveText('UTC+01:00');
  await expect(local).toHaveAttribute('aria-pressed', 'true');
  await expect(shown).toContainText('13:00:00');

  await prefs(page).zone('utc');
  await expect(utc).toHaveAttribute('aria-pressed', 'true');
  await expect(shown).toContainText('12:00:00');
  // The date field is on the clock chosen too, and says its offset beside it: none, in UTC.
  await expect(page.getByTestId('band-zone')).toHaveText('UTC+00:00');

  await page.reload();
  await timeline(page);
  await expect(page.getByTestId('zone-utc')).toHaveAttribute('aria-pressed', 'true');
  await expect(shown).toContainText('12:00:00');

  await prefs(page).zone('local');
  await expect(shown).toContainText('13:00:00');
  await prefs(page).openZone();
  await page.getByTestId('zone-pick').hover();
  await expect(page.getByRole('tooltip')).toContainText('Europe/Paris');
});

// The two blocks of the zone stay on one line in the header, and the page does not scroll sideways, at three widths: on the cluster whose
// name is the longest (110 characters), as a reader (the role is written in the header) and with the assistant open beside the page.
for (const width of [1280, 1366, 1500]) {
  for (const [cluster, user] of [['atelier', 'admin'], ['nom-long', 'lecteur']] as const) {
    test(`the two blocks of the zone are on one line and the header does not overflow at ${width} px (${cluster}, ${user}, assistant open)`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await login(page, user);
      await page.goto(`/c/${cluster}/org?at=${AT}`);
      await page.getByTestId('assistant-toggle').click();
      await expect(page.getByTestId('assistant-panel')).toBeVisible();
      await prefs(page).openZone();
      const local = await page.getByTestId('zone-local').boundingBox();
      const utc = await page.getByTestId('zone-utc').boundingBox();
      expect(local && utc && Math.abs(local.y - utc.y) < 2).toBe(true);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      expect(await page.evaluate(() => Array.from(document.querySelectorAll('header')).every((h) => h.scrollWidth <= h.clientWidth))).toBe(true);
    });
  }
}

// Every hour typed or written follows the zone (the same instant, 12:00 UTC = 13:00 in Paris, typed in the zone shown beside the field):
// the graduations of the band, its date field, and the dates sent to the API.
const stamp = Date.now().toString(36);
let serial = 0;
const TYPED = { local: '2026-01-15T13:00', utc: '2026-01-15T12:00' } as const;

async function zoneIs(page: Page, zone: 'local' | 'utc') {
  await prefs(page).zone(zone);
  await expect(page.getByTestId(`zone-${zone}`)).toHaveAttribute('aria-pressed', 'true');
}

/** The bodies of the plans asked for. */
function plans(page: Page) {
  const asked: Record<string, unknown>[] = [];
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) asked.push(r.postDataJSON());
  });
  return asked;
}

test('the graduations and the date field of the band are on the clock chosen', async ({ page }) => {
  await login(page);
  await page.goto(`/c/atelier/org?at=${AT}&win=6h`);
  await timeline(page);
  const band = page.getByTestId('time-band');
  const field = band.locator('input[type="datetime-local"]');
  const cursor = band.locator('.cursor');
  // A graduation that carries the label of the hour the cursor stands at is under the cursor: the labels and the hours agree.
  const under = async (label: string) => {
    const tick = band.locator('.ticks span', { hasText: new RegExp(`^${label}$`) }).first();
    await expect(tick).toBeVisible();
    const [a, b] = [(await tick.boundingBox())!, (await cursor.boundingBox())!];
    expect(Math.abs(a.x + a.width / 2 - (b.x + b.width / 2))).toBeLessThan(3);
  };

  await expect(field).toHaveValue(TYPED.local);
  await expect(page.getByTestId('band-zone')).toHaveText('UTC+01:00');
  await under('13:00');

  await zoneIs(page, 'utc');
  await expect(field).toHaveValue(TYPED.utc);
  await expect(page.getByTestId('band-zone')).toHaveText('UTC+00:00');
  await under('12:00');
  // An hour typed in the field is read in UTC: the cursor moves to that instant.
  await field.fill('2026-01-15T14:00');
  await expect.poll(() => new URL(page.url()).searchParams.get('at')).toBe(String(Date.UTC(2026, 0, 15, 14)));
});

for (const zone of ['local', 'utc'] as const) {
  test(`a date typed in the purge, the reset of the offsets or the messages is sent as the instant of the zone (${zone})`, async ({ page }) => {
    await login(page);
    await zoneIs(page, zone);
    const asked = plans(page);
    const reads: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/topics/clickstream/messages?')) reads.push(r.url());
    });
    const label = zone === 'utc' ? 'UTC' : 'heure locale';

    // The purge of a topic.
    const topic = `fuseau-${stamp}-${serial++}`;
    await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    await page.goto(`/c/atelier/t/${topic}`);
    await topicAct(page, 'topic-purge-action');
    await page.getByTestId('purge-by-date').click();
    await expect(page.getByTestId('purge-date').locator('xpath=..')).toContainText(`(${label})`);
    await page.getByTestId('purge-date').fill(TYPED[zone]);
    await page.getByTestId('action-preview-button').click();
    await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'topic.purge', to: `date:${AT}` });

    // The reset of the offsets of a group to a date: the zone said beside the field is the one used.
    const group = `fuseau-${stamp}-${serial++}`;
    await act(page, { kind: 'offsets.align', group, source: 'analytics' });
    await page.goto(`/c/atelier/g/${group}`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-to-date').click();
    await page.getByTestId('offsets-date').fill(TYPED[zone]);
    await expect(page.getByTestId('offsets-zone')).toHaveText(zone === 'utc' ? 'UTC+00:00' : 'UTC+01:00');
    await page.getByTestId('action-preview-button').click();
    await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${AT}` });

    // The reading of messages from a date: the address and the request of the API carry the instant.
    await page.goto('/c/banc/t/clickstream?tab=messages&partition=0');
    await chooseHow(page, 'date');
    await page.getByTestId('messages-from').fill(`${TYPED[zone]}:00`);
    await page.getByTestId('messages-read').click();
    await expect.poll(() => new URL(page.url()).searchParams.get('from')).toBe(String(AT));
    await expect.poll(() => reads.some((u) => new URL(u).searchParams.get('from') === String(AT))).toBe(true);
    // The zone of the two date fields is said in the bubble of their line, under « Depuis une date ».
    await openPiece(page, 'what');
    await expect(page.getByTestId('messages-from')).toHaveValue(new RegExp(`^${TYPED[zone]}(:00)?$`));
    await expect(page.getByTestId('messages-from').locator('xpath=../..')).toHaveAttribute('title', label);
  });
}

// A zone chosen again while a date is typed keeps the instant, not the text: the field is written again in the new zone,
// the preview already shown stays valid (the same request), and the preview asked again says the same instant.
test('a zone chosen again keeps the instant of a date already typed: reset of offsets, purge and replay', async ({ page }) => {
  await login(page);
  const asked = plans(page);
  const was = () => asked.length;

  // The reset of the offsets of a group to a date.
  const group = `fuseau-${stamp}-${serial++}`;
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  await page.goto(`/c/atelier/g/${group}`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-date').click();
  const date = page.getByTestId('offsets-date');
  await date.fill(TYPED.local);
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${AT}` });
  await expect(page.getByTestId('move-summary')).toBeVisible();
  const before = was();

  await zoneIs(page, 'utc');
  await expect(date).toHaveValue(new RegExp(`^${TYPED.utc}(:00)?$`));
  await expect(page.getByTestId('offsets-zone')).toHaveText('UTC+00:00');
  // The preview shown is still the one of the field: it was not taken away, and nothing asked a plan of another date.
  await expect(page.getByTestId('move-summary')).toBeVisible();
  expect(was()).toBe(before);
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => was()).toBeGreaterThan(before);
  expect(asked.at(-1)).toMatchObject({ kind: 'offsets.reset', group, to: `date:${AT}` });

  await zoneIs(page, 'local');
  await expect(date).toHaveValue(new RegExp(`^${TYPED.local}(:00)?$`));
  await expect(page.getByTestId('move-summary')).toBeVisible();

  // The purge of a topic.
  const topic = `fuseau-${stamp}-${serial++}`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  await page.goto(`/c/atelier/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-purge-action');
  await page.getByTestId('purge-by-date').click();
  await page.getByTestId('purge-date').fill(TYPED.local);
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'topic.purge', to: `date:${AT}` });
  await expect(page.getByTestId('action-preview')).toBeVisible();
  await zoneIs(page, 'utc');
  await expect(page.getByTestId('purge-date')).toHaveValue(new RegExp(`^${TYPED.utc}(:00)?$`));
  await expect(page.getByTestId('action-preview')).toBeVisible();
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'topic.purge', to: `date:${AT}` });

  // The replay of a topic: both dates.
  const target = `fuseau-${stamp}-${serial++}`;
  await act(page, { kind: 'topic.create', topic: target, partitions: 1, replication: 3 });
  await zoneIs(page, 'local');
  await page.goto(`/c/atelier/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-replay-action');
  await page.getByTestId(`replay-target-${target}`).click();
  await page.getByTestId('replay-by-dates').click();
  await page.getByTestId('replay-from-date').fill(TYPED.local);
  await page.getByTestId('replay-until-date').fill('2026-01-15T14:00');
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'topic.replay', start: `date:${AT}`, end: `date:${AT + 3_600_000}` });
  await zoneIs(page, 'utc');
  await expect(page.getByTestId('replay-from-date')).toHaveValue(new RegExp(`^${TYPED.utc}(:00)?$`));
  await expect(page.getByTestId('replay-until-date')).toHaveValue(new RegExp(`^2026-01-15T13:00(:00)?$`));
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.at(-1)).toMatchObject({ kind: 'topic.replay', start: `date:${AT}`, end: `date:${AT + 3_600_000}` });
});

test('the date fields of the comparison say their zone, and follow it', async ({ page }) => {
  await login(page);
  await page.goto(`/c/atelier/compare?from=${AT - 3_600_000}&to=${AT}`);
  // The date fields open from the sentence that says the two dates.
  await page.getByTestId('compare-dates-open').click();
  await expect(page.getByTestId('compare-from-zone')).toHaveText('UTC+01:00');
  await zoneIs(page, 'utc');
  await expect(page.getByTestId('compare-from-zone')).toHaveText('UTC+00:00');
  await expect(page.getByTestId('compare-to-zone')).toHaveText('UTC+00:00');
});
