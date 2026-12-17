// The model of the band of five tiles and of the line of identity of the first view of a topic. Pure: types only from the api, no
// wording (the components say it), no clock. A figure that is not known is null, never 0; a tile with nothing to show is null.
import type { EffectiveRetention, TopicRow } from './api/topics';
import type { Partitions, TopicFil } from './topicFil.ts';

export type Tone = '' | 'ok' | 'warn' | 'bad';

export interface BandInput {
  /** `TopicDetail.summary`. */
  summary: TopicRow;
  /** `TopicDetail.retention`: live only. */
  retention?: EffectiveRetention | null;
  /** Bytes of one copy (`oneCopy` of the retention model), when known. */
  oneCopyBytes?: number | null;
  fil: TopicFil;
  parts: Partitions;
  /** A past date is shown: nothing usual, nothing live. */
  past?: boolean;
  /** At a past date: the cells of `topic_est` (bytes produced per second, one per column, null where not measured) around it. */
  estBytes?: (number | null)[] | null;
}

export interface LoadTile { tone: Tone; rate: number | null; bytesRate: number | null; /** Rate over the usual (1 = as usual); null when the usual is not known or a past date is shown. */ vsUsual: number | null }
export interface FlowTile { tone: Tone; produced: number | null; read: number | null; reader: string | null }
export interface LagTile { tone: Tone; worst: { group: string; seconds: number | null; messages: number | null } | null; upToDate: number; readers: number }
export interface SizeTile {
  tone: Tone;
  copyBytes: number | null;
  messages: number | null;
  /** The limits as set; null when not known. `noSizeLimit` / `noTimeLimit`: Kafka says -1. */
  limitMs: number | null;
  limitBytes: number | null;
  noSizeLimit: boolean;
  noTimeLimit: boolean;
  /** Fill of retention.bytes on the fullest partition (1 = the limit); null when not known. */
  fill: number | null;
}
export interface BalanceTile { tone: Tone; heavy: number[]; total: number; share: number | null; skew: number; heaviest: number | null }
export interface Identity { partitions: number; replication: number; minIsr: number; retentionMs: number | null; readers: number; team: string | null }
export interface Band { load: LoadTile; flow: FlowTile | null; lag: LagTile | null; size: SizeTile; balance: BalanceTile | null; identity: Identity }

const fin = (v: number | undefined | null): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);
/** The last valued cell of a series; null when there is none (an unknown figure is never a 0). */
const lastValued = (cells: (number | null)[] | null | undefined): number | null => {
  for (let c = (cells?.length ?? 0) - 1; c >= 0; c--) { const v = fin(cells![c]); if (v !== null) return v; }
  return null;
};
const limit = (v: number | undefined): number | null => (v === undefined || v < 0 ? null : v);

/** The line of identity of a topic: the one figure set the Activité band and the Description share. `readers`: how many readers are known. */
export function identityOf(s: TopicRow, ret: EffectiveRetention | null | undefined, past: boolean, readers: number): Identity {
  const setMs = ret?.set_ms ?? s.retention_set_ms;
  return { partitions: s.partitions, replication: s.replication, minIsr: s.min_isr, retentionMs: past ? null : limit(setMs), readers: s.readers ?? readers, team: s.team ?? null };
}

export function topicBand(i: BandInput): Band {
  const { summary: s, retention: ret, fil, parts } = i;
  const sel = fil.readers.find((r) => r.group === fil.selected) ?? null;
  const live = (() => { for (let c = fil.produced.length - 1; c >= 0; c--) if (fil.produced[c] !== null) return fil.produced[c]; return null; })();
  const produced = fin(s.rate) ?? live;

  // Load. Tone: warn at 2 times the usual or more, or half of it or less; nothing is said without a usual.
  const usual = i.past ? null : fin(s.usual?.rate?.value);
  const vsUsual = usual !== null && usual > 0 && produced !== null ? produced / usual : null;
  const load: LoadTile = { tone: vsUsual !== null && (vsUsual >= 2 || vsUsual <= 0.5) ? 'warn' : '', rate: produced, bytesRate: i.past ? lastValued(i.estBytes) : fin(s.bytes_rate), vsUsual };

  // Entering and leaving: what is produced against what the followed reader reads, never the sum of the readers (each rereads it all).
  // Tone: no reader or nothing produced, ''; reads at 90 % of the production or more, ok; under half, warn.
  const read = sel ? sel.rateNow : null;
  const ratio = read !== null && produced !== null && produced > 0 ? read / produced : null;
  const flow: FlowTile | null = produced === null && !sel ? null : { tone: ratio === null ? '' : ratio >= 0.9 ? 'ok' : ratio < 0.5 ? 'warn' : '', produced, read, reader: sel?.group ?? null };

  // Lag: the first reader of the order is the gravest. Tone: bad when it reads nothing with a lag behind it or lags 15 min or more;
  // warn from 1 min; ok when nothing lags; '' otherwise (a lag in messages under a minute). No reader: no tile content.
  const first = fil.readers[0] ?? null;
  const behind = (r: { lagNow: number | null; lagSecondsNow: number | null }) => (r.lagNow ?? 0) > 0 || (r.lagSecondsNow ?? 0) > 0;
  let lag: LagTile | null = null;
  if (first) {
    const sec = first.lagSecondsNow, msg = first.lagNow, stuck = sec === null && (msg ?? 0) > 0;
    const worse = behind(first);
    lag = {
      tone: stuck || (sec ?? 0) >= 900 ? 'bad' : (sec ?? 0) >= 60 ? 'warn' : worse ? '' : 'ok',
      worst: worse ? { group: first.group, seconds: sec, messages: msg } : null,
      upToDate: fil.readers.filter((r) => !behind(r)).length,
      readers: fil.readers.length,
    };
  }

  // Size. Tone: bad when a partition fills its limit (fill 1), warn from 0.8.
  const fill = fin(ret?.fill_max ?? s.retention_fill);
  const setMs = ret?.set_ms ?? s.retention_set_ms;
  // A past date says nothing of the limit: it is the one in force now, not the one of that day.
  const past = i.past === true;
  const size: SizeTile = {
    tone: fill !== null && fill >= 1 ? 'bad' : fill !== null && fill >= 0.8 ? 'warn' : '',
    copyBytes: fin(i.oneCopyBytes), messages: i.past ? null : fin(s.messages_approx),
    limitMs: past ? null : limit(setMs), limitBytes: past ? null : limit(ret?.set_bytes),
    noSizeLimit: !past && ret?.set_bytes === -1, noTimeLimit: !past && setMs === -1, fill,
  };

  // Balance: the heaviest partition over the median; none with a single partition or no known median. Tone: ok when none stands out,
  // warn when some do. Never bad: an uneven spread is a thing to look at, not an incident.
  const balance: BalanceTile | null = parts.skew === null ? null : {
    tone: parts.heavy.length === 0 ? 'ok' : 'warn',
    heavy: parts.heavy, total: parts.total, share: parts.share, skew: parts.skew, heaviest: parts.rows[0]?.partition ?? null,
  };

  return {
    load, flow, lag, size, balance,
    identity: identityOf(s, ret, past, fil.readers.length),
  };
}
