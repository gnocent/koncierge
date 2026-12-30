// The state of the home screen of the fleet: what GET /api/v1/fleet says (every 10 s, from the memo of the server), the bodies
// of all its clusters (GET /api/v1/fleet/blocks: the screen draws each one and counts over them), and the filters. The server
// filters and searches.
import { api, FLEET_SORTS, type ChecksMorning, type Fleet, type FleetSpan, type FleetBlock, type FleetQuery, type FleetSort } from './api';
import { fleetViewOf, openedOf, spanOf, spanParam, viewParams, type FleetViewName } from './fleetAddress';
import { currentSummary } from './fleetSummary';
import { clusters } from './clusters.svelte';
import { LIVE_MS, Poll } from './poll.svelte';

/** The most blocks one request asks for (the server refuses more): more than that are asked for in several requests. */
const MAX_BLOCKS = 60;
/** The blocks that come into view within this delay are asked for together, in one request. */
const GATHER_MS = 80;
/** A curve that the server is computing is there within a second or two: read again after this long, then twice as long each time. */
const SOON_MS = 1_000;

class FleetView {
  /** The clusters of the caller, in order, with the counts of the fleet and the next actions; null before the first answer. */
  fleet = $state<Fleet | null>(null);
  /** The bodies of the blocks that were read, by cluster. */
  blocks = $state<Record<string, FleetBlock>>({});
  /** Why the last reading failed; empty while it goes through. The last answers stay on screen. */
  error = $state('');
  /** When the reading began to fail, without a success since (Unix ms); 0 while it goes through. */
  failingSince = $state(0);

  /** The morning check of every cluster (one call for the whole page); null before the first answer or when the call failed. */
  morning = $state<ChecksMorning | null>(null);
  /** True when the last call of the morning check failed: the lines « Configuration » say the configuration is not read. */
  morningFailed = $state(false);

  env = $state<string[]>([]);
  q = $state('');
  sort = $state<FleetSort>('sick');
  /** The view of the clusters (see FleetViewName); Control by default. */
  view = $state<FleetViewName>('controle');
  /** The span of the strip of the levels (the address says it); 24 h by default. */
  span = $state<FleetSpan>('24h');
  /** The cluster whose detail is open (the address says it); its body is always asked for, in view or not. */
  opened = $state<string | null>(null);

  /** The compact view (kept for the bar, which writes it until it writes `view`). */
  get dense(): boolean {
    return this.view === 'dense';
  }
  set dense(on: boolean) {
    this.view = on ? 'dense' : 'controle';
  }

  private poll = new Poll();
  private started = false;
  private visible = new Set<string>();
  /** The blocks that came into view and are not asked for yet: asked for together after GATHER_MS. */
  private pending = new Set<string>();
  private gather: ReturnType<typeof setTimeout> | undefined;
  private soon = SOON_MS;

  get query(): FleetQuery {
    return {
      env: this.env.length ? this.env : undefined,
      q: this.q.trim() || undefined,
      sort: this.sort,
      span: this.span,
    };
  }

  /** How long until the next reading: the usual pace, sooner while the curve of a cluster shown is being computed. */
  private next(): number {
    const computing = this.fleet?.items.some((c) => this.blocks[c.id]?.rates_state === 'computing');
    const wait = computing ? Math.min(LIVE_MS, this.soon) : LIVE_MS;
    this.soon = computing ? wait * 2 : SOON_MS;
    return wait;
  }

  /** Starts reading the fleet every 10 s; call it again to stop it (stop) when the screen goes. */
  start() {
    this.started = true;
    this.poll.start(async (signal) => {
      try {
        const fleet = await api.fleet(this.query, signal);
        this.fleet = { ...fleet, items: fleet.items.map(currentSummary) };
        await this.loadMorning(signal);
        await this.loadBlocks(signal);
        this.error = '';
        this.failingSince = 0;
      } catch (e) {
        if (!signal.aborted) this.failed(e);
        throw e;
      }
    }, true, () => this.next());
  }

  /** The morning check, asked for in the reading of the fleet; a failure is the lines' own, the rest of the screen stays. */
  private async loadMorning(signal: AbortSignal) {
    try {
      this.morning = await api.checksMorning(signal);
      this.morningFailed = false;
    } catch {
      if (signal.aborted) return;
      this.morning = null;
      this.morningFailed = true;
    }
  }

