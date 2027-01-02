// Who may do what on a consumer group, for the axis « Accès » of the Settings tab: the accounts that an ACL names, the ACLs of each, what each may
// do, then the super users and every other account. The server judged the rights, as the authorizer of Kafka would: nothing is judged here again.
// Pure: no Svelte, no DOM, no clock. No sentence is written here. Times are in ms.
import type { ACL, Effect, Right, SecurityAccess, SecurityState } from '../../../lib/api/security.ts';

export const OPERATIONS = ['Read', 'Describe', 'Delete'] as const;
export type Operation = (typeof OPERATIONS)[number];

export interface OpState {
  /** `implied`: allowed because of an ACL on another operation, `from`. */
  state: 'allow' | 'implied' | 'deny' | 'none';
  from?: string;
  /** The hosts an ACL names, for which the effect is another. */
  hosts: { host: string; effect: Effect }[];
}

export interface Line {
  acl: ACL;
  /** `group`: this consumer group only; `prefix`: what begins by `acl.name`; `all`: every consumer group. */
  scope: 'group' | 'prefix' | 'all';
  /** The host it is limited to; null for any. */
  host: string | null;
}

export interface Account {
  principal: string;
  /** `User:*`. */
  everyone: boolean;
  lines: Line[];
  ops: Record<Operation, OpState>;
}

export interface AccessFacts {
  /** Why the ACLs are not read; null when they are. `loading`: nothing came yet. */
  unread: { state: SecurityState | 'loading'; message?: string } | null;
  /** When the security was read. */
  at: number | null;
  accounts: Account[];
  /** More principals than those given. */
  truncated: boolean;
  /** `list` null: not readable. Null: the settings are not read. */
  /** `declared`: a person said them (by, when), the brokers do not; absent when the brokers do, or when nothing is declared. */
  supers: { list: string[] | null; declared?: { by: string; at: number } } | null;
  noAcl: boolean;
  /** What an account no ACL names may do; null when `User:*` has a line that says it. */
  others: 'allow' | 'deny' | 'unknown' | null;
  /** A person said what a resource without ACL is (by, when), the brokers do not: only when no ACL reaches the consumer group. */
  othersDeclared?: { by: string; at: number };
}

function scopeOf(acl: ACL): Line['scope'] {
  if (acl.name === '*' && acl.pattern === 'literal') return 'all';
  return acl.pattern === 'prefixed' ? 'prefix' : 'group';
}

function opOf(op: Operation, right: Right | undefined): OpState {
  const hosts = right?.hosts ?? [];
  if (!right || right.effect === 'none') return { state: 'none', hosts };
  if (right.effect === 'deny') return { state: 'deny', hosts };
  const allowing = right.acls.filter((a) => a.permission === 'allow');
  const from = allowing.some((a) => a.operation === op) ? undefined : allowing[0]?.operation;
  return from === undefined ? { state: 'allow', hosts } : { state: 'implied', from, hosts };
}

function accountOf(principal: string, rights: Right[]): Account {
  // An ACL of everyone also counts for the others: it is drawn on the line of `User:*` only.
  const own = new Map<string, ACL>();
  for (const a of rights.flatMap((r) => r.acls))
    if (a.principal === principal) own.set([a.pattern, a.name, a.host, a.operation, a.permission].join('|'), a);
  const lines = [...own.values()]
    .map((acl) => ({ acl, scope: scopeOf(acl), host: acl.host === '*' ? null : acl.host }))
    .sort((a, b) => Number(b.acl.permission === 'deny') - Number(a.acl.permission === 'deny'));
  const ops = Object.fromEntries(OPERATIONS.map((op) => [op, opOf(op, rights.find((r) => r.operation === op))])) as Record<Operation, OpState>;
  return { principal, everyone: principal === 'User:*', lines, ops };
}

export function access({ access: read, group }: { access: SecurityAccess | null; group: string }): AccessFacts {
  const settings = read?.settings;
  const supers = settings ? { list: settings.super_users_known ? (settings.super_users ?? []) : null, ...(settings.declared?.super_users ? { declared: { by: settings.declared.by, at: settings.declared.at } } : {}) } : null;
  // An answer for another consumer group, kept while the next one is read, is not this one.
  const resource = read?.resource?.name === group ? read.resource : undefined;
  if (!read || read.state !== 'ok' || !resource) {
    const unread = !read || read.state === 'ok' ? { state: 'loading' as const } : { state: read.state, ...(read.message ? { message: read.message } : {}) };
    return { unread, at: read?.at ?? null, accounts: [], truncated: false, supers, noAcl: false, others: null };
  }
  const accounts = resource.principals.map((p) => accountOf(p.principal, p.rights));
  const others = resource.no_acl ? (resource.fallback ?? 'unknown') : accounts.some((a) => a.everyone) ? null : read.truncated ? 'unknown' : 'deny';
  const othersDeclared = resource.no_acl && settings?.declared?.allow_everyone ? { othersDeclared: { by: settings.declared.by, at: settings.declared.at } } : {};
  return { unread: null, at: read.at, accounts, truncated: !!read.truncated, supers, noAcl: resource.no_acl, others, ...othersDeclared };
}
