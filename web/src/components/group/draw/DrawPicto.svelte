<script lang="ts">
  // A pictogram inside a drawing, in the colours of the theme.
  import { pictos, type Picto } from '../../../lib/pictos';

  let { name, x, y, size = 16 }: { name: Picto; x: number; y: number; size?: number } = $props();
</script>

<svg class="picto" {x} {y} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[name]}</svg>

<style>
  .picto {
    pointer-events: none;
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
