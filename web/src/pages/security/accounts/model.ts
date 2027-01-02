// The accounts of a cluster: their zones, what each reads and writes, and the sentence of the tab. Pure; it places and names what the
// server judged. Rights that were not read are never « no right ».
import type { AccountOrigin, ListenerGives, NeverWhy, ReviewReason, RowKey, SCRAMUser, SecurityListener, SecurityRights, SecurityUsers } from '../../../lib/api/security';

export type Zone = 'review' | 'weak' | 'unknown' | 'unread' | 'fine';

const ORIGINS: AccountOrigin[] = ['password', 'certificate', 'unknown'];

/** The blocks that hold accounts, in the order of the switch. */
export const originBlocks = (origins: Record<AccountOrigin, number> | undefined): AccountOrigin[] => ORIGINS.filter((o) => (origins?.[o] ?? 0) > 0);

/** The switch of blocks: only when two of them are not empty. */
export const originAxes = (origins: Record<AccountOrigin, number> | undefined): AccountOrigin[] => (originBlocks(origins).length > 1 ? originBlocks(origins) : []);

/** The block shown: the one asked for by the address when it holds accounts, else the first that does. Without the counts, the one asked for. */
export function chosenOrigin(origins: Record<AccountOrigin, number> | undefined, asked: string): AccountOrigin {
  const blocks = originBlocks(origins);
  const wanted = ORIGINS.find((o) => o === asked);
  if (!origins) return wanted ?? 'password';
  return wanted && blocks.includes(wanted) ? wanted : (blocks[0] ?? 'password');
}

/** `maybe_super`: no ACL, and the brokers do not say whether it is a super user. */
export type Tag = 'never' | 'no_acl' | 'maybe_super' | 'super' | 'gone' | 'all';

export type Ends = { state: 'unread' | 'all' | 'none' } | { state: 'rows'; rows: RowKey[]; more: number };

export interface AccountCard {
  name: string;
  user: SCRAMUser;
  zone: Zone;
  tag?: Tag;
  /** The topic without existence that an ACL of the account names. */
  gone?: string;
  /** The least iterations of its mechanisms; 0 for an account that has none (a certificate). */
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
  if (u.never) return 'never';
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
      zone: u.never || u.review?.length ? 'review' : u.weak?.length ? 'weak' : u.why ? 'unknown' : u.review ? 'fine' : 'unread',
      tag: tagOf(u),
      ...(gone !== undefined && { gone }),
      iterations: u.mechanisms.length ? Math.min(...u.mechanisms.map((m) => m.iterations)) : 0,
      reads: ends(u, u.reads, u.reads_more),
      writes: ends(u, u.writes, u.writes_more),
    };
  });
  const rank = (c: AccountCard) => (c.user.never ? -1 : c.user.review?.some((r) => r.reason === 'all_rights') ? 0 : c.user.review?.some((r) => r.reason === 'no_acl') ? 1 : 2);
  return cards.sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

/** The ACLs are not read, even late: the names that no password makes come from the quotas alone. */
export const fromQuotas = (p: SecurityUsers): boolean => !!p.acls && p.acls.state !== 'ok' && p.acls.state !== 'no_authorizer' && p.items.length > 0 && p.items.every((u) => !u.review);

export function accountZones(cards: AccountCard[]): { zone: Zone; accounts: AccountCard[] }[] {
  return (['review', 'weak', 'unknown', 'unread', 'fine'] as const).map((zone) => ({ zone, accounts: cards.filter((c) => c.zone === zone) })).filter((z) => z.accounts.length);
}

export type Level = 'ok' | 'warn' | 'bad' | 'mute';

export interface Verdict {
  level: Level;
  code: 'unread' | 'none' | 'none_certificate' | 'none_unknown' | 'everyone_all' | 'never' | 'unknown_origin' | 'rights_unread' | 'review' | 'weak' | 'unjudged' | 'hidden' | 'calm';
  /** Absent for `review` when the list is cut short: the reasons do not add into accounts. */
  n?: number;
  /** `never`: the ACLs of those names, which serve nothing. */
  acls?: number;
  why?: Record<ReviewReason, number>;
}

