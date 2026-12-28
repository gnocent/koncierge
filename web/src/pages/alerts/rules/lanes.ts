// One rule a line: what is calm before its threshold, what rings past it, and the last 7 days. Pure: the words and the formats are given,
// no Svelte, no DOM, no clock.
import type { ClusterEventRule, ClusterRule, ClusterRulesView, RuleStateNow, ShippedFamily, ShippedRule, ShippedThreshold } from '../../../lib/api/alerts.ts';
import type { Picto } from '../../../lib/pictos.ts';
import type { Chosen } from './address.ts';
import type { Words } from './top.ts';
import { pillKey } from './words.ts';

type PillKey = Parameters<Words['t']>[0];

export const WEEK = 7 * 86_400_000;

/** The stretches of the last 7 days, each in 0..1: `segments` when it rang, `missing` what is not known, never drawn as calm. */
export interface Week {
  segments: [number, number][];
  missing: [number, number][];
}

/** `from`: the start of the history that was read; `truncated`: episodes older than the oldest given may be missing. */
export function week(episodes: { start: number; end?: number }[], now: number, { from, truncated }: { from?: number; truncated?: boolean } = {}): Week {
  const at = (ms: number) => Math.min(1, Math.max(0, (ms - (now - WEEK)) / WEEK));
  const segments = episodes.filter((e) => (e.end ?? now) > now - WEEK).map((e): [number, number] => [at(e.start), at(e.end ?? now)]);
  const unread = Math.max(from === undefined ? 0 : at(from), truncated ? at(Math.min(...episodes.map((e) => e.start), now)) : 0);
  return { segments, missing: unread > 0 ? [[0, unread]] : [] };
}

export type Tone = 'calm' | 'bad' | 'warn' | 'info' | 'past' | 'unmeasured' | 'unknown' | 'off';

export interface Row {
  id: string;
  lu: Chosen;
  mine: boolean;
  icon: Picto;
  tone: Tone;
  sign: 'bell' | 'tick' | 'past' | 'dash' | 'hush';
  title: string;
  sub: string;
  /** The threshold, and under it how long it must hold. */
  pill: string;
  held: string;
  /** Before the threshold: marks at their distance (`at`, the threshold at 1), words, or nothing read (hatched). */
  calm: { marks: number[] } | { text: string } | { hatched: true } | null;
  over: { name: string; value: string; more: number } | null;
  /** Why nothing is judged. */
  note: string;
  week: Week | { text: string } | null;
}

export interface LaneWords extends Words {
  /** A value in the unit of a rule, and of a measure of an object. */
  value: (unit: string, v: number) => string;
  duration: (ms: number) => string;
  /** A count, short: 1,7 M. */
  short: (n: number) => string;
  signed: (percent: number) => string;
  /** What a shipped rule is called. */
  name: (kind: string) => string;
}

/** A round duration drops what is empty: `1 h 00` is `1 h`, `2 j 0 h` is `2 j`. */
export const trimDuration = (text: string) => text.replace(/( [jd]) 0 h$| 00$/, '$1');

const METRIC_ICON: Record<string, Picto> = { group: 'people', topic: 'messages', broker: 'broker', host: 'disk' };
const FAMILY_ICON: Record<ShippedFamily, Picto> = { brokers: 'broker', replication: 'copies', disk: 'disk', consumers: 'people', topics: 'messages', operations: 'operations', ecosystem: 'plug', koncierge: 'cible' };
const LABELLED = ['group.lag_seconds', 'group.lag_messages', 'host.fs_used_ratio', 'host.memory_used_ratio', 'broker.produce_p99_ms', 'broker.fetch_consumer_p99_ms'];
const SEVERITY = { severe: 'bad', warn: 'warn', info: 'info' } as const;
const RANK = { severe: 0, warn: 1, info: 2 } as const;

// The spread of the calm objects: 20 slices of distance, one mark for each that holds some.
const marks = (spread: number[]) => spread.flatMap((n, i) => (n > 0 ? [(i + 0.5) / spread.length] : []));

function calmOf(s: RuleStateNow, words: LaneWords): Row['calm'] {
  if (s.spread?.length) return { marks: marks(s.spread) };
  const n = s.measured - s.objects - s.waiting;
  return n > 0 ? { text: words.tn('rboard.lane.calmOnes', n) } : null;
}

export function pillOf(r: ClusterRule, words: LaneWords): string {
  const { t } = words;
  if (r.vs) return `${r.op} ${words.signed(r.value)}`;
  const v = words.value(r.unit, r.value);
  if (r.metric === 'group.lag_seconds') return t('rboard.lane.pill.late', { v });
  if (r.metric === 'group.lag_messages') return t('rboard.lane.pill.unread', { v });
  if (r.metric === 'host.fs_used_ratio') return t('rboard.lane.pill.disk', { v });
  return `${r.op} ${v}`;
}

