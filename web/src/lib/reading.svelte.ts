// The reading of a cluster at a date: issues, map and, in a simulation, the
// exposure, committed together so that the panel and the map always tell the
// same moment. The previous reading stays on screen until the next one has
// arrived, and the brokers whose figures changed between the two are named,
// for the single pulse of their tiles.
import { api, ApiError, type ClusterMap, type Exposure, type Issues, type MapBroker, type Scope } from './api';
import { Poll } from './poll.svelte';
import { eachBroker } from './eachBroker';

export interface Sim {
  scope: Scope;
  name: string;
}

/** Reads the `sim` parameter of the address: machine:kafka-b2. */
export function parseSim(value: string | null): Sim | undefined {
  const i = value?.indexOf(':') ?? -1;
  if (!value || i < 0) return undefined;
  const scope = value.slice(0, i);
  const name = value.slice(i + 1);
  if ((scope !== 'rack' && scope !== 'machine' && scope !== 'broker') || !name) return undefined;
  return { scope, name };
}

export const formatSim = (s: Sim): string => `${s.scope}:${s.name}`;

export { eachBroker };

function sameFigures(a: MapBroker, b: MapBroker): boolean {
  return a.lost === b.lost && a.leaders === b.leaders && a.followers === b.followers && a.out_of_isr === b.out_of_isr && a.replicas === b.replicas;
}

function changedBrokers(prev: ClusterMap, next: ClusterMap): Set<number> {
  const before = new Map<number, MapBroker>();
  eachBroker(prev, (b) => before.set(b.id, b));
  const out = new Set<number>();
  eachBroker(next, (b) => {
    const p = before.get(b.id);
    if (p && !sameFigures(p, b)) out.add(b.id);
  });
  return out;
}

export class Reading {
  // Raw state: a large cluster answers with thousands of objects, replaced
  // whole at each reading.
  map = $state.raw<ClusterMap | null>(null);
  issues = $state.raw<Issues | null>(null);
  /** Before the first reading: the problems that the cluster says without one (collection, certificates). */
  early = $state.raw<Issues | null>(null);
  exposure = $state.raw<Exposure | null>(null);
  exposureFailed = $state(false);
  /** Brokers whose figures changed at the last reading, and its number. */
  changed = $state.raw<Set<number>>(new Set());
  generation = $state(0);

  readonly poll = new Poll();
  private cluster = '';
  private subject = '';

  /** Reads a cluster at a date; returns the way to stop. */
  watch(cluster: string, at: number | undefined, sim: Sim | undefined): () => void {
    if (cluster !== this.cluster) {
      this.cluster = cluster;
      this.map = this.issues = this.early = this.exposure = null;
      this.changed = new Set();
    }
    // The effect of a stop is that of one date and one object: never shown under another.
    const subject = `${cluster}|${at ?? ''}|${sim ? formatSim(sim) : ''}`;
    if (subject !== this.subject) {
      this.subject = subject;
      this.exposure = null;
      this.exposureFailed = false;
    }
    this.poll.start(async (signal) => {
      const [issuesR, mapR, exposureR] = await Promise.allSettled([
        api.issues(cluster, at, signal),
        api.map(cluster, at, signal),
        sim ? api.exposure(cluster, sim.scope, sim.name, at, signal).catch(() => null) : null,
      ]);
      if (signal.aborted) return;
      if (sim && (mapR.status === 'rejected' || exposureR.status === 'rejected' || !exposureR.value)) {
        this.exposure = null;
        this.exposureFailed = true;
      }
      if (mapR.status === 'rejected') {
        // No map yet, but the problems that need none may be there: the screen that waits shows them.
        if (mapR.reason instanceof ApiError && mapR.reason.code === 'no_reading' && issuesR.status === 'fulfilled' && issuesR.value.reading === false) this.early = issuesR.value;
        throw mapR.reason;
      }
      if (issuesR.status === 'rejected') throw issuesR.reason;
      if (exposureR.status === 'rejected') throw exposureR.reason;
      const [issues, map, exposure] = [issuesR.value, mapR.value, exposureR.value];
      this.early = null;
      this.changed = this.map ? changedBrokers(this.map, map) : new Set();
      this.generation++;
      this.map = map;
      this.issues = issues;
      this.exposure = exposure;
      this.exposureFailed = !!sim && !exposure;
    }, at === undefined);
    return () => this.poll.stop();
  }
}
