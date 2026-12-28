import { expect, type Page } from '@playwright/test';

/** One piece of the sentence of the Messages screen: `what`, `topic`, `partitions` or `where`. */
export const piece = (page: Page, id: 'what' | 'topic' | 'partitions' | 'where' | 'readers') => page.getByTestId(`messages-say-${id}`);

/** Opens an address of the messages and reads it: only one that says a partition and an offset reads by itself. */
export async function readSaid(page: Page, url: string) {
  await page.goto(url);
  const read = page.getByTestId('messages-read');
  await expect(read).toBeEnabled();
  await read.click();
}
