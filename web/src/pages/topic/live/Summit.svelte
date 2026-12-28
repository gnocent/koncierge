<svelte:options namespace="svg" />

<script lang="ts">
  // The highest point of a curve, said inside its area with its value: under the point, beside it when the area is too thin there.
  import { textWidth } from '../../../lib/fitText';
  import type { FriezeTools } from '../../../components/group/draw/frieze.types';
  import { TINTS } from '../../../lib/groupDraw';

  let { F, cells, base, k, say, ceil = -Infinity }: { F: FriezeTools; cells: (number | null)[]; base: number; k: number; say: (v: number, col: number) => string; /** The top of the band. */ ceil?: number } = $props();

  const top = $derived(Math.max(...cells.map((v) => v ?? -Infinity)));
  const col = $derived(cells.indexOf(top));
</script>

{#if F.at === null && top > 0}
  {@const px = F.mid(col)}
  {@const py = base - top * k}
  {@const words = say(top, col)}
  {@const half = textWidth(words, '600 13px sans-serif') / 2 + 4}
  {@const inside = base - py >= 30}
  <circle class="dot" cx={px} cy={py} r="3.5" stroke={TINTS.produced} />
  <text class="b halo" x={Math.min(F.b - half, Math.max(F.a + half, inside ? px : px + half + 6))} y={inside ? py + 19 : Math.max(ceil + 13, py - 4)} text-anchor="middle">{words}</text>
{/if}

<style>
  .dot {
    fill: var(--surface);
    stroke-width: 2;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
</style>
