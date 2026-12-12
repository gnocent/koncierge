// What the effective retention of a topic says, in words and in gauges. The server computes the verdicts (a block `retention` of the
// detail of a topic); here they are only written, in the language of the person.
import type { EffectivePartition, EffectiveRetention, RetentionVerdict } from './api';
import { configDuration } from './configReadable';
import { bytes, num } from './format';
import { tk } from './i18n';

const DAY = 86_400_000;
/** Beyond this many partitions the sizes are drawn as a band, not as bars. */
export const MAX_BARS = 48;

const percent = (f: number) => `${num(Math.round(f * 100))} %`;
const approx = (ms: number) => `≈ ${configDuration(ms)}`;
const of = (r: EffectiveRetention, v: RetentionVerdict) => r.partitions.filter((p) => p.verdict === v);
const count = (r: EffectiveRetention, v: RetentionVerdict) => r.counts[v] ?? 0;

/** The limits as set, in words: « 7 j, 50 GiB par partition », or the absence of both. */
export function setText(r: EffectiveRetention): string {
  const parts: string[] = [];
  if (r.set_ms > 0) parts.push(configDuration(r.set_ms));
  if (r.set_bytes > 0) parts.push(`${bytes(r.set_bytes)} ${tk('config.perPartition')}`);
  return parts.join(', ') || tk('reteff.noLimit');
}

/** The durations of the partitions of a verdict, as « ≈ 2 j 9 h à 2 j 13 h » (one value when they are the same to the hour). */
function range(parts: EffectivePartition[]): string {
  const kept = parts.flatMap((p) => (p.kept_ms !== undefined ? [p.kept_ms] : []));
  if (!kept.length) return '';
  const [lo, hi] = [Math.min(...kept), Math.max(...kept)];
  return configDuration(lo) === configDuration(hi) ? approx(lo) : `${approx(lo)} ${tk('reteff.to')} ${configDuration(hi)}`;
}

/** The topic holds nothing: every partition is empty. */
export const isEmpty = (r: EffectiveRetention) => r.partitions.length > 0 && r.partitions.every((p) => p.size === 0 && p.verdict !== 'unknown');

export interface Say {
  /** The sentence, and what follows it when there is something else to say (a partition that is not like the others, the tiered storage). */
  main: string;
  more: string[];
}

/** The sentence of a topic: which of the two limits decides, and how long a message really stays. */
export function say(r: EffectiveRetention): Say {
  const total = r.partitions.length;
  const set = setText(r);
  const more: string[] = [];
  const soon = of(r, 'size_soon').filter((p) => p.reached_in_ms !== undefined);
  let main = '';
  if (isEmpty(r)) {
    main = tk('reteff.say.empty', { set });
  } else {
    switch (r.verdict) {
      case 'size': {
        const rg = range(of(r, 'size'));
        main = rg
          ? tk(r.set_ms > 0 ? 'reteff.say.size' : 'reteff.say.sizeAlone', { n: count(r, 'size'), total, range: rg, set: configDuration(r.set_ms) })
          : tk('reteff.say.sizeNoRate', { n: count(r, 'size'), total });
        break;
      }
      case 'time':
        main = tk(r.set_bytes > 0 ? 'reteff.say.timeUnder' : 'reteff.say.time', { set: configDuration(r.set_ms), fill: r.fill_max !== undefined ? percent(r.fill_max) : '' });
        break;
      case 'not_yet':
        main = tk(r.fill_max !== undefined ? 'reteff.say.notYetFill' : 'reteff.say.notYet', { fill: r.fill_max !== undefined ? percent(r.fill_max) : '' });
        break;
      case 'size_soon': {
        const first = soon.reduce((a, b) => (b.reached_in_ms! < a.reached_in_ms! ? b : a), soon[0]);
        main = tk('reteff.say.sizeSoon', {
          fill: r.fill_max !== undefined ? percent(r.fill_max) : '',
          in: first ? approx(first.reached_in_ms!) : '',
          kept: range(of(r, 'size_soon')),
          set: configDuration(r.set_ms),
        });
        break;
      }
      case 'unlimited':
        main = tk('reteff.say.unlimited');
        break;
      case 'compacted':
        main = tk('reteff.say.compacted');
        break;
      default: {
        // Partitions whose size limit is reached but of which nothing is written: the limit is said, the duration is not known.
        const reasons = Object.keys(r.unknown ?? {});
        main =
          reasons.length === 1 && reasons[0] === 'no_rate'
            ? tk('reteff.say.sizeNoRate', { n: r.unknown!.no_rate, total })
            : tk('reteff.say.unknown', { why: reasons.map((k) => tk(`reteff.reason.${k}`, {}, k)).join(' ; ') });
      }
    }
    if (r.verdict !== 'unknown' && r.unknown?.no_rate) more.push(tk('reteff.say.noRateMore', { n: r.unknown.no_rate }));
    // A partition that will reach its limit before the others is named (the soonest one).
    if (r.verdict !== 'size_soon' && r.verdict !== 'unknown' && soon.length) {
      const first = soon.reduce((a, b) => (b.reached_in_ms! < a.reached_in_ms! ? b : a));
      more.push(tk(soon.length > 1 ? 'reteff.say.soonMany' : 'reteff.say.soonOne', { p: first.partition, in: approx(first.reached_in_ms!), n: soon.length }));
    }
  }
  if (r.remote_storage) more.push(tk('reteff.say.remote'));
  return { main, more };
}

