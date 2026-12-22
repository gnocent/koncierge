// The band of six blocks of the list of the groups (v28): how many there are, what they read, the one furthest behind (in time), the ones in
// trouble, the ones that do nothing, and their types. `groupsFigures` reads them (the counts of the list and the rates of the cluster are
// already served; the delay of a group is its lag over its usual read rate, or over the mean read rate of the period of the band, read once and
// kept); `groupsBlocks` words them, so that a change of language rewords the band without a new reading.
import type { Indicateur } from '../components/frame/Indicators.svelte';
import type { SummaryBlock } from '../components/SummaryBand.svelte';
import { windowMs } from '../components/TimeBand.svelte';
import { api, type GroupCounts, type GroupRow, type VerdictName } from './api';
import { clusterRates, type ClusterRates } from './clusterRates';
import { readWords } from './flow';
import { duration, num, shortCount } from './format';
import { t, tn } from './i18n';
import { lagSeconds, lagShown, readRef, type ReadRef } from './lagtime';
import { lastAdvanceOf, verdictWord } from './verdict';
import { troubleLevel } from './level';
import { bytesPerSecond } from './volume';

/** The verdicts that are neither good order, nor a group that does nothing, nor one that is not known: the ones in trouble. */
const TROUBLE: VerdictName[] = ['retention', 'stuck', 'stopped', 'hot_partition', 'slow'];

export interface GroupsFigures {
  /** Absent before the first reading of the cluster. */
  counts?: GroupCounts;
  total: number;
  rates: ClusterRates;
  /** The group furthest behind in time among the ones read, with the rate its lag is converted at. */
  behind?: { row: GroupRow; ref: ReadRef | null; secs: number | null };
  /** The groups in trouble, the worst verdict first. */
  trouble: GroupRow[];
  /** A group that does nothing, the first. */
  idle?: GroupRow;
  /** The date of the reading, ms: the « no advance for » counts from it. */
  at: number;
}

/** The groups read by lag, which the delay is worked out for. */
const LOOKED_AT = 20;
/** The groups in trouble that are named. */
const NAMED_TROUBLE = 5;
/** The pairs group|topic of a group that are read for its mean rate, the keys of a call, and the calls made at most. */
const PAIRS_PER_GROUP = 50;
const CHUNK = 200;
const CALLS = 5;
/** A mean read rate kept for a live period this long, ms: the period moves, but not every ten seconds. */
const KEPT_MS = 5 * 60_000;

// The mean read rate of the period of a group (msg/s, the sum of its pairs), kept by cluster, group, date and period: the band is read again
// every 10 s live and the mean of a period does not change that fast. `null`: nothing read over the period.
const means = new Map<string, { read: number; mean: number | null }>();

/** The mean read rate of the period of each group that has none kept yet: one column of `grid`, 200 pairs a call, 5 calls at most. */
async function periodMeans(cluster: string, rows: GroupRow[], at: number | undefined, win: string | null, signal: AbortSignal): Promise<Map<string, number | null>> {
  const now = Date.now();
  const key = (g: string) => `${cluster}|${g}|${at ?? 'live'}|${win ?? ''}`;
  const out = new Map<string, number | null>();
  const wanted: GroupRow[] = [];
  for (const r of rows) {
    const kept = means.get(key(r.name));
    if (kept && (at !== undefined || now - kept.read < KEPT_MS)) out.set(r.name, kept.mean);
    else wanted.push(r);
  }
  const pairs = wanted.flatMap((r) => (r.topics ?? []).slice(0, PAIRS_PER_GROUP).map((x) => `${r.name}|${x}`));
  const chunks = Array.from({ length: Math.min(CALLS, Math.ceil(pairs.length / CHUNK)) }, (_, i) => pairs.slice(i * CHUNK, (i + 1) * CHUNK));
  const to = at ?? now;
  const grids = await Promise.all(chunks.map((ks) => api.grid(cluster, 'group_commit', { keys: ks }, to - windowMs(win), to, 1, at, signal).catch(() => null)));
  const sums = new Map<string, number>();
  for (const g of grids)
    for (const r of g?.rows ?? []) {
      const cell = r.cells[0];
      const group = r.key.slice(0, r.key.lastIndexOf('|'));
      if (cell !== null && cell !== undefined) sums.set(group, (sums.get(group) ?? 0) + cell);
    }
  for (const r of wanted) {
    const mean = sums.get(r.name) ?? null;
    means.set(key(r.name), { read: now, mean });
    out.set(r.name, mean);
  }
  return out;
}

