<script lang="ts">
  // The thread of a rack or of a machine (Activité): the frame and the Flux lane on the shared axis of time: what the object writes above the
  // axis, what it reads mirrored below, the mean of its peers (the racks, or the machines) as a thin line, the replication received stacked on
  // the written rate and the replicas out of the ISR on the axis. The readings come from the page (`PlaceData`); nothing is read here.
  // The lanes that depend on other readings (the disk, the resources of a machine) are given as snippets and drawn in their place.
  import type { Snippet } from 'svelte';
  import Fil from '../../components/fil/Fil.svelte';
  import LaneFlux from '../../components/fil/LaneFlux.svelte';
  import LaneTapis, { type TapisRow } from '../../components/fil/LaneTapis.svelte';
  import LaneRows, { type Row } from '../../components/fil/LaneRows.svelte';
  import Lane from '../../components/fil/Lane.svelte';
  import type { PlaceData } from '../../lib/placeData.svelte';
  import type { PlaceRef } from '../../lib/placeFil';
  import { lastOf } from '../../lib/brokerFil';
  import { niceScaleBytes, type Win } from '../../lib/fil';
  import { cruiseScale, median, zeroScale } from '../../lib/heat';
  import { BALANCE_WARN } from '../../lib/brokerFilBand';
  import { periodColumns } from '../../lib/period';
  import { bytesFit, pct } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let {
    ref, data, win, at, live = at === undefined, hrefOfRack, disk, resources,
  }: {
    ref: PlaceRef;
    /** The readings of the page: nothing is read again here. */
    data: PlaceData;
    /** The window asked (`win=`), or null for the default one. */
    win: string | null;
    at: number | undefined;
    live?: boolean;
    /** Where a broker, a rack, a machine leads (the lanes that name them). */
    hrefOfBroker: (id: number) => string;
    hrefOfRack: (name: string) => string;
    hrefOfMachine: (name: string) => string;
    /** The lane of the disk, drawn last. */
    disk?: Snippet;
    /** The lane of the resources of a machine, drawn between the flow and the brokers. */
    resources?: Snippet;
  } = $props();

  // Height of the Flux lane, and the room kept at the top (the written rate and the replication received) and at the bottom (the read rate) of its right column.
  const FLUX_HEIGHT = 170;
  const rack = $derived(ref.scope === 'rack');
  // The window ends at the date asked, or now, on the grid of the period; live, it is taken again at each new reading of the page.
  const frame = $derived.by<Win>(() => {
    void data.fil;
    const { cols, step } = periodColumns(win);
    const end = Math.floor((at ?? Date.now()) / 1000 / step) * step;
    return { from: end - cols * step, step, cols };
  });

  const fil = $derived(data.fil);
  const fluxState = $derived(fil ? data.state.flux : data.state.flux === 'ok' ? 'loading' : data.state.flux);
  // Every broker of the object is lost: its share of the live brokers of the cluster is nil.
  const stopped = $derived(fil && fil.share.brokers === 0 ? { col: 0, text: t(rack ? 'phys.place.fil.flux.stoppedRack' : 'phys.place.fil.flux.stoppedMachine') } : undefined);
  // Measured by the agents, estimated from the collection, or both: a broker without a line measured falls back to the estimate.
  const how = $derived<'measured' | 'estimated' | 'mixed'>(!data.agents ? 'estimated' : data.estimated.length ? 'mixed' : 'measured');
  const replicated = $derived(fil && fil.replicated.some((v) => v !== null && v > 0) ? fil.replicated : null);
  // The unit is that of the top of the scale: the replication received is stacked on the written rate, so their sum counts.
  const fmt = $derived(bytesFit(fil ? [...fil.written, ...fil.read, ...fil.mean.written, ...fil.mean.read, ...(replicated ? fil.written.map((v, c) => (v ?? 0) + (replicated[c] ?? 0)) : [])] : [], '/s'));
  const labels = $derived({
    produced: t('phys.place.fil.flux.written'), read: t('phys.place.fil.flux.read'), lag: '',
    title: `${t(rack ? 'phys.place.fil.flux.titleRack' : 'phys.place.fil.flux.titleMachine')} · ${t(`phys.place.fil.flux.how.${how}`)}`,
    usual: t('topic.fil.usual'), lagMax: t('topic.fil.lagMax'), noData: t('topic.fil.noData'), usualLive: t('topic.fil.usualLive'),
    zoneLocal: t('topic.fil.zoneLocal'), zoneUtc: t('topic.fil.zoneUtc'), noReader: t('topic.fil.noReaderDraw'),
  });

  // "Its brokers": one line per broker (a band above the first one of each machine), or per machine with its busiest broker named; the
  // balance tile names the broker that weighs most: past the threshold it is marked as a hot spot on its line and in the note.
  const hot = $derived(data.band?.balance.worst && data.band.balance.worst.gap > BALANCE_WARN ? data.band.balance.worst : null);
  const fmtTapis = $derived(bytesFit(fil ? fil.rows.groups.flatMap((g) => g.rows.flatMap((r) => [...r.cells, r.now])) : [], '/s'));
  const tapisRows = $derived.by<TapisRow[]>(() => {
    if (!fil) return [];
    const machineMode = fil.rows.mode === 'machine';
    return fil.rows.groups.flatMap((g, gi) => g.rows.map((r, i): TapisRow => {
      const isHot = !!hot && (machineMode ? r.top?.id === hot.id : r.id === hot.id);
      const named = machineMode
        ? t('phys.place.fil.brokers.top', { id: r.top?.id ?? 0, n: fmtTapis(r.top?.now ?? null) })
        : '';
      return {
        id: machineMode ? r.machine : String(r.id),
        label: machineMode ? r.machine : t('phys.place.fil.brokers.row', { id: r.id ?? 0 }),
        cells: r.cells, now: r.now,
        group: !machineMode && i === 0 ? g.machine : undefined,
        sep: !machineMode && i === 0 && gi > 0,
        detail: [named, isHot ? t('phys.place.fil.brokers.hot') : ''].filter(Boolean).join(' · ') || undefined,
      };
    }));
  });
  const tapisNote = $derived.by(() => {
    const parts: string[] = [];
    if (hot) parts.push(t('phys.place.fil.brokers.worst', { id: hot.id, n: pct(hot.share * 100) }));
    if (fil && fil.rows.rest > 0) parts.push(tn(fil.rows.mode === 'machine' ? 'phys.place.fil.brokers.restMachines' : 'phys.place.fil.brokers.rest', fil.rows.rest));
    return parts.join(' · ');
  });
  const tapisTitle = $derived.by(() => {
    if (!fil) return '';
    const n = fil.rows.groups.reduce((s, g) => s + g.rows.length, 0) + fil.rows.rest;
    return t(fil.rows.mode === 'machine' ? 'phys.place.fil.brokers.titleMachines' : 'phys.place.fil.brokers.title', { n });
  });

  // "The racks": the share of the written flow of the cluster of every rack, its own marked, each one a link.
  const racks = $derived(rack ? fil?.racks ?? null : null);
  const shareScale = $derived(cruiseScale(median(racks?.rows.flatMap((r) => r.share) ?? []), ''));
  const rackRows = $derived<Row[]>((racks?.rows ?? []).map((r) => ({
    id: r.name, label: r.name, cells: r.share, selected: r.own, href: hrefOfRack(r.name),
    now: `${tn('phys.place.identity.leaders', r.leaders)} · ${r.shareNow === null ? '—' : pct(r.shareNow * 100)}`,
  })));
  const rackAt = (col: number) => {
    const own = racks?.rows.find((r) => r.own)?.share[col];
    return own == null ? [] : [{ label: t('phys.place.fil.racks.own'), value: pct(own * 100) }];
  };
