<script lang="ts">
  // The right column when the frame of the values where nothing waits is chosen: each machine (or sub-network) with its members and its delay,
  // sortable by each column, the longest delay first. A click opens the machine; its panel leads back here.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { num } from '../../lib/format';
  import { span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { ConsumerTopology } from '../../lib/api';
  import { quiet, REST_ROWS, restRows, sortRest, type RestSort } from './rest';

  let {
    axis,
    read,
    taken,
    onpick,
    onclose,
  }: {
    axis: 'host' | 'subnet';
    read: ConsumerTopology;
    /** The values the drawing already shows. */
    taken: ReadonlySet<string>;
    onpick: (lu: string) => void;
    onclose?: () => void;
  } = $props();

  let by = $state<RestSort>('third');
  let up = $state(false);
  const all = $derived(restRows(axis, read, taken));
  const sorted = $derived(sortRest(all, by, up));
  const shown = $derived(sorted.slice(0, REST_ROWS));
  const third = (v: number | undefined) => (v === undefined ? '–' : axis === 'subnet' ? num(v) : v <= 0 ? t('gboard.row.upToDate') : span(v / 1000));
  const sort = (k: RestSort) => {
    up = by === k ? !up : false;
    by = k;
  };
  const cols = $derived<{ id: RestSort; label: string }[]>([
    { id: 'name', label: t(axis === 'subnet' ? 'around.subnet' : 'gboard.rest.machine') },
    { id: 'members', label: t('topo.card.members') },
    { id: 'third', label: t(axis === 'subnet' ? 'gboard.rest.hosts' : 'gboard.rest.delay') },
  ]);
</script>

<div data-testid="groups-rest">
  <ObjectDetail icon={axis === 'subnet' ? 'subnet' : 'machine'} title={tn(`gboard.chain.more.${axis}`, quiet(all))} sub={t('gboard.chain.nothing')} rows={[]} links={[]} {onclose} closeTestid="groups-detail-close">
    {#snippet below()}
      <table>
        <thead>
          <tr>
            {#each cols as c (c.id)}
              <th class:num={c.id !== 'name'} aria-sort={by === c.id ? (up === (c.id === 'name') ? 'descending' : 'ascending') : 'none'}>
                <button type="button" onclick={() => sort(c.id)} data-testid="groups-rest-sort-{c.id}">{c.label}{#if by === c.id} {up === (c.id === 'name') ? '▼' : '▲'}{/if}</button>
              </th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each shown as r (r.value)}
            <tr>
              <td><button type="button" class="name" title={r.value} onclick={() => onpick(`${axis}:${r.value}`)} data-testid="groups-rest-row">{r.value}</button></td>
              <td class="num">{num(r.members)}</td>
              <td class="num" class:ok={axis === 'host' && r.third === 0} class:bad={r.late}>{third(r.third)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if all.length > shown.length}<p class="more" data-testid="groups-rest-more">{tn('gboard.rest.more', all.length - shown.length)}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--t2);
  }
  th,
  td {
    padding: var(--s1);
    border-bottom: 1px solid var(--border);
    text-align: left;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  th button {
    color: var(--muted);
    font-weight: 400;
    background: none;
    border: 0;
    padding: 0;
    cursor: pointer;
  }
  .name {
    font-weight: 600;
    background: none;
    border: 0;
    padding: 0;
    cursor: pointer;
    max-width: 14em;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text);
  }
  .ok {
    color: var(--ok-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
  .more {
    color: var(--muted);
    font-size: var(--t2);
  }
</style>
