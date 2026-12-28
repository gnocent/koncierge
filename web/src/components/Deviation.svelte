<script lang="ts">
  // The gap of a figure to its usual (v25, lib/usual.ts): a neutral pill (« +41 % », « −60 % », « d’hab. 0 »), the colours
  // of the states being the health's, with the base of the comparison in its tooltip. In a head there is room for a sentence
  // beside it (the usual value, or why there is none); in a list or a node only the pill, and nothing when there is nothing
  // to say (inside the threshold, under the floor, no usual known).
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import type { UsualFigure } from '../lib/api';
  import { FAR, deviation } from '../lib/usual';
  import { usualHeadWords, usualPillWords, usualSpan, usualWords } from '../lib/usualWords';

  let { figure, unit, head = false }: { figure: UsualFigure | undefined; unit: 'rate' | 'lag' | 'bytes'; head?: boolean } = $props();

  const dev = $derived(deviation(figure));
  // Past +900 % the pill changes its words (usualPillWords), `data-pct` keeping the percentage.
  const pill = $derived(dev?.state === 'pct' ? usualPillWords(dev.pct, dev.value, unit) : '');
  const words = (n: number) => usualWords(n, unit);
  // What the tooltip says: the usual, then what is compared with it, which is the mean of the last hour and not the figure
  // shown beside the pill (the last reading, the window of the flow).
  const base = $derived.by(() => {
    if (dev?.state === 'pct') {
      const lead = unit === 'lag' && dev.pct > FAR ? 'usual.tip.far.lag' : unit === 'lag' ? 'usual.tip.pct.lag' : 'usual.tip.pct';
      return `${t(lead, { pct: pill, usual: words(dev.value), span: usualSpan(dev.weekly) })}\n${t('usual.tip.now', { now: words(dev.now) })}`;
    }
    if (dev?.state === 'zero') return `${t(`usual.tip.zero.${unit}`, { span: usualSpan(dev.weekly) })}\n${t('usual.tip.now', { now: words(dev.now) })}`;
    return '';
  });
</script>

{#if dev?.state === 'pct'}
  {#if head}
    <span class="hd"><span class="dev" data-testid="usual-dev" data-state="pct" data-pct={dev.pct} use:tip={base}>{pill}</span><small data-testid="usual-words">{usualHeadWords(figure, unit)}</small></span>
  {:else}
    <span class="dev" data-testid="usual-dev" data-state="pct" data-pct={dev.pct} use:tip={base}>{pill}</span>
  {/if}
{:else if dev?.state === 'zero'}
  {#if head}
    <span class="hd"><small data-testid="usual-words" data-state="zero" use:tip={base}>{usualHeadWords(figure, unit)}</small></span>
  {:else}
    <span class="dev" data-testid="usual-dev" data-state="zero" use:tip={base}>{t('usual.zero')}</span>
  {/if}
{:else if dev?.state === 'unknown' && head && dev.reason === 'short_history'}
  <span class="hd"><small data-testid="usual-words" data-state="unknown" data-reason="short_history">{usualHeadWords(figure, unit)}</small></span>
{:else if dev?.state === 'unknown' && head && dev.reason === 'few_days'}
  <span class="hd"><small data-testid="usual-words" data-state="unknown" data-reason="few_days">{usualHeadWords(figure, unit)}</small></span>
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
