<script lang="ts">
  // The one figure of a drawing, its words under it; `x` is its middle, `y` the foot of the figure.
  let { x, y, value, words, level }: { x: number; y: number; value: string; words: string; level?: 'ok' | 'warn' | 'bad' } = $props();
</script>

<text class="b {level ?? ''}" {x} {y} font-size="24" text-anchor="middle">{value}</text>
<text {x} y={y + 19} text-anchor="middle">{words}</text>

<style>
  .ok {
    fill: var(--ok-ink);
  }
</style>
