// From the whole of a large consumer group to a part of it: the filter that keeps an object alone, and what waits the most in it.
// Pure: no Svelte, no DOM. No sentence is written here.
import type { Chosen } from './groupChoice.ts';
import { common } from './groupCrowd.ts';
import { memberName } from './groupFilter.ts';
import type { GroupModel, Row } from './groupModel.ts';

/**
 * The value of `q=` that keeps the object chosen alone, by the exact names that `matching` knows. `model`: what is drawn. Null for a
 * partition, for an object without a name or without a partition, and for one that is alone already.
 */
export function zoomOf(c: Chosen, model: GroupModel): string | null {
  switch (c.kind) {
    case 'host':
      // A machine or a member without a partition would leave nothing in view.
      return c.key && model.machines.length > 1 && model.machines.find((x) => x.host === c.key)?.rows?.length !== 0 ? c.key : null;
    case 'member': {
      const m = model.members.find((x) => x.id === c.key);
      return m && model.members.length > 1 && m.rows?.length !== 0 ? memberName(m.client, m.id) : null;
    }
    case 'topic':
      return model.topics.length > 1 ? c.key : null;
    case 'family':
      return model.topics.some((t) => t.family !== c.key) ? c.key : null;
    case 'partition':
      return null;
  }
}

export interface Worst {
  /** They are partitions of one topic; else the worst partition of each topic. */
  one: boolean;
  /** The beginning that the names of all these topics share is left out of `name`. */
  items: { key: string; name: string; behind: number; open: boolean }[];
}

/** What waits the most among these partitions, the oldest first; empty when none is late, and at a past date, where they say no age. */
export function worstOf(rows: Row[], most = 3): Worst {
  const topics = [...new Set(rows.map((r) => r.topic))];
  const one = topics.length === 1;
  const stem = common(topics).length;
  const seen = new Set<string>();
  const items: Worst['items'] = [];
  for (const r of rows.filter((x) => x.late && x.behind !== null).sort((a, b) => b.behind! - a.behind! || (b.lag ?? 0) - (a.lag ?? 0))) {
    const key = one ? r.key : r.topic;
    if (seen.has(key)) continue;
    seen.add(key);
    items.push({ key, name: one ? `p${r.partition}` : r.topic.slice(stem), behind: r.behind!, open: r.open });
    if (items.length === most) break;
  }
  return { one, items };
}
