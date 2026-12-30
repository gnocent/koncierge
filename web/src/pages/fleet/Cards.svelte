<script lang="ts">
  // The clusters as cards and tiles, with their legend under them. The cards are the biggest that hold the whole fleet; the box that
  // holds them is measured on what is seen of it, never on what it holds. Under 700 px: one column, and the page scrolls.
  import type { FleetAction, FleetBlock, FleetItem, FleetSpan } from '../../lib/api/home';
  import { t } from '../../lib/i18n';
  import { clusterLevel } from '../../lib/level';
  import { inVoid } from '../../lib/zoomOn';
  import { arrange, GAP, shorten } from './cards';
  import ClusterCard from './ClusterCard.svelte';
  import { faults, type Morning } from './detail';
  import Foot from './Foot.svelte';
  import { linesOf } from './park';
  import type { Words } from './says';
  import Tiles from './Tiles.svelte';

  interface Props {
    items: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    actions: FleetAction[];
    chosen: string | null;
    words: Words;
    morning: Morning;
    span: FleetSpan;
    onpick: (id: string | null, moving?: boolean) => void;
    onspan: (span: FleetSpan) => void;
  }

  let { items, blocks, actions, chosen, words, morning, span, onpick, onspan }: Props = $props();

  // The padding of the drawing, left and right.
  const SIDES = 24;
  let box = $state(0);
  let seen = $state(0);
  const w = $derived(Math.max(0, box - SIDES));
  const narrow = $derived(w > 0 && w < 700);
  const placed = $derived(items.map((c) => ({ id: c.id, c, environment: c.environment || 'none', read: !['never', 'unreachable', 'failed'].includes(c.state), red: clusterLevel(c).niveau === 'bad' })));
  const arr = $derived(arrange(placed, w, seen || 480));
  const lay = $derived(arr.layout);
  // The arrows follow what is drawn: the cards, then the tiles of each environment.
  const ids = $derived([...arr.cards, ...arr.tiles.flatMap((g) => g.clusters)].map((m) => m.id));
  const whole = $derived(arr.cards.map((m) => m.c));
  const cut = $derived(shorten(items.map((c) => c.name)));
  const shorts = $derived(new Map(items.map((c, i) => [c.id, cut[i]])));
  const cardW = $derived((w - GAP * (lay.per - 1)) / lay.per);
  const first = $derived(items.find((c) => c.levels)?.levels);
  const axis = $derived({ end: first?.to_ms ?? Date.now(), period: (first?.span === '7d' ? 7 : 1) * 86_400_000 });
  const config = $derived(
    whole.some((c) => {
      const lines = linesOf(c, blocks[c.id], actions);
      return lines.length > 0 && !!faults(c, blocks[c.id]?.summary ?? c.summary, morning, lines, words);
    }),
  );
</script>

<!-- A click in the void between the cards takes the choice back. -->
<div class="drawing" class:narrow role="presentation" onclick={(e) => chosen !== null && inVoid(e) && onpick(null)}>
  <div class="park" class:narrow role="group" aria-label={t('park.crowd.draw')} bind:clientWidth={box} bind:clientHeight={seen}>
    {#if w > 0}
      <div class="grille" style:grid-template-columns="repeat({lay.per}, minmax(0, 1fr))" style:grid-auto-rows="{lay.height.toFixed(1)}px">
        {#each arr.cards as m (m.id)}
          <ClusterCard c={m.c} block={blocks[m.id]} {actions} {words} {morning} size={lay.size} w={cardW} h={lay.height} short={shorts.get(m.id) ?? m.c.name} {ids} chosen={chosen === m.id} {axis} {onpick} />
        {/each}
      </div>
      {#if arr.tiles.length}
        <Tiles groups={arr.tiles} unit={arr.unit} stacked={arr.stacked} {ids} {blocks} {actions} {chosen} {words} {morning} {axis} {shorts} {onpick} />
      {/if}
    {/if}
  </div>
  <!-- The legend and the period stay in sight while the cards scroll. -->
  <div class="legend">
    <Foot {items} {whole} {blocks} size={lay.size} {config} {span} {onspan} />
  </div>
</div>

<style>
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 420px;
  }
  .drawing.narrow {
    height: auto;
    min-height: 0;
  }
  .park {
    flex: 1 1 0;
    min-height: 0;
    overflow: auto;
    padding: var(--s2) var(--s3) 0;
  }
  .park.narrow {
    flex: none;
    overflow: visible;
  }
  .grille {
    display: grid;
    gap: var(--s2);
    align-content: start;
  }
  .legend {
    position: sticky;
    bottom: 0;
    flex: none;
    width: 100%;
    background: var(--surface);
    border-radius: 0 0 var(--r2) var(--r2);
  }
</style>
