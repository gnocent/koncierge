// The values a form changes against the saved version. An element of a list is followed by its identity (`id`, `name`), not by its place:
// removing a cluster shifts the next ones. Pure.
export interface ValueChange {
  /** The element of a list it stands in (a cluster, a team, a rule). */
  item?: string;
  /** The keys from there, dotted; empty when the element itself is added or removed. */
  key: string;
  /** Absent: added. */
  was?: string;
  /** Absent: removed. */
  now?: string;
}

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => typeof v === 'object' && v !== null && !Array.isArray(v);
const identity = (v: unknown) => (isObj(v) ? String(v.id ?? v.name ?? '') : '');
const named = (v: unknown) => Array.isArray(v) && v.every((x) => identity(x) !== '');
const said = (v: unknown): string => (v === undefined || v === null ? '' : Array.isArray(v) ? v.map(said).join(', ') : isObj(v) ? Object.entries(v).map(([k, x]) => `${k}: ${said(x)}`).join(', ') : String(v));

export function changedValues(before: unknown, after: unknown, item?: string, key = ''): ValueChange[] {
  if (JSON.stringify(before) === JSON.stringify(after)) return [];
  if (named(before) && named(after)) {
    const old = new Map((before as unknown[]).map((x) => [identity(x), x]));
    const kept = new Set((after as unknown[]).map(identity));
    // An element keeps the name of the one it stands in; added or removed as a whole, it has no key.
    const at = (x: unknown) => [item, identity(x)].filter(Boolean).join(' · ');
    return [
      ...(after as unknown[]).flatMap((x) => (old.has(identity(x)) ? changedValues(old.get(identity(x)), x, at(x), '') : [{ item: at(x), key: '', now: '' }])),
      ...(before as unknown[]).filter((x) => !kept.has(identity(x))).map((x) => ({ item: at(x), key: '', was: '' })),
    ];
  }
  if (isObj(before) || isObj(after)) {
    const a = isObj(before) ? before : {};
    const b = isObj(after) ? after : {};
    return [...new Set([...Object.keys(a), ...Object.keys(b)])].flatMap((k) => changedValues(a[k], b[k], item, key ? `${key}.${k}` : k));
  }
  return [{ item, key, was: before === undefined ? undefined : said(before), now: after === undefined ? undefined : said(after) }];
}

/** The saved value of the field at `path` of the draft, when it differs; nothing for an element that is new. */
export function savedAt(before: unknown, after: unknown, path: string): { was: string } | null {
  let a = before;
  let b = after;
  for (const step of path.match(/[^.[\]]+/g) ?? []) {
    if (Array.isArray(b)) {
      const element: unknown = b[Number(step)];
      const id = identity(element);
      a = Array.isArray(a) ? (id ? a.find((x) => identity(x) === id) : a[Number(step)]) : undefined;
      b = element;
      if (a === undefined) return null;
    } else {
      a = isObj(a) ? a[step] : undefined;
      b = isObj(b) ? b[step] : undefined;
    }
  }
  return JSON.stringify(a) === JSON.stringify(b) ? null : { was: said(a) };
}
