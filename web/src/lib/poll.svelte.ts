// One screen reading: a load repeated every 10 s in live, or at the pace of a
// screen that follows something, once at a past date, again and again until the
// first reading arrives. The next load waits for the end of the last. What a
// load found is the caller's to keep: nothing is cleared while the next one runs.
import { ApiError } from './api';
import { t } from './i18n';

/** Live refresh period (live view refreshed every 10 s). */
export const LIVE_MS = 10_000;
const FIRST_READING_MS = 3_000;
// A load that never answers is given up, or the view would keep its last
// reading as if it were current, with nothing said.
const LOAD_TIMEOUT_MS = 60_000;

export type PollStatus = 'idle' | 'ok' | 'waiting' | 'nodata' | 'notfound' | 'failed';

const running = new Set<Poll>();

const hidden = () => typeof document !== 'undefined' && document.visibilityState === 'hidden';
// One listener for all the loads, there only while one runs: back on screen, a load that was waiting reads at once.
function onVisible() {
  if (hidden()) return;
  for (const p of [...running]) p.wake();
}
function watch(on: boolean) {
  if (typeof document === 'undefined') return;
  document.removeEventListener('visibilitychange', onVisible);
  if (on) document.addEventListener('visibilitychange', onVisible);
}

/** After a write: every view on screen reads again, without waiting for its turn. */
export function reloadAll(): Promise<unknown> {
  for (const p of [...running]) p.reload();
  return Promise.all([...running].map((p) => p.settled));
}

export class Poll {
  status = $state<PollStatus>('idle');
  message = $state('');
  /** Done when the running load has ended, whatever its outcome. */
  settled: Promise<void> = Promise.resolve();

  private gen = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private ctrl: AbortController | undefined;
  private load: ((signal: AbortSignal) => Promise<void>) | undefined;
  private live: boolean | (() => boolean) = false;
  private every: number | (() => number) = LIVE_MS;
  private parked = false;
  private run: (() => Promise<void>) | undefined;

  /** Forgets a failure that belongs to what was read before (a new object, a new window, a retry). */
  reset() {
    this.status = 'idle';
    this.message = '';
  }

  /** Replaces the running load. A date in the past is read once. `live` may be a function, asked after each load whether to read again, and `every` one asked after each load how long to wait. */
  start(load: (signal: AbortSignal) => Promise<void>, live: boolean | (() => boolean), every: number | (() => number) = LIVE_MS) {
    this.stop();
    this.load = load;
    this.live = live;
    this.every = every;
    running.add(this);
    watch(true);
    const gen = this.gen;
    const again = () => (typeof live === 'function' ? live() : live);
    const wait = () => (typeof every === 'function' ? every() : every);
    const once = async () => {
      // Nobody looks: no call. The return to the screen starts it again (wake).
      if (hidden()) {
        this.parked = true;
        return;
      }
      const ctrl = new AbortController();
      this.ctrl = ctrl;
      let timedOut = false;
      const limit = setTimeout(() => {
        timedOut = true;
        ctrl.abort();
      }, LOAD_TIMEOUT_MS);
      try {
        await load(ctrl.signal);
        if (gen !== this.gen) return;
        if (timedOut) throw new Error(t('poll.timeout'));
        this.status = 'ok';
        if (again()) this.timer = setTimeout(() => (this.settled = once()), wait());
      } catch (e) {
        if (gen !== this.gen || (ctrl.signal.aborted && !timedOut)) return;
        const code = e instanceof ApiError ? e.code : '';
        if (code === 'no_reading') {
          this.status = 'waiting';
          this.timer = setTimeout(() => (this.settled = once()), FIRST_READING_MS);
        } else if (code === 'no_data' || code === 'not_found') {
          // Live, what is not there yet may come: read again at the usual pace.
          this.status = code === 'no_data' ? 'nodata' : 'notfound';
          if (again()) this.timer = setTimeout(() => (this.settled = once()), wait());
        } else {
          this.status = 'failed';
          this.message = timedOut ? t('poll.timeout') : (e as Error).message;
          if (again()) this.timer = setTimeout(() => (this.settled = once()), wait());
        }
      } finally {
        clearTimeout(limit);
      }
    };
    this.run = once;
    this.settled = once();
  }

  /** Back on screen: reads at once if the load was waiting for it. */
  wake() {
    if (!this.parked || !this.run) return;
    this.parked = false;
    this.settled = this.run();
  }

  reload() {
    if (this.load) this.start(this.load, this.live, this.every);
  }

  stop() {
    running.delete(this);
    if (running.size === 0) watch(false);
    this.parked = false;
    this.gen++;
    clearTimeout(this.timer);
    this.ctrl?.abort();
  }
}
