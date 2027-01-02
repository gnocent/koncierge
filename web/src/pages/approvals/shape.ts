// What a request changes, drawn twice (today, and after), and what it waits for. Pure: the words are given, no Svelte, no DOM, no clock.
// A figure that the preview does not carry is not drawn: nothing is put at zero in its place.
import type { ActionPlan, ApprovalCheck, ApprovalDetail, ApprovalRequest, OffsetChange } from '../../lib/api/actions';
import { count, span } from '../../lib/groupSay.ts';
import type { Words } from '../topics/top.ts';

export type PieceKind = 'disk' | 'cut' | 'new' | 'none' | 'read' | 'late';
/** One state: `cells` share a bar by their weight, or are squares of one each with `grid`. */
export interface Side {
  cells: [PieceKind, number][];
  grid?: boolean;
  big: string;
  sub: string;
  bad?: boolean;
}
export interface Change {
  before: Side;
  after: Side;
  /** The consumer groups that are reached, when the preview names them. */
  readers: string[];
  /** In a few words, what it does. */
  say: string;
}

type Plan = Partial<Pick<ActionPlan, 'before' | 'after' | 'changes' | 'changes_total'>>;
type Obj = Record<string, unknown>;

/** Past this many, a square no longer stands for one partition. */
const SQUARES = 96;

const obj = (v: unknown): Obj => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Obj) : {});
const num = (v: unknown): number | undefined => (typeof v === 'number' ? v : undefined);
const squares = (kind: PieceKind, n: number): [PieceKind, number][] => Array.from({ length: Math.max(0, Math.min(n, SQUARES)) }, () => [kind, 1]);
const side = (big: string, sub = '', cells: [PieceKind, number][] = [], more: Partial<Side> = {}): Side => ({ big, sub, cells, ...more });

/** A setting in words: a retention in milliseconds is a duration, the rest stays as Kafka writes it. */
const setting = (key: string, v: unknown, words: Words): string => {
  if (v === null || v === undefined || v === '') return words.t('aps.shape.default');
  const ms = Number(v);
  return key.endsWith('.ms') && ms > 0 ? span(ms / 1000) : String(v);
};

