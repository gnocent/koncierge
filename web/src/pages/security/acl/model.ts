// Where the ACLs by resource are drawn: the accounts that may write, the topics, the accounts that may read, and the ribbon of each right.
// Pure: it places and names what the server says, it judges nothing.
import type { ACL, ACLQuery, Account, HostScope, Party, PatternAccess, ResourceType, Right, RowRight, SecurityRights, TopicRightsRow } from '../../../lib/api/security';

export type Side = 'write' | 'read';

export type PillNote = { kind: 'denied' | 'partial' | 'partial_denied' | 'by_host' } | { kind: 'from' | 'except'; hosts: string[] };

export interface AclPill {
  key: string;
  side: Side;
  /** `User:*` for what every account is given. */
  principal: string;
  everyone: boolean;
  state: 'allow' | 'partial' | 'deny';
  note?: PillNote;
  /** The machines of a right on a part: the note tells the part. */
  also?: PillNote;
  party?: Party;
  /** Not an account: how many are not drawn. */
  more?: number;
}

/** The name of a principal: a certificate goes by its CN. */
export const accountName = (principal: string): string => {
  const name = principal.replace(/^User:/, '');
  return /^CN=([^,]+)/.exec(name)?.[1] ?? name;
};

/** A row as it is written: a prefix, and a name that stands for several topics, end with `*`. */
export const rowName = (r: Pick<TopicRightsRow, 'pattern' | 'name'>): string => (r.pattern === 'prefixed' ? `${r.name}*` : r.name);

function hostNote(r: HostScope): PillNote | undefined {
  if (r.by_host) return { kind: 'by_host' };
  if (r.only_from?.length) return { kind: 'from', hosts: r.only_from };
  if (r.except_from?.length) return { kind: 'except', hosts: r.except_from };
  return undefined;
}

/** A part is told as a refusal only when an ACL denies: a narrower pattern refuses nothing. */
function notesOf(state: AclPill['state'], r: RowRight & { acls?: ACL[] }): Pick<AclPill, 'note' | 'also'> {
  if (state === 'deny') return { note: { kind: 'denied' } };
  if (state !== 'partial') return { note: hostNote(r) };
  const also = hostNote(r);
  return { note: { kind: r.acls?.some((a) => a.permission === 'deny') ? 'partial_denied' : 'partial' }, ...(also && { also }) };
}

const partOf = (topics: number | undefined, all: number | undefined) => topics !== undefined && all !== undefined && topics < all;

/** The pills of one side of a row: everyone first, then the accounts in the order served (denied, on a part, the others). */
export function pillsOf(row: TopicRightsRow, side: Side): AclPill[] {
  const out: AclPill[] = [];
  const given = row.everyone?.[side];
  if (given) {
    const state = partOf(given.topics, row.topics) ? 'partial' : 'allow';
    out.push({ key: `${side}:User:*`, side, principal: 'User:*', everyone: true, state, ...notesOf(state, given) });
  }
  for (const p of side === 'write' ? row.writers : row.readers) {
    const state = p.effect !== 'allow' ? 'deny' : partOf(p.topics, row.topics) ? 'partial' : 'allow';
    out.push({ key: `${side}:${p.principal}`, side, principal: p.principal, everyone: false, state, ...notesOf(state, p), party: p });
  }
  const more = side === 'write' ? row.writers_more : row.readers_more;
  if (more) out.push(others(side, more));
  return out;
}

const others = (side: Side, more: number): AclPill => ({ key: `${side}:more`, side, principal: '', everyone: false, state: 'allow', more });

/** At most `cap` pills, the last one saying how many are left out; the served order keeps the refusals first. */
function capped(list: AclPill[], cap: number): AclPill[] {
  if (list.length <= cap) return list;
  const kept = list.slice(0, cap - 1);
  const left = list.slice(cap - 1).reduce((n, p) => n + (p.more ?? 1), 0);
  return [...kept, others(list[0].side, left)];
}

/** The row whose detail shows while nothing is chosen: the first that every account is given, else the first served. */
export const defaultRow = (rows: TopicRightsRow[] | undefined): TopicRightsRow | undefined => rows?.find((r) => r.everyone) ?? rows?.[0];

