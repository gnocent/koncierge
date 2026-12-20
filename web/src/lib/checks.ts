// The screen of the configuration checks, in pure functions: the six tiles, the order of the findings, the place of a
// retention on its axis, the bands of the other keys of a family, the line of the home. The texts come through `Tr`.
import type { ChecksReport, CheckFinding, CheckId, CheckSeverity, CheckValue, MorningCluster } from './api/checks.ts';
import { isLostState } from './fleetSummary.ts';
import type { Tr } from './fleetSummary.ts';

/** The six checks, in the order of the tiles. */
export const CHECK_IDS: CheckId[] = ['broker_config_differs', 'listeners_differ', 'unclean_election', 'min_isr_one', 'auto_create', 'family_outlier'];
/** The checks that compare the brokers' configuration: not judged when no broker was read. */
export const BROKER_CHECKS: CheckId[] = ['broker_config_differs', 'listeners_differ'];
/** The severities, the gravest first. */
export const SEVERITIES: CheckSeverity[] = ['severe', 'warn', 'info'];

const RANK: Record<CheckSeverity, number> = { severe: 3, warn: 2, info: 1 };

/** The level of a tile: the gravest finding, `ok` when judged without finding, `unjudged` when it could not be judged. */
export type TileLevel = CheckSeverity | 'ok' | 'unjudged';
export interface Tile {
  check: CheckId;
  /** Findings of the check. */
  count: number;
  level: TileLevel;
}

/** The skipped entries that are a reading missing: a family or a key without a majority is no norm, not a check that could not be judged. */
const judgedMissing = (skipped: ChecksReport['skipped']): ChecksReport['skipped'] => skipped.filter((s) => s.reason !== 'no_majority');

/**
 * Why a check is not judged, from the reason of its skipped entries: the topics that could not be read, the replication factor not
 * read, no broker read; else the setting is absent from the brokers read. Several reasons are joined.
 */
export function whyUnjudged(check: CheckId, skipped: ChecksReport['skipped'], brokersRead: boolean, tr: Tr): string {
  if (BROKER_CHECKS.includes(check) && !brokersRead) return tr.t('checks.sub.noBrokers');
  const out: string[] = [];
  for (const s of judgedMissing(skipped).filter((x) => x.check === check)) {
    const topics = /^(\d+) topics?$/.exec(s.detail ?? '');
    const text =
      s.reason === 'replication_unread' ? tr.t('checks.why.replication')
      : s.reason === 'no_broker_read' ? tr.t('checks.sub.noBrokers')
      : s.reason === 'config_unread' && topics ? tr.tn('checks.why.topics', Number(topics[1]))
      : tr.t('checks.sub.unread');
    if (!out.includes(text)) out.push(text);
  }
  return out.length > 0 ? out.join(', ') : tr.t('checks.sub.unread');
}

/** The check the screen opens on: the one with the gravest findings, the fixed order of the tiles among equals; the first when none has any. */
export function defaultCheck(t: Tile[]): CheckId {
  let best: Tile | undefined;
  for (const x of t) {
    if (x.level === 'ok' || x.level === 'unjudged') continue;
    if (!best || RANK[x.level as CheckSeverity] > RANK[best.level as CheckSeverity]) best = x;
  }
  return best?.check ?? CHECK_IDS[0];
}

/**
 * The six tiles of a report. A check is unjudged when it was skipped and found nothing (a skipped family does not hide the
 * findings of the others), or when it is a check of the brokers and `brokersRead` is false (the route skips neither).
 */
export function tiles(r: Pick<ChecksReport, 'findings' | 'skipped'>, o: { brokersRead?: boolean } = {}): Tile[] {
  const skippedChecks = judgedMissing(r.skipped);
  const brokersRead = o.brokersRead ?? true;
  return CHECK_IDS.map((check) => {
    const own = r.findings.filter((f) => f.check === check);
    if (own.length > 0) return { check, count: own.length, level: own.reduce((m, f) => (RANK[f.severity] > RANK[m] ? f.severity : m), own[0].severity) as TileLevel };
    const skipped = skippedChecks.some((s) => s.check === check) || (!brokersRead && BROKER_CHECKS.includes(check));
    return { check, count: 0, level: skipped ? 'unjudged' : 'ok' };
  });
}

/** True when no check could be judged: the screen says what could not be read, and names nothing healthy. */
export const nothingJudged = (t: Tile[]): boolean => t.every((x) => x.level === 'unjudged');
/** True when every check was judged and none found anything. */
export const allClear = (t: Tile[]): boolean => t.every((x) => x.level === 'ok');
/** How many checks could not be judged. */
export const unjudgedCount = (t: Tile[]): number => t.filter((x) => x.level === 'unjudged').length;

