// The reading of the tabs of a consumer group: one object built by the page, so that changing tab reads nothing again. The detail is
// that of the page and, with the events and the chronicle, makes the model; the grids of the topics and the total lag (for a large
// group, the reading `by=all` instead) add to it when they come. A filter on a large group has a reading of its own. A read that
// fails keeps its last value. Cleared when the cluster, the group or the date changes; another period, like a refresh, keeps the old
// drawing until the whole of the new one is there.
import { clusters } from './clusters.svelte';
import { untrack } from 'svelte';
import { api, type ChronicleItem, type CurvePoint, type GroupDetail, type LagGrid, type LagGridAll, type StoredEvent } from './api';
import { partitionKey } from './groupChoice';
import { matching } from './groupFilter';
import { completed, groupModel, type GroupModel, type Row } from './groupModel';
import { came, readings, readPeriod, settled, settledBy, whole, type Came, type Reading } from './groupRead';
import { LIVE_MS, Poll, type PollStatus } from './poll.svelte';

const EVENTS = 200;
/** What is asked when that page is full: a consumer group that rebalances without end has more. */
const MORE_EVENTS = 2000;
/** How many lines of partitions, topics or families the reading `by=all` draws apart. */
const LINES = 40;
/** The pace of the readings of a large group. */
const LARGE_MS = 60_000;
const EVENT_TYPES = 'group_members_changed,group_state_changed,group_rebalanced,offsets_removed,group_clients_changed';

export interface GroupSource {
  cluster: string;
  name: string;
  at: number | undefined;
  win: string | null;
  /** The detail read by the page. */
  detail: GroupDetail | null;
  /** The filter of the address (`q=`), empty without one. */
  query: string;
  /** False: nothing is read (share group, manual group, crossing). */
  on: boolean;
}

/** What one set of partitions was drawn from: the grids of its topics, or for a large group the reading `by=all`. */
interface Source {
  /** Where the grids of the whole stand. */
  grid?: Came;
  grids: Record<string, LagGrid>;
  served?: LagGridAll;
  total?: CurvePoint[];
  /** The period that was read. */
  period: ReturnType<typeof readPeriod>;
}

interface Read extends Source {
  key: string;
  events: StoredEvent[];
  /** The events were never read: an empty list says nothing. */
  noEvents: boolean;
  chronicle: ChronicleItem[];
  noChronicle: boolean;
  /** The rest is there when the drawing is. */
  grid: Came;
  /** ms, null when nothing came. */
  at: number | null;
}

/** The part of a large group that was last shown: that of a filter, or the whole (`query` empty). */
interface Part extends Source {
  key: string;
  sig: string;
  query: string;
}

export class GroupData {
  #poll = new Poll();
  #partPoll = new Poll();
  #read = $state.raw<Read | null>(null);
  #part = $state.raw<Part | null>(null);
  #d!: { read: () => Read | null; detail: () => GroupDetail | null; model: () => GroupModel | null; shown: () => GroupModel | null; shownServed: () => LagGridAll | null; pending: () => boolean };

