// The address of the tab Description of a broker: what is chosen in the drawing, `lu=<kind>:<name>`. Pure: no DOM, no router, no clock.

const KINDS = ['topic', 'family', 'group', 'disk'] as const;
export type Lu = { kind: (typeof KINDS)[number]; name: string };

/** A name may hold « : »: only the first one separates. */
export function readAddress(q: URLSearchParams): { lu: Lu | null } {
  const v = q.get('lu') ?? '';
  const i = v.indexOf(':');
  const kind = KINDS.find((k) => k === v.slice(0, i));
  const name = v.slice(i + 1);
  return { lu: kind && name ? { kind, name } : null };
}

export const luParam = (lu: Lu | null): string | null => (lu ? `${lu.kind}:${lu.name}` : null);

/** What an old address changes to, to be set once when the tab opens: the folded flow is now the screen itself. */
export const translate = (q: URLSearchParams): Record<string, null> | null => (q.has('flow') ? { flow: null } : null);
