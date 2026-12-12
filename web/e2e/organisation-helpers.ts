import type { Page } from '@playwright/test';

/** Opens the drawer of the filters of the screen, if it has one and it is not open (nothing to do on a screen without a drawer). */
export async function openFilters(page: Page): Promise<void> {
  const open = page.getByTestId('filter-drawer-open');
  if ((await open.count()) > 0 && !(await page.getByTestId('filter-drawer').isVisible())) await open.click();
}

/** Closes the drawer of the filters when it is open: it covers the right of the screen, so a click elsewhere needs it closed. */
export async function closeFilters(page: Page): Promise<void> {
  if (await page.getByTestId('filter-drawer').isVisible()) await page.getByTestId('filter-drawer-close').click();
}
