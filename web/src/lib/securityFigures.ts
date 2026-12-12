// The band of Security (v34, O1.18): the figures of what the cluster says of its security, nothing read here (no clock, no language, no
// request). A figure that cannot be told (a part not read, a count not asked) is null, never a zero in its place.
import type { Quota, SecurityOverview } from './api';

/** How the screen stands: the first that applies, the worst first (a silent source, no authorizer, ACLs that cannot be read). */
export type SecurityStatus = 'mute' | 'no_authorizer' | 'unreadable' | 'ok';

export interface SecurityFigures {
  status: SecurityStatus;
  /** The authorizer, by its class name without the package; null when the cluster tells none. */
  authorizer: string | null;
  /** `super.users`: known or not (real brokers hide it from the Admin API), and the principals in it. */
  supers: { known: boolean; list: string[] };
  /** `allow.everyone.if.no.acl.found`; undefined when the brokers do not tell. */
  allowEveryone: boolean | undefined;
  /** The ACLs when they were read; the share of the denials, 0 to 100. */
  acls: { readable: boolean; count: number; denies: number; denyShare: number | null };
  /** The SCRAM accounts; those that no ACL names, and the share that one names (0 to 100), when the ACLs were read. */
  accounts: { count: number; withoutAcl: number | null; namedShare: number | null };
  /** The quotas; those that are the default of a type of entity, when the quotas were read. */
  quotas: { count: number; defaults: number | null };
}

/** The quotas that are the default of an entity type (a part of their entity has no name). */
export const quotaDefaults = (items: Quota[]): number => items.filter((q) => q.entity.some((e) => e.name === '')).length;

const share = (part: number, whole: number): number | null => (whole > 0 ? Math.round((100 * part) / whole) : null);

/**
 * `withoutAcl` is the total of the accounts read with `no_acl`, `defaults` the number of default quotas of the quotas read: each null
 * when it was not read. `mute`: the source stopped answering, what is shown is its last reading.
 */
export function securityFigures(o: SecurityOverview, reads: { withoutAcl?: number | null; defaults?: number | null } = {}, mute = false): SecurityFigures {
  const aclsOk = o.acls.state === 'ok';
  const withoutAcl = aclsOk && o.users.state === 'ok' ? (reads.withoutAcl ?? null) : null;
  return {
    status: mute ? 'mute' : o.acls.state === 'no_authorizer' ? 'no_authorizer' : aclsOk ? 'ok' : 'unreadable',
    authorizer: o.authorizer ? (o.authorizer.split('.').pop() ?? o.authorizer) : null,
    supers: { known: o.settings.super_users_known, list: o.settings.super_users ?? [] },
    allowEveryone: o.settings.allow_everyone_if_no_acl,
    acls: { readable: aclsOk, count: aclsOk ? o.acls.count : 0, denies: aclsOk ? o.acls.denies : 0, denyShare: aclsOk ? share(o.acls.denies, o.acls.count) : null },
    accounts: { count: o.users.state === 'ok' ? o.users.count : 0, withoutAcl, namedShare: withoutAcl === null ? null : share(o.users.count - withoutAcl, o.users.count) },
    quotas: { count: o.quotas.state === 'ok' ? o.quotas.count : 0, defaults: o.quotas.state === 'ok' ? (reads.defaults ?? null) : null },
  };
}
