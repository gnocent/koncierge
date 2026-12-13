<script lang="ts">
  // The detail of a block, under it (Variante B of the mockup): the pad of the partitions, the problems by level, the risks
  // to come, the lags in resorption, and the brokers by rack. Every line leads to the tab that says more.
  import type { ClusterMap, FleetBlock, FleetItem, FleetLine } from '../../lib/api';
  import { api } from '../../lib/api';
  import { lineLevel, lineTarget, detailShortcuts, FLEET_LEVELS } from '../../lib/fleet';
  import { dateTime, duration } from '../../lib/format';
  import { failureLabel, issueTitle } from '../../lib/issues';
  import { t, type Key } from '../../lib/i18n';
  import { href, enc, router } from '../../lib/router.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import LevelStrip from './LevelStrip.svelte';
  import Ecosystem from './Ecosystem.svelte';
  import FleetFigures from './FleetFigures.svelte';
  import FleetOps from './FleetOps.svelte';
  import GoMark from './GoMark.svelte';

  // `closable` is false when the detail is open of itself (a fleet of one cluster): nothing to close.
  let { c, body, closable = true }: { c: FleetItem; body?: FleetBlock; closable?: boolean } = $props();
  const lost = $derived(c.state === 'unreachable' || c.state === 'never');

  let map = $state<ClusterMap | null>(null);
  $effect(() => {
    // The map is memory of the server (the last reading), not a call on the cluster.
    if (c.state === 'ok') api.map(c.id).then((m) => (map = m)).catch(() => (map = null));
  });

  const byLevel = $derived(
    FLEET_LEVELS.map((level) => ({ level, lines: (body?.lines ?? []).filter((l) => lineLevel(l) === level) })).filter((g) => g.lines.length > 0),
  );
  const shortcuts = $derived(detailShortcuts(c, body?.summary));
  const env = $derived(c.environment || 'none');
  const envLabel = $derived(t(`home.environment.${env}` as Key));
  const filterEnv = () => {
    fleetView.env = [env];
    router.set(fleetView.toUrl());
    fleetView.reload();
  };
  // « Filter » stays on the screen (the fleet, narrowed to the environment); the shortcuts to the screens of the cluster leave it.
  const ici = $derived<Entree[]>([{ key: 'filter', picto: 'filter', label: t('fleet.detail.filter', { env: envLabel }), onclick: filterEnv, testid: `fleet-detail-env-${c.id}` }]);
  // The pictogram of a way out keeps its identifier (the guard of the identifiers reads `testid:`).
  const pictoOf = { testid: 'fleet-detail-go-picto' };
  const ouvrir = $derived<Entree[]>(shortcuts.map((g) => ({ key: g.id, picto: g.picto, label: t(g.titre), href: href(g.href), testid: `fleet-detail-go-${g.id}`, pictoTestid: pictoOf.testid })));
  const go = (l: FleetLine) => {
    const to = lineTarget(c.id, l);
    return href(to.path, to.query);
  };
</script>