/** `rights` are those of the cluster without any filter; `mute`: the cluster does not answer; `origin`: the block shown. */
export function accountVerdict(p: SecurityUsers, rights: SecurityRights | undefined, mute = false, origin: AccountOrigin = 'password'): Verdict {
  const s = p.summary;
  if (mute || p.state !== 'ok' || !s) return { level: 'mute', code: 'unread' };
  if (s.accounts === 0) return { level: 'mute', code: origin === 'certificate' ? 'none_certificate' : origin === 'unknown' ? 'none_unknown' : 'none' };
  const star = rights?.rows?.find((r) => r.pattern === 'literal' && r.name === '*');
  if (star?.everyone?.read && star.everyone.write) return { level: 'bad', code: 'everyone_all' };
  if ((s.never ?? 0) > 0) return { level: 'warn', code: 'never', n: s.never, acls: s.never_acls };
  if (p.acls?.state !== 'ok') return { level: 'mute', code: 'rights_unread' };
  const whole = p.items.length >= p.total;
  const count = (reason: ReviewReason) => (whole ? p.items.filter((u) => u.review?.some((r) => r.reason === reason)).length : (s.review?.[reason] ?? 0));
  const why = { no_acl: count('no_acl'), all_rights: count('all_rights'), gone_topic: count('gone_topic') };
  const n = whole ? p.items.filter((u) => u.review?.length).length : undefined;
  if (n || why.no_acl || why.all_rights || why.gone_topic) return { level: 'warn', code: 'review', ...(n !== undefined && { n }), why };
  if (s.weak) return { level: 'warn', code: 'weak', n: s.weak };
  if (origin === 'unknown') return { level: 'mute', code: 'unknown_origin', n: p.total };
  // A listener that may give any name, or that is not read: no name counted as never given says nothing.
  if (origin === 'certificate' && s.never_known === false) return { level: 'mute', code: 'unjudged' };
  if (rights?.state !== 'ok' || rights.all_topics !== true) return { level: 'mute', code: 'hidden' };
  return { level: 'ok', code: 'calm' };
}

export interface Figure {
  id: 'accounts' | 'weak' | 'sha256' | 'supers' | 'never' | 'certs' | 'unknown' | 'listeners' | 'passwords';
  /** Absent: not known. */
  n?: number;
  /** The accounts in SHA-512 only. */
  only512?: number;
  /** `never` only: the ACLs of the names that no listener gives. */
  acls?: number;
  /** Supers only: when they were declared (ms), the brokers not saying them. */
  declared?: number;
}

