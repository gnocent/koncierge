import { expect, type Page } from '@playwright/test';
import { piece, readSaid } from './messages-say';

/**
 * Opens an address of the messages and reads it. An address reads by itself only where it says a partition and an
 * offset: one that carries dates, a filter, every partition or a follow fills the sentence and waits for « Lire ».
 */
export const openReading = readSaid;

type PieceId = Parameters<typeof piece>[1];

/** Opens the panel of a piece of the sentence, unless it is open, and gives it back. */
export async function openPiece(page: Page, id: PieceId) {
  const panel = page.getByTestId(`messages-panel-${id}`);
  if (!(await panel.isVisible())) await piece(page, id).click();
  await expect(panel).toBeVisible();
  return panel;
}

export async function closePiece(page: Page, id: PieceId) {
  const panel = page.getByTestId(`messages-panel-${id}`);
  if (await panel.isVisible()) await piece(page, id).click();
  await expect(panel).toHaveCount(0);
}

/** Says how to read: the last ones, since a date, around an offset, or the follow. The panel stays open, for its fields. */
export async function chooseHow(page: Page, how: 'last' | 'date' | 'offset' | 'tail') {
  const panel = await openPiece(page, 'what');
  await panel.getByTestId(`messages-how-${how}`).click();
  return panel;
}

/** Says which partitions to read, as one types them (`3`, `0-1`, `0,4`), or every one. */
export async function choosePartitions(page: Page, which: string | number) {
  const panel = await openPiece(page, 'partitions');
  if (which === 'all') await panel.getByTestId('messages-parts-all').click();
  else {
    await panel.getByTestId('messages-parts-typed').fill(String(which));
    await panel.getByTestId('messages-parts-typed').press('Enter');
  }
  await closePiece(page, 'partitions');
}

/** The conditions of the form that an address can carry as one parameter (`key`, `value`, `header`, `field`, `decoded`). */
export type FilterKind = 'key' | 'value' | 'header' | 'field' | 'decoded';
const LINE_OF: Record<FilterKind, [on: string, op: string]> = {
  key: ['key', 'contains'],
  value: ['value', 'contains'],
  header: ['header', 'contains'],
  field: ['field', 'contains'],
  decoded: ['value', 'fields_contain'],
};
/** How a line of several says what it looks at. */
const WORD: Partial<Record<FilterKind, RegExp>> = { key: /^(où|et|ou) clé /, value: /^(où|et|ou) valeur /, decoded: /^(où|et|ou) valeur / };

/** The parameter of the address that carries a condition: what the form holds is what it writes there. */
const held = (page: Page, kind: FilterKind) => new URL(page.url()).searchParams.get(kind);

/**
 * Types a condition the way the form takes it: the text of `header` and `field` is `name=text` (or the name alone: the header or
 * the field must be there). The one of this kind is set anew, and an empty text takes it off; the others stay.
 */
export async function filterBlock(page: Page, kind: FilterKind, text: string) {
  const panel = await openPiece(page, 'where');
  const line = panel.getByTestId('messages-where-line');
  const before = held(page, kind);
  if (before !== null) {
    const several = line.getByRole('listitem');
    if (await several.count()) {
      const word = WORD[kind] ?? before.split('=')[0];
      await several.filter({ hasText: word }).first().getByRole('button').last().click();
    } else await panel.getByTestId('messages-where-clear').click();
    await expect.poll(() => held(page, kind)).toBeNull();
  }
  if (text !== '') {
    const cut = text.indexOf('=');
    const named = kind === 'header' || kind === 'field';
    const [name, value] = named ? (cut < 0 ? [text, ''] : [text.slice(0, cut), text.slice(cut + 1)]) : ['', text];
    // « Tout retirer » is on as soon as there is a line: the new one is then added, not written over it.
    if (await panel.getByTestId('messages-where-clear').isEnabled()) await panel.getByTestId('messages-where-and').click();
    const [on, op] = LINE_OF[kind];
    if (on === 'field' && !(await panel.getByTestId('messages-where-on-field').isVisible())) {
      // After a reading the fields are chosen among those it brought; a path it did not bring is typed.
      await panel.getByRole('textbox').first().fill(name);
      await panel.getByTestId(`messages-where-field-${name}`).or(panel.getByTestId('messages-where-typed')).first().click();
    } else {
      await panel.getByTestId(`messages-where-on-${on}`).click();
      if (named) await panel.getByTestId('messages-where-name').fill(name);
    }
    await panel.getByTestId(`messages-where-op-${named && !value ? 'present' : op}`).click();
    if (value || !named) await panel.getByTestId('messages-where-value').fill(value);
    await expect.poll(() => held(page, kind)).toBe(text);
  }
  await closePiece(page, 'where');
}
