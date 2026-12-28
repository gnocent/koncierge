// The columns of a table that a person shows or removes, kept in this browser under the key of the table. Only what was chosen is
// kept: a column without a choice (one that a later version adds) is shown, and folds by the width of the screen. Nothing is sent to
// the server.
const PREFIX = 'koncierge.table.';

function load(table: string): Record<string, boolean> {
  try {
    const kept = JSON.parse(localStorage.getItem(PREFIX + table) ?? '{}');
    return Object.fromEntries(Object.entries<unknown>(kept ?? {}).filter((e): e is [string, boolean] => typeof e[1] === 'boolean'));
  } catch {
    return {};
  }
}

const chosen = $state<Record<string, Record<string, boolean>>>({});

/** What was chosen, by column: true shows it at any width, false removes it, absent leaves it to the width. */
export function columnChoice(table: string): Record<string, boolean> {
  return chosen[table] ?? load(table);
}

export function chooseColumn(table: string, column: string, shown: boolean) {
  const next = { ...columnChoice(table), [column]: shown };
  chosen[table] = next;
  try {
    localStorage.setItem(PREFIX + table, JSON.stringify(next));
  } catch {
    /* the browser keeps nothing: the choice lasts until the page is closed */
  }
}

export function resetColumns(table: string) {
  chosen[table] = {};
  try {
    localStorage.removeItem(PREFIX + table);
  } catch {
    /* nothing was kept */
  }
}
