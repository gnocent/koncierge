<script lang="ts">
  // The replicas of a broker, a square each while they fit: the leaders full, the followers pale, the late ones in red.
  import { squares } from './tiles';

  interface Props { x: number; y: number; w: number; h: number; replicas: number; leaders: number; late: number; most: number; colour: string }
  let { x, y, w, h, replicas, leaders, late, most, colour }: Props = $props();

  const s = $derived(squares(w, h, { replicas, leaders, late }, most));
</script>

{#each s.cells as c, i (i)}
  <rect x={x + c.x} y={y + c.y} width={s.side} height={s.side} rx={s.round} class={c.kind} fill={c.kind === 'late' ? undefined : colour} />
{/each}

<style>
  .leader {
    opacity: 0.78;
  }
  .follower {
    opacity: 0.24;
  }
  .late {
    fill: var(--bad);
    opacity: 0.85;
  }
</style>
