<script lang="ts">
  // The Table view of the fleet: one row for each cluster, the figures as bars and gauges on one scale from row to row (no bare
  // value). The detail is in the column on the right; a click on a row opens it. The bodies come from the blocks in view.
  import CurveIcon from '../CurveIcon.svelte';
  import type { FleetBlock as Body, FleetItem } from '../../lib/api';
  import { bytes, num, rate } from '../../lib/format';
  import { clusterLevel, isUnseen } from '../../lib/fleet';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  type Watch = (node: HTMLElement, id: string) => { destroy(): void };
  let { items, bodies, opened = null, onopen, watch }: { items: FleetItem[]; bodies: Record<string, Body | undefined>; opened?: string | null; onopen: (id: string) => void; watch?: Watch } = $props();

  // One scale for the produced and read bars of the whole table, so that rows compare.
  const top = $derived(Math.max(0, ...items.flatMap((c) => [bodies[c.id]?.summary.produce ?? 0, bodies[c.id]?.summary.read ?? 0])));
  const pct = (v: number | undefined) => (top > 0 && v !== undefined ? Math.max(3, Math.round((v / top) * 100)) : 0);
  const fill = (b?: Body) => (b?.summary.storage && b.summary.storage.total > 0 ? Math.min(100, Math.round((b.summary.storage.used / b.summary.storage.total) * 100)) : undefined);
  const levels = (c: FleetItem) =>
    (
      [
        { level: 'severe', n: c.counts.severe },
        { level: 'warn', n: c.counts.warn },
        { level: 'info', n: c.counts.info },
        { level: 'upcoming', n: c.counts.upcoming },
      ] as const
    ).filter((l) => l.n > 0);
  const total = (c: FleetItem) => c.counts.severe + c.counts.warn + c.counts.info + c.counts.upcoming;
  const none = (_n: HTMLElement, _id: string) => ({ destroy() {} });
  const observe = $derived(watch ?? none);
</script>

<table class="fleet-table" data-testid="fleet-table">
  <colgroup>
    <col style="width: 22%" /><col style="width: 14%" /><col style="width: 10%" /><col style="width: 12%" /><col style="width: 12%" /><col style="width: 13%" /><col style="width: 6%" /><col style="width: 11%" />
  </colgroup>
  <thead>
    <tr>
      <th>{t('fleet.table.cluster')}</th>
      <th>{t('fleet.table.env')}</th>
      <th>{t('fleet.table.issues')}</th>
      <th>{t('fleet.fig.produced')}</th>
      <th>{t('fleet.fig.read')}</th>
      <th>{t('fleet.fig.storage')}</th>
      <th>{t('fleet.table.brokers')}</th>
      <th>{t('fleet.table.kafka')}</th>
    </tr>
  </thead>
  <tbody>
    {#each items as c (c.id)}
      {@const b = bodies[c.id]}
      {@const f = fill(b)}
      {@const ok = c.state === 'ok'}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
      <tr class:open={opened === c.id} class:unseen={isUnseen(c)} data-testid={`fleet-table-row-${c.id}`} data-state={c.state} data-level={clusterLevel(c).niveau} use:observe={c.id} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && onopen(c.id)}>
        <td class="cl">
          <button type="button" class="link" aria-expanded={opened === c.id} onclick={() => onopen(c.id)} data-testid={`fleet-table-open-${c.id}`}>
            <span class="name" use:tip={c.name}>{c.name}</span>
            {#if c.id !== c.name}<span class="id mono muted" use:tip={c.id}>{c.id}</span>{/if}
          </button>
        </td>
        <td class="muted" title={t(`home.environment.${c.environment || 'none'}` as Key)}>{t(`home.environment.${c.environment || 'none'}` as Key)}</td>
        <td>
          {#if ok}
            <span class="stack" role="img" aria-label={levels(c).map((l) => tn(`fleet.pill.${l.level}` as PluralKey, l.n)).join(', ') || t('fleet.table.none')} data-testid={`fleet-table-issues-${c.id}`} data-n={total(c)}>
              {#each levels(c) as l (l.level)}<i data-level={l.level} data-n={l.n} style:flex-grow={l.n}></i>{/each}
            </span>
          {:else}
            <span class="muted state">{t(`fleet.state.${c.state}` as Key)}</span>
          {/if}
        </td>
        <td>
          <span class="fig" title={t('fleet.fig.produced')}><span class="bar"><i style:width={`${pct(b?.summary.produce)}%`}></i></span><b>{b?.summary.produce !== undefined ? `${rate(b.summary.produce)} msg/s` : '—'}</b></span>
        </td>
        <td>
          <span class="fig" title={t('fleet.fig.read')}><span class="bar"><i style:width={`${pct(b?.summary.read)}%`}></i></span><b>{b?.summary.read !== undefined ? `${rate(b.summary.read)} msg/s` : '—'}</b></span>
        </td>
        <td>
          <span class="fig" title={t('fleet.fig.storage')}>
            <span class="bar gauge" class:warn={f !== undefined && f >= 80} role="img" aria-label={f !== undefined ? `${f} %` : '—'} data-part={f}><i style:width={`${f ?? 0}%`}></i></span>
            <b>{b?.summary.storage ? `${bytes(b.summary.storage.used)}${f !== undefined ? ` · ${f} %` : ''}` : '—'}</b>
          </span>
        </td>
        <td><span class="brk" title={tn('fleet.brokers', c.totals.brokers)}><CurveIcon name="broker" size={13} testid="fleet-table-brokers" />{num(c.totals.brokers)}</span></td>
        <td class="mono muted" title={b?.summary.version ?? undefined}>{b?.summary.version ?? '—'}</td>
      </tr>
    {/each}
  </tbody>
</table>

<style>
  .fleet-table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
  }
  th {
    text-align: left;
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 600;
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
  }
  td {
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  tr {
    cursor: pointer;
  }
  tbody tr.open {
    background: var(--accent-soft);
  }
  tr.unseen {
    border-style: dashed;
  }
  .link {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    width: 100%;
    min-width: 0;
    max-width: 100%;
    border: 0;
    background: none;
    color: var(--text);
    text-align: left;
    cursor: pointer;
  }
  .name {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .id {
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .stack {
    display: flex;
    height: var(--s2);
    min-width: 4rem;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .stack i {
    display: block;
    flex-basis: 0;
    background: var(--accent);
  }
  .stack i[data-level='severe'] {
    background: var(--bad);
  }
  .stack i[data-level='warn'] {
    background: var(--warn);
  }
  /* the value on top, its bar under it: the bar no longer takes width from the value (no figure cut at 1280 px) */
  .fig {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    font-size: var(--t1);
  }
  .fig b {
    grid-row: 1;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .bar {
    height: var(--s1);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .bar.warn i {
    background: var(--warn);
  }
  /* a state (« Lecture en cours ») goes onto two lines rather than being cut */
  .state {
    white-space: normal;
  }
  .brk {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
</style>
