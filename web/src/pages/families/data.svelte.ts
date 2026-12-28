// The reading of the Families screen: every family that the filters keep, at the pace of the collection, and their size over 24 h.
import { untrack } from 'svelte';
import { api, type Family, type ListQuery } from '../../lib/api';
import type { OrgHeatRow } from '../../lib/api/flow';
import { Poll } from '../../lib/poll.svelte';
import type { Period } from '../topics/data.svelte';
import { periodColumns } from '../../lib/period';
import type { TimeAxisKind, TimeHeat } from '../topics/time';

/** All of them: the map is of the whole cluster. */
const EVERY = 1000;
const SIZE_EVERY_MS = 60_000;
const DAY_MS = 86_400_000;

export interface FamiliesSource {
  cluster: string;
  at: number | undefined;
  query: Omit<ListQuery, 'limit' | 'offset'>;
  /** The readings of the view in time; null when it is not shown. */
  time: { bys: (TimeAxisKind | 'growth')[]; win: string | null } | null;
  /** What the curve of each basin counts over 24 h; null when the drawing is not shown. */
  curves: 'produced' | 'read' | 'lag' | null;
}

export class FamiliesData {
  poll = new Poll();
  /** When the page shown was read (ms). */
  readAt = $state(0);
  sizePoll = new Poll();
  #got = $state.raw<{ key: string; families: Family[]; groups: number; total: number } | null>(null);
  #size = $state.raw<{ key: string; rows: OrgHeatRow[] } | null>(null);
  heatPoll = new Poll();
  #heat = $state.raw<{ key: string; rows: (OrgHeatRow & { from: number; step: number })[] } | null>(null);
  #curved!: () => string;
  timePoll = new Poll();
  #time = $state.raw<{ key: string; heat: TimeHeat; period: Period } | null>(null);
  #key!: () => string;
  #timed!: () => string;

  /** The last reading of this cluster at this date; null until there is one. */
  get page() {
    return this.#of(this.#key());
  }

  /** The bytes of each family over 24 h; empty until they are read. */
  get size(): OrgHeatRow[] {
    return this.#size?.key === this.#key() ? this.#size.rows : [];
  }

  /** The curves asked for now, by family; empty until they are read. */
  get curves(): Map<string, OrgHeatRow & { from: number; step: number }> {
    return new Map(this.#heat?.key === this.#curved() ? this.#heat.rows.map((r) => [r.name, r]) : []);
  }

  /** The readings of the period asked for now; nothing until they are there. */
  get time(): { heat: TimeHeat; period: Period | null } {
    return this.#time?.key === this.#timed() ? this.#time : { heat: {}, period: null };
  }

  // A method: in a constructor, the compiler reads a private state field without following it.
  #of(key: string) {
    return this.#got?.key === key ? this.#got : null;
  }

  constructor(source: FamiliesSource) {
    const key = $derived(`${source.cluster}|${source.at}`);
    this.#key = () => key;
    const timed = $derived(`${key}|${JSON.stringify([source.time, source.query])}`);
    this.#timed = () => timed;
    $effect(() => {
      const [c, d, time, { q, team, tag }, k] = [source.cluster, source.at, source.time, source.query, timed];
      if (!time) return;
      return untrack(() => {
        this.timePoll.start(
          async (signal) => {
            const to = d ?? Date.now();
            const { cols, step } = periodColumns(time.win);
            const got = await Promise.all(time.bys.map((by) => api.orgHeat(c, { of: 'families', by, rate_ref: by === 'lag' ? false : undefined, cols, rows: 200, from: to - cols * step * 1000, to, q, team, tag }, d, signal)));
            if (signal.aborted) return;
            const heat: TimeHeat = Object.fromEntries(got.map((g, i) => [time.bys[i], new Map(g.rows.map((r) => [r.name, r]))]));
            this.#time = { key: k, heat, period: { from: got[0].from, now: got[0].from + got[0].step * got[0].cols, computed: got[0].computed_at } };
          },
          d === undefined,
          SIZE_EVERY_MS,
        );
        return () => this.timePoll.stop();
      });
    });
    const curved = $derived(`${key}|${source.curves}|${JSON.stringify(source.query)}`);
    this.#curved = () => curved;
    $effect(() => {
      const [c, d, by, { q, team, tag }, k] = [source.cluster, source.at, source.curves, source.query, curved];
      if (!by) return;
      return untrack(() => {
        this.heatPoll.start(
          async (signal) => {
            const to = d ?? Date.now();
            const got = await api.orgHeat(c, { of: 'families', by, rate_ref: by === 'lag' ? false : undefined, cols: 96, rows: 200, from: to - DAY_MS, to, q, team, tag }, d, signal);
            if (!signal.aborted) this.#heat = { key: k, rows: got.rows.map((r) => ({ ...r, from: got.from, step: got.step })) };
          },
          d === undefined,
          SIZE_EVERY_MS,
        );
        return () => this.heatPoll.stop();
      });
    });
    $effect.pre(() => {
      void key;
      untrack(() => this.poll.reset());
    });
    $effect(() => {
      const [c, d, k, query] = [source.cluster, source.at, key, source.query];
      untrack(() =>
        this.poll.start(async (signal) => {
          const got = await api.families(c, { ...query, at: d, limit: EVERY, offset: 0 }, signal);
          if (signal.aborted) return;
          this.#got = { key: k, families: got.items ?? [], groups: got.groups, total: got.total };
          this.readAt = Date.now();
        }, d === undefined),
      );
      return () => this.poll.stop();
    });
    $effect(() => {
      const [c, d, k, { q, team, tag }] = [source.cluster, source.at, key, source.query];
      return untrack(() => {
        this.sizePoll.start(
          async (signal) => {
            const to = d ?? Date.now();
            const got = await api.orgHeat(c, { of: 'families', by: 'size', cols: 96, rows: 200, from: to - DAY_MS, to, q, team, tag }, d, signal);
            if (!signal.aborted) this.#size = { key: k, rows: got.rows };
          },
          d === undefined,
          SIZE_EVERY_MS,
        );
        return () => this.sizePoll.stop();
      });
    });
  }
}
