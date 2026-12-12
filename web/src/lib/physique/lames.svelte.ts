// v34 P1 a11: the reading of the mini-curves of the blades that are on screen. A tile tells when it enters or leaves the screen; the blades that are
// visible and not yet read go out in one `grid` per group of keys, after a short wait that gathers those that appear together. A tile outside
// the screen asks nothing and draws nothing. The view is the cluster, the date `at` and the window `win` (rules 16 and 17): another view, another reader.
import { api } from '../api';
import { periodColumns } from '../period';
import { CURVE_KIND, curveReads, curvesByBroker, missing } from './series';

const GATHER_MS = 80;

export class Lames {
  /** By broker: its cells, or null (no series, no curve). Absent: not read yet. */
  curves = $state(new Map<number, (number | null)[] | null>());
  from = $state(0);
  step = $state(0);
  private seen = new Set<number>();
  private asked = new Set<number>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private gone = new AbortController();

  constructor(
    private cluster: string,
    private at: number | undefined,
    private win: string | null | undefined,
  ) {}

  show(id: number) {
    this.seen.add(id);
    if (this.curves.has(id) || this.asked.has(id) || this.timer !== undefined) return;
    this.timer = setTimeout(() => void this.read(), GATHER_MS);
  }

  hide(id: number) {
    this.seen.delete(id);
  }

  stop() {
    clearTimeout(this.timer);
    this.gone.abort();
  }

  private async read() {
    this.timer = undefined;
    const ask = missing(this.seen, { has: (id) => this.curves.has(id) || this.asked.has(id) });
    if (!ask.length) return;
    for (const id of ask) this.asked.add(id);
    const { cols, step } = periodColumns(this.win);
    const to = this.at ?? Date.now();
    const rows: { key: string; cells: (number | null)[] }[] = [];
    let from = 0;
    let readStep = step;
    for (const keys of curveReads(ask)) {
      const g = await api.grid(this.cluster, CURVE_KIND, { keys }, to - cols * step * 1000, to, cols, this.at, this.gone.signal).catch(() => null);
      if (!g) continue;
      from = g.from;
      readStep = g.step;
      rows.push(...g.rows);
    }
    for (const id of ask) this.asked.delete(id);
    if (this.gone.signal.aborted) return;
    // A read that failed leaves its blades unanswered: they are asked again when they come back on screen.
    const answered = curvesByBroker(ask, rows);
    if (from) {
      this.from = from;
      this.step = readStep;
      const next = new Map(this.curves);
      for (const [id, cells] of answered) next.set(id, cells);
      this.curves = next;
    }
  }
}

let current: { key: string; lames: Lames } | undefined;

/** The reader shared by the tiles of one view; a tile of another view replaces it. */
export function lamesFor(cluster: string, at: number | undefined, win: string | null | undefined): Lames {
  const key = `${cluster}|${at ?? ''}|${win ?? ''}`;
  if (current?.key !== key) {
    current?.lames.stop();
    current = { key, lames: new Lames(cluster, at, win) };
  }
  return current.lames;
}
