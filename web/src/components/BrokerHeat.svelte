<script lang="ts">
  // The bytes in of the brokers, hour by hour over 72 hours, by rack, from the agents (page of the cluster; page of a broker, where
  // the grid is its rack and its row is framed). A broker without agent has no value, never an estimate; with no agent at all the
  // block says why there is nothing and where to change it, instead of an empty grid.
  import { untrack } from 'svelte';
  import { api, type BytesInGrid } from '../lib/api';
  import { num } from '../lib/format';
  import { bytesPerSecond, cruiseScale, hourWhen, lastValue, median } from '../lib/heat';
  import { t } from '../lib/i18n';
  import { clockWord } from '../lib/localDate';
  import type { Band } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import Heat, { type HeatBlock, type HeatRow, type Said } from './Heat.svelte';

  let { cluster, at, broker, bands, compact = false }: { cluster: string; at: number | undefined; broker?: number; bands?: Band[]; /** The legend lies under the grid when the grid has few rows. */ compact?: boolean } = $props();

  // The hours are slow: once a minute is plenty.
  const EVERY_MS = 60_000;
  // Past this many brokers a row is thinner, so that the grid of a dense cluster stays on a screen or two.
  const DENSE = 24;

  const poll = new Poll();
  // undefined: not answered yet.
  let grid = $state.raw<BytesInGrid | undefined>(undefined);

  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      grid = undefined;
      poll.start(
        async (signal) => {
          const r = await api.bytesInGrid(c, d, signal);
          if (!signal.aborted) grid = r;
        },
        d === undefined,
        EVERY_MS,
      );
    });
    return () => poll.stop();
  });

  // On the page of a broker, its rack only: it is compared with its peers.
  const racks = $derived.by(() => {
    const all = grid?.racks ?? [];
    return broker === undefined ? all : all.filter((r) => r.brokers.some((b) => b.id === broker));
  });
  const rack = $derived(broker === undefined ? undefined : racks[0]?.rack);
  // The scale B is centred on the median of all the brokers of the cluster over the period, whatever the rack drawn.
  const med = $derived(median((grid?.racks ?? []).flatMap((r) => r.brokers.flatMap((b) => (b.agent ? (b.cells ?? []) : [])))));
  const scale = $derived(cruiseScale(med, t('heat.in.median', { v: bytesPerSecond(med) })));
  /** The latest hour that has a measure: the value at the right of the row. */
  const latest = (cells: (number | null)[] | null | undefined): string | undefined => {
    const v = lastValue(cells);
    return v === undefined ? undefined : bytesPerSecond(v);
  };
  const blocks = $derived<HeatBlock[]>(
    racks.map((r) => ({
      key: `rack-${r.rack}`,
      title: broker === undefined && racks.length === 1 && !r.rack ? undefined : r.rack ? t('heat.in.rack', { name: r.rack }) : t('heat.in.noRack'),
      rows: r.brokers.map<HeatRow>((b) => ({
        key: `b${b.id}`,
        label: `b${b.id}`,
        title: t('heat.in.broker', { id: b.id }),
        aria: t('heat.in.row', { id: b.id }),
        cells: b.agent ? (b.cells ?? null) : null,
        value: b.agent ? latest(b.cells) : undefined,
        na: b.agent ? undefined : t('heat.in.noAgent'),
        frame: b.id === broker,
        sub: b.id === broker ? t('heat.in.thisBroker') : undefined,
      })),
    })),
  );
  const count = $derived(racks.reduce((n, r) => n + r.brokers.length, 0));

  function describe(row: HeatRow, i: number, v: number): Said {
    return { title: row.title, when: hourWhen(grid?.from ?? 0, grid?.step ?? 3600, i), value: t('heat.in.value', { v: bytesPerSecond(v) }) };
  }
</script>

<section class="panel zone heat" aria-label={t('heat.in.title')} data-testid="broker-heat" data-agents={grid?.with ?? ''}>
  <header>
    <h2>{t('heat.in.title')}</h2>
    {#if grid && grid.with > 0}<span class="muted small">{t('heat.in.note', { clock: clockWord() })}</span>{/if}
    {#if rack !== undefined}<span class="badge">{rack ? t('heat.in.rack', { name: rack }) : t('heat.in.noRack')}</span>{/if}
  </header>
  {#if poll.status === 'failed' && !grid}
    <p class="muted none" data-testid="heat-error">{t('common.error', { msg: poll.message })}</p>
  {:else if !grid}
    <p class="muted loading none">{t('common.loading')}</p>
  {:else if grid.with === 0}
    <div class="off" data-testid="heat-noagent" data-on={grid.on}>
      <div>
        <p><b>{t('heat.in.offTitle')}</b></p>
        <p class="muted small">{grid.on ? t('heat.in.silent', { n: num(grid.brokers) }) : t('heat.in.off')}</p>
        <p class="small">{t('heat.in.where')}</p>
      </div>
    </div>
  {:else if !count}
    <p class="muted none">{t('heat.in.nobroker')}</p>
  {:else}
    <Heat
      {blocks}
      {scale}
      from={grid.from}
      step={grid.step}
      hours={grid.hours}
      {bands}
      label={t('heat.in.label')}
      legend={t('heat.in.legend')}
      valueSaid={t('heat.in.said')}
      {describe}
      noHistoryText={(n) => t('heat.noHistory', { n })}
      legendBelow={compact && count <= 8}
      testid="heat-in"
      labelRem={3.9}
      rowPx={count > DENSE ? 10 : 15} />
    <p class="muted small said" data-testid="heat-agents">
      {t('heat.in.agents', { with: num(grid.with), total: num(grid.brokers) })}
      {#if grid.with < grid.brokers}{t('heat.in.never')}{/if}
    </p>
  {/if}
</section>

<style>
  .heat header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .said {
    margin: var(--s2) 0 0;
  }
  .none {
    margin: var(--s1) 0;
  }
  .off p {
    margin: var(--s1) 0;
  }
</style>
