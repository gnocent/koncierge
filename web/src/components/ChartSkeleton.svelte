<script lang="ts">
  // The place of a chart while the answer is being written: its marker has come, its values are not
  // validated yet. A card of the same width, to be replaced by the real one when the answer is done.
  import { t } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';

  let { kind = 'line' }: { kind?: 'line' | 'bars' | 'flow' } = $props();
</script>

<figure class="chart" data-testid="chart-skeleton" aria-busy="true" aria-label={t('chart.pending')}>
  <h4><CurveIcon name={kind === 'line' ? 'chart-line' : kind === 'flow' ? 'flow' : 'chart-bars'} size={18} testid="chart-icon" /><span class="bar title"></span></h4>
  <p class="sub"><span class="bar"></span></p>
  <div class="plot" class:rows={kind !== 'line'}></div>
  <p class="note">{t('chart.drawing')}</p>
</figure>

<style>
  .chart {
    margin: 0.5rem 0;
    padding: 0.5rem 0.6rem 0.45rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
    min-width: 0;
  }
  h4 {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    margin: 0;
  }
  .bar {
    display: inline-block;
    height: 0.75rem;
    width: 7rem;
    border-radius: 4px;
    background: var(--layer);
  }
  .bar.title {
    width: 11rem;
    max-width: 70%;
  }
  .sub {
    margin: 0.3rem 0;
  }
  .plot {
    height: 7rem;
    border-radius: var(--radius);
    background: linear-gradient(90deg, var(--layer), color-mix(in srgb, var(--accent) 12%, transparent), var(--layer));
    background-size: 200% 100%;
  }
  .plot.rows {
    background: repeating-linear-gradient(180deg, var(--layer) 0 0.55rem, transparent 0.55rem 1.1rem);
  }
  @media (prefers-reduced-motion: no-preference) {
    .plot:not(.rows) {
      animation: shimmer 1.4s linear infinite;
    }
  }
  @keyframes shimmer {
    to {
      background-position: -200% 0;
    }
  }
  .note {
    font-size: 0.72rem;
    color: var(--muted);
    margin: 0.35rem 0 0;
  }
</style>