/** How many partitions are of each verdict, the most common first (the legend of the sentence). */
export function tally(r: EffectiveRetention): { verdict: RetentionVerdict; n: number }[] {
  const out = (Object.entries(r.counts) as [RetentionVerdict, number][]).map(([verdict, n]) => ({ verdict, n }));
  const unknown = Object.values(r.unknown ?? {}).reduce((a, b) => a + b, 0);
  if (unknown) out.push({ verdict: 'unknown', n: unknown });
  return out.filter((x) => x.n > 0).sort((a, b) => b.n - a.n);
}

/** A gauge: a range, and the value that is set (the marker). Percentages of the track. */
export interface Gauge {
  left: number;
  width: number;
  set?: number;
}

/** The gauge of time: how long a message stays (from the shortest to the longest partition) against the time set. */
export function timeGauge(r: EffectiveRetention): { gauge: Gauge; text: string } | null {
  if (isEmpty(r) || r.longest_ms === undefined || r.shortest_ms === undefined) return null;
  const scale = Math.max(r.set_ms > 0 ? r.set_ms : 0, r.longest_ms) / 0.96;
  if (scale <= 0) return null;
  const left = (r.shortest_ms / scale) * 100;
  const gauge: Gauge = { left, width: Math.max(((r.longest_ms - r.shortest_ms) / scale) * 100, 1.5), set: r.set_ms > 0 ? (r.set_ms / scale) * 100 : undefined };
  const many = r.partitions.length > 48 && r.shortest_ms !== r.longest_ms;
  const value = approx(r.median_ms ?? r.longest_ms) + (many ? ` (${tk('reteff.median')})` : '');
  const set = r.set_ms > 0 ? tk('reteff.setIn', { set: configDuration(r.set_ms) }) : tk('reteff.noTimeLimit');
  let text: string;
  switch (r.verdict) {
    case 'not_yet':
      text = `${tk('reteff.nothingDeleted')} · ${set}`;
      break;
    case 'size_soon':
      text = `${tk('reteff.atTerm', { value })} · ${set}`;
      break;
    default:
      text = `${tk('reteff.real', { value })} · ${set}`;
  }
  return { gauge, text };
}

