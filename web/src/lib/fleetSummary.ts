// The sentence, the counters and the strip of the summary band of the home: pure, the texts come through `Tr`.
import type { Fleet, FleetItem, FleetLevelSlot, FleetSpan, FleetState, FleetTotals } from './api/home';

export type Tr = {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
};

type Level = FleetLevelSlot['level'];
/** Gravity order: unreachable > high > medium > low > nothing. */
const RANK: Record<Level, number> = { unreachable: 4, high: 3, medium: 2, low: 1, '': 0 };
export const LEVELS: Level[] = ['unreachable', 'high', 'medium', 'low', ''];

/** The one definition of « cannot be reached » for the home: a cluster that is unreachable, never joined or whose start failed. */
export const isLostState = (s: FleetState): boolean => s === 'unreachable' || s === 'never' || s === 'failed';
/** This screen shows a summary as the state of now: one that the server dates is an earlier reading. It is set aside in `last`, for the card
 *  that says it with its date. */
export const currentSummary = <T extends Pick<FleetItem, 'summary' | 'summary_at' | 'last'>>(x: T): T => (x.summary_at ? { ...x, summary: {}, last: x.summary } : x);
/** How many clusters cannot be reached, from the totals of the fleet. */
export const lostCount = (t: Partial<Pick<FleetTotals, 'unreachable' | 'never' | 'failed'>>): number => (t.unreachable ?? 0) + (t.never ?? 0) + (t.failed ?? 0);

const isDown = (c: FleetItem) => isLostState(c.state);
const isNow = (c: FleetItem) => isDown(c) || c.counts.severe > 0;

/** « 4 clusters, 1 demande une action maintenant : kafka-prod-par1 a 2 points élevés. » */
export function fleetSentence(f: Fleet, tr: Tr): string {
  const clusters = tr.tn('home.syn.clusters', f.fleet.clusters);
  const now = f.items.filter(isNow).sort((a, b) => Number(isDown(b)) - Number(isDown(a)) || b.counts.severe - a.counts.severe || b.priority - a.priority);
  if (now.length === 0) {
    // `info` never turns a cluster to « to watch »: it is counted apart (« pour info »).
    const rest = f.fleet.warn;
    return rest > 0 ? tr.tn('home.syn.watch', rest, { clusters }) : tr.t('home.syn.calm', { clusters });
  }
  const first = now[0];
  let detail = isDown(first) ? tr.t('home.syn.down', { name: first.name }) : tr.tn('home.syn.high', first.counts.severe, { name: first.name });
  if (now.length > 1) detail = tr.tn('home.syn.more', now.length - 1, { detail });
  return tr.tn('home.syn.act', now.length, { clusters, detail });
}

export interface Counter {
  key: 'severe' | 'warn' | 'info' | 'upcoming' | 'unreachable';
  n: number;
}
/** Clusters apart: high, medium, low, to come, unreachable (or never joined, or failed). */
export function fleetCounters(f: Fleet): Counter[] {
  const t = f.fleet;
  return [
    { key: 'severe', n: t.severe },
    { key: 'warn', n: t.warn },
    { key: 'info', n: t.info },
    { key: 'upcoming', n: t.upcoming },
    { key: 'unreachable', n: lostCount(t) },
  ];
}

/** The line of the fleet: the worst level of each slot over every cluster; « no history » only when no cluster has one. */
export function fleetLine(items: FleetItem[]): FleetLevelSlot[] {
  const all = items.flatMap((c) => (c.levels ? [c.levels.slots] : []));
  const n = Math.max(0, ...all.map((s) => s.length));
  return Array.from({ length: n }, (_, i) => {
    let level: Level = '';
    let seen = false;
    for (const s of all) {
      const x = s[i];
      if (!x || x.no_history) continue;
      seen = true;
      if (RANK[x.level] > RANK[level]) level = x.level;
    }
    return seen ? { level } : { level: '', no_history: true };
  });
}

/** Short label of the strip: the first run of high slots of a cluster, « 24 dernières heures : élevé de 14 h à 16 h sur kafka-prod-par1 ». */
export function stripLabel(items: FleetItem[], span: FleetSpan, tr: Tr, hour: (ms: number) => string): string {
  const head = tr.t(`home.strip.span.${span}`);
  for (const c of items) {
    const l = c.levels;
    const a = l?.slots.findIndex((s) => s.level === 'high') ?? -1;
    if (!l || a < 0) continue;
    let b = a;
    while (l.slots[b + 1]?.level === 'high') b++;
    const w = (l.to_ms - l.from_ms) / l.slots.length;
    const others = items.filter((o) => o !== c && o.levels?.slots.some((s) => s.level === 'high')).length;
    const name = others > 0 ? tr.tn('home.strip.aria.others', others, { name: c.name }) : c.name;
    return tr.t('home.strip.aria.high', { span: head, from: hour(l.from_ms + a * w), to: hour(l.from_ms + (b + 1) * w), name });
  }
  return tr.t('home.strip.aria.none', { span: head });
}

export interface Phrase {
  /** « 4 clusters » */
  clusters: string;
  /** « 2 demandent une action maintenant »; absent when no cluster does. */
  now?: string;
  /** « 3 points à prévoir »; absent without any. */
  upcoming?: string;
  /** « tout est sous contrôle », when nothing asks for action now. */
  calm?: string;
  /** « 16 autres points à regarder sans urgence »; absent without any. */
  watch?: string;
  /** « 5 pour info »: the low points, counted apart; absent without any. */
  info?: string;
  /** « collecte à jour sur les 4 clusters », or the clusters whose collection is late. */
  fresh: string;
}

/** The sentence of the band in its parts, each coloured by the band: the fleet, what needs action now, what is to plan, what can wait. */
export function fleetPhrase(f: Fleet, tr: Tr): Phrase {
  const n = f.fleet;
  const now = f.items.filter(isNow).length;
  const rest = n.warn;
  const late = f.items.filter((c) => c.state !== 'ok').length;
  return {
    clusters: tr.tn('home.syn.clusters', n.clusters),
    now: now > 0 ? tr.tn('home.syn.phr.act', now) : undefined,
    upcoming: n.upcoming > 0 ? tr.tn('home.syn.phr.up', n.upcoming) : undefined,
    calm: now === 0 ? tr.t('home.syn.phr.calm') : undefined,
    watch: rest > 0 ? tr.tn(now === 0 && n.upcoming === 0 ? 'home.syn.sub.watch' : 'home.syn.sub.more', rest) : undefined,
    info: n.info > 0 ? tr.tn('home.syn.sub.info', n.info) : undefined,
    fresh: late > 0 ? tr.tn('home.syn.sub.late', late) : tr.tn('home.syn.sub.fresh', n.clusters),
  };
}