/** The change that a preview describes; null when its kind has no drawing of its own, or when the preview says too little. */
export function fromPlan(kind: string, plan: Plan, words: Words, size: (bytes: number) => string): Change | null {
  const { t, tn } = words;
  const before = obj(plan.before);
  const after = obj(plan.after);
  const parts = (n: number) => tn('aps.shape.partitions', n, { n: count(n) });
  const messages = (n: number) => tn('aps.shape.messages', n, { n: count(n) });
  const join = (...s: (string | false)[]) => s.filter(Boolean).join(', ');

  if (kind === 'topic.delete') {
    const n = num(before.partitions);
    if (n === undefined) return null;
    const held = num(before.messages);
    const bytes = num(before.bytes);
    const volume = join(held !== undefined && messages(held), bytes !== undefined && size(bytes));
    return {
      before: side(parts(n), volume, squares('disk', n), { grid: true }),
      after: side(t('aps.shape.nothing'), t('aps.shape.nothing.sub'), squares('cut', n), { grid: true, bad: true }),
      readers: Array.isArray(before.readers) ? (before.readers as string[]) : [],
      say: join(parts(n), bytes !== undefined && size(bytes)),
    };
  }
  if (kind === 'topic.purge') {
    const held = num(after.messages);
    const removed = num(after.removed);
    if (held === undefined || removed === undefined) return null;
    const caught = Array.isArray(after.caught) ? (after.caught as { group: string }[]).map((c) => c.group) : [];
    return {
      before: side(messages(held), '', [['disk', 1]]),
      after: side(messages(held - removed), tn('aps.shape.erased', removed, { n: count(removed) }), held ? [['cut', removed], ['disk', held - removed]] : [], { bad: removed > 0 }),
      readers: caught,
      say: tn('aps.shape.erased', removed, { n: count(removed) }),
    };
  }
  if (kind === 'topic.config') {
    const moves = (Array.isArray(plan.before) ? plan.before : []) as { key: string; before: unknown; after?: unknown; becomes?: { value?: unknown } }[];
    if (!moves.length) return null;
    const [m] = moves;
    const next = m.after ?? m.becomes?.value;
    const more = moves.length > 1 ? tn('aps.shape.more', moves.length - 1, { n: count(moves.length - 1) }) : '';
    // Only a retention has two lengths that compare.
    const was = m.key === 'retention.ms' ? Number(m.before) : NaN;
    const is = m.key === 'retention.ms' ? Number(next) : NaN;
    const timed = was > 0 && is > 0;
    const lost = timed && is < was;
    return {
      before: side(setting(m.key, m.before, words), m.key, timed ? [['disk', was], ['none', Math.max(0, is - was)]] : []),
      after: side(setting(m.key, next, words), join(m.key, more), timed ? (lost ? [['cut', was - is], ['disk', is]] : [['disk', was], ['new', is - was]]) : [], { bad: lost }),
      readers: [],
      say: `${m.key} ${setting(m.key, m.before, words)} → ${setting(m.key, next, words)}`,
    };
  }
  if (kind === 'topic.partitions') {
    const was = num(before.partitions);
    const is = num(after.partitions);
    if (was === undefined || is === undefined) return null;
    return {
      before: side(parts(was), '', squares('disk', was), { grid: true }),
      after: side(parts(is), t('aps.shape.keys'), [...squares('disk', was), ...squares('new', Math.min(is, SQUARES) - Math.min(was, SQUARES))], { grid: true }),
      readers: [],
      say: tn('aps.shape.added', is - was, { n: count(is - was) }),
    };
  }
  if (kind === 'topic.create') {
    const n = num(after.partitions);
    if (n === undefined) return null;
    return { before: side(t('aps.shape.notopic'), '', [['none', 1]]), after: side(parts(n), '', squares('new', n), { grid: true }), readers: [], say: parts(n) };
  }
  if (kind.startsWith('offsets.')) {
    const rows = (plan.changes ?? []) as OffsetChange[];
    const total = Math.max(plan.changes_total ?? 0, rows.length);
    if (!total) return null;
    // Whether a partition reads again or skips is only known of the changes shown.
    const all = rows.length === total;
    const way = (r: OffsetChange): PieceKind => (r.new < 0 || (r.old >= 0 && r.new > r.old) ? 'cut' : r.old >= 0 && r.new === r.old ? 'read' : 'late');
    const sum = (k: PieceKind) => rows.filter((r) => way(r) === k && r.old >= 0 && r.new >= 0).reduce((a, r) => a + Math.abs(r.new - r.old), 0);
    const back = all ? sum('late') : 0;
    const skipped = all ? sum('cut') : 0;
    const said = join(back > 0 && tn('aps.shape.again', back, { n: count(back) }), skipped > 0 && tn('aps.shape.skipped', skipped, { n: count(skipped) }));
    return {
      before: side(t('aps.shape.position'), parts(total), squares('read', total), { grid: true }),
      after: side(said || t('aps.shape.moved'), parts(total), all ? rows.slice(0, SQUARES).map((r) => [way(r), 1]) : [], { grid: true, bad: skipped > 0 }),
      readers: [...new Set(rows.map((r) => r.group))],
      say: said || parts(total),
    };
  }
  if (kind === 'acl.create' || kind === 'acl.delete') {
    const list = (Array.isArray(after.bindings) ? after.bindings : []) as { principal?: string; name?: string }[];
    if (!list.length) return null;
    // A copy of the rights of an account: the other one holds some already, the bar fills up to all of them.
    const had = num(obj(after.copy).held);
    if (kind === 'acl.create' && had !== undefined) {
      const total = had + list.length;
      const acls = (n: number) => tn('aps.shape.acls', n, { n: count(n) });
      const to = accountOf(String(obj(after.copy).to ?? ''));
      return {
        before: side(acls(had), to, had ? [['read', had], ['none', list.length]] : [['none', 1]]),
        after: side(acls(total), to, [['read', total]]),
        readers: [],
        say: acls(list.length),
      };
    }
    const rights = tn('aps.shape.rights', list.length, { n: count(list.length) });
    const who = join(list[0].principal ?? '', list[0].name ?? '');
    const create = kind === 'acl.create';
    const without = side(t('aps.shape.norights'), who, [create ? ['none', 1] : ['cut', 1]], { bad: !create });
    const held = side(rights, who, [['read', 1]]);
    return { before: create ? without : held, after: create ? held : without, readers: [], say: rights };
  }
  if (kind === 'topic.replay') {
    const n = num(after.messages);
    if (n === undefined) return null;
    const to = String(after.target ?? '');
    return {
      before: side(messages(n), t('aps.shape.tocopy'), [['disk', 1]]),
      after: side(to, String(after.target_cluster ?? ''), [['new', 1]]),
      readers: [],
      say: messages(n),
    };
  }
  return null;
}

/** An account without its type: `User:sofia` is sofia. */
export const accountOf = (principal: string): string => principal.replace(/^User:/, '');

/** What a request acts on, as its title says it: the account a copy of rights goes to, else its target. */
export const targetOf = (r: Pick<ApprovalRequest, 'target' | 'summary'>): string => copyOf(r.summary)?.to ?? r.target;

/** The two ends of a copy of rights, when the facts of a request say it is one. */
export function copyOf(facts: ApprovalRequest['summary']): { from: string; to: string } | null {
  const f = facts?.find((x) => x.code === 'copy');
  return f ? { from: accountOf(String(f.before ?? '')), to: accountOf(String(f.after ?? '')) } : null;
}

