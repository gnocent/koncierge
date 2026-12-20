<script lang="ts">
  // The row of tiles of every band of indicators (0.42): n columns when each tile keeps at least 150 px, otherwise two even rows
  // (ceil(n / 2) columns), and two columns below two tiles of 150 px. Only the width (a number) is read, never the tiles.
  import { setContext, type Snippet } from 'svelte';
  import type { Niveau } from '../../lib/frame.svelte';

  const MIN_DEFAULT = 150;
  const GAP = 8;

  let { n, min = MIN_DEFAULT, label, testid, class: extra, role, cap, cols: fixed, style, children }: { n: number; /** The narrowest a tile may get before the band folds in two rows (default 150). */ min?: number; /** The columns, when the caller measured the room (a dashboard block). */ cols?: number; style?: string; label?: string; testid?: string; class?: string; role?: string; /** The level served for the object of the sheet: no tile is graver than it (`ok`, `warn`). */ cap?: Niveau; children: Snippet } = $props();
  setContext('bandCap', () => cap);

  let width = $state(0);
  const cols = $derived.by(() => {
    if (fixed) return fixed;
    if (width <= 0) return n;
    if (width < 2 * min + GAP) return 2;
    return (width - (n - 1) * GAP) / n >= min ? n : Math.ceil(n / 2);
  });
</script>

<div class="band {extra ?? ''}" style:grid-template-columns="repeat({cols}, minmax(0, 1fr))" {style} bind:clientWidth={width} {role} aria-label={label} data-testid={testid}>
  {@render children()}
</div>

<style>
  .band {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
</style>
