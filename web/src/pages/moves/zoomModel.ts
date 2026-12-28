// One receiving broker of a crowd, opened: the machines that give it something, and what the search of the drawing finds. Pure.
import type { Lu } from './address';
import { SQUARE_STATES, type Model, type Part } from './model.ts';

export interface Source { host: string; rack: string; partitions: number; total: number; /** null: a copy under way is not read. */ left: number | null; /** The list is cut: `partitions` and `total` are floors. */ atLeast: boolean }

const partsOf = (model: Model, broker: number): Part[] => {
  const r = model.receivers.find((b) => b.broker === broker);
  return r ? SQUARE_STATES.flatMap((s) => r.queue[s]) : [];
};

export function sourcesInto(model: Model, broker: number): Source[] {
  const giver = new Map(model.givers.map((g) => [g.broker, g]));
  const by = new Map<string, Source>();
  const cut = model.drawn < model.partitions;
  for (const p of partsOf(model, broker)) {
    if (p.state === 'failed') continue;
    const g = giver.get(p.from);
    const host = g?.host ?? '';
    const s = by.get(host) ?? { host, rack: g?.rack ?? '', partitions: 0, total: 0, left: cut ? null : 0, atLeast: cut };
    s.partitions++;
    s.total += p.bytes;
    s.left = s.left === null || p.copied === null ? null : s.left + p.bytes - p.copied;
    by.set(host, s);
  }
  return [...by.values()].sort((a, b) => a.rack.localeCompare(b.rack) || a.host.localeCompare(b.host));
}

/** A broker (« broker 95 » or « 95 »), a machine, or a topic: the broker that still has a partition of it to get, else the first that got one. */
export function find(model: Model, text: string): Lu | null {
  const q = text.trim();
  const id = /^(?:broker\s+)?(\d+)$/i.exec(q);
  const all = [...model.receivers, ...model.givers];
  if (id) return all.some((b) => b.broker === Number(id[1])) ? { kind: 'broker', id: Number(id[1]) } : null;
  if (all.some((b) => b.host === q)) return { kind: 'machine', host: q };
  const has = (states: readonly (typeof SQUARE_STATES)[number][]) => model.receivers.find((r) => states.some((s) => r.queue[s].some((p) => p.topic === q)));
  const r = has(['moving', 'pending', 'failed']) ?? has(['done']);
  return r ? { kind: 'broker', id: r.broker } : null;
}
