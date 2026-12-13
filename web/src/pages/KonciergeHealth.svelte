<script lang="ts">
  // The health of Koncierge: whether it manages to watch, never whether a cluster is well. The verdict in a sentence, the grid of the
  // sources by cluster, the resources of the process, the errors of the collection. Everything is read from the memory of the server
  // (the store of lib/health.svelte.ts); nothing here asks a cluster.
  import Screen from '../components/frame/Screen.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import HealthGrid, { type Pick } from '../components/HealthGrid.svelte';
  import HealthDetail from '../components/HealthDetail.svelte';
  import HealthCompact from '../components/HealthCompact.svelte';
  import DiagnosticDialog from '../components/DiagnosticDialog.svelte';
  import { session } from '../lib/session.svelte';
  import { healthIndicators } from '../lib/konciergeIndicators';
  import { needsLook } from '../lib/healthText';
  import { health } from '../lib/health.svelte';
  import { href, router } from '../lib/router.svelte';
  import { bytes, dateTime, duration, num, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import type { Etat } from '../lib/frame.svelte';
  import { sourceName } from '../lib/healthText';

  // Past this many clusters the grid gives way to a list of those to look at, and cards for the others.
  const WIDE = 8;
  let diagnostic = $state(false);
  const data = $derived(health.data);
  const allWell = $derived(!!data && data.clusters.length > 0 && !data.clusters.some(needsLook));
  const summary = $derived(health.summary);
  const res = $derived(data?.resources);
  // The pill and the sentence of the header say the verdict; the verdict itself stays in the body.
  const etat = $derived<Etat | undefined>(data ? { niveau: summary.level === 'ok' || summary.level === 'warn' || summary.level === 'bad' ? summary.level : 'mute', texte: summary.title } : undefined);
  // The icon "where this data comes from" leads here with the cell in the address.
  const fromAddress = (): Pick | null => {
    const cluster = router.query.get('cluster');
    const source = router.query.get('source') as Pick['source'] | null;
    return cluster && source ? { cluster, source } : null;
  };
  const picked = $derived(fromAddress());
  // The cell chosen is written in the address (a new entry of the history, so that Back leaves it), cluster then source.
  const pick = (p: Pick) => router.set({ cluster: p.cluster, source: p.source }, false);
  const pickedCluster = $derived(data && picked ? data.clusters.find((c) => c.id === picked!.cluster) : undefined);

  const days = $derived(!res || !res.volume_known ? t('kh.res.days.unknown') : res.projection_days < 0 ? t('kh.res.days.none') : duration(res.projection_days * 86_400_000));
  const history = $derived((res?.clusters ?? []).reduce((n, c) => n + c.week_bytes + c.marks_bytes, 0));
  const since = $derived(data ? dateTime(data.started_at, true) : '');
  // The first row: the dials of the resources and the two counts that lead to the grid and to the errors.
  const band = $derived.by<Indicateur[]>(() => {
    if (!data) return [];
    const page = href('/koncierge/health');
    return healthIndicators(data).map((x): Indicateur => {
      const base = { id: x.id, niveau: x.niveau, href: page, testid: `health-ind-${x.id}` };
      if (x.id === 'sources') return { ...base, valeur: num(x.value ?? 0), libelle: t('kh.ind.sources'), bulle: t('kh.ind.sources.tip'), detail: t('kh.ind.sources.of', { n: num(x.of ?? 0) }), href: `${page}#health-grid-block` };
      if (x.id === 'errors') return { ...base, valeur: num(x.value ?? 0), libelle: t('kh.errors.title'), bulle: t('kh.errors.help'), href: `${page}#health-errors` };
      if (x.id === 'volume') return { ...base, testid: 'health-volume', valeur: x.value === null ? '—' : `${x.value} %`, libelle: t('kh.res.volume'), detail: res?.volume_known ? t('kh.res.volume.sub', { free: bytes(res.volume_free), total: bytes(res.volume_total) }) : t('kh.res.volume.unknown') };
      if (x.id === 'days') return { ...base, testid: 'health-days', valeur: days, libelle: t('kh.res.days'), detail: t('kh.res.days.sub', { perDay: bytes(res?.per_day_bytes ?? 0) }) };
      return { ...base, testid: 'health-memory', valeur: bytes(x.value ?? 0), libelle: t('kh.res.memory'), detail: t('kh.res.memory.sub', { goroutines: res?.goroutines ?? 0 }), bulle: `${t('kh.res.base')} : ${t('kh.res.base.value', { meta: bytes(res?.meta_bytes ?? 0), history: bytes(history) })}` };
    });
  });
  // A link of the row that leads to a block of the page scrolls to it; the router would only follow the address.
  const jump = (e: MouseEvent) => {
    const to = (e.target as Element).closest('a')?.getAttribute('href')?.split('#')[1];
    if (!to) return;
    e.preventDefault();
    document.querySelector(`[data-testid="${to}"]`)?.scrollIntoView({ block: 'start' });
  };
</script>

<!-- Line 2 is for the super administrators, as the bundle is: to anyone else there is no link to the rights. -->
{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'health', titre: t('kr.page.nav.health'), href: href('/koncierge/health'), testid: 'koncierge-tab-health' },
      { id: 'rights', titre: t('kr.nav.rights'), href: href('/koncierge/rights'), testid: 'health-to-rights' },
    ]}
    courant="health"
  />
{/snippet}
<!-- The bundle holds the configuration: it is for the super administrators, as the settings are. -->
{#snippet side()}
  {#if picked && pickedCluster && data}
    <HealthDetail cluster={pickedCluster} source={picked.source} startedAt={data.started_at} errors={data.errors} onclose={() => router.set({ cluster: null, source: null })} />
  {/if}
{/snippet}
{#snippet bar()}
  <ActionBar items={[{ id: 'diagnostic', libelle: t('kh.diag.button'), onclick: () => (diagnostic = true), testid: 'diagnostic-open' }]} />
{/snippet}
<Screen id="sante" {etat} droite={picked && pickedCluster ? side : undefined} volets={session.info?.super ? panes : undefined} actions={session.info?.super ? bar : undefined}>
{#snippet titre()}<h1>{t('kh.page.title')}</h1>{/snippet}
<div class="page" data-testid="health-page">
  {#if diagnostic}<DiagnosticDialog onclose={() => (diagnostic = false)} />{/if}
  {#if !data}
    <p class="muted">{t('kh.page.loading')}</p>
  {:else}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="band" onclick={jump}><Indicators items={band} testid="health-resources" /></div>
    <p class="sub muted">{t('kh.page.sub', { since })}</p>
    {#if health.down}
      <p class="old" data-testid="health-old">{t('kh.page.old', { time: timeOfDay(health.lastOkAt, true) })}</p>
    {/if}
    <div class="verdict {summary.level}" class:short={allWell} data-testid="health-verdict" data-level={summary.level}>
      <div class="tx">
        <b>{summary.title}</b>
        {#each summary.lines as line, i (i)}<span class="muted">{line}</span>{/each}
      </div>
    </div>

    <div class="shl">
      <section class="panel" data-testid="health-grid-block">
        <h2>{t('kh.grid.title')}</h2>
        {#if !data.clusters.length}
          <p class="muted">{t('kh.page.empty')}</p>
        {:else}
          {#if data.clusters.length > WIDE}
            <HealthCompact clusters={data.clusters} {picked} onpick={pick} />
          {:else}
            <HealthGrid clusters={data.clusters} {picked} onpick={pick} compact={allWell} />
          {/if}
          <p class="muted small">{t('kh.grid.help')}</p>
        {/if}
      </section>

      <div class="stack">
        {#if !(picked && pickedCluster) && data.clusters.length}
          <p class="muted small" data-testid="health-detail-none">{t('kh.detail.none')}</p>
        {/if}
        <section class="panel" data-testid="health-errors">
          <h2>{t('kh.errors.title')}</h2>
          {#if !data.errors.length}
            <p class="muted">{t('kh.errors.none')}</p>
          {:else}
            <ul class="errs">
              {#each data.errors as e (`${e.cluster}|${e.source}|${e.motif}`)}
                <li>
                  <span class="mono">{e.cluster} · {sourceName(e.source)}</span>
                  <span>{e.sample}</span>
                  <span class="muted small">{t('kh.errors.count', { n: e.count })} · {t('kh.errors.last', { time: timeOfDay(e.last_at, true) })}</span>
                </li>
              {/each}
            </ul>
          {/if}
          <p class="muted small">{t('kh.errors.help')}</p>
        </section>
      </div>
    </div>
  {/if}
</div>
</Screen>

<style>
  h1 {
    margin: 0;
    font-size: var(--t4);
  }
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .sub {
    max-width: 52rem;
    font-size: var(--t1);
    margin: 0 0 var(--s2);
  }
  .old {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .verdict {
    --c: var(--ok);
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s4);
    border-radius: var(--r2);
    border: 1px solid color-mix(in srgb, var(--c) 45%, var(--border));
    background: color-mix(in srgb, var(--c) 9%, var(--panel));
    box-shadow: inset 6px 0 0 var(--c);
    margin-bottom: var(--s2);
  }
  .verdict.warn {
    --c: var(--warn);
  }
  .verdict.bad {
    --c: var(--bad);
  }
  .verdict.unknown {
    --c: var(--muted);
  }
  .verdict.short {
    padding: var(--s2) var(--s3);
  }
  .verdict .tx {
    display: grid;
    gap: 0;
    font-size: var(--t1);
    min-width: 0;
  }
  .verdict b {
    font-size: var(--t3);
  }
  .shl {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(19rem, 25rem);
    gap: var(--s3);
    align-items: start;
  }
  .stack {
    display: grid;
    gap: var(--s3);
    min-width: 0;
  }
  .panel {
    min-width: 0;
  }
  /* The content no longer touches the border: at 1280 px the half pixel of the page margin (1.25rem of 14 px) made it overflow the block by 1 px. */
  .shl > .panel {
    padding: 0 var(--s1);
  }
  .band {
    margin-bottom: var(--s2);
  }
  .errs {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .errs li {
    display: grid;
    gap: 0;
    overflow-wrap: anywhere;
  }
  .small {
    font-size: var(--t1);
  }
  @media (max-width: 1100px) {
    .shl {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