/** The findings, gravest first, then the most objects, then the order of the tiles; the input is left as it is. */
export function sortFindings(fs: CheckFinding[]): CheckFinding[] {
  return [...fs].sort(
    (a, b) => RANK[b.severity] - RANK[a.severity] || b.total - a.total || CHECK_IDS.indexOf(a.check) - CHECK_IDS.indexOf(b.check) || (a.key ?? '').localeCompare(b.key ?? '') || a.objects.join().localeCompare(b.objects.join()),
  );
}

const DAY = 86_400_000;
/** The ticks of the retention axis, in ms. */
export const RETENTION_TICKS = [DAY, 3 * DAY, 7 * DAY, 14 * DAY, 30 * DAY];
const AXIS_MIN = 3_600_000; // 1 hour
const AXIS_MAX = 90 * DAY;
/** Where « sans limite » sits: the stop at the right end of the axis. */
export const RETENTION_UNLIMITED = 1;
/** The rightmost place of a finite retention, kept short of the stop so that « sans limite » stays apart. */
const FINITE_MAX = 0.94;

/** The place of a retention on the logarithmic axis, from 0 (left) to 1 (right); no value (without limit) is the stop at 1. */
export function retentionPosition(ms: number | null | undefined): number {
  if (ms == null || ms < 0) return RETENTION_UNLIMITED;
  const x = Math.log(Math.max(ms, AXIS_MIN) / AXIS_MIN) / Math.log(AXIS_MAX / AXIS_MIN);
  return Math.min(FINITE_MAX, Math.max(0, x * FINITE_MAX));
}

/** The place of each tick of the axis. */
export const retentionTicks = (): { ms: number; x: number }[] => RETENTION_TICKS.map((ms) => ({ ms, x: retentionPosition(ms) }));

/** A value found, as a band of a family: the majority's or an outlier's. */
export interface Band {
  value: string;
  absent: boolean;
  majority: boolean;
  /** How many objects hold it. */
  count: number;
  objects: string[];
}
export interface Bands {
  bands: Band[];
  /** What the cap folded into « autres »: distinct values and objects. */
  others: { values: number; objects: number } | null;
}

/**
 * The bands of the keys other than the retention: the majority first, then the outliers by number of objects, at most `max`
 * bands drawn; the rest is folded into `others`.
 */
export function bands(f: Pick<CheckFinding, 'values' | 'majority_value' | 'majority_absent' | 'majority_count'>, max = 4): Bands {
  const all: Band[] = [];
  if ((f.majority_count ?? 0) > 0) all.push({ value: f.majority_value ?? '', absent: !!f.majority_absent, majority: true, count: f.majority_count ?? 0, objects: [] });
  const rest = [...(f.values ?? [])].sort((a: CheckValue, b: CheckValue) => b.total - a.total || a.value.localeCompare(b.value));
  for (const v of rest) all.push({ value: v.value, absent: !!v.absent, majority: false, count: v.total, objects: v.objects });
  if (all.length <= max) return { bands: all, others: null };
  const folded = all.slice(max);
  return { bands: all.slice(0, max), others: { values: folded.length, objects: folded.reduce((n, b) => n + b.count, 0) } };
}

/** Of `total` objects of which `shown` are named, how many are not drawn: the block « autres » of the big clusters. */
export const hiddenObjects = (shown: number, total: number): number => Math.max(0, total - shown);
/** The first `max` objects to draw as points, and how many are left out of the drawing (counted, not listed). */
export function capPoints<T>(objects: T[], total: number, max = 30): { shown: T[]; hidden: number } {
  const shown = objects.slice(0, max);
  return { shown, hidden: hiddenObjects(shown.length, Math.max(total, objects.length)) };
}

/** One family of topics and one setting, with every value that departs from the majority's (a finding holds one value). */
export interface FamilyGroup {
  family: string;
  key: string;
  declared: boolean;
  /** The gravest of its findings. */
  severity: CheckSeverity;
  /** How many topics were compared. */
  of: number;
  majority: { value: string; absent: boolean; count: number; ms: number | null };
  /** The values found elsewhere than the majority's, the most topics first; `ms` is null for a retention without limit. */
  outliers: { value: string; ms: number | null; objects: string[]; total: number }[];
  /** The topics left out of the comparison (dead letters, retries) and how many there were. */
  excluded: string[];
  excludedTotal: number;
}

