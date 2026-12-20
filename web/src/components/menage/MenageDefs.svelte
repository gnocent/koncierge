<script lang="ts">
  // The paints of the cleanup screen (0.50), drawn once in the page: a gradient and a pattern of hatching per reason (no flat fill), the
  // grey of what still serves, the checked and the empty box. The tiles, the map and the pills point to them by `url(#mg-…)`.
  const KEYS = ['never', 'empty', 'idle', 'noreader', 'nomembers'] as const;
</script>

<svg viewBox="0 0 1 1" width="0" height="0" style="position:absolute" aria-hidden="true" focusable="false">
  <defs>
    {#each KEYS as k (k)}
      <linearGradient id="mg-g-{k}" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" style="stop-color:var(--mg-{k})" stop-opacity=".46" />
        <stop offset="1" style="stop-color:var(--mg-{k})" stop-opacity=".12" />
      </linearGradient>
    {/each}
    <linearGradient id="mg-g-sert" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" style="stop-color:var(--mute)" stop-opacity=".2" />
      <stop offset="1" style="stop-color:var(--mute)" stop-opacity=".05" />
    </linearGradient>
    <linearGradient id="mg-g-coche" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" style="stop-color:var(--accent)" stop-opacity=".8" />
      <stop offset="1" style="stop-color:var(--accent)" />
    </linearGradient>
    <pattern id="mg-p-never" width="7" height="7" patternUnits="userSpaceOnUse"><circle cx="3.5" cy="3.5" r="1.25" class="mg-f-never" opacity=".7" /></pattern>
    <pattern id="mg-p-empty" width="6" height="6" patternUnits="userSpaceOnUse"><rect y="2.4" width="6" height="1.2" class="mg-f-empty" opacity=".55" /></pattern>
    <pattern id="mg-p-idle" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="1.6" height="7" class="mg-f-idle" opacity=".6" /></pattern>
    <pattern id="mg-p-noreader" width="9" height="9" patternUnits="userSpaceOnUse" patternTransform="rotate(-45)">
      <rect width="1.4" height="9" class="mg-f-noreader" opacity=".5" />
      <rect width="9" height="1.4" class="mg-f-noreader" opacity=".28" />
    </pattern>
    <pattern id="mg-p-nomembers" width="6" height="6" patternUnits="userSpaceOnUse"><rect x="2.4" width="1.2" height="6" class="mg-f-nomembers" opacity=".55" /></pattern>
    <pattern id="mg-hach" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="7" style="fill:var(--mute)" opacity=".34" /></pattern>
    <symbol id="mg-i-coche" viewBox="0 0 14 14">
      <rect x=".5" y=".5" width="13" height="13" rx="3.5" fill="url(#mg-g-coche)" style="stroke:var(--accent)" />
      <path d="M3.4 7.3l2.5 2.5 4.8-5.4" fill="none" style="stroke:var(--surface)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
    </symbol>
    <symbol id="mg-i-vide" viewBox="0 0 14 14">
      <rect x=".5" y=".5" width="13" height="13" rx="3.5" style="fill:var(--surface);stroke:var(--muted)" />
    </symbol>
  </defs>
</svg>

<style>
  :global(:root) {
    --mg-never: var(--series-2);
    --mg-empty: var(--series-3);
    --mg-idle: var(--series-4);
    --mg-noreader: var(--series-1);
    --mg-nomembers: color-mix(in srgb, var(--bad) 62%, var(--series-2));
  }
  :global(.mg-f-never) { fill: var(--mg-never); }
  :global(.mg-f-empty) { fill: var(--mg-empty); }
  :global(.mg-f-idle) { fill: var(--mg-idle); }
  :global(.mg-f-noreader) { fill: var(--mg-noreader); }
  :global(.mg-f-nomembers) { fill: var(--mg-nomembers); }
  :global(.mg-k-never) { stroke: var(--mg-never); }
  :global(.mg-k-empty) { stroke: var(--mg-empty); }
  :global(.mg-k-idle) { stroke: var(--mg-idle); }
  :global(.mg-k-noreader) { stroke: var(--mg-noreader); }
  :global(.mg-k-nomembers) { stroke: var(--mg-nomembers); }
  :global(.mg-k-sert) { stroke: var(--mute); }
</style>
