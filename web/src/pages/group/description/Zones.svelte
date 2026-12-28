<script lang="ts">
  // What the on-screen explanation lights of the drawing, one box per part, seen by nobody: what it reads, the way of the messages, who reads.
  let { x, top, foot }: { /** The edges of the three parts, from left to right. */ x: [number, number, number, number]; top: number; foot: number } = $props();
</script>

{#each ['lu', 'rubans', 'membres'] as zone, i (zone)}
  <rect data-anchor={zone} x={x[i]} y={top} width={Math.max(0, x[i + 1] - x[i])} height={Math.max(0, foot - top)} fill="none" pointer-events="none" />
{/each}
