// What a line, a row and the detail say of the instances of an application. Pure.
import type { StreamItem } from '../../lib/api/ecosystem';

export interface Instances {
  /** Those of the last pass; null where they were not read. */
  here: number | null;
  /** Those of before a drop, or before the last one stopped; null where none left. */
  before: number | null;
  machines: number;
  /** The drop is over 7 days old: said in grey, it asks for nothing. */
  old: boolean;
}

export function instancesOf(a: StreamItem): Instances {
  const i = a.instances;
  const items = i?.known ? i.items : null;
  if (!i || !items) return { here: null, before: null, machines: 0, old: false };
  const before = (i.before.state === 'dropped' || i.before.state === 'absent') && i.before.count > items.length ? i.before.count : null;
  return {
    here: items.length,
    before,
    old: before !== null && !i.before.red,
    machines: new Set(items.map((x) => x.host).filter(Boolean)).size,
  };
}
