<script lang="ts">
  // The table of the cleanup screen (0.50): the candidates of the map and of the timeline as lines, to sort and to copy. One box per line checks
  // the same object as a tile does (same key, same toggle). A click on a heading sorts on it; a name is written whole, wrapped when it is long.
  import type { CleanupReason } from '../../lib/api/cleanup';
  import { bytes, fullDate, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import type { Menage, Picked } from '../../lib/menage';
  import { colorKey, daysSince } from '../../lib/menageMap';
  import { sortMenage, type MenageColumn } from '../../lib/menageTable';
  import { enc, href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';

  let { cluster, m, selected, ontoggle }: { cluster: string; m: Menage; selected: ReadonlySet<string>; ontoggle: (key: string) => void } = $props();

  let col = $state<MenageColumn | null>(null);
  let dir = $state<1 | -1>(1);
  const reasonText = (r: CleanupReason) => t(`menage.reason.${r}` as 'menage.reason.idle');
  const rows = $derived(sortMenage(m, col, dir, reasonText));
  const heads: { id: MenageColumn; key: Key }[] = [
    { id: 'name', key: 'menage.tb.name' },
    { id: 'reason', key: 'menage.tb.reason' },
    { id: 'since', key: 'menage.tb.since' },
    { id: 'partitions', key: 'menage.tb.partitions' },
    { id: 'size', key: 'menage.tb.size' },
  ];
  function sort(id: MenageColumn) {
    if (col === id) dir = dir === 1 ? -1 : 1;
    else [col, dir] = [id, 1];
  }
  const since = (r: Picked) => {
    const d = daysSince(m.collectedAt, r.since);
    return d !== undefined && r.since !== undefined ? `${fullDate(r.since)} · ${t('menage.since.days', { n: d })}` : r.atLeastDays !== undefined ? t(r.kind === 'group' ? 'menage.group.noMembersAtLeast' : 'menage.since.atLeast', { n: r.atLeastDays }) : '–';
  };
</script>

<div class="tabw" data-testid="menage-table">
  <table class="data" aria-label={t('menage.tb.label')}>
    <thead>
      <tr>
        <th class="chk"><span class="sr">{t('menage.tb.check')}</span></th>
        {#each heads as h (h.id)}
          <th class:on={h.id === col} class:num={h.id === 'partitions' || h.id === 'size'} aria-sort={h.id === col ? (dir === 1 ? 'ascending' : 'descending') : undefined}>
            <button type="button" class="plain" onclick={() => sort(h.id)} data-testid={`menage-table-sort-${h.id}`}>{t(h.key)}{h.id === col ? (dir === 1 ? ' ▲' : ' ▼') : ''}</button>
          </th>
        {/each}
        <th>{t('menage.tb.links')}</th>
      </tr>
    </thead>
    <tbody>
      {#each rows as r (r.key)}
        {@const on = selected.has(r.key)}
        {@const k = colorKey(r.reason)}
        <tr data-testid="menage-table-row" data-name={r.name} data-kind={r.kind} data-reason={r.reason} data-checked={on}>
          <td class="chk">
            <button type="button" class="pick" role="checkbox" aria-checked={on} aria-label={t('menage.map.pick', { name: r.name })} data-testid="menage-table-pick" onclick={() => ontoggle(r.key)}>
              <svg viewBox="0 0 14 14" aria-hidden="true"><use href={on ? '#mg-i-coche' : '#mg-i-vide'} /></svg>
            </button>
          </td>
          <td class="nom" data-testid="menage-table-name">{r.name}</td>
          <td class="why">
            <svg viewBox="0 0 14 14" aria-hidden="true">
              <rect x=".5" y=".5" width="13" height="13" rx="3" fill="url(#mg-g-{k})" />
              <rect x=".5" y=".5" width="13" height="13" rx="3" fill="url(#mg-p-{k})" />
              <rect x=".5" y=".5" width="13" height="13" rx="3" fill="none" class="mg-k-{k}" stroke-opacity=".8" />
            </svg>{reasonText(r.reason)}
          </td>
          <td data-testid="menage-table-since">{since(r)}</td>
          <td class="num" data-testid="menage-table-partitions">{r.kind === 'topic' ? num(r.partitions ?? 0) : '–'}</td>
          <td class="num" data-testid="menage-table-size">{r.kind === 'group' ? '–' : r.bytes === undefined ? t('menage.map.unreadItem') : bytes(r.bytes)}</td>
          <td>
            <a class="vers" href={href(`/c/${enc(cluster)}/${r.kind === 'topic' ? 't' : 'g'}/${enc(r.name)}`)} data-testid="menage-table-link-{r.kind}">
              {#if r.kind === 'topic'}<CurveIcon name="cylinder" size={12} />{:else}<Icon name="group" size={12} />{/if}{t(r.kind === 'topic' ? 'menage.sel.topic' : 'menage.sel.group')} ↗
            </a>
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .tabw {
    overflow-x: auto;
  }
  th,
  td {
    padding: var(--s1) var(--s3);
    font-size: var(--t2);
    vertical-align: middle;
  }
  .plain {
    all: unset;
    cursor: pointer;
    font-weight: 600;
    font-size: var(--t1);
    white-space: nowrap;
  }
  .on .plain {
    color: var(--accent);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .chk {
    width: 1%;
  }
  .pick {
    all: unset;
    display: block;
    width: 18px;
    height: 18px;
    cursor: pointer;
  }
  .pick:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .pick svg {
    width: 14px;
    height: 14px;
    margin: var(--s1);
  }
  .nom {
    min-width: 14rem;
    font-weight: 600;
    overflow-wrap: break-word;
  }
  .why {
    white-space: nowrap;
  }
  .why svg {
    width: 12px;
    height: 12px;
    margin-right: var(--s1);
    vertical-align: -1px;
  }
  .num {
    text-align: right;
    white-space: nowrap;
  }
  .vers {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
</style>
