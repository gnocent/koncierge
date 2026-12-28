// The accounts of a cluster: their zones, what each reads and writes, and the sentence of the tab. Pure; it places and names what the
// server judged. Rights that were not read are never « no right ».
import type { ReviewReason, RowKey, SCRAMUser, SecurityRights, SecurityUsers } from '../../../lib/api/security';

export type Zone = 'review' | 'weak' | 'unread' | 'fine';

/** `maybe_super`: no ACL, and the brokers do not say whether it is a super user. */
export type Tag = 'no_acl' | 'maybe_super' | 'super' | 'gone' | 'all';

export type Ends = { state: 'unread' | 'all' | 'none' } | { state: 'rows'; rows: RowKey[]; more: number };

export interface AccountCard {
  name: string;
  user: SCRAMUser;
  zone: Zone;
  tag?: Tag;
  /** The topic without existence that an ACL of the account names. */
  gone?: string;
  /** The least iterations of its mechanisms. */
  iterations: number;
  reads: Ends;
  writes: Ends;
}

/** How hard the secret is to guess: three steps, 4 096, 8 192, 16 384. */
export const steps = (iterations: number): number => [4096, 8192, 16384].filter((n) => iterations >= n).length;

function ends(u: SCRAMUser, rows: RowKey[] | undefined, more: number | undefined): Ends {
  if (u.super_user === true) return { state: 'all' };
  if (!u.review || !rows) return { state: 'unread' };
  if (u.review.some((r) => r.reason === 'all_rights')) return { state: 'all' };
  return rows.length ? { state: 'rows', rows, more: more ?? 0 } : { state: 'none' };
}

function tagOf(u: SCRAMUser): Tag | undefined {
  if (u.super_user === true) return 'super';
  const has = (reason: ReviewReason) => u.review?.some((r) => r.reason === reason);
  if (has('no_acl')) return u.super_user === undefined ? 'maybe_super' : 'no_acl';
  if (has('gone_topic')) return 'gone';
  return has('all_rights') ? 'all' : undefined;
}

