<svelte:options namespace="svg" />

<script lang="ts">
  // The parts of the racks, from 0 to 100 %, this one against the floor so that its height is its part; the dotted line is the part it
  // should have. `DrawDefs` is on the screen.
  import type { FriezeTools } from '../../components/group/draw/frieze.types';
  import { stacked } from '../../lib/friezeLayout';
  import { area, tint, TINTS } from '../../lib/groupDraw';
  import { pct } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { ShareLine } from './rack';

  let { F, y: top, h: all, line }: { F: FriezeTools; y: number; h: number; line: ShareLine } = $props();

  const y = $derived(top + 8);
  const h = $derived(all - 10);
  const base = $derived(y + h);
  const plot = $derived({ x0: F.a, x1: F.b, base, k: h });
  // The top of each rack: its part on those under it.
  const tops = $derived(line.racks.map((_, i) => line.racks.slice(0, i + 1).map((r) => r.cells).reduce((a, b) => stacked(a, b))));
  const expected = $derived(line.expected === undefined ? undefined : base - line.expected * h);
  const names = $derived.by(() => {
    let low = 0;
    return line.racks.flatMap((r, i) => {
      const v = [...r.cells].reverse().find((x) => x !== null) ?? 0;
      const middle = base - (low + v / 2) * h;
      // In the middle of its part; under its top when the dotted line runs through that middle.
      const at = !i && (expected === undefined || Math.abs(middle - expected) > 14) ? middle + 4.5 : base - (low + v) * h + 17;
      low += v;
      // A part too thin for its name leaves it to the values at the right.
      return v * h >= 14 ? [{ name: r.name, at }] : [];
    });
  });
</script>

{@render F.level(y, pct(100))}
<!-- Narrow, the levels stand inside, where the middle one would run into a rack name. -->
{#if F.a > 40}{@render F.level(base - h / 2, pct(50))}{/if}
<!-- From the top down, so that each covers what stands under it. -->
{#each line.racks.map((r, i) => ({ r, i })).reverse() as { r, i } (r.name)}
  {#each area(tops[i], plot) as p, j (j)}
    <path d={p.fill} fill="var(--surface)" />
    <path data-curve={r.name} d={p.line} fill="none" stroke={TINTS[r.tint]} stroke-width="0" />
    <path d={p.fill} fill={tint(r.tint, i ? 'chip' : 'bed')} opacity={i ? 0.55 : 1} />
    {#if i < line.racks.length - 1}<path d={p.line} fill="none" stroke={TINTS[r.tint]} stroke-width={i ? 1.2 : 2} />{/if}
  {/each}
{/each}
{@render F.base(base)}
{#if line.usual}
  {#each area(line.usual, plot) as p, j (j)}<path class="usual" d={p.line} />{/each}
{/if}
{#each names as n (n.name)}{@render F.said(F.a + 12, n.at, n.name)}{/each}
{#if expected !== undefined}
  <line class="expected" x1={F.a} x2={F.b} y1={expected} y2={expected} />
  {@render F.said(F.b - 8, expected - 6, t('through.share.expected', { p: pct(line.expected! * 100) }), { end: true })}
{/if}

<style>
  .usual {
    fill: none;
    stroke: var(--text);
    stroke-opacity: 0.65;
    stroke-width: 1.25;
  }
  .expected {
    stroke: var(--text);
    stroke-width: 1.5;
    stroke-dasharray: 2 3;
  }
</style>
