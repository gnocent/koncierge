// The model of the line of identity and of the band of five tiles of the first view of a consumer group. Pure: types only, no wording
// (the components say it), no clock, no network. A figure that is not known is null, never 0; a tile with nothing to show is null.
import type { Balance, BalanceState, CatchUp, GroupDetail } from './api';
import type { Serie } from './flowSummary';
import type { GroupSummaryFigures } from './groupSummary';

export type Tone = '' | 'ok' | 'warn' | 'bad';

export interface GroupBandInput {
  group: GroupDetail;
  /** `groupFigures(...)` of the page. */
  figures: GroupSummaryFigures;
  /** The page's `catchup`: the state of the view and its tone (the health, as the page settles it). */
  catchup?: { view: { state: CatchUp['state'] }; tone: string } | null;
  /** The page's `retention` (the view of `retentionView`); absent for a group with nothing waiting and in a view at a date. */
  retention?: { main: string; sub: string; note: string; tone: '' | 'warn' | 'bad' } | null;
}

export interface LoadTile { tone: Tone; rate: number | null; partitions: number | null }
export interface FlowTile { tone: Tone; produced: number | null; read: number | null; /** produced - read, msg/s: positive, the lag rises. */ gap: number | null }
export interface Peak { /** Of the window of the series: seconds for the delay, messages for the lag. */ value: number; unit: 'seconds' | 'messages'; /** Index of the column; the page dates it from the series. */ column: number }
export interface LagTile {
  tone: Tone;
  seconds: number | null;
  /** Where the rate the delay is converted at comes from (`usual` or `mean`). */
  ref: { source: 'usual' | 'mean' } | null;
  messages: number | null;
  beyond: boolean;
  peak: Peak | null;
  catchup: { state: CatchUp['state']; etaMs: number | null } | null;
}
export interface SizeTile { tone: Tone; margin: { main: string; sub: string; note: string }; /** Topics the retention caught or is about to. */ atRisk: number }
export type BalanceCode = 'balanced' | 'unbalanced' | 'idle' | 'unmeasured' | 'not_applicable';
export interface BalanceTile {
  tone: Tone;
  code: BalanceCode;
  /** msg/s of the least and of the most loaded member, when every rate is known. */
  min: number | null;
  max: number | null;
  worstX: number | null;
  /** Partitions held by no member; null when it cannot be told. */
  orphans: number | null;
}
export interface Identity {
  state: string;
  /** The kind of group as the head of the page names it (`type`: classic, consumer, share, streams), else `protocol_type`; the assignor (`protocol`); null when Kafka does not tell. */
  protocol: string | null;
  assignor: string | null;
  manual: boolean;
  /** Null for a group that assigns its partitions itself. */
  members: number | null;
  /** Distinct `client_host` among the members; null with no member list. */
  machines: number | null;
  topics: number | null;
  partitions: number | null;
  coordinator: { id: number; rack: string | null; unreachable: boolean } | null;
  team: string | null;
  /** The epoch of a group of the consumer protocol (Kafka 4.x); left out for the others and when the broker does not tell it. */
  epoch?: number;
}
export interface GroupBand { load: LoadTile; flow: FlowTile | null; lag: LagTile | null; size: SizeTile | null; balance: BalanceTile | null; identity: Identity }

const fin = (v: number | undefined | null): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);
const tones = new Set(['ok', 'warn', 'bad']);

/** The highest known cell of a series and its column; null when none is known. */
function peakOf(s: Serie | undefined, unit: Peak['unit']): Peak | null {
  let best: Peak | null = null;
  s?.cells.forEach((c, i) => {
    if (c !== null && Number.isFinite(c) && (best === null || c > best.value)) best = { value: c, unit, column: i };
  });
  return best;
}

