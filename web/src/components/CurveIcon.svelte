<script lang="ts">
  // The pictogram of a curve, before its title: a small drawing in colours of what it measures
  // (see lib/pictos.ts). Decorative: the title says the same in words.
  import { pictos, type Picto } from '../lib/pictos';

  let { name, size = 20, testid = 'curve-icon' }: { name: Picto; size?: number; testid?: string } = $props();
</script>

<span class="picto" data-testid={testid} data-icon={name}>
  <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[name]}</svg>
</span>

<style>
  .picto {
    display: inline-flex;
    flex: none;
    align-self: center;
  }
  svg {
    display: block;
  }
  /* The outline, the paper, the ink and the strokes of an arrow follow the theme; the colours of the objects do not. */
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
