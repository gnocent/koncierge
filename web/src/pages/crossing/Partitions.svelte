<script lang="ts">
  // The Partitions view of a crossing: the verdict, the table of the positions of the group on the partitions of the topic, and the members that hold them.
  // Nothing is read here: the page gives the reading, the filters and the openers of the actions.
  import type { Snippet } from 'svelte';
  import CrossingPartitions from '../../components/CrossingPartitions.svelte';
  import CrossingTiles from '../../components/CrossingTiles.svelte';
  import CrossingVerdict from '../../components/CrossingVerdict.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import type { Crossing, LagGrid, Position } from '../../lib/api';
  import type { Closed } from '../../lib/actions';
  import { clusters } from '../../lib/clusters.svelte';
  import type { Format } from '../../lib/export';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { crossing, router } from '../../lib/router.svelte';
  import { crossingParams, crossingSet } from '../../lib/crossing-places';
  import { SPARK_COLS } from './shared';

  let { cluster, base, keep, group, topic, at, data, positions, rows, reading, memberOnly, clientOf, hostOf, scale, health, rates, period, shut, exportJob, openSkip, openSkipMany, openReset, onview, holders, show = 'both', bloc = false }: {
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    group: string;
    topic: string;
    at: number | undefined;
    data: Crossing | null;
    positions: Position[];
    rows: Position[];
    reading: Crossing['reading'] | undefined;
    memberOnly: string | undefined;
    clientOf: Map<string, string>;
    hostOf: Map<number, string>;
    scale: number;
    health: string;
    rates: LagGrid | null;
    period: string;
    shut: Closed | null;
    exportJob: (format: Format, when: number) => ReturnType<typeof import('../../lib/export').snapshotJob>;
    openSkip: (p: number) => void;
    openSkipMany: (ps: number[]) => void;
    openReset: (p: number) => void;
    onview: (v: string) => void;
    /** Mounted as a block of the page of the group: its jumps go to the v34 places of the views. */
    bloc?: boolean;
    holders: Snippet;
    /** `both`: the page of the crossing. In a block of the group, `tiles` (the verdict, the tiles, the reader banner and the member filter) or `table` (the table). */
    show?: 'both' | 'tiles' | 'table';
  } = $props();

  // From this many partitions, the tiles come above the table.
  const TILES_FROM = 40;
</script>

{#if show !== 'table' && data?.verdict}<CrossingVerdict verdict={data.verdict} {positions} team={data.team} subjects={data.subjects} {base} {topic} onskip={shut === null ? openSkip : undefined} onview={(v) => onview(v)} />{/if}
<div class="columns" data-testid={show === 'table' ? 'crossing-table' : undefined}>
  <section class="panel zone" aria-label={t('crossing.partitions')} data-testid="crossing-partitions">
    <header>
      <h2>{t('crossing.partitions')}</h2>
      <span class="muted small">{tn('unit.partitions', rows.length)}</span>
      <span class="spacer"></span>
      {#if positions.length}
        <ExportButton
          {cluster}
          view="crossing-partitions"
          title={t('export.title.crossing')}
          {at}
          filters={{ group, topic }}
          formats={[{ id: 'csv' }, { id: 'json' }]}
          start={exportJob}
          probe={async () => positions.length}
          rows={{ label: t('export.partitions'), text: (n) => (n === undefined ? '' : tn('unit.partitions', n)) }}
          what={t('export.what.crossing')}
          compact />
      {/if}
    </header>
    <p class="muted small why">{t('crossing.partitionsHelp', { max: num(scale) })}</p>
    {#if !reading}<p class="muted small" data-testid="crossing-no-position">{t('crossing.noPosition')}</p>{/if}
    {#if memberOnly}
      <p class="small" data-testid="crossing-member-filter">
        {t('crossing.memberOnly', { member: clientOf.get(memberOnly) ?? memberOnly })}
        <a href={keep(crossing(cluster, group, topic), crossingParams(bloc && show === 'tiles' ? 'tiles' : 'partitions', bloc))} data-testid="crossing-member-clear">{t('crossing.memberAll')}</a>
      </p>
    {/if}
    {#if show !== 'table' && shut === 'reader'}
      <p class="banner warn" data-testid="crossing-reader-banner">
        <b>{t('crossing.reader.title')}</b> {t('crossing.reader.text', { cluster: clusters.byId(cluster)?.name ?? cluster })}
        <button type="button" class="linkb" onclick={() => router.set({ ...crossingSet('access', bloc), rb: null })} data-testid="crossing-reader-access">{t('crossing.reader.who')}</button>
      </p>
    {/if}
    {#if show !== 'table' && rows.length >= (show === 'tiles' ? 1 : TILES_FROM)}
      <CrossingTiles {rows} {at} trendWindow={data?.trend_window} onskip={shut === null ? openSkip : undefined} onskipmany={shut === null ? openSkipMany : undefined} />
    {/if}
    {#if show !== 'tiles'}
    <CrossingPartitions
      {base}
      {keep}
      {group}
      {topic}
      {at}
      {rows}
      {clientOf}
      {hostOf}
      {scale}
      {health}
      {rates}
      trendWindow={data?.trend_window}
      designated={data?.verdict?.kind === 'blocked' ? data.verdict.partition : undefined}
      cols={SPARK_COLS}
      {period}
      onskip={shut === null ? openSkip : undefined}
      onreset={shut === null ? openReset : undefined}
      locked={shut === 'reader'} />
    {/if}
  </section>

  {#if show === 'both'}{@render holders()}{/if}
</div>

<style>
  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 280px;
    gap: var(--s2);
    align-items: start;
  }
  @media (max-width: 1000px) {
    .columns {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .linkb {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    text-decoration: underline;
  }
  .why {
    margin: 0 0 var(--s1);
  }
</style>
