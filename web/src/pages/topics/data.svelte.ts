// The reading of the Topics screen: the short rows of every topic that the filters keep, with their summary, at the pace of the
// collection. The last reading stays while the next is read; it is cleared when the cluster or the date changes.
import { untrack } from 'svelte';
import { api, type ListQuery, type ShortTopicsPage } from '../../lib/api';
import type { Distribution, PartitioningView } from '../../lib/api/topics';
import type { OrgHeatRow } from '../../lib/api/flow';
import { periodColumns } from '../../lib/period';
import { Poll } from '../../lib/poll.svelte';
import { faultyCount } from './split';
import type { TimeAxisKind, TimeHeat } from './time';

/** The most the list serves in one answer: the map is of all the topics, or of the biggest of them, and says how many it leaves. */
const EVERY = 10_000;
/** The curves move by quarters of an hour. */
const CURVES_EVERY_MS = 60_000;
const COLUMNS = 96;
const DAY_MS = 86_400_000;

export interface TopicsSource {
  cluster: string;
  at: number | undefined;
  query: Omit<ListQuery, 'limit' | 'offset'>;
  /** What the curves at the foot of the tiles count; null: the tiles have none. */
  curves: 'produced' | 'read' | 'lag' | null;
  /** The readings of the view in time; null when it is not shown. */
  time: { of: 'topics' | 'families'; bys: (TimeAxisKind | 'growth')[]; win: string | null } | null;
  /** The partitioning is shown: what it judges, and the detail of the one topic at fault. */
  split: boolean;
}

/** The period read, in Unix seconds. */
export interface Period {
  from: number;
  now: number;
  /** When the first of the answers was made (ms): over 7 days and more the server keeps them. */
  computed?: number;
}

export interface SplitReading {
  view: PartitioningView;
  dist: Distribution | null;
  /** The most members a group that reads the topic has; undefined when not read. */
  members: number | undefined;
}

/** A row of heat with the columns it was read on, in Unix seconds. */
type HeatRow = OrgHeatRow & { from: number; step: number };

export class TopicsData {
  poll = new Poll();
  #got = $state.raw<{ key: string; asked: string; page: ShortTopicsPage } | null>(null);
  #page!: () => ShortTopicsPage | null;

  get page() {
    return this.#page();
  }

  /** Over 24 h, for each topic; `usual` comes with what is produced. */
  #heat = $state.raw<{ key: string; rows: HeatRow[] } | null>(null);
  heatPoll = new Poll();

  /** The rows of the curves asked for; empty until they are read. */
  heat(key: string): HeatRow[] {
    return this.#heat?.key === key ? this.#heat.rows : [];
  }

  #time = $state.raw<{ key: string; heat: TimeHeat; period: Period | null } | null>(null);
  timePoll = new Poll();

  timeKey(source: TopicsSource): string {
    return `${source.cluster}|${source.at}|${JSON.stringify([source.time, source.query])}`;
  }

  time(key: string): { heat: TimeHeat; period: Period | null } {
    return (this.#time?.key === key ? this.#time : null) ?? { heat: {}, period: null };
  }

  #split = $state.raw<{ key: string; got: SplitReading } | null>(null);
  splitPoll = new Poll();

  splitKey(source: TopicsSource): string {
    return `${source.cluster}|${source.at}|${source.split}|${JSON.stringify(source.query)}`;
  }

  split(key: string): SplitReading | null {
    return this.#split?.key === key ? this.#split.got : null;
  }

  /** When the page shown was read (ms). */
  readAt = $state(0);

  curvesKey(source: TopicsSource): string {
    return `${source.cluster}|${source.at}|${source.curves}|${JSON.stringify(source.query)}`;
  }

  /** The page shown answers the filter asked for. */
  settled(query: TopicsSource['query']): boolean {
    return this.#got?.asked === JSON.stringify(query);
  }

  // A method: in a constructor, the compiler reads a private state field without following it.
  #of(key: string): ShortTopicsPage | null {
    return this.#got?.key === key ? this.#got.page : null;
  }

