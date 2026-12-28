// The quotas of a cluster: the rules present in the order Kafka reads them, what each limit of a quota comes to, the scales and the
// sentence of the tab. Pure; the server says what masks a limit and what applies instead, nothing is judged here.
import type { Quota, QuotaEntity, QuotaPage } from '../../../lib/api/security';

const LEVELS = ['user_client', 'user_client_default', 'user', 'user_default_client', 'user_default_client_default', 'user_default', 'client', 'client_default', 'ip'] as const;

export type QuotaLevel = (typeof LEVELS)[number];

/** The name Kafka's precedence gives to an entity; an empty name is a default. */
export function levelOf(entity: QuotaEntity[]): QuotaLevel {
  const user = entity.find((e) => e.type === 'user');
  const client = entity.find((e) => e.type === 'client-id');
  if (entity.some((e) => e.type === 'ip')) return 'ip';
  if (!user) return client?.name ? 'client' : 'client_default';
  const who = user.name ? 'user' : 'user_default';
  if (!client) return who;
  return client.name ? `${who}_client` : `${who}_client_default`;
}

/** `by_account`: not set by a rule of a client, the limit is that of the account. */
export type Cell = { state: 'own'; value: number } | { state: 'masked' | 'fallback'; value: number; from: QuotaLevel } | { state: 'by_account' };

export interface QuotaRow {
  quota: Quota;
  entity: QuotaEntity[];
  level: QuotaLevel;
  /** By key; a limit that nothing sets has none. */
  cells: Record<string, Cell>;
  /** One of its limits is never read. */
  idle: boolean;
}

function cellsOf(q: Quota): Record<string, Cell> {
  const cells: Record<string, Cell> = {};
  for (const [key, value] of Object.entries(q.values)) cells[key] = { state: 'own', value };
  for (const [key, l] of Object.entries(q.limits ?? {})) {
    if (l.value !== undefined) cells[key] = l.masked ? { state: 'masked', value: l.value, from: l.masked.level as QuotaLevel } : { state: 'own', value: l.value };
    else if (l.fallback) cells[key] = { state: 'fallback', value: l.fallback.value, from: l.fallback.level as QuotaLevel };
    else if (l.by_account) cells[key] = { state: 'by_account' };
  }
  return cells;
}

const BYTES = ['producer_byte_rate', 'consumer_byte_rate'];

const names = (e: QuotaEntity[]) => e.map((x) => x.name).join(' ');

/** By rule; on a rule, those without effect first, then the lowest bytes, then by name, the default of the machines last. */
export function quotaRows(quotas: Quota[]): QuotaRow[] {
  const rows = quotas.map((q): QuotaRow => {
    const cells = cellsOf(q);
    return { quota: q, entity: q.entity, level: levelOf(q.entity), cells, idle: Object.values(cells).some((c) => c.state === 'masked') };
  });
  const low = (r: QuotaRow) => Math.min(Number.MAX_VALUE, ...BYTES.map((k) => r.quota.values[k] ?? Number.MAX_VALUE));
  const unnamed = (r: QuotaRow) => (r.level === 'ip' && !names(r.entity) ? 1 : 0);
  return rows.sort(
    (a, b) => LEVELS.indexOf(a.level) - LEVELS.indexOf(b.level) || Number(b.idle) - Number(a.idle) || unnamed(a) - unnamed(b) || low(a) - low(b) || names(a.entity).localeCompare(names(b.entity)),
  );
}

/** `number` is the place of the rule among those present; the machines stand apart, without one. */
export function quotaRungs(rows: QuotaRow[]): { level: QuotaLevel; number?: number; rows: QuotaRow[] }[] {
  return LEVELS.map((level) => ({ level, rows: rows.filter((r) => r.level === level) }))
    .filter((r) => r.rows.length)
    .map((r, i) => (r.level === 'ip' ? r : { ...r, number: i + 1 }));
}

/** The limits drawn: bytes and requests always, connections and mutations of the controller where one is set. */
export function columnsOf(rows: QuotaRow[]): string[] {
  const set = (k: string) => rows.some((r) => k in r.cells);
  return [...BYTES, 'request_percentage', ...['connection_creation_rate', 'controller_mutation_rate'].filter(set)];
}

