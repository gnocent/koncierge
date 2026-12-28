<script lang="ts">
  // Saved readings (figure 7): the address of a reading kept with a name, never a message. « Ouvrir » fills the form and waits for « Lire »
  // (`wait=1`, `saved=<id>`): nothing is read when the page opens, nor when a reading is opened.
  import { onMount } from 'svelte';
  import { api, ApiError, type SavedReading } from '../../lib/api';
  import { t, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import type { Address } from '../../lib/messages/address';
  import { clusters } from '../../lib/clusters.svelte';
  import Icon from '../Icon.svelte';
  import { refusal, windowText } from '../../lib/messages/savedText';
  import SaveRead from './SaveRead.svelte';

  let { cluster, name, addr, open: unfolded = false }: { cluster: string; name: string; addr: Address; open?: boolean } = $props();

  // The reading being renamed, and the one asked to be deleted: each is a step in its block.
  let renaming = $state<number | null>(null);
  let label = $state('');
  let deleting = $state<number | null>(null);
  let failure = $state('');
  async function change(r: SavedReading, body: { name: string; shared: boolean }) {
    failure = '';
    try {
      await api.changeReading(cluster, name, r.id, body);
      renaming = null;
      await load();
    } catch (e) {
      failure = refusal(e);
    }
  }
  async function remove(r: SavedReading) {
    failure = '';
    try {
      await api.deleteReading(cluster, name, r.id);
      deleting = null;
      if (openId === r.id) router.set({ saved: null }, false);
      await load();
    } catch (e) {
      failure = refusal(e);
    }
  }

  let items = $state<SavedReading[] | null>(null);
  // i: no right to read the messages; o: the masking rules are not in force (the server closes the route).
  let closed = $state<'' | 'rights' | 'closed' | 'error'>('');
  const openId = $derived(router.num('saved'));

  const PARAMS = ['mode', 'group', 'partition', 'cursor', 'offset', 'from', 'until', 'until_offset', 'around', 'before', 'after', 'last', 'limit', 'tail', 'key', 'value', 'header', 'field', 'decoded', 'where', 'key_as', 'value_as'];

  /** The address of a saved reading, as the parameters of the page: the form is filled from them and « Lire » reads. */
  export function paramsOf(r: SavedReading, bare = false): Record<string, string | number | null> {
    const out: Record<string, string | number | null> = Object.fromEntries(PARAMS.map((k) => [k, null]));
    const s = r.spec as { mode?: string; partition?: number | string; window?: Record<string, string | number>; filters?: Record<string, string>; formats?: Record<string, string> };
    if (s.partition !== undefined) out.partition = s.partition;
    if (s.mode === 'tail') out.tail = 1;
    for (const [k, v] of Object.entries(s.window ?? {})) out[k === 'from_span' ? 'from' : k] = v;
    if (!bare) for (const [k, v] of Object.entries({ ...s.filters, ...s.formats })) if (v) out[k] = v;
    return { ...out, wait: 1, saved: r.id };
  }

  const open = (r: SavedReading, bare = false) => router.set(paramsOf(r, bare), false);

  async function load(signal?: AbortSignal) {
    try {
      items = (await api.savedReadings(cluster, name, signal)).items;
      closed = '';
      // A link with `saved` and no place (the one the assistant gives): the form is filled from the reading, which waits for « Lire ».
      const link = openId === undefined ? undefined : items.find((r) => r.id === openId);
      if (link && router.query.get('wait') !== '1') open(link, !!link.filters_withheld);
    } catch (e) {
      if (signal?.aborted) return;
      items = null;
      closed = e instanceof ApiError && e.code === 'masking_unavailable' ? 'closed' : e instanceof ApiError && e.status === 403 ? 'rights' : 'error';
    }
  }
  /** Read the list again (after a reading was kept, renamed, shared or deleted). */
  export const refresh = () => load();

  onMount(() => {
    const ctrl = new AbortController();
    load(ctrl.signal);
    return () => ctrl.abort();
  });

  function place({ partition: p }: SavedReading['spec']): string {
    if (p === undefined) return '';
    if (p === 'all') return t('msgkeys.allPartitions');
    // A subset, `5,8-15`, is said as it is written.
    return Number.isNaN(Number(p)) ? t('mread.saved.parts', { list: String(p) }) : t('msgkeys.partition', { p: Number(p) });
  }
  const count = (s: SavedReading['spec']) => Object.values((s.filters as Record<string, string> | undefined) ?? {}).filter(Boolean).length;
</script>

<details class="saved" open={unfolded} data-testid="saved-reads">
  <summary><h3>{t('msgsaved.title')}</h3></summary>
  {#if closed === 'rights'}
    <p class="muted small" data-testid="saved-rights">{t('msgsaved.rights')}</p>
  {:else if closed === 'closed'}
    <p class="muted small" data-testid="saved-closed">{t('msgsaved.closed')}</p>
  {:else if closed === 'error'}
    <p class="muted small" role="alert" data-testid="saved-error">{t('msgsaved.error')} <button type="button" class="act" onclick={() => load()} data-testid="saved-retry">{t('msgsaved.retry')}</button></p>
  {:else if items}
    {#if !items.length}<p class="muted small" data-testid="saved-empty">{t('msgsaved.empty')}</p>{/if}
    <div class="grid">
      {#each items as r (r.id)}
        {@const n = count(r.spec)}
        <div class="bk" class:team={r.shared} aria-current={openId === r.id} data-testid={`saved-${r.id}`}>
          <span class="pic"><Icon name={r.shared ? 'users' : 'shield'} size={16} /></span>
          <b title={r.name} data-testid="saved-name">{r.name}</b>
          <small data-testid="saved-line">{[place(r.spec), windowText(r.spec), n ? tn('msgsaved.filters', n, { n }) : '', r.mine ? '' : r.author, r.filters_withheld ? t('msgsaved.withheld') : ''].filter(Boolean).join(' · ')}</small>
          <button type="button" class="act" onclick={() => open(r, !!r.filters_withheld)} data-testid="saved-open">{t(r.filters_withheld ? 'msgsaved.openBare' : 'msgsaved.open')}</button>
          {#if r.mine || (r.shared && clusters.operates(cluster))}
            {#if renaming === r.id}
              <span class="row"><input type="text" bind:value={label} maxlength="80" aria-label={t('msgsaved.name')} data-testid="saved-rename-input" /><button type="button" class="act" disabled={!label.trim()} onclick={() => change(r, { name: label, shared: r.shared })} data-testid="saved-rename-ok">{t('msgsaved.submit')}</button><button type="button" class="act" onclick={() => (renaming = null)} data-testid="saved-rename-cancel">{t('msgsaved.cancel')}</button></span>
            {:else if deleting === r.id}
              <span class="row"><small>{t('msgsaved.deleteAsk', { name: r.name })}</small><button type="button" class="act" onclick={() => remove(r)} data-testid="saved-delete-yes">{t('msgsaved.delete')}</button><button type="button" class="act" onclick={() => (deleting = null)} data-testid="saved-delete-cancel">{t('msgsaved.cancel')}</button></span>
            {:else}
              <span class="row">
                <button type="button" class="act" onclick={() => ((renaming = r.id), (label = r.name))} data-testid="saved-rename">{t('msgsaved.rename')}</button>
                <button type="button" class="act" onclick={() => change(r, { name: r.name, shared: !r.shared })} data-testid="saved-share">{t(r.shared ? 'msgsaved.unshare' : 'msgsaved.share')}</button>
                <button type="button" class="act" onclick={() => (deleting = r.id)} data-testid="saved-delete">{t('msgsaved.delete')}</button>
              </span>
            {/if}
          {/if}
        </div>
      {/each}
      <SaveRead {cluster} {name} {addr} onsaved={() => load()} />
    </div>
    {#if failure}<p class="muted small" role="alert" data-testid="saved-failure">{failure}</p>{/if}
  {:else}
    <p class="muted small" data-testid="saved-loading">{t('msgsaved.loading')}</p>
  {/if}
  {#if openId !== undefined && items?.some((r) => r.id === openId)}
    <p class="muted small" role="status" data-testid="saved-opened">{t('msgsaved.opened', { name: items.find((r) => r.id === openId)?.name ?? '' })}</p>
  {/if}
</details>

<style>
  .saved {    margin: var(--s2) 0;  }
  summary {    cursor: pointer;    margin-bottom: var(--s1);  }
  h3 {    display: inline;    margin: 0;    font-size: var(--t1);  }
  p {    margin: var(--s1) 0 0;  }
  .small {    font-size: var(--t1);  }
  .grid {    display: grid;    grid-template-columns: repeat(auto-fit, minmax(17rem, 1fr));    gap: var(--s2);  }
  .bk {    position: relative;    display: grid;    gap: var(--s1);    padding: var(--s2) var(--s3);    border: 1px solid var(--border);    border-left: 5px solid var(--accent);    border-radius: var(--r2);    background: var(--surface);  }
  .bk.team {    border-left-color: var(--series-4, var(--accent));  }
  .bk[aria-current='true'] {    border-color: var(--accent);  }
  .bk b {    overflow: hidden;    text-overflow: ellipsis;    white-space: nowrap;    padding-right: var(--s5);  }
  .bk small {    color: var(--muted);  }
  .bk .act {    justify-self: start;    margin-top: var(--s1);  }
  .row {    display: flex;    flex-wrap: wrap;    gap: var(--s1);    align-items: center;  }
  .pic {    position: absolute;    right: 0.6rem;    top: 0.5rem;  }
</style>