export function identityOf(g: GroupDetail): Identity {
  const s = g.summary;
  const manual = s.coordination === 'manual';
  const list = g.group.members;
  const co = g.roles?.coordinator;
  return {
    state: s.state,
    protocol: s.type ?? s.protocol_type ?? null,
    assignor: s.protocol ?? null,
    manual,
    members: manual ? null : (list ?? []).length,
    machines: list ? new Set(list.map((m) => m.client_host)).size : null,
    topics: s.topics ? s.topics.length : null,
    partitions: s.partitions ?? fin(g.positions_total),
    coordinator: co ? { id: co.id, rack: co.rack ?? null, unreachable: !!co.unreachable } : s.coordinator !== undefined ? { id: s.coordinator, rack: s.coordinator_rack ?? null, unreachable: !!s.coordinator_unreachable } : null,
    team: s.team ?? null,
    ...(g.group.type === 'consumer' && fin(g.group.epoch) !== null ? { epoch: g.group.epoch } : {}),
  };
}

function balanceTile(g: GroupDetail, f: GroupSummaryFigures): BalanceTile | null {
  const b: Balance | undefined = g.balance;
  if (!b) return null;
  const manual = g.summary.coordination === 'manual';
  const state: BalanceState = manual ? 'not_applicable' : b.state;
  const code: BalanceCode = state === 'balanced' || state === 'unbalanced' || state === 'idle' || state === 'unmeasured' ? state : 'not_applicable';
  const members = b.members ?? [];
  const rates = members.map((m) => m.rate);
  const measured = code !== 'not_applicable' && code !== 'unmeasured' && rates.length > 0 && rates.every((r): r is number => typeof r === 'number');
  return {
    tone: code === 'balanced' ? 'ok' : code === 'unbalanced' || code === 'idle' ? 'warn' : '',
    code,
    min: measured ? Math.min(...(rates as number[])) : null,
    max: measured ? Math.max(...(rates as number[])) : null,
    worstX: code === 'not_applicable' ? null : fin(b.worst_x),
    orphans: f.orphans ?? null,
  };
}

/** Column by column, the rate of the member that reads the most over the one that reads the least; null with fewer than two known values or a least reader at 0. */
export function spreadCells(rows: (number | null)[][]): (number | null)[] {
  const cols = Math.max(0, ...rows.map((r) => r.length));
  return Array.from({ length: cols }, (_, c) => {
    const known = rows.map((r) => r[c]).filter((v): v is number => v !== null && v !== undefined);
    if (known.length < 2) return null;
    const min = Math.min(...known);
    return min > 0 ? Math.max(...known) / min : null;
  });
}

export function groupBand(i: GroupBandInput): GroupBand {
  const { group: g, figures: f } = i;
  const read = f.read ? fin(f.read.rate) : null;
  const produced = f.produced ? fin(f.produced.rate) : null;

  const load: LoadTile = { tone: '', rate: read, partitions: g.summary.partitions ?? fin(g.positions_total) };

  // Entering and leaving: what is written into its topics against what it reads. No tone: the colour of the lag is carried by the lag tile.
  const flow: FlowTile | null = read === null && produced === null ? null : {
    tone: '',
    produced, read, gap: read !== null && produced !== null ? produced - read : null,
  };

  // Lag. Tone: the health the page settles for the catch-up; without it, ok when nothing lags.
  const messages = fin(f.lag);
  const c = g.summary.catchup;
  const tone: Tone = i.catchup && tones.has(i.catchup.tone) ? (i.catchup.tone as Tone) : messages === 0 && !f.beyond ? 'ok' : '';
  const lag: LagTile | null = messages === null && !f.delay && !i.catchup ? null : {
    tone,
    seconds: f.delay ? f.delay.secs : null,
    ref: f.delay ? { source: f.delay.ref.source } : null,
    messages,
    beyond: f.beyond,
    peak: f.delaySerie ? peakOf(f.delaySerie, 'seconds') : peakOf(f.lagSerie, 'messages'),
    catchup: i.catchup ? { state: i.catchup.view.state, etaMs: fin(c?.eta_ms) } : null,
  };

  const size: SizeTile | null = i.retention
    ? { tone: i.retention.tone, margin: { main: i.retention.main, sub: i.retention.sub, note: i.retention.note }, atRisk: (g.readings ?? []).filter((r) => r.retention_risk).length }
    : null;

  return { load, flow, lag, size, balance: balanceTile(g, f), identity: identityOf(g) };
}