/** What to ask the server for a row that the whole of the rights does not serve: its detail has no line of its own to read. */
export const unservedKey = (row: TopicRightsRow | undefined, served: TopicRightsRow[] | undefined): string =>
  row && !served?.some((r) => r.pattern === row.pattern && r.name === row.name) ? `topic:${row.name}` : '';

/** What the accounts counted together do everywhere: the same for all of them, else one or the other. */
export function reachOf(accounts: { everywhere?: { read?: object; write?: object } }[]): 'writeRead' | 'write' | 'read' | 'mixed' {
  const all = accounts.map(({ everywhere: e }) => (e?.read && e.write ? 'writeRead' : e?.write ? 'write' : 'read'));
  return all.every((x) => x === all[0]) ? (all[0] ?? 'mixed') : 'mixed';
}

/** An ACL as it is named beside the right it decides. Operations keep Kafka's names. */
export function aclName(a: ACL, words: { deny: string; everyone: string; from: (host: string) => string }): string {
  return `${a.permission === 'deny' ? `${words.deny} ` : ''}${a.operation}${a.principal === 'User:*' ? ` ${words.everyone}` : ''}${a.host === '*' ? '' : `, ${words.from(a.host)}`}`;
}

/** A line of the detail of a row: everyone first, then the refusals, then the others, writers before readers. */
export interface RowLine {
  key: string;
  side: Side;
  principal: string;
  state: AclPill['state'];
  note?: PillNote;
  also?: PillNote;
  party?: Party;
}

export function rowLines(row: TopicRightsRow, max = 4): { lines: RowLine[]; more: number } {
  const all = [...pillsOf(row, 'write'), ...pillsOf(row, 'read')];
  const rank = (p: AclPill) => (p.everyone ? 0 : p.state === 'deny' ? 1 : 2);
  const named = all.filter((p) => !p.more).sort((a, b) => rank(a) - rank(b));
  return { lines: named.slice(0, max), more: named.slice(max).length + (row.writers_more ?? 0) + (row.readers_more ?? 0) };
}

/** Above that many rows, a square an account. */
export const CROWD_ROWS = 14;

/** The edges of the columns: writers (l), topics (m), readers (r), what goes round the ACLs (z). */
export function columns(width: number) {
  const narrow = width < 1051;
  const side = width > 1300 ? 290 : narrow ? 190 : 252;
  const middle = narrow ? 196 : width > 1300 ? 300 : 232;
  const far = Math.min(330, (narrow ? 200 : 214) * Math.max(1, width / 1131));
  const gap = (width - 28 - 2 * side - middle - far - 22) / 2;
  const m0 = 14 + side + gap;
  return { l0: 14, l1: 14 + side, m0, m1: m0 + middle, r0: m0 + middle + gap, r1: m0 + middle + gap + side, z0: width - 14 - far, z1: width - 14 };
}
export type Columns = ReturnType<typeof columns>;

export interface PlacedPill extends AclPill {
  /** The middle of the pill, and where its ribbon reaches the topics. */
  y: number;
  ry: number;
  ribbon: { from: [number, number]; to: [number, number] };
}

export interface PlacedRow {
  row: TopicRightsRow;
  key: string;
  y: number;
  h: number;
  writers: PlacedPill[];
  readers: PlacedPill[];
  /** The first operation refused besides reading and writing. */
  refused?: string;
}

/** The height under which a row by resource is no longer read: the card scrolls instead. Two lines of text a row, the longest sides folded to two pills. */
export function resourcesMinHeight(rows: TopicRightsRow[]): number {
  const units = rows.reduce((s, row) => s + Math.max(Math.min(2, Math.max(pillsOf(row, 'write').length, pillsOf(row, 'read').length)), 1.62), 0);
  return Math.max(420, Math.ceil(units * 19) + 6 * Math.max(0, rows.length - 1) + 60);
}

