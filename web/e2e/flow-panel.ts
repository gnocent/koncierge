import { expect, type Locator, type Page } from '@playwright/test';

// A click on a node of the flow opens its panel in the column on the right and leaves the flow where it is (lot 3, step 6; v34 C1.9): a
// zoom is « Zoomer ici », a way out is one of the buttons under it.
export const panel = (page: Page) => page.getByTestId('side-panel').getByTestId('flow-panel');

/** Opens the panel of a node, by its name. */
export async function open(page: Page, node: Locator) {
  await node.locator('.name').click();
  await expect(panel(page)).toBeVisible();
}

/** Zooms on a node: its panel, then « Zoomer ici ». */
export async function zoomOn(page: Page, node: Locator) {
  await open(page, node);
  await page.getByTestId('flow-panel-zoom').click();
}

/** Leaves by one of the ways out of the panel of a node (`families`, `topics`, `groups`, `overview`, `messages`, `partition`, `around`). */
export async function exitVia(page: Page, node: Locator, key: string) {
  await open(page, node);
  await page.getByTestId(`flow-panel-exit-${key}`).click();
}

/** A line of the drawing of the Flow screen (0.59), by its whole name; chosen, its name says what a second click does: show it alone, or open its page. */
export const line = (page: Page, kind: 'topic' | 'group', name: string) => page.locator(`[data-testid="flow-${kind}"]:is([aria-label="${name}"], [aria-label^="${name}, à activer encore"], [aria-label^="${name}, activate again"])`);
/** The object chosen, told in the column on the right. */
export const chosen = (page: Page) => page.getByTestId('flow-detail');