export interface Scale {
  /** The place of a value on the way, from 0 to 1. */
  at: (value: number) => number;
  /** In the unit of the limit. */
  ticks: number[];
}

const MiB = 1048576;

const log = (min: number, max: number) => (v: number) => (Math.log10(Math.min(max, Math.max(min, v))) - Math.log10(min)) / (Math.log10(max) - Math.log10(min));

/** Bytes and rates by powers of ten, so that the small and the large are both read; requests in percent (Kafka goes past 100). */
export function quotaScale(key: string, rows: QuotaRow[]): Scale {
  const values = (keys: string[]) => rows.flatMap((r) => keys.flatMap((k) => { const c = r.cells[k]; return c && c.state !== 'by_account' ? [c.value] : []; }));
  if (key === 'request_percentage') {
    const max = Math.max(100, ...values([key]));
    return { at: (v) => Math.min(1, Math.max(0, v / max)), ticks: [50, 100] };
  }
  if (BYTES.includes(key)) {
    const all = values(BYTES);
    return { at: log(Math.min(0.1 * MiB, ...all) / 2, Math.max(100 * MiB, ...all)), ticks: [0.1, 1, 10, 100].map((n) => n * MiB) };
  }
  const all = values([key]);
  return { at: log(Math.min(1, ...all) / 2, Math.max(1000, ...all)), ticks: [1, 10, 100] };
}

export interface Verdict {
  level: 'ok' | 'warn' | 'mute';
  code: 'unread' | 'none' | 'masked' | 'calm';
  n?: number;
}

/** `mute`: the cluster does not answer. */
export function quotaVerdict(p: QuotaPage, mute = false): Verdict {
  const s = p.summary;
  if (mute || p.state !== 'ok' || !s) return { level: 'mute', code: 'unread' };
  if (s.masked) return { level: 'warn', code: 'masked', n: s.masked };
  return s.limits ? { level: 'ok', code: 'calm' } : { level: 'mute', code: 'none' };
}

/** The quotas may not be read at all: the tab still speaks for them, never for the ACLs. */
export const quotaStand = (p: QuotaPage | null, mute = false): Verdict => (p ? quotaVerdict(p, mute) : { level: 'mute', code: 'unread' });

/** `all` are every quota, whatever the filters; null when not read. No advice when it cannot be told. */
export function quotaAdvice(v: Verdict, all: Quota[] | null): { code: 'masked'; row: QuotaRow } | { code: 'calm' | 'none' } | null {
  if (v.code === 'calm' || v.code === 'none') return { code: v.code };
  if (v.code !== 'masked') return null;
  const row = quotaRows(all ?? []).find((r) => r.idle);
  return row ? { code: 'masked', row } : null;
}

export type Figure =
  | { id: 'quotas'; n: number; limits: number }
  | { id: 'own'; n: number }
  /** `n` absent: the accounts are not read; `limited` false: no default of the accounts exists. */
  | { id: 'at_default'; n?: number; limited?: boolean; names?: string[] }
  | { id: 'lowest'; value: number; entity: QuotaEntity[]; key: string };

export function quotaFigures(p: QuotaPage): Figure[] {
  const s = p.summary;
  if (!s) return [];
  const d = s.at_default;
  return [
    { id: 'quotas', n: s.quotas, limits: s.limits },
    { id: 'own', n: s.own },
    { id: 'at_default', ...(d && { n: d.count, limited: d.limited, names: d.names }) },
    ...(s.lowest ? [{ id: 'lowest' as const, ...s.lowest }] : []),
  ];
}

/** A crowded rule names its first rows; the rest stand in one line. The chosen one is never folded. */
export function foldRungs(rungs: ReturnType<typeof quotaRungs>, most: number, chosen = ''): { level: QuotaLevel; number?: number; rows: QuotaRow[]; more: number }[] {
  const total = rungs.reduce((n, r) => n + r.rows.length, 0);
  const each = total > most ? Math.max(1, Math.floor(most / Math.max(1, rungs.length))) : total;
  return rungs.map((r) => {
    const rows = r.rows.filter((row, i) => i < each || keyOf(row.entity) === chosen);
    return { ...r, rows, more: r.rows.length - rows.length };
  });
}

/** What names an entity in the address (`open=q:<key>`). */
export const keyOf = (entity: QuotaEntity[]) => entity.map((e) => `${e.type}=${e.name}`).join(',');
