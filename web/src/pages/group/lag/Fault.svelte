<script lang="ts">
  // The value of the axis that carries the lag, in its large box: its share of the lag against its share of the load, and what it reads of
  // what it is given. Red only when the axis explains the lag.
  import { fitMiddle } from '../../../lib/fitText';
  import { per } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';

  let {
    x,
    y,
    w,
    h,
    icon,
    label,
    racks,
    share,
    load,
    read,
    produced,
    red,
    on,
  }: { x: number; y: number; w: number; h: number; icon: Picto; label: string; racks: string; share: string; load: string; read: number | null; produced: number | null; red: boolean; on: boolean } = $props();

  const c = $derived(y + h / 2);
  const large = $derived(h > 196);
  // The baselines of the words and of the bar, from the middle.
  // Under 119 px (a low window), the same words closer together.
  const at = $derived(large ? { name: -70, rack: -52, share: -4, load: 18, reads: 54, bar: 64 } : h > 118 ? { name: -42, rack: -25, share: 8, load: 27, reads: 47, bar: 54 } : { name: -32, rack: -16, share: 7, load: 23, reads: 39, bar: 44 });
  const bar = $derived(read === null || !produced ? null : (w - 32) * Math.min(1, read / produced));
</script>

<rect class="box" class:red class:on {x} {y} width={w} height={h} rx="10" />
<Pic name={icon} x={x + 16} y={c + at.name - 18} size={34} />
<text class="b" x={x + 62} y={c + at.name} font-size="18">{fitMiddle(label, w - 74, '600 18px sans-serif')}</text>
<text class="m" x={x + 62} y={c + at.rack}>{fitMiddle(racks, w - 74, '13px sans-serif')}</text>
<text class="b" class:bad={red} x={x + 16} y={c + at.share} font-size={large ? 24 : 18}>{t('glag.value.late', { p: share })}</text>
{#if produced}<text x={x + 16} y={c + at.load} font-size={large ? 15 : 13}>{t('glag.value.forLoad', { p: load })}</text>{/if}
<text class="m" x={x + 16} y={c + at.reads}>{fitMiddle(t('glag.value.reads', { read: per(read, produced), produced: per(produced) }), w - 24, '13px sans-serif')}</text>
{#if bar !== null}
  <rect class="unread" x={x + 16} y={c + at.bar} width={w - 32} height="11" rx="4" />
  <rect class="paper" x={x + 16} y={c + at.bar} width={bar} height="11" rx="4" />
  <rect class="read" x={x + 16} y={c + at.bar} width={bar} height="11" rx="4" />
{/if}

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .red {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .unread {
    fill: url(#gd-unread);
    stroke: var(--bad);
  }
  .paper {
    fill: var(--surface);
  }
  .read {
    fill: url(#gd-read-up);
    stroke: var(--series-2);
  }
</style>
