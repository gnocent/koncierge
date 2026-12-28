<script lang="ts">
  // The sign at the head of a rule: a tick (calm and measured), a bell with a stroke (cut here), a grey dash (nothing to measure, or not yet),
  // a triangle (past its threshold without having rung).
  import Pic from '../../../components/group/draw/DrawPicto.svelte';

  let { kind, size = 18 }: { kind: 'tick' | 'hush' | 'dash' | 'past'; size?: number } = $props();
  const uid = $props.id();
</script>

<svg width={size} height={size} viewBox="0 0 20 20" aria-hidden="true" focusable="false">
  {#if kind === 'tick'}
    <linearGradient id="gs-tick-{uid}" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="low" /><stop offset="1" class="high" /></linearGradient>
    <circle cx="10" cy="10" r="9" fill="url(#gs-tick-{uid})" />
    <path class="tick" d="M6 10.4l2.9 3.2 5.2-6.4" />
  {:else if kind === 'hush'}
    <g opacity="0.75"><Pic name="bell" x={1} y={1} size={18} /></g>
    <path class="under" d="M2 18L18 2" /><path class="stroke" d="M2 18L18 2" />
  {:else if kind === 'dash'}
    <path class="dash" d="M4 10h12" />
  {:else}
    <path class="past" d="M10 2L19 17H1Z" /><path class="mark" d="M10 8v4M10 14.6v.2" />
  {/if}
</svg>

<style>
  svg {
    flex: none;
    display: block;
  }
  .low {
    stop-color: color-mix(in srgb, var(--ok) 65%, var(--surface));
  }
  .high {
    stop-color: var(--ok);
  }
  .tick {
    fill: none;
    stroke: var(--surface);
    stroke-width: 2.4;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .under {
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linecap: round;
  }
  .stroke,
  .dash {
    stroke: var(--muted);
    stroke-width: 2;
    stroke-linecap: round;
  }
  .past {
    fill: color-mix(in srgb, var(--warn) 18%, var(--surface));
    stroke: var(--warn);
    stroke-width: 1.8;
    stroke-linejoin: round;
  }
  .mark {
    stroke: var(--warn);
    stroke-width: 2;
    stroke-linecap: round;
  }
</style>