/** The rows by resource in a drawing of `width` by `height`. In a crowd nothing is placed: it is drawn in squares. */
export function layoutResources(rows: TopicRightsRow[], width: number, height: number) {
  const cols = columns(width);
  const top = 38;
  const bottom = height - 38;
  const tall = height / 568;
  if (rows.length > CROWD_ROWS) return { crowd: true, cols, pillHeight: 0, rows: [] as PlacedRow[] };
  const sides = rows.map((row) => ({ row, writers: pillsOf(row, 'write'), readers: pillsOf(row, 'read') }));
  const gap = 6;
  const room = bottom - top - 12 - gap * (rows.length - 1);
  const heights = () => sides.map((s) => Math.max(s.writers.length, s.readers.length, 1.62));
  // A pill stays legible: where the pills would be under 18 high, the longest sides are folded.
  let cap = Math.max(...sides.map((s) => Math.max(s.writers.length, s.readers.length)), 2);
  while (cap > 2 && heights().reduce((a, b) => a + b, 0) * 18 > room) {
    cap--;
    for (const s of sides) {
      s.writers = capped(s.writers, cap);
      s.readers = capped(s.readers, cap);
    }
  }
  const units = heights();
  const sum = units.reduce((a, b) => a + b, 0);
  const unit = Math.min(38 * tall, room / sum);
  let y = top + 6 + Math.max(0, (room - unit * sum) / 2);
  const placed = sides.map((s, i): PlacedRow => {
    const h = units[i] * unit;
    const c = y + h / 2;
    const place = (list: AclPill[]) =>
      list.map((p, j): PlacedPill => {
        const off = j - (list.length - 1) / 2;
        const py = c + off * unit;
        const ry = c + off * Math.min(9, unit);
        const ribbon = p.side === 'write' ? { from: [cols.l1, py] as [number, number], to: [cols.m0 + 6, ry] as [number, number] } : { from: [cols.m1 - 6, ry] as [number, number], to: [cols.r0, py] as [number, number] };
        return { ...p, y: py, ry, ribbon };
      });
    const out = { row: s.row, key: `${s.row.pattern}:${s.row.name}`, y, h, writers: place(s.writers), readers: place(s.readers), refused: s.row.refused?.[0]?.operation };
    y += h + gap;
    return out;
  });
  return { crowd: false, cols, pillHeight: Math.min(24, unit - 3), rows: placed };
}

export interface CrowdSquare {
  pill: AclPill;
  x: number;
  /** Its middle. */
  y: number;
}

export interface CrowdSide {
  side: Side;
  /** What every account is given, told by name. */
  everyone?: AclPill;
  squares: CrowdSquare[];
  /** How many accounts have no square. */
  left: number;
  thick: number;
}

export interface CrowdRow {
  row: TopicRightsRow;
  key: string;
  y: number;
  h: number;
  sides: CrowdSide[];
}

/** The room of the name of everyone, before the squares. */
export const EVERYONE_ROOM = 94;