<div class="detail" data-testid={`fleet-detail-${c.id}`}>
  <div class="dhead" data-testid={`fleet-detail-head-${c.id}`}>
    <div class="who">
      <span class="dname">{c.name}</span>
      <span class="mono muted">{c.id}</span>
      <span class="denv" data-testid={`fleet-detail-env-label-${c.id}`}>{envLabel}</span>
      {#if c.sim}<span class="badge" data-testid={`fleet-detail-sim-${c.id}`}>{t('home.sim')}</span>{/if}
      {#if c.state === 'failed'}<span class="badge" data-testid={`fleet-detail-failed-${c.id}`}>{t('home.failed')}</span>{/if}
      {#if !clusters.byId(c.id)?.actions}<span class="badge" data-testid={`fleet-detail-readonly-${c.id}`}>{t('cluster.readonly')}</span>{/if}
    </div>
    {#if c.levels}<div class="dband" data-testid={`fleet-detail-band-${c.id}`}><LevelStrip levels={c.levels} testid={`fleet-detail-strip-${c.id}`} /></div>{/if}
    <div class="acts">
      {#if lost}
        <a class="enter" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-detail-open-${c.id}`}>{t('fleet.openAnyway')} →</a>
      {:else}
        <a class="enter" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-detail-enter-${c.id}`}>{t('fleet.detail.enter')}</a>
      {/if}
      <ObjectMenu {ici} {ouvrir} cle={`c:${c.id}`} titre={c.name} testid={`fleet-detail-menu-${c.id}`} />
      {#if closable}<button type="button" onclick={() => router.set({ cluster: null })} data-testid={`fleet-detail-close-${c.id}`}>{t('fleet.detail.close')}</button>{/if}
    </div>
  </div>
  {#if lost}
    <div class="grp" data-testid={`fleet-detail-cause-${c.id}`}>
      <span>{t(`fleet.cause.${c.state}` as Key)} {c.error ? failureLabel(c.error) : ''}</span>
      {#if c.state === 'unreachable' && c.last_contact}<span class="muted">{t('fleet.lastContact', { at: dateTime(c.last_contact) })}</span>{/if}
      {#if c.attempt_at}<span class="muted">{t('fleet.lastAttempt', { at: dateTime(c.attempt_at) })}</span>{/if}
    </div>
  {/if}
  <div class="pad" data-testid={`fleet-detail-pad-${c.id}`}>
    <span class="pbar" role="img" aria-label={`${c.totals.offline} / ${c.totals.under_replicated} / ${c.totals.under_min_isr} / ${c.totals.partitions}`}>
      {#each [{ k: 'offline', n: c.totals.offline }, { k: 'ur', n: c.totals.under_replicated }, { k: 'isr', n: c.totals.under_min_isr }] as p (p.k)}
        {#if p.n && c.totals.partitions}<i class={p.k} style:width={`${Math.max(2, Math.round((p.n / c.totals.partitions) * 100))}%`}></i>{/if}
      {/each}
    </span>
    <span class="n"><b>{c.totals.offline}</b> {t('fleet.detail.offline')}</span>
    <span class="n"><b>{c.totals.under_replicated}</b> {t('fleet.detail.underReplicated')}</span>
    <span class="n"><b>{c.totals.under_min_isr}</b> {t('fleet.detail.underMinIsr')}</span>
  </div>
  {#if body && (body.operations.length || body.summary.leaders_off)}
    <div class="grp" data-testid={`fleet-detail-ops-${c.id}`}>
      <span class="lbl">{t('fleet.operations')}</span>
      <FleetOps {c} operations={body.operations} leadersOff={body.summary.leaders_off} />
    </div>
  {/if}
  {#if body}<FleetFigures {c} s={body.summary} testid={`fleet-detail-figures-${c.id}`} />{/if}
  {#if body}<Ecosystem {c} s={body.summary} />{/if}
  {#each byLevel as g (g.level)}
    <div class="grp" data-level={g.level} data-testid={`fleet-detail-${c.id}-${g.level}`}>
      <span class="lbl">{t(`fleet.level.${g.level}` as Key)}</span>
      {#each g.lines as l (l.id)}
        <a class="line" href={go(l)} data-kind={l.kind}>{issueTitle(l)} <GoMark cluster={c.id} path={lineTarget(c.id, l).path} /></a>
      {/each}
    </div>
  {/each}
  {#if (body?.summary.resorbing ?? []).length}
    <div class="grp">
      <span class="lbl">{t('fleet.resorbing')}</span>
      {#each body?.summary.resorbing ?? [] as r (r.group)}
        <a class="line" href={href(`/c/${c.id}/g/${encodeURIComponent(r.group)}`)}>{t('fleet.resorbingRow', { group: r.group, eta: duration(r.eta_ms) })} <GoMark cluster={c.id} path={`/c/${c.id}/g/${encodeURIComponent(r.group)}`} /></a>
      {/each}
      {#if body?.summary.resorbing_more}<span class="muted">{t('fleet.more', { n: body.summary.resorbing_more })}</span>{/if}
    </div>
  {/if}
  {#if map}
    {#if map.racks.some((r) => r.name)}
      <div class="grp" data-testid={`fleet-racks-${c.id}`}>
        <span class="lbl">{t('fleet.detail.racks')}</span>
        {#each map.racks as r (r.name)}
          <span class="rack"><span class="mono">{r.name || '—'}</span>{#each r.machines.flatMap((m) => m.brokers.map((b) => b.id)) as id (id)}<i class="bk">{id}</i>{/each}</span>
        {/each}
      </div>
    {:else}
      <span class="muted" data-testid={`fleet-racks-none-${c.id}`}>{t('fleet.detail.racksNone')}</span>
    {/if}
  {/if}
</div>

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r2);
    background: var(--accent-soft);
    font-size: var(--t1);
  }
  .dhead {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .who {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
  }
  .dname {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .badge {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .dband {
    height: 22px;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .enter {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--accent);
    color: var(--on-accent, #fff);
    text-decoration: none;
  }
  .pbar {
    display: flex;
    flex-basis: 100%;
    height: 8px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .pbar i {
    display: block;
    height: 100%;
  }
  .pbar .offline {
    background: var(--bad, #c0392b);
  }
  .pbar .ur {
    background: var(--warn, #d68910);
  }
  .pbar .isr {
    background: var(--accent);
  }
  .pad {
    display: flex;
    gap: var(--s4);
    flex-wrap: wrap;
  }
  .grp {
    display: flex;
    flex-direction: column;
    gap: 0;
  }
  .lbl {
    font-size: var(--t1);
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
  }
  .line {
    overflow-wrap: anywhere;
  }
  .rack {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
  }
  .bk {
    font-style: normal;
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
</style>