export async function groupsFigures(cluster: string, at: number | undefined, win: string | null, signal: AbortSignal): Promise<GroupsFigures> {
  const [page, byVerdict, idle, rates] = await Promise.all([
    api.groups(cluster, { limit: LOOKED_AT, offset: 0, sort: 'lag', desc: true, at }, signal),
    api.groups(cluster, { limit: NAMED_TROUBLE, offset: 0, sort: 'verdict', at }, signal),
    api.groups(cluster, { limit: 1, offset: 0, verdict: 'idle', sort: 'name', at }, signal),
    clusterRates(cluster, at, signal),
  ]);
  const rows = (page.items ?? []).filter((g) => (g.lag ?? 0) > 0);
  // Each line read is told in time, at its usual rate or else at the mean of the period; the furthest behind is the one of the most seconds.
  const period = await periodMeans(cluster, rows.filter((g) => !g.usual?.read?.value), at, win, signal);
  let behind: GroupsFigures['behind'];
  for (const row of rows) {
    const ref = readRef({ usual: row.usual, period: period.get(row.name) ?? undefined });
    const secs = lagSeconds(row.lag ?? 0, ref?.rate);
    if (secs !== null && (!behind || behind.secs === null || secs > behind.secs)) behind = { row, ref, secs };
  }
  // No line can be told in time: the one with the most messages is named, without a delay.
  if (!behind && rows[0]) behind = { row: rows[0], ref: null, secs: null };
  return {
    counts: page.counts,
    total: page.total,
    rates,
    behind,
    trouble: (byVerdict.items ?? []).filter((g) => g.verdict && TROUBLE.includes(g.verdict.name)),
    idle: idle.items?.[0],
    at: page.at ?? at ?? Date.now(),
  };
}

const NAMED = 3;
const named = (names: string[], total: number, shown: number) => {
  const list = names.slice(0, shown);
  return total > list.length ? `${list.join(', ')} ${tn('org.band.others', total - list.length)}` : list.join(', ');
};

export function groupsBlocks(f: GroupsFigures, at: number | undefined): SummaryBlock[] {
  const { counts, rates } = f;
  const noCounts = t('org.band.noReading');
  const partial = rates.partial ? `\n${t('org.band.partial', { n: num(1000) })}` : '';
  const live = at === undefined;
  // No group: the counts are 0, the rates and the delay have nothing to say, and their bubble says why.
  const empty = !!counts && f.total === 0;

  const troubled = counts ? TROUBLE.reduce((n, v) => n + (counts.verdict[v] ?? 0), 0) : undefined;
  const idled = counts?.verdict.idle;
  const stopped = counts?.verdict.stopped;
  const types = counts ? Object.entries(counts.type) : [];
  const b = f.behind;
  const shown = b && b.secs !== null ? lagShown(b.row.lag ?? 0, b.secs, b.row.retention_left?.retention_ms) : undefined;
  // A read rate for the bytes: what is produced in bytes, at the share of it that is read (the same mean size of a message).
  const readBytes = rates.bytes !== undefined && rates.produced > 0 ? (rates.bytes * rates.read) / rates.produced : undefined;
  const since = f.idle ? lastAdvanceOf(f.idle) : undefined;

  return [
    {
      key: 'groups',
      picto: 'people',
      label: t('groups.band.groups'),
      value: counts ? tn('groups.band.count', f.total) : undefined,
      sub: counts ? `${tn('groups.band.active', counts.activity.active)} · ${tn('groups.band.stopped', stopped ?? 0)} · ${tn('groups.band.inactive', idled ?? 0)}` : undefined,
      tip: counts ? t('groups.band.groupsTip') : noCounts,
    },
    {
      key: 'read',
      picto: 'messages',
      label: t('groups.band.read'),
      value: empty ? undefined : readWords(rates.read),
      sub: !empty && live && readBytes !== undefined ? `${rates.bytesPartial ? '≥' : '≈'} ${bytesPerSecond(readBytes)} ${t('org.band.bytesWord')}` : undefined,
      tip: empty ? t('groups.band.emptyTip') : t('groups.band.readTip') + partial,
    },
    {
      key: 'lag',
      picto: 'hourglass',
      label: t('groups.band.lag'),
      value: empty ? undefined : b ? (b.secs === null ? undefined : shown?.kind === 'messages' ? t('groups.band.lagBeyond', { n: shortCount(shown.lag) }) : b.secs < 1 ? t('group.tree.under1s') : `≈ ${duration(b.secs * 1000)}`) : t('groups.band.none'),
      detail: b ? t('groups.band.behind', { name: b.row.name }) : undefined,
      tip: empty
        ? t('groups.band.emptyTip')
        : !b
          ? undefined
          : [
              tn('flow.lag', b.row.lag ?? 0),
              b.ref ? t(b.ref.source === 'usual' ? 'group.tree.refUsual' : 'group.tree.refMean', { r: `${num(Math.round(b.ref.rate * 10) / 10)} msg/s` }) : t('groups.band.noRate'),
            ].join('\n'),
    },
    {
      key: 'trouble',
      picto: 'caution',
      // The word of the worst level served among them: to watch when none is to handle (a stopped group with a lag, choice A).
      label: troubleLevel({ trouble: f.trouble }) === 'warn' ? t('groups.band.troubleWatch') : t('groups.band.trouble'),
      value: troubled === undefined ? undefined : tn('groups.band.count', troubled),
      detail: troubled
        ? named(
            f.trouble.map((g) => `${g.name} (${verdictWord(g.verdict!.name).toLowerCase()})`),
            troubled,
            NAMED,
          )
        : undefined,
      tip: counts ? t('groups.band.troubleTip') : noCounts,
    },
    {
      key: 'idle',
      picto: 'stopwatch',
      label: t('groups.band.idle'),
      value: idled === undefined ? undefined : tn('groups.band.count', idled),
      detail: f.idle ? (since ? `${f.idle.name}, ${t('groups.band.noAdvance', { d: duration(f.at - since) })}` : f.idle.name) : undefined,
      tip: counts ? t('groups.band.idleTip') : noCounts,
    },
    {
      key: 'types',
      picto: 'cluster',
      label: t('groups.band.types'),
      value: counts
        ? types
            .filter(([, n]) => n > 0)
            .map(([k, n]) => `${num(n)} ${k}`)
            .join(' · ') || undefined
        : undefined,
      detail: counts
        ? types
            .filter(([, n]) => n === 0)
            .map(([k]) => `0 ${k === 'consumer' ? 'consumer (KIP-848)' : k}`)
            .join(' · ') || undefined
        : undefined,
      tip: counts ? t('groups.band.typesTip') : noCounts,
    },
  ];
}

