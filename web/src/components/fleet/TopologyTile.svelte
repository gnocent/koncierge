<script lang="ts">
  // The tile of a cluster in the "Topology" view of the home screen: its drawing (racks, hosts, brokers, ribbon produced → read) in large,
  // under it its inventory, rates, storage, companions and notes. Same parts and states as the
  // "Control" tile; without its block (still loading) the tile keeps its size, with placeholders.
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import Spark from '../Spark.svelte';
  import ClusterMiniature from './ClusterMiniature.svelte';
  import Ecosystem from './Ecosystem.svelte';
  import FleetLines from './FleetLines.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { clusterLevel, isUnseen } from '../../lib/fleet';
  import { mainCause } from '../../lib/fleetCause';
  import { causePicto } from '../../lib/fleetHorizon';
  import { layoutMiniature } from '../../lib/fleetMiniature';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { bytes, dateTime, duration, num, rate } from '../../lib/format';
  import { failureLabel, issueTitle } from '../../lib/issues';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';

  let { item: c, block }: { item: FleetItem; block?: FleetBlock } = $props();

  const s = $derived(c.summary);
  const env = $derived(c.environment || 'none');
  const seen = $derived(c.state === 'ok');
  const down = $derived(isUnseen(c));
  const old = $derived(!seen);
  const memoStale = $derived(!!c.failing_since && c.state !== 'failed');
  const open = $derived(fleetView.opened === c.id);
  const toggle = () => router.set({ cluster: open ? null : c.id });
  const fill = $derived(s.storage && s.storage.total > 0 ? (s.storage.used / s.storage.total) * 100 : undefined);
  // The clock of the screen (ticks every 5 s): the 48 points of 30 min end now, the series start 24 h before the last of them.
  let nowMs = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (nowMs = Date.now()), 5000);
    return () => clearInterval(id);
  });
  const from = $derived(Math.round(nowMs / 1000) - 48 * 1800);
  const topRate = $derived(Math.max(0, ...(block?.rates?.produced ?? []).map((v) => v ?? 0), ...(block?.rates?.read ?? []).map((v) => v ?? 0)));
  const levels = ['severe', 'warn', 'info', 'upcoming'] as const;
  const quiet = $derived(c.counts.severe + c.counts.warn + c.counts.upcoming === 0);
  const cause = $derived(seen ? mainCause(block?.lines) : undefined);
  const stCol = $derived(fill === undefined ? 'var(--accent)' : fill >= 90 ? 'var(--bad)' : fill >= 75 ? 'var(--warn)' : 'var(--ok)');
  // The drawing takes the width of the box that holds it.
  let width = $state(300);
  const lay = $derived(block?.topology ? layoutMiniature(block.topology, Math.max(120, Math.round(width))) : undefined);
  const racks = $derived(block?.topology?.racks.length ?? 0);
  const ago = $derived(c.last_contact ? duration(Date.now() - c.last_contact) : '');
</script>

