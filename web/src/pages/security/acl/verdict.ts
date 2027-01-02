// What the ACLs of a cluster come to: one sentence, its figures and what to do. Pure, from the rights read without any filter. It never
// reassures on what is not read, and a refusal or a right of everyone is not left unsaid.
import type { Account, HostScope, RowKey, SecurityRights } from '../../../lib/api/security';
import type { Side } from './model';

export type Level = 'ok' | 'warn' | 'bad' | 'mute';

export type VerdictCode =
  | 'no_authorizer'
  | 'unread'
  | 'empty_allow'
  | 'empty_deny'
  | 'empty_unknown'
  | 'writes_all'
  | 'writes_except'
  | 'writes_star'
  | 'uncovered_open'
  | 'everyone_writes'
  | 'reads_all'
  | 'everyone_reads'
  | 'uncovered_unsaid'
  | 'open_default'
  | 'grants'
  | 'topics_unread'
  | 'hidden_topics'
  | 'calm';

export interface Verdict {
  level: Level;
  code: VerdictCode;
  /** The account of the sentence, `User:*` for every account. */
  principal?: string;
  n?: number;
  /** The topics a refusal takes from it. */
  except?: number;
  /** The machines the right holds from; absent when from every one. */
  from?: HostScope;
  /** When the default that the sentence rests on was declared (ms), the brokers not saying it. */
  declared?: number;
  /** What was declared is the super users alone: the default was read. */
  onlySupers?: boolean;
}

const scope = (s: HostScope | undefined): HostScope | undefined => {
  if (!s || !(s.only_from?.length || s.except_from?.length || s.by_host)) return undefined;
  return { ...(s.only_from?.length && { only_from: s.only_from }), ...(s.except_from?.length && { except_from: s.except_from }), ...(s.by_host && { by_host: true }) };
};

/** The operations of everyone that make its other rights more than a word. */
const DANGEROUS = ['Create', 'Delete', 'Alter', 'AlterConfigs', 'ClusterAction', 'All'];

/** The first account that a topic `*` gives that side to, everyone before the others; super users are not bound by ACLs. */
function everywhere(r: SecurityRights, side: Side): { principal: string; topics?: number; except?: number; from?: HostScope } | undefined {
  const star = r.rows?.find((x) => x.pattern === 'literal' && x.name === '*');
  const all = star?.everyone?.[side];
  if (all) return { principal: 'User:*', topics: all.topics, except: star.topics !== undefined && all.topics !== undefined ? star.topics - all.topics : 0, from: scope(all) };
  const a = r.accounts?.find((x: Account) => x.super_user !== true && x.everywhere?.[side]);
  const reach = a?.everywhere?.[side];
  return a && reach ? { principal: a.principal, topics: reach.topics, except: reach.except?.count, from: scope(reach) } : undefined;
}

const BY_DEFAULT: VerdictCode[] = ['empty_allow', 'empty_deny', 'uncovered_open', 'open_default'];

/** `mute`: the cluster does not answer, what was read before is not to reassure. */
export function aclVerdict(r: SecurityRights, mute = false): Verdict {
  const v = judge(r, mute);
  // The green rests on the default, and on the super users that it leaves out, as much as what a sentence by default does: a declaration of either is said.
  if (r.declared?.allow_everyone && BY_DEFAULT.includes(v.code)) return { ...v, declared: r.declared.at };
  return r.declared && v.code === 'calm' ? { ...v, declared: r.declared.at, ...(!r.declared.allow_everyone && { onlySupers: true }) } : v;
}

