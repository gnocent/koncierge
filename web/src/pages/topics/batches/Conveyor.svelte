<script lang="ts">
  // A conveyor belt: the crates on it, its rollers, and the broker that receives them at the end.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Crate from './Crate.svelte';

  let { x, y, w, crates, plein, c = 46, gap = 7, amber = false, testid }: { x: number; y: number; w: number; crates: number[]; plein: number; c?: number; gap?: number; amber?: boolean; testid: string } = $props();
  const rollers = $derived(Array.from({ length: Math.max(0, Math.ceil((w - 8) / 26)) }, (_, i) => i));
</script>

<g data-testid={testid} data-crates={crates.length}>
  {#each crates as n, i (i)}
    <Crate x={x + 4 + i * (c + gap)} {y} {c} {n} {plein} {amber} />
  {/each}
  <rect {x} y={y + c + 1} width={w} height="11" rx="5.5" fill="url(#lt-gris)" stroke="var(--rack-n)" stroke-width="1" />
  {#each rollers as i (i)}
    <circle cx={x + 8 + i * 26} cy={y + c + 6.5} r="2.6" fill="var(--surface)" stroke="var(--rack-n)" stroke-width="0.9" />
  {/each}
  <path d="M{x + w + 7} {y + c + 6.5}h13m-5 -4.5l5 4.5l-5 4.5" fill="none" stroke="var(--rack-n)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
  <DrawPicto name="broker" x={x + w + 23} y={y + c - 7} size={23} />
</g>
