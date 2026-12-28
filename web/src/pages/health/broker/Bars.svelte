<script lang="ts">
  // What each broker of the cluster writes, at the instant looked at: the broker of the screen among the others, the line is the median.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { bytes } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { columns, type Bar, type Box } from './shelf';

  let { box, brokers, median, id, chosen, onpick }: { box: Box; brokers: Bar[]; median: number | null; id: number; chosen: boolean; onpick: () => void } = $props();

  // A narrow box: the title has a line of its own.
  const narrow = $derived(box.w < 420);
  const a = $derived(box.x + (narrow ? 12 : 128));
  const z = $derived(box.x + box.w - 92);
  const base = $derived(box.y + box.h - 20);
  const tall = $derived(Math.max(8, box.h - (narrow ? 66 : 50)));
  const most = $derived(Math.max(median ?? 0, ...brokers.map((b) => b.v ?? 0)) || 1);
  const drawn = $derived(columns(brokers, a, z, id));
  const speed = (v: number) => t('mhealth.perSecond', { v: bytes(v) });
  const said = (b: Bar) => `broker ${b.id} · ${b.v === null ? t('mhealth.disk.unknown') : speed(b.v)}`;
  const own = $derived(brokers.find((b) => b.id === id));
  const my = $derived(median === null ? null : base - (median / most) * tall);
</script>

<DrawPick label={`${t('hbroker.bars')} ${t('hbroker.barsBy')}${own ? ` · ${said(own)}` : ''}`} pressed={chosen} {onpick} data-testid="broker-health-bars">
  <rect class="box" class:on={chosen} x={box.x} y={box.y} width={box.w} height={box.h} rx="9" />
  <DrawPicto name="broker" x={box.x + 11} y={box.y + 9} size={18} />
  <text class="b" x={box.x + 36} y={box.y + 23} font-size="15">{t('hbroker.bars')}{#if narrow}<tspan class="m" dx="6" font-size="12">{t('hbroker.barsBy')}</tspan>{/if}</text>
  {#if !narrow}<text class="m" x={box.x + 36} y={box.y + 41}>{t('hbroker.barsBy')}</text>{/if}
  {#each drawn.names as n (n.rack)}
    <text class={n.mine ? 'b' : 'm'} x={n.x} y={box.y + (narrow ? 40 : 19)} font-size="12">{n.rack}</text>
  {/each}
  {#each drawn.list as b (b.id)}
    {@const h = b.v === null ? tall / 2 : Math.max(1.5, (b.v / most) * tall)}
    <g use:tip={said(b)}>
      <rect x={b.x} y={base - h} width={b.w} height={h} rx="2.5" class="bar" class:own={b.id === id} fill={b.v === null ? 'url(#gd-missing)' : b.id === id ? 'url(#gd-produced)' : undefined} />
    </g>
    {#if b.named}<text class={b.id === id ? 'b' : 'm'} x={b.mid} y={base + 14} font-size="12" text-anchor="middle">{b.id}</text>{/if}
  {/each}
  <path class="base" d="M{a} {base}H{z}" />
  {#if my !== null && median !== null}
    <path class="median" d="M{a} {my}H{z + 6}" />
    <text class="m" x={z + 12} y={Math.min(my - 3, base - 12)} font-size="12">{t('hbroker.median')}</text>
    <text class="b" x={z + 12} y={Math.min(my + 13, base + 4)} font-size="12">{bytes(median)}/s</text>
  {/if}
</DrawPick>

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .bar:not([fill]) {
    fill: color-mix(in srgb, var(--series-1) 14%, var(--surface));
  }
  .bar {
    stroke: var(--border-strong);
  }
  .bar.own {
    stroke: var(--series-1);
    stroke-width: 1.75;
  }
  .base {
    stroke: var(--border-strong);
  }
  .median {
    stroke: var(--text);
    stroke-width: 1.25;
  }
</style>
