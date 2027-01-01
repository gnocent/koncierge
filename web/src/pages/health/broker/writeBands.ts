// The three bands under the path of a write, on one scale of time: the duration of a write step by step, the threads, the batches. Pure geometry
// and figures. A series that is not measured is a hole, never 0.
import type { Grid } from '../../../lib/api/flow.ts';
import type { WriteBroker, WriteStep } from '../../../lib/api/writes.ts';
import { writeLines, WRITE_METRICS, sinceColumn, type WriteLines } from '../../place/map/writeTime.ts';
import { on, type Cells, type Span } from './lanes.ts';
import { scaleOf } from './writePath.ts';

/** The series of the bands, besides the steps of a write. */
export const BAND_METRICS = [...WRITE_METRICS, 'request_handler_idle', 'network_idle', 'produce_requests'] as const;
const STEPS: readonly WriteStep[] = ['queue', 'leader', 'copies', 'response'];
const busy = (idle: Cells): Cells => idle.map((v) => (v === null ? null : Math.min(1, Math.max(0, 1 - v))));
const some = (c: Cells) => c.some((v) => v !== null);

export interface BandsModel {
  lines: WriteLines;
  steps: boolean;
  requests: Cells;
  network: Cells;
  threads: boolean;
  lots: Cells;
  /** The most batches a second, with a little room over it. */
  lotsMax: number;
  /** ms that the height of the first band stands for. */
  scale: number;
  /** The column where it began to be slow, when it is slow and the beginning is in the period. */
  since: number | null;
}

/** `grid`: the series of the broker (`broker_metric`, keys `id|metric`); `span`: the columns of the screen; `live`: the period ends now. */
export function bandsOf(grid: Grid | null, b: WriteBroker, span: Span, live = false): BandsModel {
  const cells = (k: string) => on(grid, `${b.id}|${k}`, span, live);
  // The grid of the steps on the columns of the screen, in the shape that the physical view reads.
  const fake = { from: 0, step: 0, cols: span.n, rows: WRITE_METRICS.map((k) => ({ key: `${b.id}|${k}`, cells: cells(k) })) } as unknown as Grid;
  const lines = writeLines(b.id, fake, null, span.n);
  const requests = busy(cells('request_handler_idle'));
  const network = busy(cells('network_idle'));
  const lots = cells('produce_requests');
  const own = STEPS.reduce((a, s) => a + (b.steps?.[s] ?? 0), 0);
  const slow = b.state === 'slow';
  return {
    lines,
    steps: lines.cols.some((c) => c !== null),
    requests,
    network,
    threads: some(requests) || some(network),
    lots,
    lotsMax: Math.max(0, ...lots.map((v) => v ?? 0)) * 1.08,
    scale: scaleOf(Math.max(b.mean_ms ?? 0, own, ...lines.cols.map((c) => c?.total ?? 0))),
    since: slow ? sinceColumn(b.since, { from: span.from / 1000, step: span.step / 1000, n: span.n }) : null,
  };
}