  stop() {
    this.started = false;
    this.poll.stop();
    clearTimeout(this.gather);
    this.gather = undefined;
    this.pending.clear();
    this.visible = new Set(); // back on the screen, every block in view is asked for again
  }

  /** The reading failed: it is said, and the date it began to fail is kept (the first one). */
  private failed(e: unknown) {
    this.error = (e as Error).message;
    if (!this.failingSince) this.failingSince = Date.now();
  }

  /** Takes the filters from the address (env, q, sort, dense): a link to a filtered home is the same screen. */
  fromUrl(q: URLSearchParams) {
    this.env = (q.get('env') ?? '').split(',').filter(Boolean);
    this.q = q.get('q') ?? '';
    const sort = q.get('sort');
    this.sort = FLEET_SORTS.includes(sort as FleetSort) ? (sort as FleetSort) : 'sick';
    this.view = fleetViewOf(q);
    this.span = spanOf(q);
    this.open(openedOf(q));
  }

  /** The cluster whose detail is open changed: its body is asked for like that of a block that comes into view. */
  open(id: string | null) {
    if (id === this.opened) return;
    this.opened = id;
    if (id && this.started) {
      this.pending.add(id);
      if (this.gather === undefined) this.gather = setTimeout(() => this.flush(), GATHER_MS);
    }
  }

  /** The filters as the parameters of the address: those that are at their default are left out. */
  toUrl(): Record<string, string | null> {
    return {
      env: this.env.join(',') || null,
      q: this.q.trim() || null,
      sort: this.sort === 'sick' ? null : this.sort,
      ...viewParams(this.view),
      span: spanParam(this.span),
      cluster: this.opened,
    };
  }

  /** A filter changed: read again now. */
  reload() {
    this.poll.reload();
  }

  /**
   * The blocks in view: their bodies are asked for, and only theirs. A block that comes into view (again: its body may have changed
   * while it was away) is asked for on its own, without restarting the reading of the fleet (bodies make the blocks grow, which moves
   * others in and out of view: a restart at each move would never end). The ones that come together are asked for in one request.
   */
  see(ids: string[]) {
    for (const id of ids) if (!this.visible.has(id)) this.pending.add(id);
    this.visible = new Set(ids);
    for (const id of this.pending) if (!this.visible.has(id) && id !== this.opened) this.pending.delete(id);
    if (this.pending.size && this.gather === undefined) this.gather = setTimeout(() => this.flush(), GATHER_MS);
  }

  private flush() {
    this.gather = undefined;
    const ids = [...this.pending];
    this.pending.clear();
    if (ids.length) void this.fetchBlocks(ids).catch((e) => this.failed(e)); // the next reading asks again
  }

  /** The bodies of these blocks, MAX_BLOCKS at a time (the server refuses more in one request). */
  private async fetchBlocks(ids: string[], signal?: AbortSignal) {
    const chunks: string[][] = [];
    for (let i = 0; i < ids.length; i += MAX_BLOCKS) chunks.push(ids.slice(i, i + MAX_BLOCKS));
    const got = (await Promise.all(chunks.map((c) => api.fleetBlocks(c, signal, this.span)))).flat();
    const next = { ...this.blocks };
    for (const b of got) next[b.id] = currentSummary(b);
    this.blocks = next;
  }

  private async loadBlocks(signal: AbortSignal) {
    const ids = this.fleet?.items.map((c) => c.id) ?? [];
    if (ids.length) await this.fetchBlocks(ids, signal);
    // A cluster read, whose curves came and are all empty, has a `history_from` from its first capture: the list is read again while one lacks it,
    // for the first curve. Curves that did not come (history unreadable) do not make it read every 10 s.
    const empty = (id: string) => {
      const r = this.blocks[id]?.rates;
      return !!r && [...r.produced, ...r.read].every((v) => v === null);
    };
    if (this.fleet?.items.some((c) => c.state === 'ok' && empty(c.id) && clusters.byId(c.id)?.history_from === undefined)) void clusters.load();
  }
}

export const fleetView = new FleetView();
