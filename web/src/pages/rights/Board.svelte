<script lang="ts">
  // The rights of Koncierge: what the account that Koncierge uses may do on each cluster, function by function, as the brokers say it (the
  // operations authorized, asked once an hour and on demand). It tests no gesture and reads no ACL: what it cannot establish is "unknown",
  // never "missing". The page is for the super administrators (the diagnostic bundle that it opens holds the configuration); to anyone else
  // the address says "not found", as the server does. This file puts the figures, the column of the clusters and the card together.
  import Detail from './Detail.svelte';
  import Draw from './Draw.svelte';
  import Table from './Table.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import DiagnosticDialog from '../../components/DiagnosticDialog.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import PanelTabs from '../../components/frame/PanelTabs.svelte';
  import ActionBar from '../../components/frame/ActionBar.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import { RightsData } from './data.svelte';
  import { chosenCluster, column, CROWD, exportRows, hurting, readKey, todoOf, topline } from './shape';
  import { exportName, toCSV, toJSON, type Format, type Job } from '../../lib/export';
  import { timeOfDay } from '../../lib/format';
  import { href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { t, tk, tn } from '../../lib/i18n';
  import { lineFits } from '../../lib/topFit';
  import type { Tr } from '../../lib/fleetSummary';

  const isSuper = $derived(!!session.info?.super);
  const reading = new RightsData();
  let diagnostic = $state(false);
  let filter = $state('');

  $effect(() => {
    // Not for anyone but a super administrator: no reading, no poll (the server says "not found" anyway).
    if (!isSuper) return;
    return reading.start();
  });

  const data = $derived(reading.data);
  const now = $derived(reading.now);
  const rechecking = $derived(reading.rechecking);
  const recheckFailure = $derived(reading.recheckFailure);
  const clusters = $derived(data?.clusters ?? []);
  const current = $derived(chosenCluster(clusters, router.query.get('cluster')));
  // A click on the cluster already read shows the cluster itself.
  const pick = (id: string) => router.set({ cluster: id, lu: id === current?.id ? 'cluster' : null });
  // The field narrows the clusters when it names one of them, else it fades what does not match in the drawing.
  const byCluster = $derived(!!filter.trim() && clusters.some((c) => `${c.name} ${c.id}`.toLowerCase().includes(filter.trim().toLowerCase())));
  const inColumn = $derived(column(clusters, current, byCluster ? filter : ''));
  // A narrow card takes a narrow column.
  const columnWidth = (w: number) => (w >= 1300 ? 290 : w < 1000 ? 158 : 186);

  // What the right side reads: the function, the right or the cluster of the address, else the right that lacks the most.
  const lu = $derived(router.query.get('lu') ?? '');
  const worst = $derived(current && hurting(current)[0]);
  const readFn = $derived(current?.functions.find((f) => f.id === lu));
  const readRight = $derived(readFn || lu === 'cluster' ? undefined : (current?.rights.find((r) => readKey(r) === lu) ?? worst));
  const selected = $derived(readFn ? readFn.id : readRight ? readKey(readRight) : '');
  const stale = $derived(!!data && reading.poll.status === 'failed');
  const words: Tr = { t: t as Tr['t'], tn: tn as Tr['tn'] };
  const todo = $derived(current ? todoOf(current, stale, words, (ms) => timeOfDay(ms), (id) => tk(`kr.fn.${id}`)) : '');
  const read = (key: string) => router.set({ lu: key });

  // The figures; those of a state of the functions lead to the first function of that state. The short words as soon as the long ones would be cut.
  let width = $state(0);
  const top = $derived.by(() => {
    if (!current) return null;
    const of = (narrow: boolean) => topline({ c: current, clusters, narrow, time: (ms) => timeOfDay(ms), stale, words });
    const long = of(false);
    return lineFits(long.verdict, long.items, width) ? long : of(true);
  });
  const items = $derived.by<Indicateur[]>(() =>
    (top?.items ?? []).map((i) => {
      const first = current?.functions.find((f) => f.state === i.id);
      return { id: i.id, valeur: i.valeur, libelle: i.libelle, niveau: i.niveau, href: first ? `${href('/koncierge/rights')}?cluster=${encodeURIComponent(current?.id ?? '')}&lu=${first.id}` : undefined, testid: `rights-count-${i.id}` };
    }),
  );
  const recheck = () => current && reading.recheck(current.id);

  const asTable = $derived(router.query.get('as') === 'table');
  const exportLines = () => exportRows(clusters, (id) => tk(`kr.fn.${id}`));
  // Every function of every cluster, made at once from the reading on screen.
  const exportJob = (format: Format, at: number): Job => ({
    once: true,
    run: async () => {
      const e = { cluster: 'all', view: 'rights', at, filters: {}, items: exportLines() };
      const blob = new Blob([format === 'csv' ? toCSV(e) : toJSON(e)], { type: format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' });
      return { name: exportName(e.cluster, e.view, at, format), blob, rows: e.items.length };
    },
  });
</script>

{#snippet titre()}{#if isSuper}<h1>{t('kr.page.title')}</h1>{/if}{/snippet}
{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'health', titre: t('kr.page.nav.health'), href: href('/koncierge/health'), testid: 'rights-to-health' },
      { id: 'rights', titre: t('kr.nav.rights'), href: href('/koncierge/rights'), testid: 'koncierge-tab-rights' },
    ]}
    courant="rights"
  />
{/snippet}
{#snippet bar()}
  <ActionBar items={[{ id: 'diagnostic', libelle: t('kh.diag.button'), onclick: () => (diagnostic = true), testid: 'diagnostic-open' }]} />
{/snippet}
{#snippet foot()}
  <ExportButton cluster="all" view="rights" title={t('krb.export.title')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={async () => exportLines().length} />
{/snippet}
{#snippet side()}
  {#if current}
    <Detail c={current} fn={readFn} right={readRight} {todo} {now} {rechecking} failure={recheckFailure} onrecheck={recheck} onread={read} />
  {:else}
    <h3>{t('frame.todo')}</h3>
    <p>{t('krb.empty.todo')}</p>
  {/if}
{/snippet}
<Screen id="droits" volets={isSuper ? panes : undefined} actions={isSuper ? bar : undefined} droite={isSuper && data ? side : undefined} pied={isSuper && current ? foot : undefined} droiteSansTitre tient conseilsEnTete={false} aide={isSuper ? t('kr.page.sub') : undefined}>
{#if !isSuper}
  <p class="muted">{t('notfound')}</p>
{:else}
  <div class="page" data-testid="rights-page">
    {#if diagnostic}<DiagnosticDialog onclose={() => (diagnostic = false)} />{/if}
    {#if data && reading.poll.status === 'failed'}
      <p class="bad" role="alert">
        {t('common.error', { msg: reading.poll.message })}
        <button type="button" class="link" onclick={() => reading.retry()} data-testid="rights-retry">{t('krb.retry')}</button>
      </p>
    {/if}
    {#if !data}
      {#if reading.poll.status === 'failed'}
        <div role="alert">
          <Empty testid="rights-failed" phrase={t('common.error', { msg: reading.poll.message })} action={{ texte: t('krb.retry'), testid: 'rights-retry', onclick: () => reading.retry() }} />
        </div>
      {:else}
        <p class="muted">{t('kr.page.loading')}</p>
      {/if}
    {:else if !clusters.length}
      <div class="figures"><Indicators testid="rights-counts" verdict={{ niveau: 'mute', nom: t('krb.empty.verdict'), texte: t('krb.empty.text') }} items={[]} /></div>
      <Card testid="rights-card" plein>
        <Empty testid="rights-empty" phrase={t('krb.empty.phrase')} action={{ texte: t('krb.empty.add'), testid: 'rights-add-cluster', href: href('/clusters/new') }} />
      </Card>
    {:else}
      {#if top}
        <div class="figures" bind:clientWidth={width}><Indicators testid="rights-counts" verdict={top.verdict} {items} /></div>
      {/if}
      <div class="choice">
        <ChoiceLine
          name="rights-view"
          question={t('krb.views')}
          vues={[
            { forme: 'drawing', id: 'draw', testid: 'rights-view-draw' },
            { forme: 'table', id: 'table', testid: 'rights-view-table' },
          ]}
          vue={asTable ? 'table' : 'draw'}
          onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
        />
      </div>
      <Card testid="rights-card" plein>
        <DrawDefs />
        <div class="drawing">
          <input type="search" class="find" placeholder={t(clusters.length > CROWD ? 'krb.filter.all' : 'krb.filter.fn')} aria-label={t('kr.filter')} bind:value={filter} data-testid="rights-filter" />
          {#if current && asTable}
            <div class="head"></div>
            <Table c={current} clusters={byCluster ? inColumn.named : clusters} selected={readFn?.id ?? ''} query={byCluster ? '' : filter} onpick={(cluster, fn) => router.set({ cluster, lu: fn ?? 'cluster' })} />
          {:else if current}
            <Draw c={current} named={inColumn.named} rest={inColumn.rest} {selected} query={byCluster ? '' : filter} {columnWidth} oncluster={pick} onread={read} />
          {/if}
        </div>
      </Card>
    {/if}
  </div>
{/if}
</Screen>

<style>
  .page > :global(.carte) {
    flex: 1;
  }
  .page :global(.carte > .dedans) {
    display: flex;
    flex-direction: column;
  }
  h1 {
    margin: 0;
    font-size: var(--t4);
  }
  h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  [role='alert']:not(p) {
    display: flex;
    flex: 1;
    flex-direction: column;
  }
  .figures,
  .choice {
    margin-bottom: var(--s2);
  }
  /* The room of the filter, above the columns of the table. */
  .head {
    height: 2.5rem;
  }
  .page {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }
  .drawing {
    position: relative;
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }
  .find {
    position: absolute;
    top: var(--s2);
    right: var(--s3);
    z-index: 2;
    max-width: 14rem;
  }
  @media (max-width: 800px) {
    .find {
      position: static;
      align-self: flex-end;
      margin-bottom: var(--s2);
    }
    .head {
      display: none;
    }
  }
</style>
