<script lang="ts">
  // Health band: worst health per slice, event density below. A slice that
  // could not be read is hatched; a slice without history stays empty,
  // nothing was expected there.
  import type { Bucket } from '../lib/api';
  import { dateTime, shortTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';

  let { buckets, height }: { buckets: Bucket[]; height: number } = $props();

  const w = $derived(Math.max(buckets.length, 1));
  const maxEvents = $derived(Math.max(1, ...buckets.map((b) => b.events)));

  function color(b: Bucket): string {
    switch (b.status) {
      case 'green':
        return 'var(--ok)';
      case 'yellow':
        return 'var(--warn)';
      case 'red':
        return 'var(--bad)';
      default:
        return 'transparent';
    }
  }

  // Tooltip of a slice: period, worst health, failed capture, events.
  function label(b: Bucket): string {
    const lines = [`${dateTime(b.from)} → ${shortTime(b.to)}`];
    if (b.no_history) return [...lines, t('band.noHistory')].join('\n');
    lines.push(t('band.health', { status: b.status ? t(`health.${b.status}`) : t('health.unknown') }));
    if (b.unknown) lines.push(t('band.failed'));
    lines.push(b.events ? t('band.events', { n: b.events, s: b.severe }) : t('band.noEvents'));
    return lines.join('\n');
  }
</script>

<svg
  class="band"
  viewBox={`0 0 ${w} ${height + 8}`}
  preserveAspectRatio="none"
  shape-rendering="crispEdges"
  role="img"
  style:height={`${height + 8}px`}
>
  <defs>
    <pattern id="hatch" width="1" height="6" patternUnits="userSpaceOnUse">
      <path d="M0 6 L1 0" stroke="var(--mute)" stroke-width="0.4" vector-effect="non-scaling-stroke" />
    </pattern>
  </defs>
  <rect x="0" y="0" width={w} {height} fill="var(--surface-2)" />
  {#each buckets as b, i (b.from)}
    <rect x={i} y="0" width="1.02" {height} fill={b.no_history ? 'transparent' : color(b)} use:tip={label(b)} />
    {#if b.unknown && !b.no_history}<rect x={i} y="0" width="1.02" {height} fill="url(#hatch)" pointer-events="none" />{/if}
    {#if b.events > 0}
      <rect
        x={i + 0.1}
        y={height + 8 - Math.max(1.5, (b.events / maxEvents) * 7)}
        width="0.8"
        height={Math.max(1.5, (b.events / maxEvents) * 7)}
        fill={b.severe > 0 ? 'var(--bad)' : 'var(--muted)'}
      />
    {/if}
  {/each}
</svg>

<style>
  .band {
    width: 100%;
    display: block;
    border-radius: 4px;
    overflow: hidden;
  }
</style>
