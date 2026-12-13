import type { Locator, Page } from '@playwright/test';

// Utilities of the home of the fleet, valid before and after the v34 change of the home (lot H1): the specs go through them, so the
// product changes in one place.

/** Enters a cluster from the home: the button « Entrer » of its tile (v35 views, or the former tile under ?as=full), else
 * the link of the header of the block. */
export async function enter(page: Page, id: string): Promise<void> {
  await page
    .locator(`[data-testid="fleet-enter-${id}"], [data-cluster="${id}"] a.enter[data-testid$="-enter"], [data-testid="fleet-block-${id}"] a.cluster`)
    .first()
    .click();
}

/** Opens the detail of a cluster and returns it, read on the page (in v33 it is in the block, after the change in the column). */
export async function detail(page: Page, id: string): Promise<Locator> {
  await page.getByTestId(`fleet-detail-toggle-${id}`).click();
  const d = page.getByTestId(`fleet-detail-${id}`);
  await d.waitFor();
  return d;
}

/** Opens the drawer of the filters of the home if it has one; nothing to do before the change. */
export async function openEnv(page: Page): Promise<void> {
  const opener = page.getByTestId('filter-drawer-open');
  if ((await opener.count()) === 0) return;
  if ((await page.getByTestId('filter-drawer').count()) === 0) await opener.click();
  await page.getByTestId('filter-drawer').waitFor();
}

/** Chooses an environment on the home. */
export async function pickEnv(page: Page, env: string): Promise<void> {
  await openEnv(page);
  await page.getByTestId(`fleet-env-${env}`).click();
}
