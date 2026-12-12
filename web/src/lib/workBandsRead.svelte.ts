// The reading of the bands of the work for a screen: the operations, the restarts seen and the jobs of Koncierge over a span that ends
// now (or at the date looked at), once a minute. A failed reading leaves the screen without bands and says so (`failed`).
import { api } from './api';
import { t } from './i18n';
import { windowMs } from '../components/TimeBand.svelte';
import { Poll } from './poll.svelte';
import { enc, href } from './router.svelte';
import type { Band } from './period';
import { workBands } from './workBands';

const EVERY_MS = 60_000;
const WINDOWS = ['1h', '6h', '24h', '7d', '15d'];

/** The date and the window that hold a span whole: an object still going is looked at from now, one that ended at its end. */
function reach(from: number, to: number | undefined): { at: string | undefined; win: string } {
  const end = to && to > 0 ? to : undefined;
  const win = WINDOWS.find((w) => windowMs(w) >= ((end ?? Date.now()) - from) * 1.1) ?? '15d';
  return { at: end === undefined ? undefined : String(end), win };
}

export class WorkBandsRead {
  bands = $state.raw<Band[]>([]);
  omitted = $state(0);
  jobsMore = $state(false);
  failed = $state(false);
  private poll = new Poll();

  start(cluster: string, at: number | undefined, spanMs: number) {
    const base = `/c/${enc(cluster)}`;
    const hrefs = {
      op: (id: number, from: number, to: number | undefined) => href(`${base}/operations`, { op: id, ...reach(from, to) }),
      job: (id: number) => href(`${base}/moves`, { job: id }),
      seen: (from: number, to: number | undefined) => href(`${base}/operations`, { seen: from, ...reach(from, to) }),
    };
    this.bands = [];
    this.omitted = 0;
    this.jobsMore = false;
    this.failed = false;
    this.poll.start(
      async (signal) => {
        const to = at ?? Date.now();
        try {
          const list = await api.operations(cluster, to - spanMs, to, signal, false);
          if (signal.aborted) return;
          const w = workBands(list, to - spanMs, to, hrefs);
          this.bands = w.bands;
          this.omitted = w.omitted;
          this.jobsMore = w.jobsMore;
          this.failed = false;
        } catch (e) {
          if (signal.aborted) return;
          this.bands = [];
          this.failed = true;
        }
      },
      at === undefined,
      EVERY_MS,
    );
  }

  stop() {
    this.poll.stop();
  }

  /** What the bands leave out or could not read, in one line each. */
  get notes(): { kind: 'failed' | 'omitted' | 'jobs'; text: string }[] {
    return [
      ...(this.failed ? [{ kind: 'failed' as const, text: t('operation.band.failed') }] : []),
      ...(this.omitted ? [{ kind: 'omitted' as const, text: t('operation.band.more', { n: this.omitted }) }] : []),
      ...(this.jobsMore ? [{ kind: 'jobs' as const, text: t('operation.band.jobsMore') }] : []),
    ];
  }
}
