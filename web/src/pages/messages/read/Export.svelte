<script lang="ts">
  // « Exporter », at the foot of the column: the messages ticked, the page, or the whole reading that was made.
  import ExportButton from '../../../components/ExportButton.svelte';
  import { api, ApiError } from '../../../lib/api';
  import type { Message } from '../../../lib/api/messages';
  import { messagesJob, type Format } from '../../../lib/export';
  import { num } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { exportFilters } from './filters';
  import type { ReadRequest } from '../../../lib/messages/reader.svelte';
  import { exportSelection } from '../../../lib/messages/selection';

  let { items, picked, onclear, done, masked }: { items: Message[]; picked: Message[]; onclear: () => void; done: { request: ReadRequest; at: number }; masked: boolean } = $props();

  /** The server's own bound of one export. */
  const CAP = 10_000;

  let format = $state<'csv' | 'json'>('csv');
  let busy = $state(false);
  let note = $state('');
  let failure = $state('');
  async function make(list: Message[]) {
    const { cluster, name, ...filters } = done.request;
    busy = true;
    note = failure = '';
    try {
      note = tn('messages.sel.done', await exportSelection({ cluster, topic: name, items: list, format, filters, at: done.at }));
    } catch (e) {
      failure = e instanceof ApiError && e.code === 'audit_unavailable' ? t('messages.sel.auditDown') : (e as Error).message;
    } finally {
      busy = false;
    }
  }

  // The server exports one partition at a time: a reading of several has no whole to give.
  const off = $derived(done.request.partition === 'all' ? t('messages.exportAll') : undefined);
  const filters = $derived(exportFilters(done.request));
  function job(f: Format, to: number) {
    const { cluster, name, partition } = done.request;
    const p = partition === 'all' ? 0 : partition;
    return messagesJob({
      cluster,
      view: `${name}-p${p}`,
      at: to,
      filters: { partition: p, ...filters },
      format: f === 'json' ? 'json' : 'csv',
      read: (signal) => api.messagesExport(cluster, name, { partition: p, ...filters }, signal),
      facts: [...(masked ? [t('export.masked')] : []), t('export.audited')],
    });
  }
</script>

<details class="export" data-testid="messages-export">
  <summary class="act"><svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><path d="M2 10v3.2h12V10M8 1.5v8M4.6 6.8L8 10.2l3.4-3.4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /></svg>{t('export.button')}</summary>
  <div class="pop" role="group" aria-label={t('mread.export.title')}>
  <b>{t('mread.export.title')}</b>
  <p>
    {#each ['csv', 'json'] as const as f (f)}<button type="button" class="btn" aria-pressed={format === f} onclick={() => (format = f)}>{f.toUpperCase()}</button>{/each}
  </p>
  <p>
    <button type="button" class="btn" disabled={busy || !picked.length} onclick={() => make(picked)} data-testid="messages-export-selection">{t('mread.export.selection', { n: num(picked.length) })}</button>
    <button type="button" class="btn" disabled={busy || !items.length} onclick={() => make(items)} data-testid="messages-export-page">{t('mread.export.page')}</button>
    {#if picked.length}<button type="button" class="btn" onclick={onclear} data-testid="selection-clear">{t('messages.sel.clear')}</button>{/if}
    <ExportButton
      cluster={done.request.cluster}
      view={`${done.request.name}-p${done.request.partition}`}
      title={t('export.title.messages')}
      at={undefined}
      {filters}
      scope={[t('export.scope.partition', { p: done.request.partition }), ...(done.request.around === undefined ? [] : [t('export.scope.around', { offset: num(done.request.around), before: num(done.request.before ?? 10), after: num(done.request.after ?? 40) })])].join(' · ')}
      {off}
      name={t('mread.export.whole')}
      formats={[{ id: 'csv' }, { id: 'json' }]}
      start={job}
      rows={{ label: t('export.messages'), text: () => t('export.upTo', { n: num(CAP) }) }}
      what={t('export.what.messages')}
    />
  </p>
  {#if note}<p class="muted" role="status" data-testid="selection-done">{note}</p>{/if}
  {#if failure}<p role="alert" data-testid="selection-error">{t('common.error', { msg: failure })}</p>{/if}
  </div>
</details>

<style>
  /* The box hangs above « Exporter », and grows towards the inside of the column. */
  .export {
    position: relative;
  }
  summary {
    list-style: none;
    cursor: pointer;
  }
  summary::-webkit-details-marker {
    display: none;
  }
  .pop {
    position: absolute;
    right: 0;
    bottom: 100%;
    width: 16rem;
    z-index: 5;
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
  }
  p {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin: var(--s2) 0 0;
  }
  @media (max-width: 800px) {
    .pop {
      position: static;
      width: auto;
      margin-top: var(--s2);
    }
  }
</style>
