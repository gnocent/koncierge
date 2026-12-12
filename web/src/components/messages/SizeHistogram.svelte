<script lang="ts">
  // The sizes of the messages that the reading went through, in slices on a logarithmic scale; a click on a slice proposes the block « taille ≥ ».
  import type { ReadStats } from '../../lib/api';
  import { bytes, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { sizes, onpick, full }: { sizes: ReadStats['sizes']; onpick: (edgeBytes: number) => void; /** The filter has all the blocks it can have. */ full: boolean } = $props();

  const kib = (n: number) => String(Math.round(n / 1024));
  // « < 1 », « 1–2 », … « ≥ 256 » in Kio.
  const label = (i: number) => (i === 0 ? `< ${kib(sizes.edges[0])}` : i === sizes.edges.length ? `≥ ${kib(sizes.edges[i - 1])}` : `${kib(sizes.edges[i - 1])}–${kib(sizes.edges[i])}`);
  // A logarithmic scale: a slice of 3 messages stays visible beside one of 283.
  const top = $derived(Math.log1p(Math.max(1, ...sizes.buckets)));
  const height = (n: number) => (n === 0 ? 0 : Math.max(6, (Math.log1p(n) / top) * 100));
</script>

<div class="hist" data-testid="size-histogram">
  <div class="bars" role="group" aria-label={t('messages.stats.sizes.title')}>
    {#each sizes.buckets as n, i (i)}
      <button type="button" class="bar" disabled={i === 0 || n === 0 || full} onclick={() => onpick(sizes.edges[i - 1])} use:tip={i === 0 ? '' : t('messages.stats.sizes.pick', { v: kib(sizes.edges[i - 1]) })} data-testid={`size-bucket-${i}`}>
        <span class="n">{num(n)}</span>
        <span class="fill" style:height={`${height(n)}%`}></span>
        <span class="lab">{label(i)}</span>
      </button>
    {/each}
  </div>
  <p class="line muted small" data-testid="size-line">{t('messages.stats.sizes.line', { median: bytes(sizes.median), mean: bytes(sizes.mean), p99: bytes(sizes.p99), max: bytes(sizes.max), total: bytes(sizes.total) })}</p>
</div>

<style>
  .bars {
    display: flex;
    gap: var(--s1);
    align-items: flex-end;
    height: 6.2rem;
    max-width: 100%;
    overflow-x: auto; /* a narrow screen scrolls the bars, not the page */
  }
  .bar {
    position: relative;
    display: grid;
    grid-template-rows: auto 1fr auto;
    justify-items: center;
    flex: none;
    width: 3.6rem;
    height: 100%;
    padding: 0;
    border: 0;
    background: none;
    font-size: var(--t1);
    cursor: pointer;
  }
  .bar:disabled {
    cursor: default;
  }
  .fill {
    align-self: end;
    width: 70%;
    min-height: 0;
    border-radius: var(--r1) var(--r1) 0 0;
    background: color-mix(in srgb, var(--accent) 70%, var(--layer));
  }
  .bar:not(:disabled):hover .fill {
    background: var(--accent);
  }
  .n {
    font-variant-numeric: tabular-nums;
  }
  .lab {
    color: var(--muted);
    border-top: 1px solid var(--border);
    width: 100%;
    text-align: center;
  }
  .line {
    margin: var(--s1) 0 0;
  }
</style>