/** The key whose values sit on the logarithmic axis of the retentions. */
export const RETENTION_KEY = 'retention.ms';

/** The `family_outlier` findings grouped by family and setting, in the order of the findings (gravest first). */
export function familyGroups(fs: CheckFinding[]): FamilyGroup[] {
  const out = new Map<string, FamilyGroup>();
  for (const f of fs) {
    if (f.check !== 'family_outlier' || !f.family || !f.key) continue;
    const id = `${f.family}\u0000${f.key}`;
    let g = out.get(id);
    if (!g) {
      g = {
        family: f.family,
        key: f.key,
        declared: !!f.declared,
        severity: f.severity,
        of: f.of ?? 0,
        majority: { value: f.majority_value ?? '', absent: !!f.majority_absent, count: f.majority_count ?? 0, ms: f.majority_ms ?? null },
        outliers: [],
        excluded: f.excluded ?? [],
        excludedTotal: f.excluded_total ?? (f.excluded ?? []).length,
      };
      out.set(id, g);
    }
    if (RANK[f.severity] > RANK[g.severity]) g.severity = f.severity;
    const v = f.values?.[0];
    g.outliers.push({ value: v?.value ?? '', ms: f.value_ms ?? null, objects: v?.objects ?? f.objects, total: v?.total ?? f.total });
  }
  for (const g of out.values()) g.outliers.sort((a, b) => b.total - a.total || a.value.localeCompare(b.value));
  return [...out.values()];
}

/** The brokers as the map lays them out: by rack (an empty name for a cluster without racks). */
export interface BrokerLayout {
  rack: string;
  brokers: number[];
}
/** What a broker holds for a setting: the majority's value, a departing one, or one among a tie. */
export interface GridCell {
  value: string;
  absent: boolean;
  kind: 'majority' | 'outlier' | 'tie';
}
export interface GridRow {
  key: string;
  severity: CheckSeverity;
  tie: boolean;
  majority: { value: string; absent: boolean; count: number };
  /** How many brokers were compared. */
  of: number;
  /** By broker id; a broker not read has none. */
  cells: Record<number, GridCell>;
}
export interface BrokerGridModel {
  /** The columns by rack, in the order of the map; a broker of a finding the map does not know goes under no rack. */
  racks: { rack: string; columns: { id: number; read: boolean }[] }[];
  rows: GridRow[];
  /** How many tracked settings are identical on the brokers read (folded in one line); 0 when `tracked` is unknown. */
  identical: number;
  read: number;
  unread: number[];
}

/**
 * The grid of the brokers and of the settings that differ: one row per setting found different (the findings of a key are merged), one
 * column per broker laid out by rack. `compared` is the brokers read (a broker not in it is not judged); `tracked` the settings compared.
 */
export function brokerGrid(fs: CheckFinding[], layout: BrokerLayout[], compared: number[], tracked = 0): BrokerGridModel {
  const rows = new Map<string, GridRow>();
  const known = new Set(layout.flatMap((l) => l.brokers));
  const named = new Set<number>();
  for (const f of fs) {
    const key = f.key || f.check;
    let r = rows.get(key);
    if (!r) {
      r = { key, severity: f.severity, tie: !!f.tie, majority: { value: f.majority_value ?? '', absent: !!f.majority_absent, count: f.majority_count ?? 0 }, of: f.of ?? compared.length, cells: {} };
      rows.set(key, r);
    }
    if (RANK[f.severity] > RANK[r.severity]) r.severity = f.severity;
    for (const v of f.values ?? []) {
      for (const o of v.objects) {
        const id = Number(o);
        if (!Number.isFinite(id)) continue;
        named.add(id);
        r.cells[id] = { value: v.value, absent: !!v.absent, kind: r.tie ? 'tie' : 'outlier' };
      }
    }
  }
  const read = new Set(compared);
  for (const r of rows.values()) {
    if (r.tie) continue;
    for (const id of compared) if (!r.cells[id]) r.cells[id] = { value: r.majority.value, absent: r.majority.absent, kind: 'majority' };
  }
  const racks = layout.map((l) => ({ rack: l.rack, columns: l.brokers.map((id) => ({ id, read: read.has(id) })) }));
  const loose = [...named, ...compared].filter((id, i, a) => !known.has(id) && a.indexOf(id) === i).sort((a, b) => a - b);
  if (loose.length) racks.push({ rack: '', columns: loose.map((id) => ({ id, read: read.has(id) })) });
  const all = racks.flatMap((r) => r.columns);
  return {
    racks,
    rows: [...rows.values()],
    identical: tracked > 0 ? Math.max(0, tracked - rows.size) : 0,
    read: all.filter((c) => c.read).length,
    unread: all.filter((c) => !c.read).map((c) => c.id),
  };
}

