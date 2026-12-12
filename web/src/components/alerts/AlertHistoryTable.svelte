<script lang="ts">
  // The history as a table, one line for each episode: what, which object, from when to when, how it ended, who saw it, and its
  // address. A click on a heading sorts on it.
  import { alertAddress, cutMiddle, outcomeOf, sortHistory, type HistoryColumn } from '../../lib/alerts';
  import type { AlertEpisode } from '../../lib/api';
  import { dateTime, duration } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';

  let { episodes, publicUrl, cluster, onopen }: { episodes: AlertEpisode[]; publicUrl: string; cluster: string; onopen: (e: AlertEpisode) => void } = $props();

  let col = $state<HistoryColumn>('opened');
  let dir = $state<1 | -1>(-1);
  const rows = $derived(sortHistory(episodes, col, dir));
  const heads: { id: HistoryColumn | null; key: Key }[] = [
    { id: 'kind', key: 'al.tab.kind' },
    { id: 'object', key: 'al.tab.object' },
    { id: 'opened', key: 'al.tab.when' },
    { id: 'outcome', key: 'al.tab.outcome' },
    { id: 'seen', key: 'al.tab.seen' },
    { id: null, key: 'al.tab.link' },
  ];

  function sort(id: HistoryColumn | null) {
    if (!id) return;
    if (col === id) dir = dir === 1 ? -1 : 1;
    else [col, dir] = [id, id === 'opened' ? -1 : 1];
  }

  // A plain left click opens the episode in the page; Ctrl, Meta, Shift and the middle button keep the real link (new tab or window).
  const plain = (ev: MouseEvent) => !(ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.button !== 0);

  const outcome = (e: AlertEpisode) => {
    const o = outcomeOf(e);
    return o === 'open' ? t('al.out.open') : o === 'cut' ? t('al.out.cut') : o === 'taken' ? t('al.out.taken', { who: e.taken?.by ?? '' }) : t('al.out.alone');
  };
</script>

<div class="tabw">
  <table class="data" data-testid="alert-history-table">
    <thead>
      <tr>
        {#each heads as h}
          <th class:on={h.id === col} aria-sort={h.id === col ? (dir === 1 ? 'ascending' : 'descending') : undefined}>
            {#if h.id}<button type="button" class="plain" onclick={() => sort(h.id)} data-testid={`alert-sort-${h.id}`}>{t(h.key)}{h.id === col ? (dir === 1 ? ' ▲' : ' ▼') : ''}</button>{:else}{t(h.key)}{/if}
          </th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each rows as e (e.id)}
        <tr data-testid="alert-history-row" data-id={e.id} data-outcome={outcomeOf(e)}>
          <td><span class="severity {e.severity}">{t(`events.severity.${e.severity}` as Key)}</span> {tk(`alerts.kind.${e.kind}`, {}, e.kind)}{#if e.root} <a class="linkedtag" href={`/c/${enc(cluster)}/alerts?a=${e.root}`} title={t('al.link.root')} onclick={(ev) => plain(ev) && (ev.preventDefault(), onopen({ ...e, id: e.root as number }))} data-testid="alert-history-linked">{t('al.hist.linked')} ↗</a>{/if}</td>
          <td class="mono" title={e.subject || (e.items ?? []).join(', ')}>{cutMiddle(e.subject || e.items?.[0] || '—', 30)}{e.total_peak > 1 ? ` +${e.total_peak - 1}` : ''}</td>
          <td class="when">{dateTime(e.opened)} → {e.closed ? dateTime(e.closed) : t('al.band.open')}{e.closed ? ` (${duration(e.closed - e.opened)})` : ''}</td>
          <td data-testid="alert-outcome">{outcome(e)}</td>
          <td>{e.seen.length ? e.seen.map((s) => s.user).join(', ') : t('al.tab.never')}</td>
          <td><a href={`/c/${enc(cluster)}/alerts?a=${e.id}`} title={alertAddress(publicUrl, location.origin, e.cluster, e.id)} onclick={(ev) => plain(ev) && (ev.preventDefault(), onopen(e))} data-testid="alert-history-link">{e.ref}</a></td>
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
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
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
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
