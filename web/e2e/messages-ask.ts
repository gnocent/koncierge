import { expect, type Page } from '@playwright/test';

/**
 * Opens an address of the messages and reads it. An address reads by itself only where it says a partition and an
 * offset: one that carries dates, a filter, every partition or a follow fills the form and waits for « Lire ».
 */
export async function openReading(page: Page, url: string) {
  await page.goto(url);
  const read = page.getByTestId('messages-read');
  await expect(read).toBeEnabled();
  await read.click();
}

/** The filters of the form that an address can carry as one parameter (`key`, `value`, `header`, `field`, `decoded`). */
export type FilterKind = 'key' | 'value' | 'header' | 'field' | 'decoded';
const BLOCK_OF: Record<FilterKind, [on: string, op: string]> = {
  key: ['key', 'contains'],
  value: ['value', 'contains'],
  header: ['header', 'contains'],
  field: ['field', 'contains'],
  decoded: ['value', 'fields_contain'],
};

/**
 * Types a filter of the form the way the five fields took it: the text of `header` and `field` is `name=text` (or the name alone: the
 * header or the field must be there). The block is added when there is none, and an empty text takes it off.
 */
export async function filterBlock(page: Page, kind: FilterKind, text: string) {
  const input = page.getByTestId(`messages-${kind}`);
  const named = kind === 'header' || kind === 'field';
  const nameZone = page.getByTestId(kind === 'header' ? 'messages-header-name' : 'messages-field-path');
  // The filter of this kind is set anew: the block that holds it goes, and a new one takes its place.
  const mine = page.getByTestId(/^messages-fb-and\d+$/).filter({ has: named ? nameZone : input });
  if (await mine.count()) await mine.first().getByTestId(/-remove$/).click();
  if (text === '') return;
  const cut = text.indexOf('=');
  const [name, value] = named ? (cut < 0 ? [text, ''] : [text.slice(0, cut), text.slice(cut + 1)]) : ['', text];
  await page.getByTestId('messages-fb-add').click();
  const id = `messages-fb-and${(await page.getByTestId(/^messages-fb-and\d+$/).count()) - 1}`;
  const [on, op] = BLOCK_OF[kind];
  await page.getByTestId(`${id}-on-${on}`).click();
  await page.getByTestId(`${id}-op-${named && !value ? 'present' : op}`).click();
  if (named) await nameZone.fill(name);
  if (value || !named) await input.fill(value);
}
