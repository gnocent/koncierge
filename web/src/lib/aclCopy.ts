// What the drawing of a copy of rights reads, with no word of the interface: the counts of a copy, the list that a click changes,
// what does not travel with the ACLs, and the curves. Plain functions, so that the unit tests read them.
import type { ACL, ACLCopyEntry, ACLCopyView, Account, Quota, RightsRow } from './api';

/** Past this many ACLs the ribbons give way to a band of colour by line, in a list that scrolls. */
export const COMPACT_AFTER = 14;
export const isCompact = (n: number) => n > COMPACT_AFTER;

const same = (a: ACL, b: ACL) =>
  a.resource_type === b.resource_type && a.pattern === b.pattern && a.name === b.name && a.principal === b.principal && a.host === b.host && a.operation === b.operation && a.permission === b.permission;

/** The ACLs left out of a copy after a click on one: a click takes it out, a second one puts it back. */
export const toggleWithout = (without: ACL[], acl: ACL): ACL[] => (without.some((w) => same(w, acl)) ? without.filter((w) => !same(w, acl)) : [...without, acl]);

/** What the other account has already cannot be taken out. */
export const pickable = (e: ACLCopyEntry) => e.state !== 'held';

/** The ACLs of each end: the source as it is, the other account before and after (« 1 ACL, puis 4 »). */
export function ends({ counts, held }: Pick<ACLCopyView, 'counts' | 'held'>): { source: number; before: number; after: number } {
  return { source: counts.create + counts.held + counts.removed, before: held, after: held + counts.create };
}

/** A name cut in its middle when it is longer than `max` characters; the whole of it goes in a bubble. */
export function midCut(name: string, max: number): string {
  const chars = [...name];
  if (chars.length <= max) return name;
  const head = Math.ceil((max - 1) / 2);
  const tail = max - 1 - head;
  return `${chars.slice(0, head).join('')}…${chars.slice(chars.length - tail).join('')}`;
}

/** The resource of an ACL as the drawing writes it: a topic by its name, any other type after its name in words, a prefix with its star. */
export const resourceOf = (a: Pick<ACL, 'resource_type' | 'pattern' | 'name'>, type: (code: string) => string): string => {
  const name = a.resource_type === 'cluster' ? 'cluster' : a.pattern === 'prefixed' ? `${a.name}*` : a.name;
  return a.resource_type === 'topic' || a.resource_type === 'cluster' ? name : `${type(a.resource_type)} ${name}`;
};

/** The colour of a line: what is there already, a denial, a reading, a writing, or any other right. */
export type LineKind = 'held' | 'deny' | 'read' | 'write' | 'other';
export const lineKind = (e: ACLCopyEntry): LineKind =>
  e.state === 'held' ? 'held' : e.acl.permission === 'deny' ? 'deny' : e.acl.operation === 'Read' ? 'read' : e.acl.operation === 'Write' || e.acl.operation === 'IdempotentWrite' ? 'write' : 'other';

/** The heights of the drawing, in pixels: a box and the space under it, and where the ribbons of an account are stacked. */
export const BOX = 34;
const ROW = BOX + 8;
const STACK = 14;
const CARD = 92;

export interface CopyRibbon {
  entry: ACLCopyEntry;
  i: number;
  /** Its middle at the account and at the box. */
  account: number;
  box: number;
}

/** Where the ribbons go: one from the source to each of its ACLs, and one to the other account from each ACL that the copy writes. */
export function layoutCopy(entries: ACLCopyEntry[]) {
  const list = Math.max(0, entries.length * ROW - (ROW - BOX));
  const card = Math.max(CARD, entries.length * STACK + 8);
  const height = Math.max(list, card);
  const ribbons = (kept: ACLCopyEntry[]): CopyRibbon[] =>
    kept.map((entry, k) => {
      const i = entries.indexOf(entry);
      return { entry, i, account: height / 2 + (k - (kept.length - 1) / 2) * STACK, box: (height - list) / 2 + i * ROW + BOX / 2 };
    });
  return { height, card, from: ribbons(entries), to: ribbons(entries.filter((e) => e.state === 'create')) };
}

