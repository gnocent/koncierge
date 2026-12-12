<script lang="ts">
  // The size of each partition against retention.bytes: a bar by partition up to 48, a band (smallest, median, fullest) beyond,
  // where the fullest are named. A bar leads to the curves of its partition.
  import type { EffectivePartition } from '../lib/api';
  import { t } from '../lib/i18n';
  import { num } from '../lib/format';
  import { tip } from '../lib/tip';
  import { MAX_BARS } from '../lib/retentionEffective';

  let { partitions, hrefOf }: { partitions: EffectivePartition[]; hrefOf: (p: number) => string } = $props();

  /** A partition may pass its limit by a segment; the track goes a little beyond. */
  const TOP = 1.04;
    const MOST = 5;

  const filled = $derived(partitions.flatMap((p) => (p.fill !== undefined ? [{ p: p.partition, fill: p.fill, size: p.verdict === 'size' }] : [])));
  const percent = (f: number) => `${num(Math.round(f * 100))} %`;
  const pos = (f: number) => `${(Math.min(f, TOP) / TOP) * 100}%`;
  const sorted = $derived([...filled].sort((a, b) => a.fill - b.fill));
  const median = $derived(sorted.length ? sorted[Math.floor(sorted.length / 2)].fill : 0);
  const fullest = $derived([...sorted].reverse().slice(0, MOST));
</script>

{#if filled.length && filled.length <= MAX_BARS}
  <div class="bars" class:labelled={filled.length <= 24} data-testid="retention-bars">
    <i class="limit" style:bottom={pos(1)}></i>
    {#each filled as f (f.p)}
      <a class="bar" class:full={f.size} href={hrefOf(f.p)} data-partition={f.p} data-testid={`retention-bar-${f.p}`} use:tip={t('reteff.bar', { p: f.p, fill: percent(f.fill) })} aria-label={t('reteff.bar', { p: f.p, fill: percent(f.fill) })}>
        <i style:height={pos(f.fill)}></i>
        <span>{f.p}</span>
      </a>
    {/each}
  </div>
{:else if filled.length}
  {@const lo = sorted[0].fill}
  {@const hi = sorted[sorted.length - 1].fill}
  <div class="band" data-testid="retention-band">
    <i class="range" style:left={pos(lo)} style:width={`${((Math.min(hi, TOP) - Math.min(lo, TOP)) / TOP) * 100}%`}></i>
    <i class="med" style:left={pos(median)}></i>
    <i class="limit" style:left={pos(1)}></i>
  </div>
  <p class="range-text" data-testid="retention-fullest">
    {t('reteff.fullest')}
    {#each fullest as f, i (f.p)}{i ? ', ' : ' '}<a href={hrefOf(f.p)} data-partition={f.p} data-testid={`retention-fullest-${f.p}`}>{f.p}</a> ({percent(f.fill)}){/each}
    · {t('reteff.eachLeads')}
  </p>
{/if}

<style>
  .bars {
    position: relative;
    display: flex;
    align-items: stretch;
    gap: var(--s1);
    height: 2.8rem;
    min-width: 0;
  }
  .labelled {
    height: 3.5rem;
    padding-bottom: var(--s3);
  }
  .bar {
    position: relative;
    flex: 1 1 0;
    min-width: 3px;
    display: flex;
    align-items: flex-end;
    background: var(--layer);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    color: var(--muted);
    font-size: var(--t1);
    text-decoration: none;
  }
  .bar i {
    display: block;
    width: 100%;
    background: color-mix(in srgb, var(--accent) 45%, transparent);
  }
  .bar.full i {
    background: var(--accent);
  }
  .bar span {
    position: absolute;
    left: 0;
    right: 0;
    top: 100%;
    text-align: center;
    line-height: 1;
    margin-top: var(--s1);
  }
  .bar:not(:hover) span {
    color: var(--muted);
  }
  .bars:not(.labelled) .bar span {
    display: none;
  }
  .limit {
    position: absolute;
    left: 0;
    right: 0;
    height: 2px;
    background: var(--text);
    z-index: 1;
    pointer-events: none;
  }
  .band {
    position: relative;
    height: 0.8rem;
    border-radius: var(--r1);
    background: var(--layer);
    border: 1px solid var(--tile-border);
  }
  .band .range {
    position: absolute;
    top: 0;
    bottom: 0;
    background: color-mix(in srgb, var(--accent) 60%, transparent);
    border-radius: 0;
  }
  .band .med {
    position: absolute;
    top: -2px;
    bottom: -2px;
    width: 3px;
    background: var(--accent);
  }
  .band .limit {
    top: -3px;
    bottom: -3px;
    left: auto;
    right: auto;
    width: 2px;
    height: auto;
  }
  .range-text {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
