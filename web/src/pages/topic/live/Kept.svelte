<svelte:options namespace="svg" />

<script lang="ts">
  // What one copy has gained or lost since the start of the period, around zero. A column without a measure is hatched.
  import type { FriezeTools } from '../../../components/group/draw/frieze.types';
  import { bytes } from '../../../lib/format';
  import { area, holes } from '../../../lib/groupDraw';
  import { clearOf } from '../../../lib/friezeLayout';
  import { keptFrame } from './bands';

  let { F, y, h, delta, say, marks = [] }: { F: FriezeTools; y: number; h: number; delta: (number | null)[]; say: (change: string) => string; /** The instants of the marks, ms. */ marks?: number[] } = $props();

  const frame = $derived(keptFrame(delta, y, h));
  const k = $derived(frame.k);
  const base = $derived(frame.base);
  const known = $derived(delta.filter((v): v is number => v !== null));
  const end = $derived(known.at(-1));
  const col = (i: number) => F.a + (i * (F.b - F.a)) / delta.length;
</script>

{#each area(delta, { x0: F.a, x1: F.b, base, k }) as s (s.line)}
  <path d={s.fill} fill="color-mix(in srgb, var(--accent) 22%, transparent)" />
  <path data-curve="kept" d={s.line} fill="none" stroke="var(--accent)" stroke-width="1.6" />
{/each}
{#each holes(delta) as q (q.from)}
  <rect x={col(q.from)} {y} width={col(q.to) - col(q.from)} height={h} rx="4" fill="url(#gd-missing)" opacity="0.55" />
{/each}
{@render F.base(base)}
{#if end !== undefined}
  {@const words = say(`${end < 0 ? '−' : '+'}${bytes(Math.abs(end))}`)}
  <text class="b halo" x={clearOf(F.b - 8, words.length * 7.6, marks.map(F.x))} y={frame.textY} text-anchor="end">{words}</text>
{/if}

<style>
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
</style>