/** A square an account, in the row of the resource it reaches: one or two lines of them, the ones refused or on a part first. The ribbon of a side is as thick as its accounts are many. */
export function layoutCrowd(rows: TopicRightsRow[], cols: Columns, height: number): { size: number; rows: CrowdRow[] } {
  const top = 43;
  const sorted = [...rows].sort((a, b) => (b.topics ?? 0) - (a.topics ?? 0));
  const pitch = (height - 38 - 5 - top) / Math.max(1, sorted.length);
  const size = Math.max(3, Math.min(9, pitch / 2 - 1.5));
  const step = size + 2.5;
  const of = (r: TopicRightsRow, side: Side) => pillsOf(r, side).filter((p) => !p.everyone && !p.more);
  const total = (r: TopicRightsRow, side: Side) => of(r, side).length + ((side === 'write' ? r.writers_more : r.readers_more) ?? 0);
  const most = Math.max(1, ...sorted.flatMap((r) => [total(r, 'write'), total(r, 'read')]));
  const rank = (p: AclPill) => (p.state === 'deny' ? 0 : p.state === 'partial' ? 1 : 2);
  const placed = sorted.map((row, i): CrowdRow => {
    const y = top + i * pitch;
    const c = y + pitch / 2;
    const sides = (['write', 'read'] as Side[]).flatMap((side): CrowdSide[] => {
      const everyone = pillsOf(row, side).find((p) => p.everyone);
      const list = of(row, side).sort((a, b) => rank(a) - rank(b));
      const count = total(row, side);
      if (!everyone && !count) return [];
      const offset = everyone ? EVERYONE_ROOM : 0;
      const room = cols.l1 - cols.l0 - offset;
      const lines = pitch >= 2 * step ? 2 : 1;
      let per = Math.max(0, Math.floor(room / step));
      // Where some are left out, the room of their number is taken from the squares.
      if (count > per * lines) per = Math.max(0, Math.floor((room - 34) / step));
      const two = lines === 2 && list.length > per;
      const edge = side === 'write' ? cols.l1 : cols.r0;
      const dir = side === 'write' ? -1 : 1;
      const squares = list.slice(0, per * lines).map((pill, j): CrowdSquare => {
        const k = two ? Math.floor(j / 2) : j;
        const x = edge + dir * (offset + size / 2 + k * step);
        return { pill, x, y: two ? c + (j % 2 ? step / 2 : -step / 2) : c };
      });
      return [{ side, everyone, squares, left: count - squares.length, thick: Math.max(2, Math.min(pitch - 3, 2 + (count / most) * (pitch - 7))) }];
    });
    return { row, key: `${row.pattern}:${row.name}`, y, h: pitch, sides };
  });
  return { size, rows: placed };
}

export type ZoneId = 'admin' | 'write' | 'read' | 'group' | 'other' | 'none';
const ZONES: Record<ZoneId, Account['kind'][]> = { admin: ['admin', 'everywhere'], write: ['write'], read: ['read'], group: ['group'], other: ['other', 'denied'], none: ['none'] };

/** The accounts kind by kind, the served order kept in each; everyone is not an account. */
export function accountZones(accounts: Account[]): { id: ZoneId; accounts: Account[] }[] {
  return (Object.keys(ZONES) as ZoneId[])
    .map((id) => ({ id, accounts: accounts.filter((a) => a.principal !== 'User:*' && ZONES[id].includes(a.kind)) }))
    .filter((z) => z.accounts.length);
}

/** The accounts of a reading that the screen lists: under filters, those with an ACL that passes. */
export const listedAccounts = (r: Pick<SecurityRights, 'accounts'>, filtered: boolean): Account[] => (r.accounts ?? []).filter((a) => a.principal !== 'User:*' && (!filtered || a.acls_kept > 0));

/** The filters of an export, as the list of ACLs is read with them: what is exported is what is seen. */
export function aclRead(f: Record<string, unknown>): Omit<ACLQuery, 'limit' | 'offset'> {
  const str = (k: string) => (f[k] === undefined || f[k] === '' ? undefined : String(f[k]));
  return { principal: str('principal'), type: str('type'), name: str('name'), account: str('account'), exact: str('exact'), match: f.match === 'resource' ? 'resource' : undefined, operation: str('operation'), permission: str('permission'), host: str('host'), host_text: str('host_text'), team: str('team'), q: str('q'), everyone: f.everyone ? 1 : undefined };
}

/**
 * The box of an account, `kept` of whose ACLs pass the filters. `passing` holds those read that do, null without a filter;
 * `cut`: the list is read in part, so a ticked ACL outside `passing` is not known to be outside the filters.
 */
export function tickState(ticked: string[], passing: ReadonlySet<string> | null, kept: number, cut: boolean): { n: number; checked: boolean; indeterminate: boolean } {
  const n = passing ? ticked.filter((k) => passing.has(k)).length : ticked.length;
  const checked = n > 0 && n >= kept;
  return { n, checked, indeterminate: !checked && (n > 0 || (cut && ticked.length > n)) };
}

/** The account drawn as chosen: the one asked, else the first that reaches every topic, else the first. */
export function chosenAccount(accounts: Account[], asked: string): string {
  if (asked) return asked;
  const listed = accountZones(accounts).flatMap((z) => z.accounts);
  return (listed.find((a) => a.super_user !== true && a.everywhere) ?? listed[0])?.principal ?? '';
}

