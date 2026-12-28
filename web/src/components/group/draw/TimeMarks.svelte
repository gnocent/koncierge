<script lang="ts">
  // The hours at the foot of a drawing in time, « now » in bold (at a past date, the hour of the view). `folded`: what was not collected before the first hour known, folded into a
  // narrow hatched margin left of `axis.x0` (the drawing keeps `FOLD` = 96 px there, the margin and its gap).
  import { shortTime } from '../../../lib/format';
  import type { TimeAxis } from '../../../lib/groupDraw';
  import { t } from '../../../lib/i18n';

  let { axis, y, folded }: { axis: TimeAxis; y: number; folded?: { from: number; y0: number; y1: number } } = $props();

  const FOLD = 96;
  const now = $derived(axis.x(axis.now));
  const left = $derived(axis.x0 - FOLD);
  const middle = $derived(folded ? (folded.y0 + folded.y1) / 2 : 0);
</script>

{#if folded}
  <rect x={left} y={folded.y0} width={FOLD - 10} height={folded.y1 - folded.y0} rx="6" fill="url(#gd-missing)" opacity="0.55" />
  <rect class="plate" x={left + 4} y={middle - 34} width="78" height="68" rx="6" />
  <text class="b" x={left + 43} y={middle - 13} text-anchor="middle">{t('gd.not')}</text>
  <text class="b" x={left + 43} y={middle + 3} text-anchor="middle">{t('gd.collected')}</text>
  <text class="m" x={left + 43} y={middle + 24} font-size="12" text-anchor="middle">{t('gd.before', { time: shortTime(folded.from * 1000) })}</text>
{/if}
{#each axis.hours as h (h.t)}
  <line x1={h.x} x2={h.x} y1={y - 14} y2={y - 9} />
  <text class="m" x={h.x} y={y + 3} font-size="12" text-anchor="middle">{h.label}</text>
{/each}
<text class="b" x={now} y={y + 3} font-size="12" text-anchor={now < axis.x1 - 1 ? 'middle' : 'end'}>{axis.past ?? t('gd.now')}</text>

<style>
  line {
    stroke: var(--border-strong);
  }
  .plate {
    fill: var(--surface);
  }
</style>
