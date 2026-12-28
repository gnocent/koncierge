<script lang="ts">
  // The sign of a check, `x` at its left edge and `y` at its middle. Beside the ticks and crosses of the other screens it
  // needs « for information », « nothing to compare » and a grey tick: what was good when read, and may no longer be.
  import type { Mark } from './shape';

  let { x, y, mark, label }: { x: number; y: number; mark: Mark; label: string } = $props();
</script>

{#if mark !== 'none'}
  <g class={mark} transform="translate({x + 7} {y})" role="img" aria-label={label} data-mark={mark}>
    <circle r={mark === 'idle' ? 6.5 : 7} style={mark === 'unsure' ? 'fill: url(#gd-missing)' : undefined} />
    {#if mark === 'ok' || mark === 'past'}
      <path d="M-3.4 0.2l2.3 2.4 4.4-5" />
    {:else if mark === 'bad' || mark === 'warn'}
      <path d="M-2.4 -2.4l4.8 4.8M2.4 -2.4l-4.8 4.8" />
    {:else if mark === 'info'}
      <rect x="-2.5" y="-2.5" width="5" height="5" rx="1" />
    {/if}
  </g>
{/if}

<style>
  circle {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-width: 1.2;
  }
  path {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.7;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .ok circle {
    fill: color-mix(in srgb, var(--ok) 12%, var(--surface));
    stroke: var(--ok);
  }
  .ok path {
    stroke: var(--ok);
  }
  .warn circle {
    fill: color-mix(in srgb, var(--warn) 10%, var(--surface));
    stroke: var(--warn);
  }
  .warn path {
    stroke: var(--warn);
  }
  .bad circle {
    fill: color-mix(in srgb, var(--bad) 9%, var(--surface));
    stroke: var(--bad);
  }
  .bad path {
    stroke: var(--bad);
  }
  .info circle {
    stroke: var(--text);
  }
  .info rect {
    fill: var(--text);
  }
  .idle circle {
    stroke-dasharray: 2.5 2;
  }
</style>
