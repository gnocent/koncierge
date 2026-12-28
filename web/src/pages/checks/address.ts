// The address of the screen: `control` is the row chosen, `lu` the element read on the right. Anything else is ignored.
import type { CheckId } from '../../lib/api/checks.ts';
import { CHECK_IDS } from '../../lib/checks.ts';

export type Lu = { kind: 'broker' | 'topic' | 'family'; name: string };

export function readAddress(q: URLSearchParams): { control: CheckId | null; lu: Lu | null } {
  const control = q.get('control') as CheckId | null;
  const m = /^(broker|topic|family):(.+)$/.exec(q.get('lu') ?? '');
  return { control: control && CHECK_IDS.includes(control) ? control : null, lu: m ? { kind: m[1] as Lu['kind'], name: m[2] } : null };
}

export const luParam = (lu: Lu | null): string | null => (lu ? `${lu.kind}:${lu.name}` : null);