/** What an account gains on some resources, each way of gaining it once: an operation, from everywhere or from one machine. */
export interface MoreRight {
  principal: string;
  operation: string;
  host: string;
  resources: { name: string; count: number }[];
}

/** The rights that the denials left out give back, for the sentence under the drawing: the rows that gain the same right are one. */
export function moreRights(rows: RightsRow[] | undefined, type: (code: string) => string): MoreRight[] {
  const out = new Map<string, MoreRight>();
  for (const r of rows ?? [])
    for (const g of r.gains) {
      const key = JSON.stringify([r.principal, g.operation, g.host ?? '']);
      const right = out.get(key) ?? { principal: r.principal, operation: g.operation, host: g.host ?? '', resources: [] };
      right.resources.push({ name: resourceOf(r, type), count: r.count });
      out.set(key, right);
    }
  return [...out.values()];
}

/** What the sentence under the drawing tells of the rights that the denials left out give back. */
export interface MoreSaid {
  /** The account told in full: the one that receives the copy when it gains something, `User:*` for every account. */
  principal: string;
  /** Its rights, the first `max` in words and the others by their operation (none is silent: one of them may delete). */
  said: MoreRight[];
  others: { operation: string; host: string }[];
  /** The resources where it gains a right, and that no right in words names. */
  resources: number;
  /** The other accounts that gain too. */
  accounts: number;
  /** The server counted more than it sent, and nothing says whose the rest is: a copy to every account concerns several. */
  cut: boolean;
}

export function moreSaid(copy: Pick<ACLCopyView, 'to' | 'more' | 'more_total'>, type: (code: string) => string, max = 3): MoreSaid | null {
  const rows = copy.more ?? [];
  if (!rows.length) return null;
  const principal = rows.some((r) => r.principal === copy.to) ? copy.to : rows[0].principal;
  const own = rows.filter((r) => r.principal === principal);
  const rights = moreRights(own, type);
  const said = rights.slice(0, max);
  const named = new Set(said.flatMap((r) => r.resources.slice(0, max).map((x) => x.name)));
  const unsent = Math.max(0, (copy.more_total ?? 0) - rows.length);
  const everyone = copy.to === 'User:*';
  return {
    principal,
    said,
    others: rights.slice(max).map(({ operation, host }) => ({ operation, host })),
    resources: new Set(own.map((r) => resourceOf(r, type))).size - named.size + (everyone ? 0 : unsent),
    accounts: new Set(rows.map((r) => r.principal)).size - 1,
    cut: everyone && unsent > 0,
  };
}

/** `clients` counts the quotas that limit the source for one client-id only. */
export type NotCopied = { read: false } | { read: true; quotas: { key: string; value: number }[]; clients: number; password: boolean };

/**
 * What does not travel with the ACLs: the quotas of the source and its password. `read: false` when either is not known (the
 * quotas or the accounts not read, a source past the accounts the page holds): the screen says so, never a silence that would read as
 * « it has none ». A quota counts when its entity names the source as a user; a default entry is the quota of no one in particular, and
 * a quota of the source for one client-id is not its quota: it is only counted.
 */
export function notCopied(from: string, quotas: Quota[] | null, accounts: Account[] | null | undefined, accountsMore = 0): NotCopied {
  if (!quotas || !accounts) return { read: false };
  const account = accounts.find((a) => a.principal === from);
  if (!account && accountsMore > 0) return { read: false };
  if (account && account.scram === null) return { read: false };
  const name = from.replace(/^User:/, '');
  const named = quotas.filter((q) => q.entity.some((e) => e.type === 'user' && e.name === name));
  const own = Object.entries(named.find((q) => q.entity.length === 1)?.values ?? {});
  return {
    read: true,
    quotas: own.map(([key, value]) => ({ key, value })).sort((a, b) => a.key.localeCompare(b.key)),
    clients: named.filter((q) => q.entity.length > 1).length,
    password: !!account?.scram?.length,
  };
}

/** What a form of copy hands down to the drawing of its preview: a click on an ACL, and the line on what does not travel. A drawing without it (an approval, the journal) is only read. */
export const COPY_CONTEXT = Symbol('aclCopy');
export interface CopyContext {
  pick: (acl: ACL) => void;
  said: () => string;
}