function judge(r: SecurityRights, mute: boolean): Verdict {
  if (r.state === 'no_authorizer') return { level: 'bad', code: 'no_authorizer' };
  const s = r.summary;
  if (mute || r.state !== 'ok' || !s) return { level: 'mute', code: 'unread' };
  const fallback = s.fallback;
  if (s.acls === 0) return { level: 'warn', code: fallback === 'allow' ? 'empty_allow' : fallback === 'deny' ? 'empty_deny' : 'empty_unknown' };
  const writes = everywhere(r, 'write');
  if (writes) {
    const code = writes.topics === undefined ? 'writes_star' : writes.except ? 'writes_except' : 'writes_all';
    return { level: 'bad', code, principal: writes.principal, n: writes.topics, except: writes.except || undefined, ...(writes.from && { from: writes.from }) };
  }
  const uncovered = r.beyond?.uncovered?.count ?? 0;
  if (uncovered > 0 && fallback === 'allow') return { level: 'warn', code: 'uncovered_open', n: uncovered };
  if (s.everyone.written) return { level: 'warn', code: 'everyone_writes', n: s.everyone.written, ...(s.everyone.written_from && { from: scope(s.everyone.written_from) }) };
  const reads = everywhere(r, 'read');
  if (reads) return { level: 'warn', code: 'reads_all', principal: reads.principal, ...(reads.from && { from: reads.from }) };
  if (s.everyone.read) return { level: 'warn', code: 'everyone_reads', n: s.everyone.read, ...(s.everyone.read_from && { from: scope(s.everyone.read_from) }) };
  if (uncovered > 0 && fallback === 'unknown') return { level: 'warn', code: 'uncovered_unsaid', n: uncovered };
  if (fallback === 'allow') return { level: 'warn', code: 'open_default' };
  if (s.everyone.grants > 0) return { level: s.everyone.operations.some((o) => DANGEROUS.includes(o)) ? 'warn' : 'mute', code: 'grants', n: s.everyone.grants };
  if (!r.topology) return { level: 'mute', code: 'topics_unread' };
  if (fallback === 'unknown' && r.all_topics !== true) return { level: 'mute', code: 'hidden_topics' };
  return { level: 'ok', code: 'calm' };
}

export interface Figure {
  id: 'accounts' | 'uncovered' | 'supers' | 'denies' | 'fallback';
  /** Absent: not known. */
  n?: number;
  acls?: number;
  names?: string[];
  fallback?: 'allow' | 'deny' | 'unknown';
  level?: 'warn';
  /** Supers and fallback: when it was declared (ms), the brokers not saying it. */
  declared?: number;
}

/** The figures of the first line; nothing when the ACLs are not read. `crowd`: the topics without ACL are counted there too. */
export function aclFigures(r: SecurityRights, crowd = false): Figure[] {
  const s = r.summary;
  const b = r.beyond;
  if (!s || !b) return [];
  const out: Figure[] = [{ id: 'accounts', n: s.accounts, acls: s.acls }];
  if (crowd && b.uncovered?.count) out.push({ id: 'uncovered', n: b.uncovered.count, names: b.uncovered.sample, level: 'warn' });
  out.push({ id: 'supers', n: b.supers?.count, names: b.supers?.sample, ...(r.declared?.super_users ? { declared: r.declared.at } : {}) });
  out.push({ id: 'denies', n: s.denies, names: s.denied.sample });
  out.push({ id: 'fallback', fallback: s.fallback, level: s.fallback === 'allow' ? 'warn' : undefined, ...(r.declared?.allow_everyone ? { declared: r.declared.at } : {}) });
  return out;
}

export type Advice =
  | { code: 'authorizer' | 'create' | 'cover' | 'grants' | 'nothing' }
  /** Take from the account its rights on `*`. */
  | { code: 'narrow'; principal: string }
  /** Give the topics of the row to their accounts only. */
  | { code: 'close'; row: RowKey; side: Side };

/** What to do about the sentence; nothing is proposed, not even « nothing », when it is not known. */
export function aclAdvice(r: SecurityRights, v: Verdict): Advice | undefined {
  switch (v.code) {
    case 'no_authorizer':
      return { code: 'authorizer' };
    case 'empty_allow':
    case 'empty_deny':
    case 'empty_unknown':
      return { code: 'create' };
    case 'writes_all':
    case 'writes_except':
    case 'writes_star':
    case 'reads_all':
      return { code: 'narrow', principal: v.principal! };
    case 'everyone_writes':
    case 'everyone_reads': {
      const side: Side = v.code === 'everyone_writes' ? 'write' : 'read';
      const row = r.rows?.find((x) => x.everyone?.[side]);
      return row && { code: 'close', row: { pattern: row.pattern, name: row.name }, side };
    }
    case 'uncovered_open':
    case 'uncovered_unsaid':
    case 'open_default':
      return { code: 'cover' };
    case 'grants':
      return v.level === 'warn' ? { code: 'grants' } : undefined;
    case 'calm':
      return { code: 'nothing' };
    default:
      return undefined;
  }
}