export interface PlacedAccount {
  account: Account;
  x: number;
  y: number;
  w: number;
  /** In a crowd an account is a square of side `w`. */
  square?: boolean;
}

export interface PlacedZone {
  id: ZoneId;
  count: number;
  /** The baseline of its title. */
  y: number;
  items: PlacedAccount[];
}

export const SQUARES_ABOVE = 80;
/** The server names no more than that; a longer list is not drawn. */
const SERVED = 500;

/** The pills of the accounts from `x` = 14 to `right`, between `top` and `bottom`; `null` when they do not fit. `width` is that of a name. */
export function layoutAccounts(accounts: Account[], right: number, top: number, bottom: number, width: (principal: string) => number): { pillHeight: number; zones: PlacedZone[] } | null {
  const zones = accountZones(accounts);
  // Above that many accounts, a long kind is drawn in squares.
  const count = zones.reduce((n, z) => n + z.accounts.length, 0);
  let many = count > SQUARES_ABOVE && count <= SERVED;
  const squared = (z: { accounts: Account[] }) => many && z.accounts.length > 12;
  const lay = (step: number, most: number) => {
    let y = top;
    const out = zones.map((z): PlacedZone => {
      y += 20;
      const head = y - 7;
      let x = 14;
      const square = squared(z);
      const line = square ? step : many ? Math.max(step, 23) : step;
      const items = z.accounts.map((account): PlacedAccount => {
        const w = square ? step - 4 : Math.min(most, width(account.principal) + 20);
        if (x + w > right && x > 14) {
          x = 14;
          y += line;
        }
        const at = { account, x, y, w, ...(square && { square }) };
        x += w + (square ? 4 : 5);
        return at;
      });
      y += (square ? step : Math.max(step, 23)) + 8;
      return { id: z.id, count: z.accounts.length, y: head, items };
    });
    return { zones: out, end: y - 8 };
  };
  // Names whole while there is room, then two or three by line, cut in the middle. A long kind that still does not fit is drawn in squares.
  for (const squares of count <= SERVED && !many ? [false, true] : [many]) {
    many = squares;
    for (const most of [right - 14, (right - 19) / 2, (right - 24) / 3]) {
      for (let step = 32; step > (many ? 9 : 19); step--) {
        const laid = lay(step, most);
        if (laid.end > bottom) continue;
        const slack = Math.max(0, Math.min(26, (bottom - laid.end) / Math.max(1, zones.length - 1)));
        return { pillHeight: Math.max(18, Math.min(24, step - 4)), zones: laid.zones.map((z, i) => ({ ...z, y: z.y + i * slack, items: z.items.map((p) => ({ ...p, y: p.y + i * slack })) })) };
      }
    }
  }
  return null;
}

export interface RightLine {
  /** Several only for those that no ACL gives, said on one line. */
  operations: string[];
  state: 'allow' | 'deny' | 'partial' | 'none';
  /** The ACL that decides. */
  acl?: ACL;
  by_host?: boolean;
}

export interface RightBlock {
  key: string;
  type: ResourceType;
  pattern: 'literal' | 'prefixed';
  name: string;
  /** Every ACL of it is one of everyone's. */
  shared: boolean;
  lines: RightLine[];
  covers?: PatternAccess['covers'];
  deniedBy: ACL[];
  deniedTotal: number;
}

const OPERATIONS = ['Read', 'Write', 'All', 'Create', 'Delete', 'Alter', 'AlterConfigs', 'ClusterAction', 'IdempotentWrite', 'Describe', 'DescribeConfigs'];
const MISSING = ['Read', 'Write', 'Create', 'Delete', 'AlterConfigs'];
const rank = (op: string) => (OPERATIONS.indexOf(op) + 1 || OPERATIONS.length + 1);

