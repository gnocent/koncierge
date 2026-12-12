// The marks of the curves of a page (v33, lot D4a). The page reads the chronicle of its object once, once a minute, and puts the marks in a
// Svelte context; every curve under it reads them there and draws those of its own window. No curve is wired one by one: a page that
// provides nothing has curves without marks.
import { getContext, setContext, untrack } from 'svelte';
import { api, type ChronicleAnswer, type ChronicleKind } from './api';
import { windowMs } from '../components/TimeBand.svelte';
import { Poll } from './poll.svelte';
import { marksOf, parseMarksScope, type Mark, type MarksScope } from './marks';
import { router } from './router.svelte';

const EVERY_MS = 60_000;
const KEY = Symbol('chronicle-marks');
/** The reads that run on screen: a change made outside the page (the rail under the time band) asks them all to read again. */
const running = new Set<MarksRead>();
export const reloadMarks = () => running.forEach((r) => r.reload());

/** What a curve reads from its page. */
export interface MarksContext {
  readonly scope: MarksScope;
  readonly marks: Mark[];
  /** The chronicle was cut or the first reading has not come: said once by the page, not by each curve. */
  readonly partial: boolean;
  readonly pending: boolean;
  readonly failed: boolean;
  /** False at a past date: it is read once, nothing is tried again. */
  readonly live?: boolean;
  /** An answer is there. */
  readonly loaded: boolean;
  /** False: the reader does not read the journal, so no gesture is among the marks. */
  readonly gestures: boolean;
  /** Neighbours left out, and neighbours that are today's (a past date): said once by the page. */
  readonly nearMore: number;
  readonly nearToday: boolean;
  readonly nearAt: number;
  /** The object whose chronicle it is. */
  readonly cluster: string;
  readonly kind: ChronicleKind;
  readonly name: string;
  /** Reads the chronicle again now (after a note was posted, changed or removed). */
  reload(): void;
}

export class MarksRead implements MarksContext {
  answer = $state.raw<ChronicleAnswer | null>(null);
  scope = $state<MarksScope>('none');
  private down = $state(false);
  /** Read again every minute (now); false for a past date, read once. */
  live = true;
  cluster = '';
  kind: ChronicleKind = 'cluster';
  name = '';
  private poll = new Poll();

  marks = $derived(marksOf(this.answer, this.scope));
  get partial() {
    return !!this.answer?.partial;
  }
  get loaded() {
    return !!this.answer;
  }
  get gestures() {
    return this.answer?.gestures !== false;
  }
  /** A reading that failed, or that the poll gave up (60 s): said, never silent. */
  get failed() {
    return this.down || this.poll.status === 'failed';
  }
  get nearMore() {
    return this.answer?.near_more ?? 0;
  }
  get nearAt() {
    return this.answer?.near_at ?? 0;
  }
  get nearToday() {
    return !!this.answer?.near_today;
  }
  get pending() {
    return !!this.answer?.pending;
  }

  /** Reads the chronicle of an object over the window that ends at `at` (now when undefined). `none` reads nothing. */
  start(cluster: string, kind: ChronicleKind, name: string | undefined, scope: MarksScope, at: number | undefined, win: string | null) {
    this.stop();
    this.poll.reset();
    this.scope = scope;
    [this.cluster, this.kind, this.name] = [cluster, kind, name ?? ''];
    this.answer = null;
    this.down = false;
    this.live = at === undefined;
    if (scope === 'none') return; // nothing is read, so nothing is read again every minute
    running.add(this);
    this.poll.start(
      async (signal) => {
        const to = at ?? Math.ceil(Date.now() / 60_000) * 60_000;
        try {
          const a = await api.chronicle(cluster, { kind, name, from: to - windowMs(win), to, near: scope === 'near' ? 'near' : 'self' }, signal);
          if (signal.aborted) return;
          this.answer = a;
          this.down = false;
        } catch {
          if (signal.aborted) return;
          // What was read stays (a card being edited is under it); the failure is said beside it.
          this.down = true;
        }
      },
      at === undefined,
      EVERY_MS,
    );
  }

  reload() {
    if (running.has(this)) this.poll.reload();
  }

  stop() {
    running.delete(this);
    this.poll.stop();
  }
}

/** Called by the page while it is built: the curves under it read `read`. */
export const provideMarks = (read: MarksContext) => setContext(KEY, read);

/** Called by a curve while it is built: undefined when its page provides no marks. */
export const useMarks = (): MarksContext | undefined => getContext<MarksContext | undefined>(KEY);

/**
 * The page of an object that is not the topic: reads its chronicle while `on` (its curves are on screen) and gives it to the curves under it.
 * The scope is in the address (`marks`). Called while the page is built.
 */
export function pageMarks(args: () => { cluster: string; kind: ChronicleKind; name: string | undefined; at: number | undefined; win: string | null; on: boolean }) {
  const read = new MarksRead();
  provideMarks(read);
  const scope = $derived(parseMarksScope(router.query.get('marks')));
  $effect(() => {
    const [a, sc] = [args(), scope];
    untrack(() => read.start(a.cluster, a.kind, a.name, a.on && a.name ? sc : 'none', a.at, a.win));
    return () => read.stop();
  });
  return {
    read,
    get scope() {
      return scope;
    },
    set: (v: MarksScope) => router.set({ marks: v }, false),
  };
}
