<script lang="ts">
  // Two half dials, one in the other: the processor, and the memory of the machine.
  import { loadTone } from './tiles';

  interface Props { cx: number; cy: number; r: number; cpu: number | null; mem: number | null }
  let { cx, cy, r, cpu, mem }: Props = $props();

  const width = $derived(Math.max(5, r / 6));
  const arc = (rr: number, v: number) => `M${cx - rr} ${cy}A${rr} ${rr} 0 0 1 ${(cx + rr * Math.cos(Math.PI * (1 - v))).toFixed(1)} ${(cy - rr * Math.sin(Math.PI * (1 - v))).toFixed(1)}`;
  const part = (v: number) => Math.min(1, Math.max(0.02, v));
</script>

<g stroke-width={width}>
  <path class="bed" d={arc(r, 1)} class:unknown={cpu === null} />
  {#if cpu !== null}<path class="cpu {loadTone(cpu)}" d={arc(r, part(cpu))} />{/if}
  <path class="bed" d={arc(r - width * 1.7, 1)} />
  {#if mem !== null}<path class="mem {loadTone(mem)}" d={arc(r - width * 1.7, part(mem))} />{/if}
</g>

<style>
  path {
    fill: none;
    stroke-linecap: round;
  }
  .bed {
    stroke: var(--border);
    opacity: 0.7;
  }
  .bed.unknown {
    stroke: url(#gd-missing);
    opacity: 1;
  }
  .cpu {
    stroke: var(--muted);
  }
  .mem {
    stroke: color-mix(in srgb, var(--muted) 50%, var(--surface));
  }
  .warn {
    stroke: var(--warn);
  }
  .bad {
    stroke: var(--bad);
  }
</style>
