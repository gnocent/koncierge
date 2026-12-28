// The restarts of a broker drawn from the same zero: away, then its copies catching up, then leading again. Pure: no Svelte, no DOM, no
// clock. A duration that is not measured stays absent: it draws nothing and enters no median.
import type { BrokerRuns, RunLine } from '../../../lib/api/home';
import { leftOf } from '../../../lib/brokerRuns.ts';
import type { Lu } from './address';

/** Each from the departure (ms); absent when not measured. */
export interface Spans {
  down?: number;
  sync?: number;
  lead?: number;
}
export interface Run extends Spans {
  line: RunLine;
  /** Not a clean stop: abrupt, or nobody knows. */
  bad: boolean;
}
export interface Past {
  /** The stop going on: what is measured of it so far. */
  now?: Spans & { phase: 'away' | 'catching'; since?: number; elapsed?: number };
  /** What the clean stops before let expect; absent when none is known. */
  expected?: Spans & { of: 'self' | 'others'; runs: number };
  /** One line each, the latest first. */
  named: Run[];
  /** In a long history, the clean stops drawn as thin lines and said by their medians. */
  rest?: { runs: Run[]; median: Spans };
  /** The end of the scale (ms), 0 when nothing is measured, and the step of its ticks. */
  max: number;
  step: number;
}

/** More restarts than this and the clean ones are drawn together. */
export const CROWD = 12;
const STEPS = [30, 60, 120, 300, 600, 1200, 1800, 3600, 7200, 14400, 43200, 86400].map((s) => s * 1000);

const since = (from: number | undefined, to: number | undefined) => (from === undefined || to === undefined || to < from ? undefined : to - from);
const run = (l: RunLine): Run => ({ line: l, bad: l.how !== 'clean', down: l.down_ms ?? since(l.left_at, l.back_at), sync: since(l.left_at, l.synced_at), lead: since(l.left_at, l.led_at) });

function median(values: (number | undefined)[]): number | undefined {
  const s = values.filter((v): v is number => v !== undefined).sort((a, b) => a - b);
  if (!s.length) return undefined;
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1]! + s[m]!) / 2;
}

/** Under three stops, a duration is what happened then, not what to expect of the next one. */
export const isHabit = (u: { runs: number } | undefined) => !!u && u.runs >= 3;

export function past(runs: BrokerRuns): Past {
  const n = runs.now;
  // The stop going on is said by `now`, not listed a second time.
  const open = n ? runs.items.findIndex((l) => l.left_at === n.left_at) : -1;
  const all = runs.items.filter((_, i) => i !== open).map(run);
  const crowd = all.length > CROWD;
  const clean = crowd ? all.filter((r) => !r.bad) : [];
  const named = crowd ? all.filter((r) => r.bad) : all;

  const u = runs.usual;
  const expected = u && { down: u.down_ms, sync: u.sync_ms, lead: u.lead_ms, of: u.of, runs: u.runs };
  const now = n && { phase: n.phase, since: n.left_at, elapsed: since(n.left_at, runs.at), down: since(n.left_at, n.back_at) };

  const spans: (Spans | undefined)[] = [...all, expected, now];
  const measured = spans.flatMap((r) => (r ? [r.down, r.sync, r.lead] : [])).concat(now?.elapsed);
  // Room to the right of what is expected.
  const max = Math.max(0, ...measured.filter((v): v is number => v !== undefined), (expected?.lead ?? 0) * 1.3);
  const step = STEPS.find((s) => max / s <= 7) ?? STEPS[STEPS.length - 1]!;
  return {
    now,
    expected,
    named,
    rest: clean.length ? { runs: clean, median: { down: median(clean.map((r) => r.down)), sync: median(clean.map((r) => r.sync)), lead: median(clean.map((r) => r.lead)) } } : undefined,
    max,
    step,
  };
}

/** 52 s, 2 min 40: the seconds tell two restarts apart; from ten minutes on, as `longer` writes every duration. */
export function took(ms: number, longer: (ms: number) => string): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  if (s < 600) return `${Math.floor(s / 60)} min${s % 60 ? ` ${String(s % 60).padStart(2, '0')}` : ''}`;
  return longer(ms);
}

/** The restart the address asks for; else, when `auto`, the one whose copies took more than three times what is expected. */
export function chosen(p: Past, lu: Lu | null, auto: boolean): Run | undefined {
  const all = [...p.named, ...(p.rest?.runs ?? [])];
  if (lu?.kind === 'run') return all.find((r) => leftOf(r.line) === lu.left);
  const usual = p.expected?.sync;
  if (!auto || usual === undefined) return undefined;
  const worst = all.reduce<Run | undefined>((a, r) => ((r.sync ?? 0) > (a?.sync ?? 0) ? r : a), undefined);
  return worst && worst.sync! > 3 * usual ? worst : undefined;
}

/** The server counts the usual catch-up and lead from the return; the drawing counts everything from the departure. */
export function fromDeparture(runs: BrokerRuns): BrokerRuns {
  const u = runs.usual;
  if (!u) return runs;
  const after = (ms: number | undefined) => (ms === undefined || u.down_ms === undefined ? undefined : u.down_ms + ms);
  return { ...runs, usual: { ...u, sync_ms: after(u.sync_ms), lead_ms: after(u.lead_ms) } };
}
