// The address of the Clean-up screen, and the translation of the old ones. Pure: no DOM, no router, no clock.
import type { ACL } from '../../lib/api/security';

export const DELAYS = [7, 30, 90] as const;
export const DEFAULT_DELAY = 30;

export interface Address {
  idle: (typeof DELAYS)[number];
  view: 'draw' | 'time' | 'table';
  /** The object opened, as `objectKey` writes it. The ticked ones are never in the address: a link must not prepare a deletion. */
  lu?: string;
}

const FIELDS = ['resource_type', 'pattern', 'name', 'principal', 'host', 'operation', 'permission'] as const;

/** A whole ACL as one word: its place in a list changes at every reading, its seven fields do not. */
export const aclKey = (a: ACL): string => FIELDS.map((f) => encodeURIComponent(a[f])).join('|');

/** The key of an object, in the address and in the selection. */
export const objectKey = (o: { kind: 'topic' | 'group' | 'acl'; name: string; acl?: ACL }): string =>
  `${o.kind}:${o.kind === 'acl' && o.acl ? aclKey(o.acl) : o.name}`;

export function readAddress(q: URLSearchParams): Address {
  const idle = Number(q.get('idle'));
  const as = q.get('as');
  const lu = q.get('lu');
  return {
    idle: DELAYS.find((d) => d === idle) ?? DEFAULT_DELAY,
    view: as === 'time' ? 'time' : as === 'table' ? 'table' : 'draw',
    lu: lu && /^(topic|group|acl):./.test(lu) ? lu : undefined,
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const as = q.get('as');
  return as === 'timeline' || as === 'frieze' ? { as: 'time' } : null;
}