/** The same drawing from the few facts that the list carries. */
export function fromSummary(kind: string, facts: ApprovalRequest['summary'], words: Words, size: (bytes: number) => string): Change | null {
  const { t, tn } = words;
  const of = (code: string) => facts?.find((f) => f.code === code);
  if (kind.startsWith('offsets.')) {
    const n = of('partitions')?.n;
    if (n === undefined) return null;
    const parts = tn('aps.shape.partitions', n, { n: count(n) });
    return { before: side(t('aps.shape.position'), parts, squares('read', n), { grid: true }), after: side(t('aps.shape.moved'), parts), readers: [], say: parts };
  }
  if (kind === 'acl.create' || kind === 'acl.delete') {
    const n = of('rights')?.n;
    const copy = of('copy');
    return n === undefined ? null : fromPlan(kind, { after: { bindings: Array.from({ length: n }, () => ({})), ...(copy ? { copy: { held: copy.n ?? 0, to: copy.after } } : {}) } }, words, size);
  }
  if (kind === 'topic.config') {
    const moves = (facts ?? []).filter((f) => f.code.startsWith('config:')).map((f) => ({ key: f.code.slice(7), before: f.before, after: f.after }));
    return fromPlan(kind, { before: moves }, words, size);
  }
  const messages = of('messages');
  if (kind === 'topic.purge') {
    const held = num(messages?.before);
    const left = num(messages?.after);
    return held === undefined || left === undefined ? null : fromPlan(kind, { after: { messages: held, removed: held - left } }, words, size);
  }
  const parts = of('partitions');
  const before = { partitions: num(parts?.before) ?? parts?.n, bytes: of('bytes')?.n, messages: messages?.n };
  const after = { partitions: num(parts?.after) ?? parts?.n, messages: messages?.n };
  // The list does not say where a replay writes.
  return kind === 'topic.replay' ? null : fromPlan(kind, { before, after }, words, size);
}

/** One line of what a waiting request meets: `unread` is what was not looked at again, never taken for sound. */
export interface Gate {
  state: 'allow' | 'deny' | 'unread';
  code: 'own' | 'notmine' | 'other' | 'unread' | 'moved' | 'maybe' | 'same' | 'blocked' | 'free' | 'unchecked';
}

/** A detail, and when the screen read it. */
export type ReadDetail = ApprovalDetail & { read_at?: number };

/** Without a second reading, how long the preview of a detail is trusted. */
const FRESH_MS = 60_000;

export function gates(r: ApprovalRequest, detail: ReadDetail | null, check: ApprovalCheck | undefined, at = 0): Gate[] {
  if (r.state !== 'pending') return [];
  const d = detail?.id === r.id ? detail : null;
  const who: Gate = r.can_decide ? { state: 'allow', code: 'other' } : { state: 'deny', code: r.cannot === 'own' ? 'own' : 'notmine' };
  const now = d?.preview_now;
  // What the second reading found against the request wins over a preview that may have been read before it.
  if (check === 'moved') return [who, { state: 'deny', code: 'moved' }, ...(now?.blockers?.length ? [{ state: 'deny', code: 'blocked' } as const] : [])];
  if (check === 'blocked' && !now?.blockers?.length) return [who, { state: 'deny', code: 'blocked' }];
  if (now?.fingerprint || now?.blockers?.length) {
    const asked = d?.preview?.fingerprint;
    // Without the comparison of the server, only a fingerprint that moved is certain.
    const moved = d?.plan_moved ?? (asked && asked !== now.fingerprint ? true : undefined);
    const diff: Gate = moved ? { state: 'deny', code: 'moved' } : !asked ? { state: 'unread', code: 'maybe' } : moved === false ? { state: 'allow', code: 'same' } : { state: 'unread', code: 'maybe' };
    const block: Gate = now.blockers?.length ? { state: 'deny', code: 'blocked' } : { state: 'allow', code: 'free' };
    // Nothing read it again since: only what stops the request still holds.
    if (!check && d?.read_at !== undefined && at - d.read_at > FRESH_MS)
      return [who, diff.state === 'deny' ? diff : { state: 'unread', code: 'unread' }, block.state === 'deny' ? block : { state: 'unread', code: 'unchecked' }];
    return [who, diff, block];
  }
  if (check === 'ok') return [who, { state: 'allow', code: 'same' }, { state: 'allow', code: 'free' }];
  return [who, { state: 'unread', code: 'unread' }, { state: 'unread', code: 'unchecked' }];
}

/** The round mark of each state of a line. */
export const MARK = { allow: 'ok', deny: 'bad', unread: 'unknown' } as const;

/** The line that a short row shows: what stops first, else what was not read, else the last. */
export const worst = (list: Gate[]): Gate | undefined => list.find((g) => g.state === 'deny') ?? list.find((g) => g.state === 'unread') ?? list.at(-1);