  /** The detail of the page; at a past date, with the ages and the rates of its positions. */
  get detail() { return this.#d.detail(); }
  get model() { return this.#d.model(); }
  /** What the drawings show: `model`, or with a filter the same calculated on the partitions it keeps. For a large group, the part
   * of the previous filter stays until that of the new one is read; null before the first one of an address that filters. */
  get shown() { return this.#d.shown(); }
  /** The reading `by=all` of the whole of a large group. */
  get served() { return this.#d.read()?.served ?? null; }
  /** The reading `by=all` behind `shown`; null when `shown` comes from grids. */
  get shownServed() { return this.#d.shownServed(); }
  /** The part kept by the filter is not read yet. */
  get pending() { return this.#d.pending(); }
  /** When the server has not read every partition. */
  get partial() {
    const s = this.served;
    return s && !s.complete ? { read: s.read, total: s.partitions } : null;
  }
  get events() { return this.#d.read()?.events ?? []; }
  get noEvents() { return this.#d.read()?.noEvents ?? false; }
  /** Seconds: the events of the period before it were not read, there are too many. null: the whole period was. */
  get eventsSince() {
    const l = this.events;
    return l.length < MORE_EVENTS ? null : Math.min(...l.map((e) => e.ts_hi)) / 1000;
  }
  get chronicle() { return this.#d.read()?.chronicle ?? []; }
  /** The chronicle was never read: an empty list says nothing. */
  get noChronicle() { return this.#d.read()?.noChronicle ?? false; }
  /** The curves: what the grids, or for a large group the reading `by=all`, give. */
  get grid(): Came { return this.#d.read()?.grid ?? 'reading'; }
  get status(): PollStatus { return this.#partPoll.status === 'failed' ? 'failed' : this.#poll.status; }
  get message() {
    const failed = [this.#poll, this.#partPoll].find((p) => p.status === 'failed');
    return failed?.message ?? '';
  }
  /** ms, the last reading that came through. */
  get readAt() { return this.#d.read()?.at ?? null; }

  // A method: in a constructor, the compiler reads a private state field without following it.
  #of(key: string): Read | null {
    return this.#read?.key === key ? this.#read : null;
  }

  #partOf(key: string): Part | null {
    return this.#part?.key === key ? this.#part : null;
  }

  /** `source` is an object of getters: each reading depends only on the fields it uses. */
  constructor(source: GroupSource) {
    const key = $derived(`${source.cluster}|${source.name}|${source.at}`);
    const read = $derived(this.#of(key));
    const part = $derived(this.#partOf(key));
    const ready = $derived(source.on && source.detail !== null);
    const large = $derived(!!source.detail && whole(source.detail));
    // A number of its own: the list of the clusters is read again all the time, the model is not made again for it.
    const began = $derived(clusters.byId(source.cluster)?.history_from);
    const completedBy = (from: Source | null) => (source.detail && from && source.at !== undefined ? completed(source.detail, from.grids, from.served) : source.detail);
    const detail = $derived(completedBy(read));
    const calculate = (from: Source | null, only?: (r: Row) => boolean) => {
      const d = completedBy(from);
      if (!from || !d) return null;
      const m = groupModel({ detail: d, grids: from.grids, total: from.total, served: from.served, at: source.at ?? d.at, period: from.period, only, began });
      return from.grid && from.grid !== 'there' ? { ...m, curves: from.grid } : m;
    };
    const model = $derived(calculate(read));
    // A string: the reading of a part starts again only when what it reads changes.
    const sig = $derived.by(() => {
      const kept = source.detail ? readings(source.detail, model, source.query).kept : null;
      return kept ? JSON.stringify([source.query.trim(), kept]) : '';
    });
    const filtered = (from: Source, of: GroupModel | null, query: string) => {
      // Without partitions (a date long past) there is nothing to filter.
      const share = source.detail?.summary.type === 'share';
      const keep = of?.rows.length ? matching(of, query, share ? (source.detail!.group.members ?? []) : undefined) : null;
      if (keep) return calculate(from, (r) => keep.has(partitionKey(r.topic, r.partition)));
      // A share group without positions: its filtered series are still those of the part.
      return share && !of?.rows.length ? calculate(from) : of;
    };
    const shown = $derived.by(() => {
      if (!large) return read ? filtered(read, model, source.query) : null;
      if (!sig) return model;
      // The last part shown, read for this filter or for the one before.
      if (!part || !model) return null;
      return part.query ? filtered(part, model, part.query) : model;
    });
    const shownServed = $derived.by(() => {
      if (!large) return null;
      if (!sig || (part && !part.query)) return read?.served ?? null;
      return part?.served ?? null;
    });
    const pending = $derived(!!sig && part?.sig !== sig);
    this.#d = { read: () => read, detail: () => detail, model: () => model, shown: () => shown, shownServed: () => shownServed, pending: () => pending };

    // A failure belongs to what was read before.
    $effect.pre(() => {
      void key;
      untrack(() => {
        this.#poll.reset();
        this.#partPoll.reset();
      });
    });
    $effect(() => {
      const [c, n, d, w, k, go] = [source.cluster, source.name, source.at, source.win, key, ready];
      if (!go) return;
      untrack(() => {
        this.#poll.start(async (signal) => {
          const period = readPeriod(w, d ?? Date.now());
          const read = readings(source.detail!, null, '').whole;
          const topics = read.all ? [] : read.topics;
          const eventsOf = (limit: number) => api.events(c, period.from, period.to, { subject: n, types: EVENT_TYPES }, limit, signal);
          const many = this.#read?.key === k && this.#read.events.length >= EVENTS;
          const before = this.#read?.key === k ? this.#read : null;
          let drawn: PromiseSettledResult<unknown>[] | undefined;
          let events: PromiseSettledResult<StoredEvent[]> | undefined;
          let chronicle: PromiseSettledResult<{ items: ChronicleItem[] }> | undefined;
          const publish = () => {
            if (signal.aborted) return;
            const last = this.#read?.key === k ? this.#read : null;
            const g = drawn as PromiseSettledResult<LagGrid>[] | undefined;
            const all = read.all ? (drawn?.[0] as PromiseSettledResult<LagGridAll> | undefined) : undefined;
            const some = [...(drawn ?? []), events, chronicle].some((r) => r?.status === 'fulfilled');
            this.#read = {
              key: k,
              grids: g && !read.all ? settledBy(topics, g.slice(0, -1), last?.grids ?? {}) : (last?.grids ?? {}),
              served: all ? settled(all, last?.served) : last?.served,
              total: drawn && !read.all ? settled(drawn.at(-1) as PromiseSettledResult<CurvePoint[]>, last?.total) : last?.total,
              events: events ? settled(events, last?.events ?? []) : (last?.events ?? []),
              noEvents: events?.status !== 'fulfilled' && (last?.noEvents ?? true),
              chronicle: chronicle?.status === 'fulfilled' ? chronicle.value.items : (last?.chronicle ?? []),
              noChronicle: chronicle?.status !== 'fulfilled' && (last?.noChronicle ?? true),
              // The total curve alone draws nothing.
              grid: came(drawn && (read.all ? drawn : drawn.slice(0, -1)), last?.grid),
              at: some ? Date.now() : (last?.at ?? null),
              // A reading that failed, or has not come, keeps the period of what is drawn.
              period: read.all && all?.status !== 'fulfilled' && last?.served ? last.period : period,
            };
          };
          // The events and the chronicle are quick and the drawing needs them; on a first reading it does not wait for the grids.
          const soon = () => before?.grid !== 'there' && events && chronicle && publish();
          await Promise.all([
            Promise.allSettled([
              ...(read.all ? [api.lagGridAll(c, n, { period, at: d, lines: LINES }, signal)] : []),
              ...topics.map((tp) => api.lagGrid(c, n, tp, d, signal, { ...period, rates: true }, true)),
              ...(read.all ? [] : [api.curve(c, 'group_total', n, period.from, period.to, d, signal)]),
            ] as Promise<unknown>[]).then((r) => ((drawn = r), soon())),
            Promise.allSettled([many ? eventsOf(MORE_EVENTS) : eventsOf(EVENTS).then((l) => (l.length < EVENTS ? l : eventsOf(MORE_EVENTS)))]).then(([r]) => ((events = r), soon())),
            Promise.allSettled([api.chronicle(c, { kind: 'group', name: n, from: period.from, to: period.to, near: 'near' }, signal)]).then(([r]) => ((chronicle = r), soon())),
          ]);
          if (signal.aborted) return;
          publish();
          const all = [...drawn!, events!, chronicle!];
          if (all.every((r) => r.status === 'rejected')) throw (all[0] as PromiseRejectedResult).reason;
          // A large group has its curves from this reading alone.
          if (read.all && drawn![0].status === 'rejected') throw drawn![0].reason;
        }, d === undefined, () => (large ? LARGE_MS : LIVE_MS));
      });
      return () => this.#poll.stop();
    });
    // A boolean of its own: the model is remade by each reading, which must not start this one again.
    const known = $derived(!!model);
    // The part a filter keeps, of a large group: its own reading, so that the whole is not read again.
    $effect(() => {
      const [c, n, d, w, k, go, s, big, there] = [source.cluster, source.name, source.at, source.win, key, ready, sig, large, known];
      if (!go || !big || !there) return;
      if (!s) {
        // The whole is on screen: it is what stays until the part of a next filter is read.
        untrack(() => this.#partPoll.reset());
        this.#part = { key: k, sig: '', query: '', grids: {}, period: readPeriod(w, d ?? Date.now()) };
        return;
      }
      const [query, kept] = JSON.parse(s) as [string, Reading];
      untrack(() => {
        this.#partPoll.start(async (signal) => {
          const period = readPeriod(w, d ?? Date.now());
          const last = this.#part?.key === k && this.#part.sig === s ? this.#part : null;
          let grids: Record<string, LagGrid> = {};
          let served: LagGridAll | undefined;
          if (kept.all) served = await api.lagGridAll(c, n, { period, at: d, q: kept.q, lines: LINES }, signal);
          else {
            const got = await Promise.allSettled(kept.topics.map((tp) => api.lagGrid(c, n, tp, d, signal, { ...period, rates: true }, true)));
            if (got.length && got.every((r) => r.status === 'rejected')) throw (got[0] as PromiseRejectedResult).reason;
            grids = settledBy(kept.topics, got, last?.grids ?? {});
          }
          if (signal.aborted) return;
          this.#part = { key: k, sig: s, query, grids, served, period };
        }, d === undefined, LARGE_MS);
      });
      return () => this.#partPoll.stop();
    });
  }

  retry() {
    this.#poll.reload();
    this.#partPoll.reload();
  }
}