/** A retention as the axis says it: whole days, else whole hours, else minutes; no value is « sans limite ». */
export function retentionText(ms: number | null | undefined, tr: Tr): string {
  if (ms == null) return tr.t('checks.axis.unlimited');
  if (ms % DAY === 0) return tr.tn('checks.dur.days', ms / DAY);
  if (ms % 3_600_000 === 0) return tr.tn('checks.dur.hours', ms / 3_600_000);
  return tr.tn('checks.dur.minutes', Math.max(1, Math.round(ms / 60_000)));
}

/** A long name cut in the middle, its head and its tail kept: `eu.west.logistics…reconciliation`. Whole when it fits `max`. */
export function midCut(name: string, max: number): string {
  if (name.length <= max || max < 5) return name;
  const tail = Math.floor((max - 1) / 2);
  const head = max - 1 - tail;
  return `${name.slice(0, head)}…${name.slice(name.length - tail)}`;
}

/**
 * The line under the figure of a tile, from the report's fields: the brokers and settings of the broker checks (`objects`),
 * the topics and partitions (`total`, `object_partitions`), the families declared or by default. `brokers` is how many brokers
 * were read, for the checks of the brokers that found nothing.
 */
export function tileSub(check: CheckId, fs: CheckFinding[], brokers: number, tr: Tr): string {
  const own = fs.filter((f) => f.check === check);
  if (own.length === 0) return BROKER_CHECKS.includes(check) && brokers > 0 ? tr.t('checks.sub.same', { n: brokers }) : tr.t('checks.sub.none');
  const total = own.reduce((n, f) => n + f.total, 0);
  switch (check) {
    case 'broker_config_differs':
      return `${tr.tn('checks.sub.brokers', new Set(own.flatMap((f) => f.objects)).size)}, ${tr.tn('checks.sub.settings', own.length)}`;
    case 'listeners_differ':
    case 'auto_create':
      return tr.tn('checks.sub.brokers', total);
    case 'unclean_election':
      return tr.tn('checks.sub.unclean', total);
    case 'min_isr_one': {
      const named = own.reduce((n, f) => n + f.objects.length, 0);
      const parts = own.reduce((n, f) => n + Object.values(f.object_partitions ?? {}).reduce((a, b) => a + b, 0), 0);
      return named === total && parts > 0 ? `${tr.tn('checks.sub.topics', total)}, ${tr.tn('checks.sub.partitions', parts)}` : tr.tn('checks.sub.topics', total);
    }
    case 'family_outlier': {
      const declared = own.filter((f) => f.declared).length;
      return [declared > 0 ? tr.tn('checks.sub.declared', declared) : '', own.length - declared > 0 ? tr.t('checks.sub.guessed', { n: own.length - declared }) : ''].filter(Boolean).join(', ');
    }
  }
}

/** How old a reading is, in ms, against the time of the answer that holds it (never the clock of the browser). */
export const readingAge = (answerAt: number, readAt: number): number => Math.max(0, answerAt - readAt);

/** A reading older than this, on a cluster still online, is shown as an old one. */
export const STALE_MS = 30 * 60_000;

/** « 9 heures », « 25 minutes », « 3 jours »: through the keys `checks.age.{minutes,hours,days}.{one,other}`. */
export function ageText(ms: number, tr: Tr): string {
  const m = Math.floor(ms / 60_000);
  if (m < 60) return tr.tn('checks.age.minutes', Math.max(m, 1));
  const h = Math.floor(m / 60);
  return h < 48 ? tr.tn('checks.age.hours', h) : tr.tn('checks.age.days', Math.floor(h / 24));
}

/** What the card of a cluster shows of its configuration, in the line of the home. */
export interface ConfigLine {
  /** No configuration was ever read: nothing is said of the six checks. */
  unread: boolean;
  /** One row per level that has findings, the gravest first (« à traiter » then « à surveiller » then « pour information »). */
  rows: { level: CheckSeverity; count: number; mode: 'icons' | 'number' }[];
  /** How many of the six checks were not judged. */
  unjudged: number;
  /** All six judged, no finding. */
  clear: boolean;
  /** The reading is an old one (cluster lost, or older than STALE_MS): the counts are drawn hatched. */
  stale: boolean;
  /** Age of the reading against the answer's `at`. */
  ageMs: number;
}

/** A pictogram per finding up to this many, a number beyond. */
export const ICONS_MAX = 8;

