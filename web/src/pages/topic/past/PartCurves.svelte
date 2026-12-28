<script lang="ts">
  // Under the figures of a partition chosen in the History: its size with the replicas and its active readers over the window of the screen,
  // read by `grid` for this partition only. Nothing is drawn while they are not read; a failure leaves them out.
  import Spark from '../../../components/Spark.svelte';
  import { untrack } from 'svelte';
  import { Poll } from '../../../lib/poll.svelte';
  import { about } from '../../../lib/groupSay';
  import { api, type Grid } from '../../../lib/api';
  import { bytes, num, timeOfDay } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { readPeriod } from '../../../lib/groupRead';
  import { periodColumns } from '../../../lib/period';
  import { lastGain } from './partCurves';

  let { cluster, topic, id, at, win }: { cluster: string; topic: string; id: number; at: number | undefined; win: string | null } = $props();

  let size = $state.raw<Grid | null>(null);
  let readers = $state.raw<Grid | null>(null);
  // Read at the pace of the live page, once at a past date; what was read stays on screen while the next reading runs.
  const poll = new Poll();
  $effect(() => {
    const [c, key, d, w] = [cluster, `${topic}/${id}`, at, win];
    untrack(() => {
      size = readers = null;
      poll.start(async (signal) => {
        const { from, to, cols } = readPeriod(w, d ?? Date.now());
        const [s, r] = await Promise.allSettled([api.grid(c, 'part_bytes', { keys: [key] }, from, to, cols, d, signal), api.grid(c, 'part_readers', { keys: [key] }, from, to, cols, d, signal)]);
        if (signal.aborted) return;
        if (s.status === 'fulfilled') size = s.value;
        if (r.status === 'fulfilled') readers = r.value;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  const ago = $derived(t('tpast.d.ago', { d: about(periodColumns(win).cols * periodColumns(win).step) }));
  const step = $derived(periodColumns(win).step);
  const cellsOf = (g: Grid | null) => g?.rows[0]?.cells;
  const sized = $derived(size ? lastGain(cellsOf(size) ?? []) : null);
  const readIn = $derived(readers ? lastGain(cellsOf(readers) ?? []) : null);
  const signed = (v: number) => (v === 0 ? bytes(0) : `${v > 0 ? '+' : '−'}${bytes(Math.abs(v))}`);
</script>

{#if size && cellsOf(size)}
  <div class="one" data-testid="topic-past-part-size">
    <p><span class="muted">{t('tpast.d.size')}</span><b>{sized ? (sized.gain === null ? bytes(sized.last) : `${bytes(sized.last)}, ${signed(sized.gain)}`) : t('tpast.top.notMeasured')}</b></p>
    <Spark cells={cellsOf(size)!} from={size.from} {step} w={227} h={50} rich fmt={bytes} name={t('tpast.d.sizeFull')} testid="topic-past-part-size-curve" />
    <p class="ends muted"><span>{ago}</span><span>{at === undefined ? t('tpast.d.now') : timeOfDay(at)}</span></p>
  </div>
{/if}
{#if readers && cellsOf(readers)}
  <div class="one" data-testid="topic-past-part-readers">
    <p><span class="muted">{t('tpast.d.readers')}</span><b>{readIn ? num(readIn.last) : t('tpast.top.notMeasured')}</b></p>
    <Spark cells={cellsOf(readers)!} from={readers.from} {step} w={227} h={34} fade fmt={num} name={t('tpast.d.readers')} testid="topic-past-part-readers-curve" />
  </div>
{/if}

<style>
  .one {
    margin: var(--s2) 0;
  }
  .ends {
    font-size: var(--t1);
  }
  p {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    margin: 0 0 var(--s1);
  }
</style>
