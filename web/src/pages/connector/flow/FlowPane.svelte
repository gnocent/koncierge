<script lang="ts">
  // The Flow tab of a connector: its two views. It reads nothing: the page gives the connector.
  import ViewSwitch, { type ViewItem } from '../../../components/frame/ViewSwitch.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { t } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { inVoid } from '../../../lib/zoomOn';
  import Chain from './Chain.svelte';
  import Crowd from './Crowd.svelte';
  import Source from './Source.svelte';
  import Table from './Table.svelte';

  let { connector, base, table, picked, onpick, stale = false }: {
    connector: Connector;
    base: string;
    table: boolean;
    picked?: string;
    onpick: (name: string) => void;
    /** What is shown was read before: nothing of it is green. */
    stale?: boolean;
  } = $props();

  const topics = $derived(connector.flows?.length ?? 0);

  const views: ViewItem[] = [
    { id: 'sankey', titre: t('cflow.view.drawing'), picto: 'drawing', testid: 'connector-flow-sankey-view' },
    { id: 'table', titre: t('connector.flow.table'), picto: 'table', testid: 'connector-flow-table-view' },
  ];
</script>

<section class="pane" aria-label={t('connector.pane.flow')} data-testid="connector-flow">
  <header>
    <h3>{t('cflow.question')}</h3>
    <ViewSwitch noms items={views} valeur={table ? 'table' : 'sankey'} onchange={(v) => router.set({ flow: v === 'table' ? 'table' : null })} />
  </header>
  {#if table}
    <Table {connector} {base} {stale} />
  {:else if topics}
    <!-- A click in the empty of the drawing lets go of what is chosen. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="card" class:stale onclick={(e) => picked && (e.target as Element).closest('svg') && inVoid(e) && router.set({ node: null })}>
      {#if topics > 1}<Crowd {connector} {picked} {onpick} />
      {:else if connector.type === 'sink'}<Chain {connector} {picked} {onpick} />
      {:else}<Source {connector} {picked} {onpick} />{/if}
    </div>
  {:else}
    <p class="muted" data-testid="connector-no-topics">{t('connect.noTopics')}</p>
  {/if}
</section>

<style>
  .pane {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .card {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
  }
  .stale {
    filter: grayscale(1);
  }
</style>
