<script lang="ts">
  // The small drawing of one setting, in the width its box leaves it; the default is a dashed mark.
  import { tint, type Tint } from '../../../lib/groupDraw';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import type { Sketched } from './boxes';

  let { sketch: m, level, x, y, w }: { sketch: Sketched; level: 'warn' | 'bad' | null; x: number; y: number; w: number } = $props();

  const KEYS = [['a', true], ['b', false], ['a', false]] as const;
  const good = (name: Tint): Tint => level ?? name;
  const copy = $derived(m.kind === 'copies' ? Math.min(32, w / Math.min(m.copies, 7)) : 0);
  const seg = $derived(m.kind === 'segments' ? Math.min(26, (w - 4) / m.fills.length) : 0);
</script>

<g transform="translate({x} {y})">
  {#if m.kind === 'copies'}
    {#each { length: Math.min(m.copies, 7) }, i (i)}
      <rect class="box" class:empty={i >= m.needed} x={i * copy} width={copy - 6} height="20" rx="5" fill={i < m.needed ? tint(good('produced'), 'chip') : 'none'} style:stroke={i < m.needed ? `var(--${level ?? 'series-1'})` : undefined} />
    {/each}
    {#if m.copies * copy + 90 < w}<text class="m" x={m.copies * copy + 4} y="14.5">{m.needed < m.copies ? t('tset.box.margin', { n: m.copies - m.needed }) : t('tset.box.all')}</text>{/if}
  {:else if m.kind === 'segments'}
    {#each m.fills as fill, i (i)}<rect class="seg" x={i * seg} y="2" width={Math.max(1, (seg - 3) * fill)} height="16" rx="3" fill={tint('plain', 'chip')} />{/each}
    {#if m.fills.length * seg + 100 < w}<text class="m" x={m.fills.length * seg + 4} y="14.5">{t('tset.box.usual', { n: num(Math.round(m.times * 10) / 10) })}</text>{/if}
  {:else if m.kind === 'keys'}
    {#each KEYS as [k, gone], i (i)}
      <rect class="box" class:empty={gone} x={i * 32} width="26" height="20" rx="5" fill={gone ? 'none' : tint('produced', 'chip')} />
      <text class={gone ? 'm' : 'b'} x={i * 32 + 13} y="14.5" text-anchor="middle">{k}</text>
    {/each}
  {:else if m.kind === 'oldest'}
    {#each { length: 5 }, i (i)}<rect class="box" class:empty={i < 2} x={i * 32} width="26" height="20" rx="5" fill={i < 2 ? 'none' : tint('produced', 'chip')} />{/each}
  {:else if m.kind === 'size'}
    <rect class="track" y="4" width={w} height="12" rx="4" />
    <rect y="4" width={w * m.largest} height="12" rx="4" fill={tint(good('plain'), 'bed')} style:stroke="var(--{level ?? 'disk'})" />
    <path class="limit" d="M{w * m.limit} 0v20" />
  {:else}
    <rect class="track" y="4" width={w} height="12" rx="4" />
    <rect y="4" width={w * m.value} height="12" rx="4" fill={tint(good('produced'), 'bed')} style:stroke="var(--{level ?? 'series-1'})" />
    <path class="def" d="M{w * m.def} 1v18" />
  {/if}
</g>

<style>
  .box {
    stroke: var(--series-1);
    stroke-width: 1.4;
  }
  .empty {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .seg {
    stroke: var(--disk);
  }
  .track {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.8;
  }
  .def {
    stroke: var(--muted);
    stroke-width: 1.6;
    stroke-dasharray: 3 2;
  }
  text {
    fill: var(--text);
    font-size: var(--t2);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
</style>
