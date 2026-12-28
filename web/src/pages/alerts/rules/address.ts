// The address of the rules of a cluster: what is chosen on the right (`lu`) and the filter of a crowd (`q`). Pure: no DOM, no router.
import type { ShippedFamily } from '../../../lib/api/alerts.ts';

export type Chosen = { kind: 'rule' | 'shipped'; name: string } | { kind: 'family'; name: ShippedFamily };

export interface Address {
  lu: Chosen | null;
  q: string;
}

const FAMILIES: Record<ShippedFamily, true> = { brokers: true, replication: true, disk: true, consumers: true, topics: true, operations: true, ecosystem: true, koncierge: true };

/** An unknown `lu` chooses nothing; the address is left as it is. */
export function readAddress(q: URLSearchParams): Address {
  const lu = q.get('lu') ?? '';
  const cut = lu.indexOf(':');
  const [kind, name] = [lu.slice(0, cut), lu.slice(cut + 1)];
  let chosen: Chosen | null = null;
  if (cut > 0 && name) {
    if (kind === 'rule' || kind === 'shipped') chosen = { kind, name };
    else if (kind === 'family' && Object.hasOwn(FAMILIES, name)) chosen = { kind, name: name as ShippedFamily };
  }
  return { lu: chosen, q: q.get('q') ?? '' };
}

/** What `router.set` takes for a change of the address: only the keys that are given move. */
export function addressParams(change: Partial<Address>): Record<string, string | null> {
  const out: Record<string, string | null> = {};
  if (change.lu !== undefined) out.lu = change.lu && `${change.lu.kind}:${change.lu.name}`;
  if (change.q !== undefined) out.q = change.q || null;
  return out;
}