/** The « Configuration » line of a cluster of the morning check; `answerAt` is the `at` of the answer. */
export function configLine(c: MorningCluster, answerAt: number): ConfigLine {
  const cfg = c.config;
  if (!cfg) return { unread: true, rows: [], unjudged: CHECK_IDS.length, clear: false, stale: false, ageMs: 0 };
  const rows = SEVERITIES.map((level) => ({ level, count: cfg[level], mode: (cfg[level] <= ICONS_MAX ? 'icons' : 'number') as 'icons' | 'number' })).filter((r) => r.count > 0);
  const ageMs = readingAge(answerAt, cfg.at);
  return {
    unread: false,
    rows,
    unjudged: cfg.unjudged,
    clear: rows.length === 0 && cfg.unjudged === 0,
    stale: isLostState(c.state) || ageMs > STALE_MS,
    ageMs,
  };
}

/** One topic of the triads: a block as wide as it has partitions. */
export interface TriadBlock {
  name: string;
  /** 0 when the report does not give the partitions of this topic. */
  partitions: number;
  /** Width in per cent of the row, between TRIAD_MIN_WIDTH and 100. */
  width: number;
}
export interface TriadGroup {
  /** The finding's own words (what was found), to tell apart the topics that set the key from those that inherit it. */
  found: string;
  blocks: TriadBlock[];
  /** Topics of the finding the list does not name (`objects` shorter than `total`). */
  hidden: number;
  total: number;
  partitions: number;
}
/** A block never gets narrower than this (per cent of the row): its name and its triad stay readable. */
export const TRIAD_MIN_WIDTH = 22;
/** At most this many blocks are drawn per finding; the rest is counted. */
export const TRIADS_MAX = 24;

/** Width of a block (per cent): proportional to its partitions against the widest topic, never under TRIAD_MIN_WIDTH. */
export const triadWidth = (partitions: number, widest: number): number =>
  widest <= 0 ? TRIAD_MIN_WIDTH : Math.max(TRIAD_MIN_WIDTH, Math.min(100, Math.round((partitions / widest) * 1000) / 10));

/** The blocks of the `min_isr_one` findings, one group per finding, the topics with most partitions first. */
export function triadGroups(fs: CheckFinding[], max = TRIADS_MAX): TriadGroup[] {
  const own = fs.filter((f) => f.check === 'min_isr_one');
  const widest = Math.max(0, ...own.flatMap((f) => f.objects.map((n) => f.object_partitions?.[n] ?? 0)));
  return own.map((f) => {
    const all = f.objects.map((name) => ({ name, partitions: f.object_partitions?.[name] ?? 0 }));
    all.sort((a, b) => b.partitions - a.partitions || a.name.localeCompare(b.name));
    const shown = all.slice(0, max);
    return {
      found: f.found,
      blocks: shown.map((b) => ({ ...b, width: triadWidth(b.partitions, widest) })),
      hidden: Math.max(0, f.total - shown.length),
      total: f.total,
      partitions: all.reduce((n, b) => n + b.partitions, 0),
    };
  });
}

/** The two lines of a card or of the list, composed in the language of the interface; `key` is said once, apart. */
export interface FindingLines {
  key: string;
  expected: string;
  found: string;
}

/**
 * « Attendu » and « Trouvé » from the structured fields of a finding (`key`, `majority_*`, `of`, `family`, `values`): « delete · 10 topics sur 12 de
 * logistics.events » and « compact · 2 topics sur 12 ». A finding without them (or a tie, with no majority to expect) keeps the server's text.
 */
export function findingLines(f: CheckFinding, tr: Tr): FindingLines {
  const plain = { key: f.key ?? '', expected: f.expected, found: f.found };
  const of = f.of ?? 0;
  if (!f.key || of <= 0 || f.tie || (f.majority_count ?? 0) <= 0 || !f.values?.length) return plain;
  const unit = f.scope === 'broker' ? 'checks.sub.brokers' : 'checks.sub.topics';
  const val = (v: string, absent?: boolean) => (absent ? tr.t('checks.line.absent') : v);
  const line = (value: string, absent: boolean | undefined, n: number, family?: string) => {
    const what = tr.tn(unit, n);
    const count = family ? tr.t('checks.line.ofFamily', { what, of, family }) : tr.t('checks.line.of', { what, of });
    return `${val(value, absent)} · ${count}`;
  };
  return {
    key: f.key,
    expected: line(f.majority_value ?? '', f.majority_absent, f.majority_count ?? 0, f.family),
    found: f.values.map((v) => line(v.value, v.absent, v.total)).join(' ; '),
  };
}
