// The health of Koncierge, as the pastille and the pages read it: the answer of the server read every 10 s. A server that does
// not answer is asked again at 5, 10, 20, 40 s, then every minute: the browser then says that it does not know, and keeps
// the last state received, which is shown as the last, never as the present.
import { ApiError, api, type KonciergeHealth } from './api';
import { summarize, type BadgeSummary } from './healthText';

const LIVE_MS = 10_000;
/** A server that is frozen (it accepts the request and never answers) is a server that does not answer: the reading is given up after this long. */
const READ_TIMEOUT_MS = 10_000;
const FIRST_MS = 2_000;
const RETRIES_MS = [5_000, 10_000, 20_000, 40_000, 60_000];

class HealthStore {
  /** The last answer; null before the first. */
  data = $state<KonciergeHealth | null>(null);
  /** When the last answer came (ms, the clock of the browser); 0 before the first. */
  lastOkAt = $state(0);
  /** The server does not answer (no network answer, or a 5xx): the colour of the pastille is not known. */
  down = $state(false);
  /** Since when the server does not answer: the date of the first request that failed (ms), 0 while it answers. */
  downSince = $state(0);
  /** Requests that failed since the last answer. */
  failures = $state(0);
  /** The date of the next request (ms). */
  nextAt = $state(0);

  summary: BadgeSummary = $derived(summarize(this.data, this.lastOkAt, this.down));

  private timer: ReturnType<typeof setTimeout> | undefined;
  private ctrl: AbortController | undefined;
  private gen = 0;
  private parked = false;
  private onVisible = () => {
    if (document.visibilityState === 'hidden' || !this.parked) return;
    this.parked = false;
    void this.tick(this.gen);
  };

  start() {
    if (this.timer !== undefined || this.ctrl) return;
    document.addEventListener('visibilitychange', this.onVisible);
    void this.tick(this.gen);
  }

  stop() {
    document.removeEventListener('visibilitychange', this.onVisible);
    this.parked = false;
    this.gen++;
    clearTimeout(this.timer);
    this.timer = undefined;
    this.ctrl?.abort();
    this.ctrl = undefined;
  }

  /** Asks again now (the button of the bandeau). */
  retryNow() {
    if (!this.ctrl) {
      clearTimeout(this.timer);
      void this.tick(this.gen);
    }
  }

  private async tick(gen: number) {
    this.timer = undefined;
    // Nobody looks: no call; the return to the screen asks at once (onVisible).
    if (document.visibilityState === 'hidden') {
      this.parked = true;
      return;
    }
    const ctrl = new AbortController();
    this.ctrl = ctrl;
    let wait = LIVE_MS;
    let timedOut = false;
    const giveUp = setTimeout(() => {
      timedOut = true;
      ctrl.abort();
    }, READ_TIMEOUT_MS);
    try {
      const h = await api.konciergeHealth(ctrl.signal);
      if (gen !== this.gen) return;
      this.data = h;
      this.lastOkAt = Date.now();
      this.down = false;
      this.downSince = 0;
      this.failures = 0;
      // The first readings of a cluster that has just started come within seconds: asked again sooner than every 10 s.
      if (h.clusters.some((c) => c.cells.some((x) => (x.source === 'metadata' || x.source === 'offsets') && x.state === 'never' && x.level === 'none'))) wait = FIRST_MS;
    } catch (e) {
      // Aborted by stop(): nothing to say. Aborted by the delay: the server is frozen, which is down like a server that is stopped.
      if (gen !== this.gen || (ctrl.signal.aborted && !timedOut)) return;
      // An answer of the server that is not a failure of it (401: the session; 404: an older server) is not "down".
      const serverDown = timedOut || !(e instanceof ApiError) || e.status >= 500;
      if (serverDown) {
        if (!this.down) this.downSince = this.lastOkAt || Date.now();
        this.down = true;
        wait = RETRIES_MS[Math.min(this.failures, RETRIES_MS.length - 1)];
        this.failures++;
      }
    } finally {
      clearTimeout(giveUp);
      if (gen === this.gen) {
        this.ctrl = undefined;
        this.nextAt = Date.now() + wait;
        this.timer = setTimeout(() => void this.tick(gen), wait);
      }
    }
  }
}

export const health = new HealthStore();