/** `scramRead`: the accounts with a password are read; when they are not, their count is not « none ». */
export function accountFigures(p: SecurityUsers, origin: AccountOrigin = 'password', scramRead = true): Figure[] {
  const s = p.summary;
  if (!s) return [];
  const supers: Figure = { id: 'supers', n: s.supers, ...(p.declared?.super_users ? { declared: p.declared.at } : {}) };
  if (origin === 'password') return [{ id: 'accounts', n: s.accounts }, { id: 'weak', n: s.weak }, { id: 'sha256', n: s.sha256, only512: s.sha512_only }, supers];
  const never: Figure = { id: 'never', n: s.never || (s.never_known === false ? undefined : 0), acls: s.never_acls ?? 0 };
  const passwords: Figure = { id: 'passwords', n: scramRead ? p.origins?.password : undefined };
  if (origin === 'unknown') return [never, { id: 'unknown', n: p.origins?.unknown ?? s.accounts }, passwords, supers];
  // A broker has a listener at least: none told means that they are not read.
  const asking = p.listeners?.length ? p.listeners.filter((l) => l.auth === 'certificate').length : undefined;
  return [never, { id: 'certs', n: p.origins?.certificate ?? s.accounts }, { id: 'listeners', n: asking }, passwords, supers];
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

export type Advice = { code: 'never'; name: string; why: NeverWhy; acls?: number } | { code: 'never_elsewhere'; n: number } | { code: 'narrow' | 'gone' | 'no_acl' | 'bare_shared' | 'bare_unknown'; name: string; topic?: string } | { code: 'weak'; n: number } | { code: 'everyone' | 'calm' | 'unknown' | 'unknown_origin' };

/** The one thing to do, the worst first; « nothing » only under a green sentence. `elsewhere`: the names that no listener gives, in the blocks not shown. */
export function accountAdvice(cards: AccountCard[], v: Verdict, shared: Shared, elsewhere = 0): Advice {
  if (v.code === 'everyone_all') return { code: 'everyone' };
  const never = cards.find((c) => c.user.never);
  if (never) return { code: 'never', name: never.name, why: never.user.never_why ?? 'rule', ...(never.user.acl_count !== undefined && { acls: never.user.acl_count }) };
  const found = (reason: ReviewReason) => cards.find((c) => c.user.review?.some((r) => r.reason === reason));
  const wide = found('all_rights');
  if (wide) return { code: 'narrow', name: wide.name };
  const gone = found('gone_topic');
  if (gone) return { code: 'gone', name: gone.name, topic: gone.gone };
  const bare = cards.find((c) => c.tag === 'no_acl');
  if (bare) return { code: shared === 'none' ? 'no_acl' : shared === 'some' ? 'bare_shared' : 'bare_unknown', name: bare.name };
  const weak = cards.filter((c) => c.user.weak?.length).length;
  if (weak) return { code: 'weak', n: weak };
  if (elsewhere) return { code: 'never_elsewhere', n: elsewhere };
  return { code: v.code === 'calm' || v.code === 'unknown_origin' ? v.code : 'unknown' };
}

/** What `review=` of the address keeps. */
export const reviewed = (cards: AccountCard[], reason: string): AccountCard[] =>
  reason === '' ? cards : cards.filter((c) => (reason === 'never' ? !!c.user.never : reason === 'weak' ? !!c.user.weak?.length : c.user.review?.some((r) => r.reason === reason)));

/** The name of a certificate account by its CN, and its OU beside; the whole name when two accounts would read alike. */
export interface CertLabel {
  main: string;
  ou?: string;
}

export function certLabels(cards: AccountCard[]): (c: AccountCard) => CertLabel {
  const by = new Map<string, number>();
  const cns = new Map<string, number>();
  for (const c of cards) {
    const { cn, ou } = c.user;
    // A short name reads as it is written: a CN of the same words is not to be written as it is.
    if (!cn) {
      cns.set(c.name, (cns.get(c.name) ?? 0) + 1);
      continue;
    }
    by.set(`${cn}\0${ou ?? ''}`, (by.get(`${cn}\0${ou ?? ''}`) ?? 0) + 1);
    cns.set(cn, (cns.get(cn) ?? 0) + 1);
  }
  return (c) => {
    const { cn, ou } = c.user;
    if (!cn) return { main: c.name };
    if ((cns.get(cn) ?? 0) > 1 && (!ou || by.get(`${cn}\0${ou}`) !== 1)) return { main: c.name };
    return { main: cn, ...(ou && { ou }) };
  };
}

/** What each listener of certificates makes of the name of an account: the boxes of its sheet, in the order of the listeners. */
export function listenerNames(u: SCRAMUser, listeners: SecurityListener[]): { listener: string; inter: boolean; gives: ListenerGives; rule: number; name?: string }[] {
  const by = new Map((u.names ?? []).map((n) => [n.listener, n]));
  return listeners.flatMap((l) => {
    const n = by.get(l.name);
    return n ? [{ listener: l.name, inter: l.inter, gives: n.gives, rule: n.rule, ...(n.name !== undefined && { name: n.name }) }] : [];
  });
}

/**
 * The name to copy the rights of a name never given to, as the advice says: the whole one where a listener gives it whole, since the ACLs were
 * written with a whole name; else the one that every listener that names this certificate gives. None when they give several: it is for the
 * person to say which.
 */
export function givenInstead(u: SCRAMUser): string | undefined {
  const given = u.never ? (u.names ?? []).filter((n) => n.name !== undefined && n.name !== u.name) : [];
  const whole = given.find((n) => n.rule === 0);
  return whole?.name ?? (new Set(given.map((n) => n.name)).size === 1 ? given[0].name : undefined);
}

/** The first attribute of a name written as a certificate's (`O` of `O=Example,CN=x`); empty for a short name. */
export const firstAttribute = (name: string): string => /^([A-Za-z][A-Za-z0-9.]*)=/.exec(name)?.[1] ?? '';
