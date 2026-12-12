<script lang="ts">
  // The gap of a figure to its usual (v25, lib/usual.ts): a neutral pill (« +41 % », « −60 % », « d’hab. 0 »), the colours
  // of the states being the health's, with the base of the comparison in its tooltip. In a head there is room for a sentence
  // beside it (the usual value, or why there is none); in a list or a node only the pill, and nothing when there is nothing
  // to say (inside the threshold, under the floor, no usual known).
  import { rateWords } from '../lib/flow';
  import { bytesPerSecond } from '../lib/volume';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import type { UsualFigure } from '../lib/api';
  import { DAYS_MIN, DAYS_NEEDED, deviation, pctSign } from '../lib/usual';

  let { figure, unit, head = false }: { figure: UsualFigure | undefined; unit: 'rate' | 'lag' | 'bytes'; head?: boolean } = $props();

  // Past +900 % a percentage is hard to read: the pill says how many times the usual instead («× 260»), `data-pct` keeping the percentage.
  const TIMES_FROM = 900;
  const pctWords = (pct: number) => (pct > TIMES_FROM ? `× ${num(Math.round(1 + pct / 100))}` : `${pctSign(pct)}${num(Math.abs(pct))} %`);
  const dev = $derived(deviation(figure));
  const words = (n: number) => (unit === 'rate' ? rateWords(n) : unit === 'bytes' ? bytesPerSecond(n) : tn('unit.messages', Math.round(n)));
  // What the tooltip says: the usual, then what is compared with it, which is the mean of the last hour and not the figure
  // shown beside the pill (the last reading, the window of the flow).
  const base = $derived.by(() => {
    if (dev?.state === 'pct')
      return `${t('usual.tip.pct', { pct: pctWords(dev.pct), usual: words(dev.value) })}\n${t('usual.tip.now', { now: words(dev.now) })}`;
    if (dev?.state === 'zero') return `${t(`usual.tip.zero.${unit}`)}\n${t('usual.tip.now', { now: words(dev.now) })}`;
    return '';
  });
</script>

{#if dev?.state === 'pct'}
  {#if head}
    <span class="hd"><span class="dev" data-testid="usual-dev" data-state="pct" data-pct={dev.pct} use:tip={base}>{pctWords(dev.pct)}</span><small data-testid="usual-words">{t('usual.head.pct', { usual: words(dev.value) })}</small></span>
  {:else}
    <span class="dev" data-testid="usual-dev" data-state="pct" data-pct={dev.pct} use:tip={base}>{pctWords(dev.pct)}</span>
  {/if}
{:else if dev?.state === 'zero'}
  {#if head}
    <span class="hd"><small data-testid="usual-words" data-state="zero" use:tip={base}>{t(`usual.head.zero.${unit}`)}</small></span>
  {:else}
    <span class="dev" data-testid="usual-dev" data-state="zero" use:tip={base}>{t('usual.zero')}</span>
  {/if}
{:else if dev?.state === 'unknown' && head && dev.reason === 'short_history'}
  <span class="hd"><small data-testid="usual-words" data-state="unknown" data-reason="short_history">{t('usual.head.unknown.history', { age: tn('unit.days', dev.ageDays ?? 0), need: DAYS_NEEDED })}</small></span>
{:else if dev?.state === 'unknown' && head && dev.reason === 'few_days'}
  <span class="hd"><small data-testid="usual-words" data-state="unknown" data-reason="few_days">{t('usual.head.unknown.days', { days: dev.days, need: DAYS_MIN })}</small></span>
{/if}

<style>
  .dev {
    display: inline-block;
    padding: 0 0.35rem;
    border-radius: 999px;
    font-size: 0.72rem;
    font-weight: 600;
    line-height: 1.5;
    font-variant-numeric: tabular-nums;
    background: var(--menu);
    border: 1px solid var(--menu-border);
    color: var(--menu-ink);
    white-space: nowrap;
    cursor: help;
  }
  .hd {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 0.4rem;
  }
  small {
    font-size: 0.72rem;
    font-weight: 400;
    color: var(--muted);
  }
</style>
