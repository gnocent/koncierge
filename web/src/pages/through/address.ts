// What the address of an Activity tab says (broker, machine, rack): what is chosen, the family opened, the search. Pure: no DOM, no
// router, no clock.
import type { Scope, Through } from '../../lib/api/through.ts';

export type Lu = { kind: 'topic' | 'family' | 'group' | 'machine'; name: string } | { kind: 'broker'; id: number } | { kind: 'share' | 'disk' };

export interface Address {
  /** null: what the answer makes the choice. */
  lu: Lu | null;
  family: string | null;
  q: string;
}

export function parseLu(v: string | null): Lu | null {
  if (v === 'share' || v === 'disk') return { kind: v };
  const i = v?.indexOf(':') ?? -1;
  if (!v || i < 0) return null;
  const kind = v.slice(0, i), name = v.slice(i + 1);
  if (!name) return null;
  if (kind === 'broker') return /^\d+$/.test(name) ? { kind, id: Number(name) } : null;
  return kind === 'topic' || kind === 'family' || kind === 'group' || kind === 'machine' ? { kind, name } : null;
}

export function luParam(lu: Lu | null): string | null {
  if (!lu) return null;
  if ('id' in lu) return `broker:${lu.id}`;
  return 'name' in lu ? `${lu.kind}:${lu.name}` : lu.kind;
}

export const readAddress = (q: URLSearchParams): Address => ({ lu: parseLu(q.get('lu')), family: q.get('family') || null, q: q.get('q') ?? '' });

/** What of the address is asked of the server: another family or search reads again. */
export const asked = (a: Address) => JSON.stringify([a.family, a.q]);

function exists(lu: Lu, a: Through): boolean {
  if (lu.kind === 'topic' || lu.kind === 'family') return !!a.topics?.rows.some((r) => r.kind === lu.kind && r.key === lu.name);
  if (lu.kind === 'group') return !!a.groups?.rows?.some((r) => r.name === lu.name);
  if (lu.kind === 'broker') return !!a.brokers?.some((b) => b.id === lu.id);
  if (lu.kind === 'machine') return !!a.brokers?.some((b) => b.machine === lu.name);
  return lu.kind === 'disk' || a.racks?.state === 'ok';
}

const latest = (l: (number | null)[]) => [...l].reverse().find((v) => v !== null) ?? 0;

/** What is chosen when the address names nothing the answer holds. Broker: the stopped group, else the topic out of its usual, else the
 *  first one. Machine: the silent broker, else the first. Rack: its share, or its busiest broker when it has none. */
export function settle(scope: Scope, lu: Lu | null, a: Through): Lu | null {
  if (lu && exists(lu, a)) return lu;
  if (scope === 'broker') {
    const group = a.groups?.rows?.find((g) => g.stopped_at !== undefined);
    if (group) return { kind: 'group', name: group.name };
    const rows = a.topics?.rows ?? [];
    const topic = rows.find((r) => r.odd_since !== undefined || r.odd) ?? rows[0];
    return topic ? { kind: topic.kind, name: topic.key } : null;
  }
  if (scope === 'rack' && a.racks?.state === 'ok') return { kind: 'share' };
  const brokers = [...(a.brokers ?? [])].sort((p, q) => latest(q.written) - latest(p.written));
  const one = (scope === 'machine' ? brokers.find((b) => b.mute_since !== undefined) : undefined) ?? brokers[0];
  return one ? { kind: 'broker', id: one.id } : null;
}
