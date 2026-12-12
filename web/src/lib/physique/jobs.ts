// v34 P4a r3: the indicators of the reassignments, as a pure function of the list of the jobs (no clock, no store). The text comes through `say`
// and the figures through `fmt` (the page gives `t`/`tnk` and its own formats); the keys, prefix `phys.moves.ind.`, are in `lib/i18n/physique.ts`.
// A job that is over counts for nothing: the strip speaks of what is left to do.
import type { MoveJob, MoveItemState } from '../api';
import type { Niveau } from '../frame.svelte';
import type { Say } from './state';

export type JobIndicatorId = 'running' | 'left' | 'bytes' | 'rate' | 'end' | 'cap';

export interface JobIndicator {
  id: JobIndicatorId;
  valeur: string;
  libelle: string;
  niveau: Niveau;
  /** The share done, or held, from 0 to 1: the page draws it as a bar. None when there is nothing to measure. */
  part?: number;
  detail?: string;
  bulle?: string;
}

export interface JobFacts {
  indicators: JobIndicator[];
  /** The job the links go to: the first that moves, else the first that is not over. */
  focus?: number;
}

/** How the page writes a figure: a count, a size in bytes, a rate in bytes per second, the hour of a date in ms. */
export interface JobFormat {
  count: (n: number) => string;
  bytes: (n: number) => string;
  rate: (n: number) => string;
  clock: (ms: number) => string;
}

const DASH = '—';
const ALL: MoveItemState[] = ['pending', 'moving', 'done', 'failed', 'cancelled'];
// The same rule as `jobActive` (lib/actions.ts), written here so that the file imports no store.
const active = (j: MoveJob) => j.state !== 'done' && j.state !== 'cancelled';
const sum = (l: number[]) => l.reduce((a, b) => a + b, 0);
const share = (done: number, total: number) => (total > 0 ? Math.min(1, Math.max(0, done / total)) : undefined);
const bad = (stalled: boolean, warn: boolean): Niveau => (stalled ? 'bad' : warn ? 'warn' : 'ok');