/** The gauge of size, for the topic as a whole: the fullest partition against the limit. */
export function sizeGauge(r: EffectiveRetention): { gauge: Gauge; text: string } | null {
  if (r.set_bytes <= 0) return { gauge: { left: 0, width: 0 }, text: tk('reteff.noSizeLimit') };
  if (r.fill_max === undefined) return null;
  // Beyond the bars, a band: the smallest, the median, the fullest.
  const fills = r.partitions.flatMap((p) => (p.fill !== undefined ? [p.fill] : [])).sort((a, b) => a - b);
  if (r.partitions.length > MAX_BARS && fills.length) {
    return {
      gauge: { left: 0, width: 0, set: 96 },
      text: tk('reteff.band', { lo: percent(fills[0]), hi: percent(fills[fills.length - 1]), median: percent(fills[Math.floor(fills.length / 2)]) }),
    };
  }
  return {
    gauge: { left: 0, width: Math.min(r.fill_max, 1.04) * 96, set: 96 },
    text: tk('reteff.fillMax', { fill: percent(r.fill_max), set: bytes(r.set_bytes) }),
  };
}

/** The calculation behind a duration limited by size, written out: « 50 GiB ÷ ≈ 20 GiB écrits par jour et par partition = 2 j 12 h ». */
export function calculation(r: EffectiveRetention): string {
  const sized = of(r, 'size').filter((p) => p.write_bytes !== undefined && p.kept_ms !== undefined).sort((a, b) => a.kept_ms! - b.kept_ms!);
  const p = sized[Math.floor(sized.length / 2)];
  if (!p || r.set_bytes <= 0) return '';
  return tk('reteff.calc', { limit: bytes(r.set_bytes), perDay: bytes(p.write_bytes! * (DAY / 1000)), kept: configDuration(p.kept_ms!) });
}

/** The control by the marks of the collection: how old the oldest message kept is, when they close it. Empty when they do not. */
export function control(r: EffectiveRetention): string {
  const ages = r.partitions.flatMap((p) => (p.age_min_ms !== undefined && p.age_max_ms !== undefined ? [(p.age_min_ms + p.age_max_ms) / 2] : []));
  if (!ages.length) return '';
  ages.sort((a, b) => a - b);
  return tk('reteff.control', { age: approx(ages[Math.floor(ages.length / 2)]) });
}

/** The proposal that keeps the time that is set: the limit, what it adds on disk, the write of the busiest partition each day. */
export function proposal(r: EffectiveRetention): { limit: number; extra: number; perDay: number; text: string } | null {
  if (!r.proposal || r.set_ms <= 0) return null;
  const perDay = r.proposal.retention_bytes / (r.set_ms / DAY);
  return {
    limit: r.proposal.retention_bytes,
    extra: r.proposal.extra_bytes,
    perDay,
    text: tk('reteff.proposal.text', { set: configDuration(r.set_ms), limit: bytes(r.proposal.retention_bytes), perDay: bytes(perDay), extra: bytes(r.proposal.extra_bytes) }),
  };
}

/** A count, short, with the sign that it is approximate: ≈ 436 M, ≈ 1,84 M, ≈ 9 800. */
export function approxCount(n: number): string {
  const f = (v: number, unit: string) => `≈ ${v.toLocaleString(undefined, { maximumFractionDigits: v < 10 ? 2 : v < 100 ? 1 : 0 })} ${unit}`;
  if (n >= 1e9) return f(n / 1e9, tk('reteff.unit.billion'));
  if (n >= 1e6) return f(n / 1e6, 'M');
  return `≈ ${num(n)}`;
}

const POLICIES: Record<string, string> = { delete: 'reteff.policy.delete', compact: 'reteff.policy.compact', 'compact,delete': 'reteff.policy.both', 'delete,compact': 'reteff.policy.both' };

