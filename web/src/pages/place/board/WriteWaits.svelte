<script module lang="ts">
  let clips = 0;
</script>

<script lang="ts">
  // The wires of the axis Write: from the edge of each broker that waits to the broker it waits for, in amber, under the tiles. They run along
  // their row, then gather in the aisle before the broker that is waited for. A plan draws them several times, each clipped to a rack or to a
  // machine, so that they stand above the ground of each and below the tiles.
  import { t, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { Box } from './plan';
  import { wiresIn, type Wire } from './writeDraw';

  interface Props { wires: readonly Wire[]; clip: Box }
  let { wires, clip }: Props = $props();

  const id = `wr-clip-${++clips}`;
  const drawn = $derived(wiresIn(wires, clip));
  const said = (from: number, to: number) => t('wr.wire' as Key, { from, to });
</script>

{#if drawn.length}
  <clipPath {id}><rect x={clip.x} y={clip.y} width={clip.w} height={clip.h} /></clipPath>
  <g clip-path={`url(#${id})`} data-testid="board-write-wires">
    {#each drawn as wire (`${wire.from}-${wire.to}`)}
      <g use:tip={said(wire.from, wire.to)} data-testid={`board-write-wire-${wire.from}-${wire.to}`}>
        <path class="wire" d={wire.d} stroke-width={wire.width} />
        <path class="hit" d={wire.d} stroke-width={Math.max(wire.width, 6)} />
      </g>
    {/each}
  </g>
{/if}

<style>
  .wire {
    fill: none;
    stroke: var(--warn);
    opacity: 0.5;
    stroke-linecap: round;
    stroke-linejoin: round;
    pointer-events: none;
  }
  .hit {
    fill: none;
    stroke: transparent;
    pointer-events: stroke;
  }
</style>