/**
 * The band of the frame (v34): the five blocks of v33 that are not the types, then the groups with no member. The types leave the band and
 * go into the bubble of the groups; a level says the groups in trouble, the groups that do nothing and the ones with no member. `href` says
 * where each indicator leads (by block key).
 */
export function groupsIndicators(f: GroupsFigures, at: number | undefined, href: (key: string) => string): Indicateur[] {
  const { counts } = f;
  const blocks = groupsBlocks(f, at);
  const types = blocks.find((b) => b.key === 'types');
  const typesLine = types?.value ? `${types.label} : ${[types.value, types.detail].filter(Boolean).join(' · ')}` : undefined;
  const members = counts ? (counts.state?.Empty ?? 0) : undefined;
  const level = (key: string): Indicateur['niveau'] => {
    if (!counts) return undefined;
    if (key === 'trouble') return (blocks.find((b) => b.key === key)?.value ?? '').startsWith('0') ? 'ok' : troubleLevel(f);
    return undefined;
  };
  const out: Indicateur[] = blocks
    .filter((b) => b.key !== 'types')
    .map((b) => ({
      id: b.key,
      valeur: b.value ?? '—',
      libelle: [b.label, b.sub?.replace(/^·\s*/, '')].filter(Boolean).join(' · '),
      detail: b.detail,
      bulle: [b.tip, b.key === 'groups' ? typesLine : undefined].filter(Boolean).join('\n') || undefined,
      picto: b.picto,
      niveau: level(b.key),
      href: href(b.key),
      testid: `summary-${b.key}`,
    }));
  const idle = out.find((i) => i.id === 'idle');
  if (idle && counts && (counts.verdict.idle ?? 0) > 0) idle.niveau = 'warn';
  out.push({
    id: 'members',
    valeur: members === undefined ? '—' : tn('groups.band.count', members),
    libelle: t('groups.band.noMembers'),
    bulle: counts ? t('groups.band.noMembersTip') : t('org.band.noReading'),
    picto: 'people',
    niveau: members ? 'warn' : undefined,
    href: href('members'),
    testid: 'summary-members',
  });
  return out;
}