</script>

<div class="thread" data-testid="place-fil" data-scope={ref.scope} data-name={ref.name} data-how={how}>
  <Fil win={frame} {live} nowLabel={t('phys.place.fil.now')} label={t(rack ? 'phys.place.fil.labelRack' : 'phys.place.fil.labelMachine')}>
    {#if fluxState === 'failed'}
      <p class="muted" data-testid="place-fil-flux-error">{t('phys.place.fil.flux.error')} <button type="button" onclick={() => data.retry('flux')}>{t('phys.place.fil.flux.retry')}</button></p>
    {:else if !fil || fluxState === 'loading'}
      <p class="muted" data-testid="place-fil-flux-loading">{t('phys.place.fil.flux.loading')}</p>
    {:else if fluxState === 'empty' && !stopped}
      <p class="muted" data-testid="place-fil-flux-empty">{t('phys.place.fil.flux.empty')}</p>
    {:else}
      <!-- A lost object is drawn even with no value: the lane is hatched and says that it is lost, not that nothing was read. -->
      {@const isr = fil.outOfIsr}
      <LaneFlux
        testid="place-fil-flux"
        producedId="written"
        produced={fil.written}
        read={fil.read}
        lag={[]}
        noLag
        reference={{ above: fil.mean.written, below: fil.readState === 'ok' ? fil.mean.read : undefined, label: t(rack ? 'phys.place.fil.flux.meanRacks' : 'phys.place.fil.flux.meanMachines', { n: fil.mean.n }), id: 'mean' }}
        readUnmeasured={fil.readState === 'unmeasured' ? t('phys.place.fil.flux.unmeasured') : undefined}
        axisRow={isr.some((v) => v !== null) ? { cells: isr, label: t('phys.place.fil.flux.outOfIsr'), tone: isr.some((v) => v !== null && v > 0) ? 'warn' : undefined, fmt: (v) => String(Math.round(v)) } : undefined}
        ticksOf={niceScaleBytes}
        extra={replicated ? { values: replicated, label: t('phys.place.fil.flux.replicated') } : undefined}
        scale={zeroScale()}
        unit=""
        fmtRate={fmt}
        fmtLag={() => ''}
        fmtLagShort={() => ''}
        fmtWhenShort={() => ''}
        fmtSpan={() => ''}
        {labels}
        height={FLUX_HEIGHT}
        {stopped}
      >
        {#snippet present()}
          <div class="flux-right" style:height="{FLUX_HEIGHT}px">
            <div class="now" data-testid="place-fil-flux-now">
              <div>
                <div class="w">{t('phys.place.fil.flux.writtenNow', { n: fmt(fil.writtenNow) })}</div>
                {#if replicated}<div class="x" data-testid="place-fil-flux-replicated-now">{t('phys.place.fil.flux.replicatedNow', { n: fmt(lastOf(replicated)) })}</div>{/if}
              </div>
              {#if fil.readState === 'ok'}<span class="r">{t('phys.place.fil.flux.readNow', { n: fmt(fil.readNow) })}</span>{/if}
            </div>
          </div>
        {/snippet}
      </LaneFlux>
    {/if}
    {#if data.state.isr === 'failed'}
      <p class="muted" data-testid="place-fil-isr-error">{t('phys.place.fil.isr.error')} <button type="button" onclick={() => data.retry('isr')}>{t('phys.place.fil.flux.retry')}</button></p>
    {/if}
    {#if !rack}{@render resources?.()}{/if}
    {#if fluxState === 'failed'}
      <p class="muted" data-testid="place-fil-brokers-error">{t('phys.place.fil.brokers.error')}</p>
    {:else if !fil || fluxState === 'loading'}
      <p class="muted" data-testid="place-fil-brokers-loading">{t('phys.place.fil.flux.loading')}</p>
    {:else if fluxState === 'empty' || !tapisRows.length}
      <p class="muted" data-testid="place-fil-brokers-empty">{t('phys.place.fil.brokers.empty')}</p>
    {:else}
      <LaneTapis
        rows={tapisRows}
        note={tapisNote}
        noteTone={hot ? 'warn' : ''}
        title={tapisTitle}
        barsLabel={t('phys.place.fil.brokers.bars')}
        tintLabel={t('phys.place.fil.brokers.tint')}
        noData={t('topic.fil.noData')}
        fmt={fmtTapis}
        order={2}
        rowHeight={fil.rows.mode === 'machine' ? 14 : 20}
        labelAll
        testid="place-fil-brokers"
        rowTestid="place-fil-brokers-row"
      />
    {/if}
    {#if rack}
      {#if fluxState === 'failed'}
        <p class="muted" data-testid="place-fil-racks-error">{t('phys.place.fil.brokers.error')}</p>
      {:else if !fil || fluxState === 'loading'}
        <p class="muted" data-testid="place-fil-racks-loading">{t('phys.place.fil.flux.loading')}</p>
      {:else if fluxState === 'empty' || !racks}
        <p class="muted" data-testid="place-fil-racks-empty">{t('phys.place.fil.brokers.empty')}</p>
      {:else if racks.state !== 'ok'}
        <Lane title={t('phys.place.fil.racks.titleAlone')} testid="place-fil-racks" height={24}>
          <p class="muted alone" data-testid="place-fil-racks-alone">{t(racks.state === 'alone' ? 'phys.place.fil.racks.alone' : 'phys.place.fil.racks.undeclared')}</p>
        </Lane>
      {:else}
        <LaneRows
          title={t('phys.place.fil.racks.title')}
          rows={rackRows} cls={shareScale.cls} noData={t('topic.fil.noData')} order={3} testid="place-fil-racks"
          rowTestid="place-fil-racks-row" rowsTestid="place-fil-racks-rows" at={rackAt}
        />
      {/if}
    {/if}
    {@render disk?.()}
  </Fil>
</div>

<style>
  .flux-right { position: relative; }
  .flux-right .now { position: absolute; inset: 0; height: auto; pointer-events: none; }
  .now { display: flex; flex-direction: column; justify-content: space-between; height: 100%; padding: 0 var(--s2); font-variant-numeric: tabular-nums; font-size: var(--t1); }
  .x { color: var(--series-1); opacity: 0.8; }
  .w { color: var(--series-1); }
  .r { color: var(--series-2); }
  .alone { margin: 0; line-height: 24px; }
  /* Room above the title of every lane that follows another one. */
  .thread :global(.lane ~ .head) { margin-top: var(--s2); }
</style>
