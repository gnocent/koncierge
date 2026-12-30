<script lang="ts">
  // The clusters that do not fit in cards: tiles, by environment, in a block of their own.
  import type { FleetAction, FleetBlock, FleetItem } from '../../lib/api/home';
  import { t, type Key } from '../../lib/i18n';
  import { TILE } from './cards';
  import ClusterCard from './ClusterCard.svelte';
  import type { Morning } from './detail';
  import type { Words } from './says';

  interface Props {
    groups: { environment: string; clusters: { id: string; c: FleetItem }[]; cols: number }[];
    unit: number;
    stacked: boolean;
    ids: string[];
    blocks: Record<string, FleetBlock | undefined>;
    actions: FleetAction[];
    chosen: string | null;
    words: Words;
    morning: Morning;
    axis: { end: number; period: number };
    shorts: Map<string, string>;
    onpick: (id: string | null, moving?: boolean) => void;
  }

  let { groups, unit, stacked, ids, blocks, actions, chosen, words, morning, axis, shorts, onpick }: Props = $props();
  const columns = $derived(stacked ? '1fr' : groups.map((g) => `${(g.cols * unit + 8).toFixed(1)}px`).join(' '));
</script>

<div class="envs" style:grid-template-columns={columns}>
  {#each groups as g (g.environment)}
    <div class="ev" data-anchor="reste">
      <h3>{t(`home.environment.${g.environment}` as Key)}<i>{g.clusters.length}</i></h3>
      <div class="vg" style:grid-template-columns="repeat({stacked ? 2 : g.cols}, minmax(0, 1fr))" style:grid-auto-rows="{TILE.h}px">
        {#each g.clusters as m (m.id)}
          <ClusterCard c={m.c} block={blocks[m.id]} {actions} {words} {morning} size="t" w={unit} h={TILE.h} short={shorts.get(m.id) ?? m.c.name} {ids} chosen={chosen === m.id} {axis} {onpick} />
        {/each}
      </div>
    </div>
  {/each}
</div>

<style>
  .envs {
    display: grid;
    gap: var(--s2);
    margin-top: var(--s2);
    align-items: stretch;
  }
  .ev {
    background: color-mix(in srgb, var(--muted) 7%, transparent);
    border-radius: var(--r2);
    padding: var(--s1);
  }
  h3 {
    margin: 0 var(--s1) var(--s1);
    font-size: var(--t2);
    font-weight: 600;
    display: flex;
    justify-content: space-between;
    line-height: 19px;
  }
  h3 i {
    font-style: normal;
    font-weight: 400;
    color: var(--muted);
  }
  .vg {
    display: grid;
    gap: var(--s1);
  }
</style>
