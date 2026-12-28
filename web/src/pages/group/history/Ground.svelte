<script lang="ts">
  // Under the bands: the hours across all of them, a thin line between two, and, where the events and the commits are known later than the
  // lag, the hatching of what is not known.
  import { hour } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { HistoryFrame } from './frame';

  let { frame: f }: { frame: HistoryFrame } = $props();

  const bands = $derived(Object.values(f.bands).filter((b) => b !== null).sort((p, q) => p.y - q.y));
  const top = $derived(bands[0]?.y ?? 0);
  const bottom = $derived(bands.length ? bands[bands.length - 1].y + bands[bands.length - 1].h : 0);
  /** Half the room between two bands. */
  const between = $derived(bands.length > 1 ? (bands[1].y - bands[0].y - bands[0].h) / 2 : 0);
</script>

{#each f.axis.hours as h, i (i)}
  <line x1={h.x} x2={h.x} y1={top} y2={bottom + 5} />
{/each}
{#each bands.slice(1) as b, i (i)}
  <line x1={f.cols.t} x2={f.cols.e} y1={b.y - between} y2={b.y - between} />
{/each}
{#if f.unknown !== null}
  <g data-testid="history-unknown">
    <title>{t('ghistoryTab.ground.unknown', { time: hour(f.since) })}</title>
    {#each [f.bands.move, f.bands.who, f.bands.commit] as b, i (i)}
      {#if b}<rect x={f.cols.a} y={b.y} width={Math.max(0, f.unknown - f.cols.a)} height={b.h} rx="4" fill="url(#gd-missing)" opacity="0.55" />{/if}
    {/each}
  </g>
{/if}

<style>
  line {
    stroke: var(--border);
  }
</style>
