<script lang="ts">
  // The entries of the catalogue whose topic is gone. They stay until someone
  // empties them: the operators of the cluster can do it from here.
  import { untrack } from 'svelte';
  import { api, type CatalogEntry } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import { Poll } from '../lib/poll.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';

  let { cluster }: { cluster: string } = $props();

  const poll = new Poll();
  let entries = $state.raw<CatalogEntry[]>([]);
  let total = $state(0);
  let failure = $state('');
  // The strip of blocks (one pad a fiche, the name in a bubble) is the drawing by default; the table is the last view.
  let view = $state<'blocks' | 'table'>('blocks');
  const views = [
    { id: 'blocks', titre: t('donnees.orph.view.blocks'), picto: 'overview' as const, testid: 'orphans-view-blocks' },
    { id: 'table', titre: t('donnees.orph.view.table'), picto: 'configuration' as const, testid: 'orphans-view-table' },
  ];

  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        const r = await api.orphans(c, signal);
        if (signal.aborted) return;
        entries = r.items ?? [];
        total = r.total;
      }, true),
    );
    return () => poll.stop();
  });

  async function clear(topic: string) {
    failure = '';
    try {
      await api.saveCatalog(cluster, topic, { description: '', tags: [] });
      poll.reload();
    } catch (e) {
      failure = (e as Error).message;
    }
  }
</script>

{#if total > 0}
  <details class="orphans" data-testid="catalog-orphans">
    <summary data-testid="catalog-orphans-summary">{tn('catalog.orphans', total)}</summary>
    <p class="muted small">{t('catalog.orphansHelp')}</p>
    <ViewSwitch items={views} valeur={view} onchange={(id) => (view = id === 'table' ? 'table' : 'blocks')} />
    {#if view === 'blocks'}
      <div class="frise" data-testid="catalog-orphans-strip">
        {#each entries as e (e.topic)}
          <span class="pave" role="img" aria-label={e.topic} use:tip={e.topic} data-testid="catalog-orphan-pad" data-topic={e.topic}></span>
        {/each}
      </div>
    {:else}
    <table class="data dense">
      <thead>
        <tr><th>{t('col.name')}</th><th>{t('catalog.description')}</th><th>{t('catalog.tags')}</th>{#if clusters.operates(cluster)}<th></th>{/if}</tr>
      </thead>
      <tbody>
        {#each entries as e (e.topic)}
          <tr data-testid="catalog-orphan" data-topic={e.topic}>
            <td class="mono">{e.topic}</td>
            <td>{e.description}</td>
            <td>{e.tags.join(' ')}</td>
            {#if clusters.operates(cluster)}
              <td><button type="button" onclick={() => clear(e.topic)} data-testid="catalog-orphan-clear">{t('catalog.orphanClear')}</button></td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
    {/if}
    {#if failure}<p class="banner warn" role="alert">{failure}</p>{/if}
  </details>
{/if}

<style>
  .orphans {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  summary {
    cursor: pointer;
  }
  .frise {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: var(--s2) 0;
  }
  .pave {
    width: 16px;
    height: 16px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--accent-soft);
  }
  .small {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
</style>