  constructor(source: TopicsSource) {
    const key = $derived(`${source.cluster}|${source.at}`);
    const page = $derived(this.#of(key));
    this.#page = () => page;
    $effect.pre(() => {
      void key;
      untrack(() => this.poll.reset());
    });
    $effect(() => {
      const [c, d, k, query] = [source.cluster, source.at, key, source.query];
      untrack(() =>
        this.poll.start(async (signal) => {
          // The size in bytes is not kept in the past: the biggest are then those of the most partitions.
          const got = await api.shortTopics(c, { ...query, at: d, sort: d === undefined ? 'bytes' : 'partitions', desc: true, limit: EVERY, offset: 0, counts: true }, signal);
          if (signal.aborted) return;
          this.#got = { key: k, asked: JSON.stringify(query), page: got };
          this.readAt = Date.now();
        }, d === undefined),
      );
      return () => this.poll.stop();
    });
    const asked = $derived(this.curvesKey(source));
    $effect(() => {
      void asked;
      return untrack(() => {
        const [c, d, by, { q, family, team, tag, group, broker }, k] = [source.cluster, source.at, source.curves, source.query, asked];
        if (!by) return;
        this.heatPoll.start(
          async (signal) => {
            const to = d ?? Date.now();
            // As many rows as the route serves: the topics that the screen hides take places among them.
            const got = await api.orgHeat(c, { of: 'topics', by, rate_ref: by === 'lag' ? false : undefined, cols: COLUMNS, rows: 200, from: to - DAY_MS, to, q, family, team, tag, group, broker }, d, signal);
            if (!signal.aborted) this.#heat = { key: k, rows: got.rows.map((r) => ({ ...r, from: got.from, step: got.step })) };
          },
          d === undefined,
          CURVES_EVERY_MS,
        );
        return () => this.heatPoll.stop();
      });
    });
    const timed = $derived(this.timeKey(source));
    $effect(() => {
      void timed;
      return untrack(() => {
        const [c, d, time, { q, family, team, tag, group, broker }, k] = [source.cluster, source.at, source.time, source.query, timed];
        if (!time) return;
        this.timePoll.start(
          async (signal) => {
            const to = d ?? Date.now();
            const { cols, step } = periodColumns(time.win);
            const got = await Promise.all(
              time.bys.map((by) => api.orgHeat(c, { of: time.of, by, rate_ref: by === 'lag' ? false : undefined, cols, rows: time.of === 'families' ? 200 : 60, from: to - cols * step * 1000, to, q, family, team, tag, group, broker }, d, signal)),
            );
            if (signal.aborted) return;
            const heat: TimeHeat = Object.fromEntries(got.map((g, i) => [time.bys[i], new Map(g.rows.map((r) => [r.name, r]))]));
            this.#time = { key: k, heat, period: { from: got[0].from, now: got[0].from + got[0].step * got[0].cols, computed: got[0].computed_at } };
          },
          d === undefined,
          CURVES_EVERY_MS,
        );
        return () => this.timePoll.stop();
      });
    });
    const parted = $derived(this.splitKey(source));
    $effect(() => {
      void parted;
      return untrack(() => {
        const [c, on, { q, family, team, tag, group, broker }, k] = [source.cluster, source.split, source.query, parted];
        if (!on) return;
        this.splitPoll.start(async (signal) => {
          const view = await api.partitioning(c, { q, family, team, tag, group, broker, top: 50 }, signal);
          // The detail is read for the one topic that is told at length.
          const one = faultyCount(view.header) === 1 ? (view.under?.[0]?.topic ?? view.over?.[0]?.topic) : undefined;
          const [dist, readers] = one ? await Promise.all([api.distribution(c, one, undefined, signal), api.topicGroups(c, one, undefined, signal)]) : [null, []];
          if (!signal.aborted) this.#split = { key: k, got: { view, dist, members: Math.max(0, ...readers.map((r) => r.members)) } };
        }, true);
        return () => this.splitPoll.stop();
      });
    });
  }
}
