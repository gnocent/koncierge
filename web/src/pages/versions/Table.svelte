<script lang="ts">
  // The versions as a table, a line a broker; the column of the climb only during one. Under it, every finalised feature level read.
  import { useZoom } from '../../lib/zoomContext';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import type { ClusterFeature } from '../../lib/api';
  import { num, timeOfDay } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { compareLabels } from '../../lib/versionsPure';
  import type { BrokerLine } from './facts';

  let {
    lines,
    features,
    leader,
    to,
    now,
    openId,
    onpick,
  }: {
    lines: BrokerLine[];
    /** undefined while not answered, null when not read. */
    features: ClusterFeature[] | null | undefined;
    leader: number | undefined;
    /** The version of the climb; absent without one. */
    to: string | undefined;
    now: number;
    openId: number | null;
    onpick: (id: number) => void;
  } = $props();

  let sort = $state('broker');
  let down = $state(false);
  const rows = $derived(
    [...lines].sort((a, b) => {
      const dir = down ? -1 : 1;
      if (sort === 'broker') return (a.broker - b.broker) * dir;
      // A broker without a version goes last whatever the direction.
      if (!a.version || !b.version) return a.version === b.version ? a.broker - b.broker : a.version ? -1 : 1;
      return compareLabels(a.version, b.version) * dir || a.broker - b.broker;
    }),
  );
  const when = (at: number) => timeOfDay(at);
  const climbSaid = (l: BrokerLine) => {
    if (l.climb === 'done' && l.state === 'down') return t('versionsScreen.down');
    if (l.climb === 'done') return `✓ ${t('versionsScreen.table.done')}`;
    if (l.climb === 'off') return t('versionsScreen.table.off');
    if (l.climb === 'unread') return t('versionsScreen.noVersion');
    if (l.order === undefined) return t('versionsScreen.table.left');
    const rank = tk(`versionsScreen.table.rank.${l.order === 1 ? 'first' : 'other'}`, { n: l.order }, String(l.order));
    return l.plan === undefined ? rank : t('versionsScreen.table.planned', { rank, at: when(l.plan) });
  };
  const columns = $derived<Column<BrokerLine>[]>([
    { id: 'broker', label: t('versionsScreen.col.broker'), sort: 'broker', sortTestid: 'versions-sort-broker', text: (l) => l.broker },
    { id: 'version', label: t('versionsScreen.col.version'), sort: 'version', sortTestid: 'versions-sort-version', text: (l) => l.version, cell: version },
    { id: 'machine', label: t('versionsScreen.col.machine'), text: (l) => l.host, cell: machine },
    { id: 'rack', label: t('versionsScreen.col.rack'), text: (l) => l.rack || '—' },
    { id: 'since', label: t('versionsScreen.col.since'), text: (l) => (l.since === null ? '—' : when(l.since)) },
    { id: 'stops', label: t('versionsScreen.col.stops'), num: true, text: (l) => (l.stops.length ? num(l.stops.length) : '—'), hint: (l) => (l.stops.length ? tn('phys.versions.stops.label', l.stops.length) : undefined) },
    ...(to ? [{ id: 'climb', label: t('versionsScreen.col.climb'), text: climbSaid }] : []),
  ]);
  const zoomOf = useZoom();
  const glass = $derived(openId === undefined || openId === null ? undefined : zoomOf(openId));
</script>

{#snippet version(l: BrokerLine)}
  <span class="vpill" class:done={!!to && l.climb === 'done' && l.state === 'version'} data-version={l.version}>{l.version || t(l.state === 'down' ? 'versionsScreen.down' : 'versionsScreen.noVersion')}</span>
{/snippet}

{#snippet machine(l: BrokerLine)}
  <span data-testid={`versions-table-machine-${l.broker}`} title={l.host}>{l.host}</span>
{/snippet}

{#snippet name(l: BrokerLine)}
  <button type="button" class="open" onclick={() => onpick(l.broker)} data-testid={`versions-table-open-${l.broker}`}>
    <CurveIcon name={l.broker === leader ? 'crown' : 'broker'} size={16} />
    {t('versionsScreen.broker', { id: l.broker })}
  </button>
{/snippet}

<div data-testid="versions-table-wrap">
  <DataTable zoom={glass && openId !== undefined && openId !== null ? { key: String(openId), name: glass.name, open: glass.open } : undefined}
    testid="versions-table"
    {columns}
    {rows}
    cle={(l) => String(l.broker)}
    {name}
    {sort}
    {down}
    onsort={(k, d) => ((sort = k), (down = d))}
    rowAttrs={(l) => ({ 'data-testid': `versions-table-row-${l.broker}`, 'data-broker': String(l.broker), 'data-state': l.state === 'version' ? 'up' : l.state })}
    choisi={openId === null ? undefined : String(openId)}
    onchoisi={(k) => onpick(Number(k))}
  />
</div>
{#if features !== undefined}
  <div class="levels" data-testid="versions-features-table">
    <h3>{t('versionsScreen.table.levels')}</h3>
    {#if !features?.length}
      <p class="muted">{t(features ? 'versionsScreen.levels.none' : 'versionsScreen.levels.unread')}</p>
    {:else}
      <ul>
        {#each features as f (f.name)}<li data-testid={`feature-${f.name}`}><span>{f.name}</span> <b>{f.level}{f.level_name ? ` (${f.level_name})` : ''}</b></li>{/each}
      </ul>
    {/if}
  </div>
{/if}

<style>
  .open {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: inherit;
    font-weight: 600;
    cursor: pointer;
  }
  /* The name of a broker is short: the columns share the width. */
  :global([data-testid='versions-table'] :is(th, td):first-child) {
    width: 18ch;
  }
  .vpill {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .vpill.done {
    color: var(--ok-ink, var(--ok));
  }
  .levels {
    padding: var(--s3);
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  ul {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    list-style: none;
    margin: 0;
    padding: 0;
  }
  p {
    margin: 0;
  }
</style>