/** The figure of the retention in the header of a topic, and the line under it. */
export function headline(r: EffectiveRetention | undefined, policy: string | undefined): { value: string; label: string; bad?: boolean } {
  const word = policy === undefined ? tk('reteff.policy.unknown') : POLICIES[policy] ? tk(POLICIES[policy]) : policy;
  if (!r) return { value: '—', label: tk('reteff.head.label', { policy: word, set: '' }) };
  const set = setText(r);
  switch (r.verdict) {
    case 'compacted':
      return { value: tk('reteff.verdict.compacted'), label: tk('reteff.head.compacted') };
    case 'unlimited':
      return { value: tk('reteff.verdict.unlimited'), label: tk('reteff.head.unlimited'), bad: true };
    case 'size':
    case 'time':
    case 'size_soon':
      return { value: r.median_ms !== undefined ? tk('reteff.real', { value: approx(r.median_ms) }) : set, label: tk('reteff.head.label', { policy: word, set: tk('reteff.setSuffix', { set }) }) };
    case 'not_yet':
      return { value: tk('reteff.nothingDeleted'), label: tk('reteff.head.label', { policy: word, set: tk('reteff.setSuffix', { set }) }) };
    default:
      return { value: set, label: tk('reteff.head.label', { policy: word, set: '' }) };
  }
}

/** What one copy of the topic weighs: the biggest replica of each partition added up; the sum of the replicas over their number when the partitions are not given. */
export function oneCopy(r: EffectiveRetention | undefined, onDisk: number | undefined, replication: number): number | undefined {
  const sizes = r?.partitions.filter((p) => p.size >= 0 && p.reason !== 'no_size') ?? [];
  if (sizes.length && r && sizes.length === r.partitions.length) return sizes.reduce((a, p) => a + p.size, 0);
  return onDisk !== undefined && replication > 0 ? Math.round(onDisk / replication) : undefined;
}

type ListRetentionRow = { retention_by?: RetentionVerdict; retention_set_ms?: number; retention_kept_ms?: number };

/** « 7 j réglés → »: the time that is set, in front of what the topic really keeps; empty when there is none. */
const setHead = (r: ListRetentionRow): string => (r.retention_set_ms !== undefined ? `${tk('reteff.list.set', { set: configDuration(r.retention_set_ms) })} → ` : '');

/** The retention of a row of the list: the time set, how long a message really stays, and what decides. */
export function listRetention(r: ListRetentionRow): string {
  if (!r.retention_by || r.retention_by === 'unknown') return '—';
  const head = setHead(r);
  // A duration that the server did not give is not written as a dangling « · taille »: the verdict alone is.
  const kept = r.retention_kept_ms !== undefined ? approx(r.retention_kept_ms) : '';
  if (!kept && (r.retention_by === 'size' || r.retention_by === 'time' || r.retention_by === 'size_soon')) return tk(`reteff.verdict.${r.retention_by}`);
  return tk(`reteff.list.${r.retention_by}`, { head, kept }).trim();
}

/** The same in the bubble of a block: « 7 j réglés → ≈ 2 j 12 h réels (taille) ». */
export function bubbleRetention(r: ListRetentionRow): string {
  if (!r.retention_by || r.retention_by === 'unknown') return '—';
  const head = setHead(r);
  const kept = r.retention_kept_ms !== undefined ? approx(r.retention_kept_ms) : '';
  if (!kept && (r.retention_by === 'size' || r.retention_by === 'time' || r.retention_by === 'size_soon')) return tk(`reteff.verdict.${r.retention_by}`);
  return tk(`reteff.bubble.${r.retention_by}`, { head, kept }).trim();
}

/** The fill of the fullest partition of a row, in percent (the bar is drawn to 100 % at most). */
export const listFill = (r: { retention_fill?: number }): string => (r.retention_fill === undefined ? '' : percent(r.retention_fill));

/** The highest fill, in the bubble of a block: « 101 % au plus ». */
export const bubbleFill = (r: { retention_fill?: number }): string => (r.retention_fill === undefined ? '' : tk('reteff.bubble.fill', { pct: percent(r.retention_fill) }));

/** How near the mean size of a message is to max.message.bytes, in percent. */
export const nearMaxPercent = (r: { mean_size?: number; max_message_bytes?: number }): number | undefined =>
  r.mean_size !== undefined && r.max_message_bytes ? Math.round((r.mean_size / r.max_message_bytes) * 100) : undefined;
