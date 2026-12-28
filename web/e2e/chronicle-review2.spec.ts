import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { beforeCounts } from '../src/lib/justBefore';
import { afterAChange, topicTab } from './donnees-helpers';
import { groupTab } from './conso-helpers';

// Corrections of the second web review of the lot D4a (v33): what an answer says about itself is said where it is read, a failure is not kept
// from one reading to the next, the arguments of the address are kept or let go with the tab. The date is taken from the window the page
// itself asks for; a real answer is completed, never written by hand.

const TAB = '/c/chronique/t/payments.orders?tab=activity&win=1h';

async function theDate(page: Page): Promise<number> {
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(TAB);
  return Number(new URL((await asked).url()).searchParams.get('to')) - 60_000;
}

test('the ACL that cover the object are counted apart from its changes', () => {
  const at = (kind: string, name: string, covers?: string) => ({ object: { kind, name }, covers }) as never;
  const b = { self: [at('topic', 'a'), at('topic', 'a', 'topic a'), at('topic', 'a', 'topic a')], near: [], late: [], elsewhere: {} } as never;
  expect(beforeCounts(b, 'topic', 'a')).toMatchObject({ self: 1, acl: 2 });
});

test('« Just before » says what its answer says of itself: what may arrive, the gestures not read, the neighbours left out and those of today', async ({ page }) => {
  await login(page);
  const before = await theDate(page);
  await page.route('**/chronicle?*', async (route) => {
    if (!route.request().url().includes('before=')) return route.continue();
    const r = await route.fetch();
    const j = await r.json();
    await route.fulfill({ response: r, json: { ...j, gestures: false, pending: true, near_today: true, near_at: j.before?.at ?? 1, near_more: 3 } });
  });
  await page.goto(`${TAB}&before=${before}`);
  const jb = page.getByTestId('just-before');
  await expect(jb.getByTestId('jb-pending')).toBeVisible();
  await expect(jb.getByTestId('jb-nogestures')).toBeVisible();
  await expect(jb.getByTestId('jb-neartoday')).toBeVisible();
  await expect(jb.getByTestId('jb-nearmore')).toContainText('3');
});

test('a retry does not show the failure of the reading before it, and the reading in progress is said', async ({ page }) => {
  await login(page);
  const before = await afterAChange(page);
  let n = 0;
  let release: () => void = () => undefined;
  const gate = new Promise<void>((r) => (release = r));
  await page.route('**/chronicle?*', async (route) => {
    if (!route.request().url().includes('before=')) return route.continue();
    if (++n === 1) return route.abort();
    await gate;
    await route.continue();
  });
  await page.goto(`${TAB}&before=${before}`);
  await expect(page.getByTestId('jb-error')).toBeVisible();
  await page.getByTestId('jb-retry').click();
  await expect(page.getByTestId('jb-loading')).toBeVisible();
  await expect(page.getByTestId('jb-error')).toHaveCount(0);
  release();
  await expect(page.getByTestId('jb-lane-self')).toBeVisible();
});

test('the date of « Just before » goes from Messages to Activity, and is let go when it leaves Activity', async ({ page }) => {
  await login(page);
  await page.goto('/c/chronique/t/payments.orders?tab=messages&before=5');
  await page.getByTestId('topic-tab-activity').click();
  await expect(page).toHaveURL(/tab=activity.*before=5/);
  const before = await theDate(page);
  await page.goto(`${TAB}&before=${before}`);
  await topicTab(page, 'messages');
  await expect(page).toHaveURL(/tab=messages/);
  await expect(page).not.toHaveURL(/before=/);
});

test('« Annotate here » and its text stay through « Retry » of the counts of a point of a curve', async ({ page }) => {
  await login(page);
  let n = 0;
  await page.route('**/chronicle?*', (route) => (route.request().url().includes('before=') && ++n === 1 ? route.abort() : route.continue()));
  await page.goto('/c/chronique/t/payments.orders?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await page.waitForFunction(() => Number(document.querySelector('[data-testid="curve-topic_end"]')?.getAttribute('data-points')) > 1, undefined, { timeout: 60_000 });
  await curve.locator('svg[role="img"]').click();
  await expect(page.getByTestId('jbc-error')).toBeVisible();
  await page.getByTestId('curve-acts').getByTestId('object-annotate').click();
  await page.getByTestId('note-text').fill('texte en cours');
  await page.getByTestId('jbc-retry').click();
  await expect(page.getByTestId('jb-counts').getByTestId('jbc-sub')).toBeVisible();
  await expect(page.getByTestId('curve-acts').getByTestId('object-annotate')).toBeVisible();
  await expect(page.getByTestId('note-text')).toHaveValue('texte en cours');
});

test('the group lets go of the date of « Just before » when its view changes', async ({ page }) => {
  await login(page);
  const group = '/c/kafka4/g/prod-paiements-ordres-enrichment-app';
  const asked = page.waitForRequest('**/chronicle?*');
  await page.goto(`${group}?view=activity`);
  const before = Number(new URL((await asked).url()).searchParams.get('to')) - 60_000;
  await page.goto(`${group}?view=activity&before=${before}`);
  await expect(page).toHaveURL(/before=/);
  await groupTab(page, 'flow');
  await expect(page).not.toHaveURL(/before=/);
});
