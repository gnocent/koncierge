<script lang="ts">
  // A round mark laid on a drawing: done, at fault, to watch, or not known. `label` is what a screen reader and the bubble say.
  interface Props { x: number; y: number; r?: number; state: 'ok' | 'bad' | 'warn' | 'unknown'; label: string }

  let { x, y, r = 8, state, label }: Props = $props();

  // Drawn for a radius of 8.
  const SHAPES = {
    ok: 'M-3.8 0.2L-1.2 3.1L3.9 -2.9',
    bad: 'M-3 -3L3 3M3 -3L-3 3',
    warn: 'M0 -4.2V0.8M0 3.8v0.1',
    unknown: 'M-2.5 -2.1C-2.3 -5 2.6 -5 2.6 -2.1C2.6 -0.4 0 -0.3 0 1.4M0 4.2v0.1',
  };
</script>

<g class={state} transform="translate({x} {y})" role="img" aria-label={label}>
  <title>{label}</title>
  <circle {r} />
  <path d={SHAPES[state]} transform="scale({r / 8})" />
</g>

<style>
  circle {
    fill: var(--surface);
    stroke-width: 1.6;
  }
  path {
    fill: none;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .ok circle {
    stroke: var(--ok);
  }
  .ok path {
    stroke: var(--ok-ink);
  }
  .bad circle {
    stroke: var(--bad);
  }
  .bad path {
    stroke: var(--bad-ink);
  }
  .warn circle {
    stroke: var(--warn);
  }
  .warn path {
    stroke: var(--warn-ink);
  }
  .unknown circle {
    stroke: var(--mute);
    stroke-dasharray: 3 2.5;
  }
  .unknown path {
    stroke: var(--muted);
  }
</style>
