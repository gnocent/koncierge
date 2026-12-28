// How a subject of the registry is named and ordered on the screen. Pure: no clock, no fetch.

/** Up to the first dot, else up to the last dash, else the whole name. */
export function familyOf(subject: string): string {
  const dot = subject.indexOf('.');
  if (dot > 0) return subject.slice(0, dot);
  const dash = subject.lastIndexOf('-');
  if (dash > 0) return subject.slice(0, dash);
  return subject;
}

/** What the family leaves of the subject (`orders-value` in `orders`: `value`); the whole name when nothing is left. */
export function shortOf(subject: string, family: string): string {
  const rest = subject.startsWith(family) ? subject.slice(family.length).replace(/^[.-]+/, '') : subject;
  return rest || subject;
}

/** The sort the server knows (`sort` of the address). */
export type SchemaSort = 'name' | 'versions' | 'changed';
