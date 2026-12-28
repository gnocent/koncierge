<script lang="ts">
  // What an account may do: granted, refused by an ACL, on a part only, or no ACL (an empty dashed box).
  import { TINTS, tint } from '../../lib/groupDraw';
  import { tip } from '../../lib/tip';

  let { x, y, state, size = 16, bubble }: { x: number; y: number; state: 'allow' | 'deny' | 'partial' | 'none'; size?: number; bubble?: string } = $props();

  const look = $derived(state === 'allow' ? 'ok' : state === 'deny' ? 'bad' : 'warn');
  const at = (kx: number, ky: number) => `${x + size * kx} ${y + size * ky}`;
</script>

<g use:tip={bubble} data-state={state}>
  <rect class="paper" {x} {y} width={size} height={size} rx="4" />
  {#if state === 'none'}
    <rect {x} {y} width={size} height={size} rx="4" fill="none" stroke="var(--border-strong)" stroke-dasharray="3 3" />
  {:else}
    <rect {x} {y} width={size} height={size} rx="4" fill={tint(look, 'chip')} stroke={TINTS[look]} stroke-width="1.4" />
    {#if state === 'allow'}
      <path d="M{at(0.25, 0.52)}L{at(0.43, 0.71)}L{at(0.76, 0.31)}" stroke="var(--ok-ink)" />
    {:else if state === 'deny'}
      <path d="M{at(0.3, 0.3)}L{at(0.7, 0.7)}M{at(0.7, 0.3)}L{at(0.3, 0.7)}" stroke="var(--bad)" />
    {:else}
      <path d="M{at(0.28, 0.5)}L{at(0.72, 0.5)}" stroke="var(--warn)" />
    {/if}
  {/if}
</g>

<style>
  .paper {
    fill: var(--surface);
  }
  path {
    fill: none;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