/** What one account may do, resource by resource, as the server computed it: its own first, topics first, the widest first. */
export function accountBlocks(patterns: PatternAccess[]): RightBlock[] {
  const line = (r: Right): RightLine => {
    const by_host = !!r.hosts?.some((h) => h.effect !== r.effect);
    const state = by_host ? 'partial' : r.effect === 'deny' ? 'deny' : 'allow';
    return { operations: [r.operation], state, acl: r.acls.find((a) => a.permission === (r.effect === 'deny' ? 'deny' : 'allow')) ?? r.acls[0], ...(by_host ? { by_host } : {}) };
  };
  const blocks = patterns.map((p): RightBlock => {
    const rights = p.rights.filter((r) => r.effect !== 'none' || r.hosts?.length).sort((a, b) => rank(a.operation) - rank(b.operation));
    const acls = p.rights.flatMap((r) => r.acls);
    return {
      key: `${p.resource_type}:${p.pattern}:${p.name}`,
      type: p.resource_type,
      pattern: p.pattern,
      name: p.name,
      shared: acls.length > 0 && acls.every((a) => a.principal === 'User:*'),
      lines: rights.map(line),
      covers: p.covers,
      deniedBy: p.denied_by ?? [],
      deniedTotal: p.denied_total ?? p.denied_by?.length ?? 0,
    };
  });
  blocks.sort((a, b) => Number(a.shared) - Number(b.shared) || Number(b.type === 'topic') - Number(a.type === 'topic') || Number(b.name === '*') - Number(a.name === '*') || a.name.localeCompare(b.name));
  const first = blocks.find((b) => !b.shared && b.type === 'topic');
  if (first && !first.lines.some((l) => l.operations.includes('All'))) {
    // Told as given by no ACL only when no other block that covers it gives it either.
    const covering = blocks.filter((b) => b !== first && b.type === 'topic' && (b.pattern === 'prefixed' ? first.name.startsWith(b.name) : b.name === '*' || b.name === first.name));
    const given = (b: RightBlock, op: string) => b.lines.some((l) => l.state !== 'deny' && (l.operations.includes(op) || l.operations.includes('All')));
    const miss = MISSING.filter((op) => !first.lines.some((l) => l.operations.includes(op)) && !covering.some((b) => given(b, op)) && !(op === 'Create' && blocks.some((b) => b.type === 'cluster' && given(b, op))));
    if (miss.length) first.lines.push({ operations: miss, state: 'none' });
  }
  return blocks.filter((b) => b.lines.length);
}

/** What the count of a prefix or of the wildcard counts: the consumer groups of a right on groups, else topics. */
export const coversKey = (type: ResourceType) => (type === 'group' ? 'security.covers.group' : 'securityAcl.topics.covered');

export const HEAD = 28;

/** The blocks that fit between `top` and `bottom`, and how many are left out. */
export function layoutBlocks(blocks: RightBlock[], top: number, bottom: number): { lineHeight: number; blocks: (RightBlock & { y: number; h: number })[]; more: number } {
  const gap = 9;
  const need = (list: RightBlock[], lh: number) => list.reduce((n, b) => n + HEAD + 6 + b.lines.length * lh, 0) + Math.max(0, list.length - 1) * gap;
  let shown = blocks;
  while (shown.length > 1 && need(shown, 20) > bottom - top - (shown.length < blocks.length ? 20 : 0)) shown = shown.slice(0, -1);
  const lines = shown.reduce((n, b) => n + b.lines.length, 0);
  const lineHeight = Math.max(20, Math.min(40, (bottom - top - need(shown, 0)) / Math.max(1, lines)));
  let y = top + Math.max(0, (bottom - top - need(shown, lineHeight)) / 2);
  const placed = shown.map((b) => {
    const h = HEAD + 6 + b.lines.length * lineHeight;
    const out = { ...b, y, h };
    y += h + gap;
    return out;
  });
  return { lineHeight, blocks: placed, more: blocks.length - shown.length };
}

/** The lines of the table: everyone first, what every account gets, then the accounts; those with an ACL that passes. */
export const tableAccounts = (r: Pick<SecurityRights, 'accounts' | 'everyone'> | null, filtered: boolean): Account[] =>
  [...(r?.everyone ? [r.everyone] : []), ...(r?.accounts ?? []).filter((a) => a.principal !== 'User:*')].filter((a) => (filtered ? a.acls_kept : a.acls) > 0);