/** The first lines of a threshold, yours or shipped, from its state. */
function judged(base: Row, s: RuleStateNow | undefined, r: ClusterRule, words: LaneWords): Row {
  const { t, day, hour } = words;
  const hatched = { hatched: true } as const;
  if (!s || s.state === 'unknown') return { ...base, tone: 'unknown', sign: 'dash', sub: t('rboard.lane.unknown'), calm: hatched, note: s?.why ? t(`rboard.lane.why.${s.why}`) : '' };
  if (s.state === 'unmeasured') {
    const sub = s.measured_at === undefined ? t('rboard.lane.never') : t('rboard.lane.lost', { h: day(s.measured_at) });
    return { ...base, tone: 'unmeasured', sign: 'dash', sub, calm: hatched, note: s.why ? t(`rboard.lane.why.${s.why}`) : '' };
  }
  const worst = s.over?.[0];
  const over = worst ? { name: worst.name, value: worst.unread ? t('rboard.lane.notReread') : r.metric === 'group.lag_messages' && worst.value >= 1e6 ? words.short(worst.value) : words.value(r.unit, worst.value), more: Math.max(0, (s.state === 'past' ? s.waiting : s.objects) - 1) } : null;
  if (s.state === 'crossed') {
    const since = s.began ?? s.since;
    // Already crossed at the first reading, and nothing older known: it began before that date, not at it.
    const before = s.since_before && (s.began === undefined || s.began >= (s.since ?? 0));
    return { ...base, tone: SEVERITY[r.severity], sign: 'bell', sub: since === undefined ? t('rboard.lane.ringing') : t(before ? 'rboard.lane.ringingBefore' : 'rboard.lane.ringingSince', { d: day(since) }), calm: calmOf(s, words), over };
  }
  if (s.state === 'past') {
    return { ...base, tone: 'past', sign: 'past', sub: s.rings_at === undefined ? t('rboard.lane.notRung') : t('rboard.lane.ringsAt', { h: hour(s.rings_at) }), calm: calmOf(s, words), over };
  }
  // Calm: what goes well leads, the name of the rule (which often names the problem) comes under it.
  const top = s.calm?.[0];
  let good = t('rboard.lane.under');
  if (top && !r.vs && !r.and?.length) {
    const label = LABELLED.includes(r.metric) ? t(`rboard.lane.label.${r.metric}` as 'rboard.lane.label.group.lag_messages') : '';
    const v = t(r.op.startsWith('<') ? 'rboard.lane.atLeast' : 'rboard.lane.atMost', { v: words.value(r.unit, top.value) });
    good = label ? t('rboard.lane.labelled', { label, v }) : v;
  }
  return { ...base, tone: 'calm', sign: 'tick', title: good, sub: base.title, calm: calmOf(s, words) };
}

function replayWeek(r: ClusterRule | ClusterEventRule, now: number, words: LaneWords): Row['week'] {
  const p = r.replay;
  if (p?.state === 'pending') return { text: words.t('rboard.lane.pending') };
  if (!p || p.state !== 'ok') return { segments: [], missing: [[0, 1]] };
  return week(p.episodes ?? [], p.to ?? now, { from: p.from, truncated: (p.count ?? 0) > (p.episodes?.length ?? 0) });
}

function mineRow(r: ClusterRule | ClusterEventRule, now: number, words: LaneWords): Row {
  const { t, day, duration } = words;
  const event = r.kind === 'event';
  const base: Row = {
    id: `rule:${r.name}`,
    lu: { kind: 'rule', name: r.name },
    mine: true,
    icon: event ? 'events' : (METRIC_ICON[r.metric.split('.')[0]] ?? 'broker'),
    tone: 'off',
    sign: 'hush',
    title: r.name,
    sub: t('rboard.lane.off'),
    pill: event ? t('rboard.lane.everyTime') : pillOf(r, words),
    held: event ? r.types.join(', ') : r.for > 0 ? t('rboard.lane.for', { d: duration(r.for) }) : t('rboard.lane.atOnce'),
    calm: null,
    over: null,
    note: '',
    week: null,
  };
  if (r.active === false) return base;
  const shown = { ...base, week: replayWeek(r, now, words) };
  if (!event) return judged(shown, r.state_now, r, words);
  const p = r.replay;
  // Without its history a rule on events is not said to be calm.
  if (p?.state !== 'ok') return { ...shown, tone: 'unknown', sign: 'dash', sub: t(p?.state === 'pending' ? 'rboard.lane.pending' : 'rboard.lane.unknown') };
  const last = Math.max(0, ...(p.episodes ?? []).map((e) => e.end ?? e.start));
  const recent = last > (p.to ?? now) - WEEK;
  // A journal younger than the week says nothing of the days before it.
  if (!recent && p.from === undefined) return { ...shown, tone: 'unknown', sign: 'dash', sub: t('rboard.lane.unknown') };
  const quiet = recent ? t('rboard.lane.quietSince', { d: day(last) }) : p.from! <= (p.to ?? now) - WEEK ? t('rboard.lane.quietWeek') : t('rboard.lane.quietJournal', { d: day(p.from!) });
  return { ...shown, tone: 'calm', sign: 'tick', title: quiet, sub: r.name };
}

