<script lang="ts">
  // A row that can be chosen, over the whole width of the drawing: its ground takes the click, its blue ring says it is the one chosen.
  let { y, h, w, on }: { y: number; h: number; w: number; on: boolean } = $props();
</script>

<rect class:on x="7" {y} width={Math.max(0, w - 14)} height={h} rx="8" />

<style>
  rect {
    fill: transparent;
  }
  rect.on {
    fill: color-mix(in srgb, var(--accent) 7%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