<!-- A click on the tile, outside its links and its buttons, opens its detail as the line does. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="tile" class:open class:down class:unseen={isUnseen(c)} data-testid="fleet-topo-tile" data-cluster={c.id} data-state={c.state} data-level={clusterLevel(c).niveau} data-env={env} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && toggle()}>
  <header>
    <div class="who">
      <button type="button" class="name" aria-expanded={open} onclick={toggle} data-testid="fleet-topo-name">{c.name}</button>
      <div class="meta">
        <span class="env"><i></i>{t(`home.environment.${env}` as Key)}</span>
        {#if c.sim}<span class="tag sim">{t('home.sim')}</span>{/if}
        {#if c.state === 'ok' && c.last_contact && !memoStale}<span class="live"><i></i>{t('fleet.topo.live', { d: ago })}</span>{/if}
        {#if !clusters.byId(c.id)?.actions}<span class="tag">{t('cluster.readonly')}</span>{/if}
        {#if memoStale}<span class="tag"><CurveIcon name="hourglass" size={12} /> {t('fleet.memoStale', { at: dateTime(c.memo_at) })}</span>{/if}
        {#if c.partial}<span class="tag">{t('fleet.partial')}</span>{/if}
        {#if c.state === 'failed' || c.state === 'reading'}<span class="tag">{t(`fleet.state.${c.state}` as Key)}</span>{/if}
      </div>
    </div>
    {#if !down}
      <a class="btn enter" href={href(`/c/${enc(c.id)}`)} data-testid="fleet-topo-enter">{t('fleet.enter')}</a>
    {:else}
      <a class="enter" href={href(`/c/${enc(c.id)}`)} data-testid="fleet-topo-enter">{t('fleet.openAnyway')}</a>
    {/if}
  </header>

  <div class="tb">
    <div class="mini" class:old={old || memoStale}>
      <div class="draw" bind:clientWidth={width}>
        <ClusterMiniature topology={block?.topology} rates={block?.rates} width={Math.max(120, Math.round(width))} />
      </div>
      {#if lay}
        <div class="cap">
          <span><CurveIcon name="broker" size={14} /> <b>{tn('miniature.racks', racks)}</b> · <b>{tn('fleet.brokers', lay.brokers)}</b></span>
          <span class:warn={lay.watch > 0}>{lay.watch ? t('miniature.watch', { n: lay.watch }) : t('miniature.allOk')}</span>
        </div>
      {/if}
    </div>

    <div class="info">
      {#if down}
        <div class="cause box" data-testid="fleet-topo-cause">
          <CurveIcon name="caution" size={22} />
          <div>
            <b>{t(`fleet.state.${c.state}` as Key)}</b>
            <span class="muted">{t(`fleet.cause.${c.state}` as Key)} {c.error ? failureLabel(c.error) : ''}</span>
            <span class="muted">{#if c.state === 'unreachable' && c.last_contact}{t('fleet.lastContact', { at: dateTime(c.last_contact) })}{/if} {#if c.attempt_at}{t('fleet.lastAttempt', { at: dateTime(c.attempt_at) })}{/if}</span>
            {#if c.totals.brokers}<span class="muted"><CurveIcon name="hourglass" size={12} /> {t('fleet.stale', { at: dateTime(c.last_contact) })}</span>{/if}
          </div>
        </div>
      {:else if c.state === 'failed'}
        <div class="cause box"><span class="muted">{t('fleet.cause.failed')}</span></div>
      {:else}
        <div class="cnts" class:old data-testid="fleet-topo-counts">
          {#each levels as l (l)}
            {@const n = c.counts[l]}
            <div class="cnt" class:zero={n === 0} data-level={l} data-n={n} data-testid={`fleet-topo-level-${l}`}><b>{n}</b><span>{tn(`fleet.pill.${l}` as PluralKey, n).replace(/^\d+\s*/, '')}</span></div>
          {/each}
        </div>
        {#if cause}
          <div class="first" data-level={cause.severity} data-testid="fleet-topo-first"><CurveIcon name={causePicto(cause.kind)} size={22} /><span>{issueTitle(cause)}</span></div>
        {:else if quiet && seen}
          <div class="first quiet"><CurveIcon name="shield" size={22} /><span><b>{t('fleet.ctl.none')}</b> <span class="muted">{t('fleet.ctl.noneSub')}</span></span></div>
        {/if}
      {/if}

      <section class="mets" class:old data-testid="fleet-topo-rates">
        {#each [{ k: 'produced', label: 'fleet.fig.produced', v: s.produce, series: block?.rates?.produced, color: 'var(--accent)' }, { k: 'read', label: 'fleet.fig.read', v: s.read, series: block?.rates?.read, color: 'var(--accent-2)' }] as r (r.k)}
          <span class="k"><i style:background={r.color}></i>{t(r.label as Key)}</span>
          <span class="curve" style:--series-1={r.color}>
            {#if r.series}<Spark cells={r.series} {from} step={1800} max={topRate} w={190} h={22} fmt={rate} />{:else}<span class="ph"></span>{/if}
          </span>
          <span class="v">{r.v !== undefined ? rate(r.v) : '—'} <small>msg/s</small></span>
        {/each}
        <span class="k"><i style:background={stCol}></i>{t('fleet.fig.storage')}</span>
        <span class="gauge" data-testid="fleet-topo-storage" role="img" aria-label={fill !== undefined ? `${Math.round(fill)} %` : '—'}><i style:width={`${Math.max(fill !== undefined ? 2 : 0, fill ?? 0)}%`} style:background={stCol}></i></span>
        <span class="v">{#if s.storage && fill !== undefined}{t('fleet.topo.storage', { used: bytes(s.storage.used), total: bytes(s.storage.total), pct: fill < 1 ? '< 1' : Math.floor(fill) })}{:else}—{/if}</span>
      </section>

      <section class="eco" class:old>
        {#if seen}<Ecosystem {c} {s} />{/if}
      </section>
    </div>
  </div>

  <section class="notes" class:old>
    {#if block}<FleetLines {c} body={block} notes />{:else}<span class="ph wait"></span>{/if}
  </section>

  <footer class="inv" class:old data-testid="fleet-topo-inventory">
    {#if !lay}<span title={tn('fleet.brokers', c.totals.brokers)}><CurveIcon name="broker" size={16} /><b>{num(c.totals.brokers)}</b> {t('fleet.ctl.brokers')}</span>{/if}
    <span title={tn('unit.topics', c.totals.topics)}><CurveIcon name="cylinder" size={16} /><b>{num(c.totals.topics)}</b> {t('fleet.ctl.topics')}</span>
    <span title={tn('unit.partitions', c.totals.partitions)}><CurveIcon name="queue" size={16} /><b>{num(c.totals.partitions)}</b>{#if s.replication}<small>× {num(s.replication)}</small>{/if} {t('fleet.ctl.partitions')}</span>
    <span title={tn('fleet.groups', c.totals.groups)}><CurveIcon name="people" size={16} /><b>{num(c.totals.groups)}</b> {t('fleet.ctl.groups')}</span>
    <span class="when muted">{#if c.last_contact && old}{t('fleet.lastContact', { at: dateTime(c.last_contact) })}{/if}</span>
    {#if c.id !== c.name}<span class="mono muted">{c.id}</span>{/if}
    {#if block?.summary.version}<span class="muted">{t('fleet.version', { v: block.summary.version })}</span>{/if}
  </footer>
</article>

<style>
  .tile {
    container-type: inline-size;
    position: relative;
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    padding: var(--s3) var(--s4);
    min-width: 0;
    overflow: hidden;
    background: linear-gradient(180deg, var(--glass-hi), var(--glass));
    backdrop-filter: blur(14px) saturate(1.3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: inset 0 1px 0 var(--hairline);
    cursor: pointer;
    transition: border-color var(--fast) var(--ease);
  }
  .tile::before {
    content: '';
    position: absolute;
    left: 0;
    top: 14px;
    bottom: 14px;
    width: 3px;
    border-radius: 0 var(--r1) var(--r1) 0;
    background: transparent;
  }
  /* The bar says the level served for the cluster, not a recount of its lines. */
  .tile[data-level='warn']::before {
    background: var(--warn);
  }
  .tile[data-level='bad']::before {
    background: var(--bad);
  }
  .tile:hover,
  .tile.open {
    border-color: var(--accent);
  }
  .tile.unseen {
    border-style: dashed;
  }
  .tile.down {
    border-color: color-mix(in srgb, var(--bad) 40%, var(--border));
  }
  header {
    display: flex;
    gap: var(--s3);
    align-items: flex-start;
  }
  .who {
    min-width: 0;
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
  }
  .name {
    all: unset;
    cursor: pointer;
    font-weight: 700;
    font-size: var(--t3);
    line-height: 1.25;
    overflow-wrap: anywhere;
    color: var(--text);
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
    min-width: 0;
  }
  .env {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-weight: 500;
    color: var(--text);
  }
  .env i {
    width: 8px;
    height: 8px;
    border-radius: var(--r1);
    background: var(--muted);
  }
  [data-env='production'] .env i {
    background: var(--accent);
  }
  [data-env='preproduction'] .env i {
    background: var(--accent-2);
  }
  .live {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .live i {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--ok) 18%, transparent);
  }
  .tag {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    background: var(--layer);
    white-space: nowrap;
  }
  .tag.sim {
    border-style: dashed;
  }
  .enter {
    flex: none;
    white-space: nowrap;
    padding: var(--s1) var(--s3);
    border-radius: var(--r1);
    font-weight: 600;
    background: var(--accent-soft);
    color: var(--accent);
    box-shadow: inset 0 0 0 1px var(--accent-ring);
    text-decoration: none;
  }
  .enter:hover {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }
  .tb {
    display: grid;
    grid-template-columns: minmax(0, 46%) minmax(0, 1fr);
    gap: var(--s4);
    align-items: stretch;
  }
  @container (max-width: 470px) {
    .tb {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .mini {
    display: flex;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
    padding: var(--s1) var(--s1) var(--s1);
    background: var(--well);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  .draw {
    min-width: 0;
  }
  .cap {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: var(--s2);
    margin: var(--s1) var(--s2) var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .cap b {
    color: var(--text);
    font-weight: 600;
  }
  .cap .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .info {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    gap: var(--s2);
    min-width: 0;
  }
  .old {
    opacity: 0.5;
    filter: grayscale(0.6);
  }
  .cnts {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s1);
  }
  .cnt {
    --c: var(--muted);
    display: flex;
    flex-direction: column;
    padding: var(--s1) var(--s2);
    min-width: 0;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--c) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--c) 28%, transparent);
    line-height: 1.15;
  }
  .cnt b {
    font-size: var(--t3);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--c);
  }
  .cnt span {
    font-size: var(--t1);
    color: var(--c);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .cnt[data-level='severe'] {
    --c: var(--bad-ink);
  }
  .cnt[data-level='warn'] {
    --c: var(--warn-ink);
  }
  .cnt[data-level='info'] {
    --c: var(--accent);
  }
  .cnt[data-level='upcoming'] {
    border-style: dashed;
  }
  .cnt.zero {
    --c: var(--muted);
    background: transparent;
    border-color: var(--border);
  }
  .cnt.zero b {
    font-weight: 500;
  }
  .first {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    font-size: var(--t2);
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .first :global(.picto) {
    flex: none;
  }
  .first.quiet {
    color: var(--ok-ink);
  }
  .cause.box {
    display: flex;
    gap: var(--s2);
    font-size: var(--t1);
    padding: var(--s2) var(--s3);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--bad) 8%, transparent);
    border: 1px solid color-mix(in srgb, var(--bad) 28%, transparent);
  }
  .cause > div {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .cause b {
    color: var(--bad-ink);
  }
  .mets {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .k {
    display: flex;
    align-items: center;
    gap: var(--s1);
    color: var(--muted);
    white-space: nowrap;
  }
  .k i {
    width: 8px;
    height: 3px;
    border-radius: var(--r1);
  }
  .v {
    font-weight: 600;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .v small {
    color: var(--muted);
    font-weight: 400;
  }
  .curve {
    min-width: 0;
    overflow: hidden;
  }
  .ph {
    display: block;
    height: 22px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .ph.wait {
    height: 14px;
    opacity: 0.5;
  }
  .gauge {
    display: block;
    height: 7px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .gauge i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
  }
  .eco,
  .notes {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .eco:empty,
  .notes:empty {
    display: none;
  }
  .inv {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    padding-top: var(--s2);
    margin-top: auto;
    border-top: 1px solid var(--border);
    font-size: var(--t1);
    color: var(--muted);
  }
  .inv span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
  .inv b {
    color: var(--text);
    font-variant-numeric: tabular-nums;
  }
  .inv small {
    font-weight: 400;
  }
  .when {
    flex: 1;
    min-width: 0;
  }
</style>
