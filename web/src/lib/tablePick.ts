// The column of boxes of a table, and the columns it keeps hidden until asked for. Pure: the selection belongs to the page.

/** What the box of the head says of the rows shown. */
export type PickState = 'none' | 'some' | 'all';

export function pickState(picked: readonly string[], shown: readonly string[]): PickState {
  const set = new Set(picked);
  const n = shown.filter((k) => set.has(k)).length;
  return n === 0 ? 'none' : n === shown.length ? 'all' : 'some';
}

/** The box of the head: every row shown is ticked, or all of them unticked. A key that is not shown stays as it is. */
export function pickShown(picked: readonly string[], shown: readonly string[]): string[] {
  if (pickState(picked, shown) === 'all') {
    const out = new Set(shown);
    return picked.filter((k) => !out.has(k));
  }
  return [...new Set([...picked, ...shown])];
}

export function pickOne(picked: readonly string[], key: string, on: boolean): string[] {
  const others = picked.filter((k) => k !== key);
  return on ? [...others, key] : others;
}

/** How a column leaves when its table finds no room: 'wide' before 'panel' before true; 'always' stays out until it is asked for. */
export type Fold = boolean | 'wide' | 'panel' | 'always';

/** A column the person asked for does not fold. */
export function foldOf(fold: Fold | undefined, choice: boolean | undefined): Fold | undefined {
  return choice ? undefined : fold;
}

/** The columns that may leave, in the order they do: by how they fold, then the last first. Never the one the rows are sorted on: its arrow says why they stand in that order.
 *  On a phone the others may leave too, after them: all but the name (the first), the state or the severity, and those the person asked for. */
export function leaving(columns: readonly { id: string; fold: Fold | undefined; sort?: string; alt?: { sort: string }; asked?: boolean }[], sorted?: string, phone = false): string[] {
  const rank: Fold[] = ['wide', 'panel', true];
  const stays = (c: { sort?: string; alt?: { sort: string } }) => sorted !== undefined && (c.sort === sorted || c.alt?.sort === sorted);
  const folding = rank.flatMap((f) => columns.filter((c) => c.fold === f && !stays(c)).map((c) => c.id).reverse());
  if (!phone) return folding;
  const rest = columns.slice(1).filter((c) => !c.fold && !c.asked && c.id !== 'state' && c.id !== 'severity' && !stays(c));
  return [...folding, ...rest.map((c) => c.id).reverse()];
}

/** What the box of a column says in the list: whether it is on the screen. */
export function onScreen(fold: Fold | undefined, choice: boolean | undefined, gone: boolean): boolean {
  return choice !== false && !gone && fold !== 'always';
}