// A measure says what it counts when its unit does not.
function measured(m: { what: string; value: number; unit: string }, words: LaneWords): string {
  if (m.what === 'erased') return words.t('rboard.lane.erased');
  // The line is narrow: millions are said short.
  const v = m.what === 'unread' ? words.short(m.value) : words.value(m.unit, m.value);
  if (m.what === 'unread') return words.t('rboard.lane.pill.unread', { v });
  return m.what === 'margin' ? words.t('rboard.lane.margin', { v }) : v;
}

function shippedRow(r: ShippedRule, view: ClusterRulesView, now: number, words: LaneWords): Row {
  const { t, day, hour, duration } = words;
  const past = r.state === 'past';
  const worst = r.items?.[0];
  const limit = r.limit;
  const n = limit ? words.value(limit.unit, limit.value) : '';
  return {
    id: `shipped:${r.kind}`,
    lu: { kind: 'shipped', name: r.kind },
    mine: false,
    icon: FAMILY_ICON[r.family],
    tone: past ? 'past' : SEVERITY[r.severity ?? 'warn'],
    sign: past ? 'past' : 'bell',
    title: words.name(r.kind),
    sub: past
      ? r.rings_at === undefined
        ? t('rboard.lane.notRung')
        : t('rboard.lane.ringsAt', { h: hour(r.rings_at) })
      : r.since === undefined
        ? t('rboard.lane.ringing')
        : t('rboard.lane.ringingSince', { d: day(r.since) }),
    pill: t(pillKey(r.kind, !!limit) as PillKey, { n, d: limit?.unit === 's' ? duration(limit.value * 1000) : n }),
    held: view.min_duration_ms ? t('rboard.lane.for', { d: duration(view.min_duration_ms) }) : '',
    calm: null,
    over: worst
      ? { name: /^\d+$/.test(worst.name) ? t('rboard.lane.broker', { id: worst.name }) : worst.name, value: worst.measure ? measured(worst.measure, words) : '', more: Math.max(0, (r.objects ?? 1) - 1) }
      : null,
    note: '',
    week: r.episodes ? week(r.episodes, now, { truncated: r.episodes_truncated }) : { segments: [], missing: [[0, 1]] },
  };
}

function thresholdRow(r: ShippedThreshold, now: number, words: LaneWords): Row {
  const rule = { name: r.name, metric: r.metric, op: r.op, value: r.value, unit: r.unit, for: r.for, severity: r.severity } as ClusterRule;
  const base: Row = {
    ...mineRow({ ...rule, active: false }, now, words),
    id: `shipped:${r.name}`,
    lu: { kind: 'shipped', name: r.name },
    mine: false,
    icon: FAMILY_ICON[r.family],
    title: words.name(r.name),
    pill: words.t(pillKey(r.name) as PillKey, { n: words.value(r.unit, r.value), d: '' }),
  };
  return judged({ ...base, week: replayWeek({ ...rule, replay: r.replay }, now, words) }, r.state_now, rule, words);
}

const ORDER: Record<Tone, number> = { bad: 0, warn: 0, info: 0, past: 1, unmeasured: 2, unknown: 3, calm: 4, off: 5 };
const RINGS = (s: string) => s === 'crossed' || s === 'past';

export const GROUP = 12;
/** The lines of a group that are drawn, and how many are folded away; the chosen one is never hidden. */
export function folded(rows: Row[], open: boolean, chosen: Chosen | null): { rows: Row[]; more: number } {
  const hidden = rows.slice(GROUP);
  if (open || !hidden.length || hidden.some((r) => r.lu.kind === chosen?.kind && r.lu.name === chosen.name)) return { rows, more: 0 };
  return { rows: rows.slice(0, GROUP), more: hidden.length };
}

/** Your rules, what rings first; then the shipped ones that ring or are about to. `now`: when the answer was read, ms. */
export function lanes(view: ClusterRulesView, now: number, words: LaneWords): { mine: Row[]; shipped: Row[] } {
  const severity = (r: { severity?: keyof typeof RANK }) => RANK[r.severity ?? 'warn'];
  const sorted = <R extends { severity?: keyof typeof RANK }>(list: R[], row: (r: R) => Row) =>
    list.map((r) => ({ row: row(r), rank: severity(r) })).sort((a, b) => ORDER[a.row.tone] - ORDER[b.row.tone] || a.rank - b.rank).map((x) => x.row);
  return {
    mine: sorted(view.items ?? [], (r) => mineRow(r, now, words)),
    shipped: sorted<ShippedRule | ShippedThreshold>(
      [...view.shipped, ...view.thresholds].filter((r) => r.active && RINGS(r.state)),
      (r) => (r.kind === 'threshold' ? thresholdRow(r as ShippedThreshold, now, words) : shippedRow(r as ShippedRule, view, now, words)),
    ),
  };
}