export function jobIndicators(jobs: MoveJob[], say: Say, fmt: JobFormat): JobFacts {
  const live = jobs.filter(active);
  const label = (id: JobIndicatorId) => say(`phys.moves.ind.${id}`);
  if (!live.length) {
    const none = (id: JobIndicatorId, valeur = DASH): JobIndicator => ({ id, valeur, libelle: label(id), niveau: 'mute' });
    return { indicators: [none('running', say('phys.moves.ind.none')), none('left'), none('bytes'), none('rate'), none('end'), none('cap')] };
  }

  const paused = live.filter((j) => j.state === 'paused').length;
  const stalled = live.some((j) => j.eta?.state === 'stalled');
  const failed = sum(live.map((j) => j.counts.failed ?? 0));
  const count = (s: MoveItemState) => sum(live.map((j) => (j.counts[s] ?? 0) + (s === 'done' ? (j.elections?.done ?? 0) : 0)));
  const size = (s: MoveItemState) => sum(live.map((j) => j.bytes[s] ?? 0));
  const left = count('pending') + count('moving');
  const bytesLeft = size('pending') + size('moving');
  const trouble = failed > 0;

  // The jobs whose speed is measured now: a pause or a stall has no speed to say.
  const measured = live.filter((j) => j.eta?.state === 'running');
  const real = sum(measured.map((j) => j.eta?.rate ?? 0));
  const room = sum(measured.map((j) => j.rate * (j.eta?.receivers ?? 0)));
  const held = room > 0 ? Math.min(1, real / room) : undefined;
  const ends = live.map((j) => j.eta?.end_ms).filter((e): e is number => e !== undefined);
  const odd = live.some((j) => j.eta?.state === 'partial' || j.eta?.state === 'interrupted');
  const caps = live.filter((j) => j.state !== 'paused' && j.kind !== 'placement.leaders' && j.rate > 0).map((j) => j.rate);

  const bytesPart = share(size('done'), sum(ALL.map(size)));
  const indicators: JobIndicator[] = [
    {
      id: 'running',
      valeur: fmt.count(live.length),
      libelle: label('running'),
      niveau: bad(stalled, paused > 0 || trouble),
      part: share(live.length - paused, live.length),
      detail: paused ? say('phys.moves.ind.paused', { n: paused }, paused) : undefined,
    },
    { id: 'left', valeur: fmt.count(left), libelle: label('left'), niveau: bad(stalled, trouble), part: share(count('done'), sum(ALL.map(count))) },
    { id: 'bytes', valeur: fmt.bytes(bytesLeft), libelle: label('bytes'), niveau: bad(stalled, trouble), part: bytesPart },
    measured.length
      ? { id: 'rate', valeur: fmt.rate(real), libelle: label('rate'), niveau: bad(stalled, false), part: held, bulle: say('phys.moves.ind.rateHelp') }
      : { id: 'rate', valeur: DASH, libelle: label('rate'), niveau: stalled ? 'bad' : 'mute' },
    ends.length
      ? { id: 'end', valeur: fmt.clock(Math.max(...ends)), libelle: label('end'), niveau: bad(stalled, odd), part: bytesPart, bulle: say('phys.moves.ind.endHelp') }
      : { id: 'end', valeur: DASH, libelle: label('end'), niveau: stalled ? 'bad' : 'mute' },
    caps.length
      ? { id: 'cap', valeur: fmt.rate(Math.max(...caps)), libelle: label('cap'), niveau: 'ok', part: held }
      : { id: 'cap', valeur: DASH, libelle: label('cap'), niveau: 'mute' },
  ];
  const moving = live.find((j) => j.state !== 'paused') ?? live[0];
  return { indicators, focus: moving.id };
}

// v34 P4a r5: the jobs on a time axis. The period and the clock come in as arguments (`to` is the present when the page looks at it): the function reads no clock.
export interface TimelineRow {
  id: number;
  kind: string;
  target: string;
  request?: MoveJob['request'];
  state: MoveJob['state'];
  niveau: Niveau;
  /** The start and the end of the job in ms; a job that is not over runs up to `to`. They may lie outside the period: the drawing clips them. */
  start: number;
  end: number;
  running: boolean;
  /** The share done, elections included, from 0 to 1; none when the job holds no partition. */
  part?: number;
}

export interface Timeline {
  rows: TimelineRow[];
  /** The jobs that ended before the period began. */
  before: number;
}

const rowLevel = (j: MoveJob): Niveau => {
  if (!active(j)) return 'mute';
  if (j.eta?.state === 'stalled') return 'bad';
  return j.state === 'paused' || j.state === 'cancelling' || (j.counts.failed ?? 0) > 0 ? 'warn' : 'ok';
};

/** The jobs that touch the period [from, to], the most recent start first; the ones that ended before it are only counted. */
export function jobsTimeline(jobs: MoveJob[], from: number, to: number): Timeline {
  let before = 0;
  const rows: TimelineRow[] = [];
  for (const j of jobs) {
    const running = active(j);
    const end = running ? to : (j.ended ?? j.updated);
    if (end < from) {
      before++;
      continue;
    }
    if (j.created > to) continue;
    const total = sum(ALL.map((s) => (j.counts[s] ?? 0) + (s === 'done' ? (j.elections?.done ?? 0) : 0)));
    const done = (j.counts.done ?? 0) + (j.elections?.done ?? 0);
    rows.push({ id: j.id, kind: j.kind, target: j.target, request: j.request, state: j.state, niveau: rowLevel(j), start: j.created, end: Math.max(end, j.created), running, part: share(done, total) });
  }
  rows.sort((a, b) => b.start - a.start || b.id - a.id);
  return { rows, before };
}
