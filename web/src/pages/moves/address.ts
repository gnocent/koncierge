// The address of the Reassignments screen, and the translation of the old ones. Pure: no DOM, no router, no clock.

export type Axis = 'running' | 'past';
export type View = 'draw' | 'time' | 'table';
export type Lu = { kind: 'broker'; id: number } | { kind: 'machine'; host: string } | { kind: 'part'; topic: string; partition: number };

export interface Address {
  axis: Axis;
  view: View;
  job: number | null;
  /** What is read in the side panel; null: the screen chooses. */
  lu: Lu | null;
  /** The filters of the table. */
  state: string | null;
  error: string | null;
  offset: number;
}

export function parseLu(v: string | null): Lu | null {
  const broker = /^broker:(\d+)$/.exec(v ?? '');
  if (broker) return { kind: 'broker', id: Number(broker[1]) };
  const machine = /^machine:(.+)$/.exec(v ?? '');
  if (machine) return { kind: 'machine', host: machine[1] };
  const part = /^part:(.+)\/(\d+)$/.exec(v ?? '');
  return part ? { kind: 'part', topic: part[1], partition: Number(part[2]) } : null;
}

export function luParam(lu: Lu | null): string | null {
  if (!lu) return null;
  if (lu.kind === 'broker') return `broker:${lu.id}`;
  return lu.kind === 'machine' ? `machine:${lu.host}` : `part:${lu.topic}/${lu.partition}`;
}

const whole = (v: string | null) => (/^\d+$/.test(v ?? '') ? Number(v) : null);

export function readAddress(q: URLSearchParams): Address {
  const view = q.get('view');
  return {
    axis: q.get('by') === 'past' ? 'past' : 'running',
    view: view === 'time' || view === 'table' ? view : 'draw',
    job: whole(q.get('job')),
    lu: parseLu(q.get('lu')),
    state: q.get('state'),
    error: q.get('error'),
    offset: whole(q.get('offset')) ?? 0,
  };
}

/** The view in time of a job: `as=time`, which leaves `view=time` to what linked here before. */
export const asTime = (q: URLSearchParams) => q.get('as') === 'time' || q.get('view') === 'time';

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  const out: Record<string, string | null> = {};
  const view = q.get('view');
  if (view === 'list') out.view = 'table';
  if (view === 'flow') out.view = null;
  if (q.has('as') && q.get('as') !== 'time') out.as = null;
  if (q.get('as') === 'table') Object.assign(out, { by: 'past', view: 'table' });
  if (q.has('brokers')) out.brokers = null;
  if (q.get('brokers') === 'table' && view === null) out.view = 'table';
  if (q.has('layer')) out.layer = null;
  return Object.keys(out).length ? out : null;
}

/**
 * What the past axis shows: the jobs in time, the jobs as a table, or the job opened. Only an opened job has its drawing and
 * the table of its partitions: stacked under the jobs, they would not hold on the screen.
 */
export function pastPane(view: View, opened: boolean): 'time' | 'table' | 'job' {
  if (!opened) return view === 'table' ? 'table' : 'time';
  return view === 'time' ? 'time' : 'job';
}