/** All rights first, then none, then by name. */
export function accountCards(p: SecurityUsers): AccountCard[] {
  const cards = p.items.map((u): AccountCard => {
    const gone = u.review?.find((r) => r.reason === 'gone_topic')?.topic;
    return {
      name: u.name,
      user: u,
      zone: u.review?.length ? 'review' : u.weak?.length ? 'weak' : u.review ? 'fine' : 'unread',
      tag: tagOf(u),
      ...(gone !== undefined && { gone }),
      iterations: Math.min(...u.mechanisms.map((m) => m.iterations)),
      reads: ends(u, u.reads, u.reads_more),
      writes: ends(u, u.writes, u.writes_more),
    };
  });
  const rank = (c: AccountCard) => (c.user.review?.some((r) => r.reason === 'all_rights') ? 0 : c.user.review?.some((r) => r.reason === 'no_acl') ? 1 : 2);
  return cards.sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

export function accountZones(cards: AccountCard[]): { zone: Zone; accounts: AccountCard[] }[] {
  return (['review', 'weak', 'unread', 'fine'] as const).map((zone) => ({ zone, accounts: cards.filter((c) => c.zone === zone) })).filter((z) => z.accounts.length);
}

export type Level = 'ok' | 'warn' | 'bad' | 'mute';

export interface Verdict {
  level: Level;
  code: 'unread' | 'none' | 'everyone_all' | 'rights_unread' | 'review' | 'weak' | 'hidden' | 'calm';
  /** Absent for `review` when the list is cut short: the reasons do not add into accounts. */
  n?: number;
  why?: Record<ReviewReason, number>;
}

/** `rights` are those of the cluster without any filter; `mute`: the cluster does not answer. */
export function accountVerdict(p: SecurityUsers, rights: SecurityRights | undefined, mute = false): Verdict {
  const s = p.summary;
  if (mute || p.state !== 'ok' || !s) return { level: 'mute', code: 'unread' };
  if (s.accounts === 0) return { level: 'mute', code: 'none' };
  const star = rights?.rows?.find((r) => r.pattern === 'literal' && r.name === '*');
  if (star?.everyone?.read && star.everyone.write) return { level: 'bad', code: 'everyone_all' };
  if (p.acls?.state !== 'ok') return { level: 'mute', code: 'rights_unread' };
  const whole = p.items.length >= p.total;
  const count = (reason: ReviewReason) => (whole ? p.items.filter((u) => u.review?.some((r) => r.reason === reason)).length : (s.review?.[reason] ?? 0));
  const why = { no_acl: count('no_acl'), all_rights: count('all_rights'), gone_topic: count('gone_topic') };
  const n = whole ? p.items.filter((u) => u.review?.length).length : undefined;
  if (n || why.no_acl || why.all_rights || why.gone_topic) return { level: 'warn', code: 'review', ...(n !== undefined && { n }), why };
  if (s.weak) return { level: 'warn', code: 'weak', n: s.weak };
  if (rights?.state !== 'ok' || rights.all_topics !== true) return { level: 'mute', code: 'hidden' };
  return { level: 'ok', code: 'calm' };
}

export interface Figure {
  id: 'accounts' | 'weak' | 'sha256' | 'supers';
  /** Absent: not known. */
  n?: number;
  /** The accounts in SHA-512 only. */
  only512?: number;
}

export function accountFigures(p: SecurityUsers): Figure[] {
  const s = p.summary;
  if (!s) return [];
  return [{ id: 'accounts', n: s.accounts }, { id: 'weak', n: s.weak }, { id: 'sha256', n: s.sha256, only512: s.sha512_only }, { id: 'supers', n: s.supers }];
}

/** The account shown: the one asked for, else the first of what is to be looked at. */
export function chosenCard(cards: AccountCard[], name: string): AccountCard | undefined {
  return cards.find((c) => c.name === name) ?? accountZones(cards)[0]?.accounts[0];
}

/** What every account holds whatever its own ACLs: by an ACL of User:*, or where the brokers allow what no ACL names. */
export type Shared = 'none' | 'some' | 'unknown';

export function sharedRights(rights: SecurityRights | undefined): Shared {
  const s = rights?.state === 'ok' ? rights.summary : undefined;
  if (!s) return 'unknown';
  if (s.fallback === 'allow' || s.everyone.any > 0) return 'some';
  return s.fallback === 'deny' ? 'none' : 'unknown';
}

export type Advice = { code: 'narrow' | 'gone' | 'no_acl' | 'bare_shared' | 'bare_unknown'; name: string; topic?: string } | { code: 'weak'; n: number } | { code: 'everyone' | 'calm' | 'unknown' };

/** The one thing to do, the worst first; « nothing » only under a green sentence. */
export function accountAdvice(cards: AccountCard[], v: Verdict, shared: Shared): Advice {
  if (v.code === 'everyone_all') return { code: 'everyone' };
  const found = (reason: ReviewReason) => cards.find((c) => c.user.review?.some((r) => r.reason === reason));
  const wide = found('all_rights');
  if (wide) return { code: 'narrow', name: wide.name };
  const gone = found('gone_topic');
  if (gone) return { code: 'gone', name: gone.name, topic: gone.gone };
  const bare = cards.find((c) => c.tag === 'no_acl');
  if (bare) return { code: shared === 'none' ? 'no_acl' : shared === 'some' ? 'bare_shared' : 'bare_unknown', name: bare.name };
  const weak = cards.filter((c) => c.user.weak?.length).length;
  if (weak) return { code: 'weak', n: weak };
  return { code: v.code === 'calm' ? 'calm' : 'unknown' };
}

/** What `review=` of the address keeps. */
export const reviewed = (cards: AccountCard[], reason: string): AccountCard[] =>
  reason === '' ? cards : cards.filter((c) => (reason === 'weak' ? !!c.user.weak?.length : c.user.review?.some((r) => r.reason === reason)));
