<script lang="ts" module>
  export type { Column } from './frame/DataTable.svelte';
</script>

<script lang="ts" generics="Row extends { name: string }">
  // A dense list of a paged API: the server filters, sorts and pages the whole
  // list, only the page shown is ever loaded. All of it is in the address.
  import { untrack, type Snippet } from 'svelte';
  import type { ListQuery, Page } from '../lib/api';
  import type { ListFilters } from '../lib/listFilters';
  import { num, shortTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import DataTable, { type Column } from './frame/DataTable.svelte';

  let {
    columns,
    load,
    at,
    filters,
    name,
    empty,
    register,
    testid,
    rowClass,
    byDefault,
    colonnes,
    choisi,
    onchoisi,
    zoom,
    pagedOnly = false,
    limit: LIMIT = 100,
  }: {
    columns: Column<Row>[];
    load: (q: ListQuery, s: AbortSignal) => Promise<Page<Row>>;
    at: number | undefined;
    /** The filters of the list, from the address. */
    filters: ListFilters;
    /** First cell of a row. */
    name: Snippet<[Row]>;
    /** What an empty list says, in place of the table. */
    empty?: Snippet;
    register: (p: Poll) => void;
    testid: string;
    /** A class of the row (a liseré, a row that is simplified). */
    rowClass?: (r: Row) => string | undefined;
    /** The order of an address that names none; without it, by name. */
    byDefault?: { sort: string; down: boolean };
    /** As DataTable takes them: the choice of columns kept in the browser, the chosen row. */
    colonnes?: string;
    choisi?: string;
    onchoisi?: (cle: string) => void;
    /** The chosen row, when a second click leads on: its key and what it says. */
    zoom?: { key: string; name: string; open?: boolean };
    /** The range and its arrows only for a list of more than one page. */
    pagedOnly?: boolean;
    /** The rows of a page. */
    limit?: number;
  } = $props();

  const q = $derived(router.query.get('q') ?? '');
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  const sort = $derived(router.query.get('sort') ?? byDefault?.sort ?? 'name');
  const down = $derived(router.query.has('sort') ? router.query.get('dir') === 'desc' : !!byDefault?.down);

  const poll = new Poll();
  let page = $state.raw<Page<Row> | null>(null);
  // When the list shown was read: it stays shown, greyed, when the next reading fails.
  let okAt = $state(0);

  $effect(() => {
    const query: ListQuery = { q: q || undefined, ...filters, sort, desc: down || undefined, limit: LIMIT, offset, at };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await load(query, signal);
        if (!signal.aborted) {
          page = r;
          okAt = Date.now();
        }
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const rows = $derived(page?.items ?? []);
  const total = $derived(page?.total ?? 0);
</script>

<!-- The line stays when it has nothing to page: a screen may set its field on it. -->
<div class="tools" class:held={pagedOnly}>
  {#if !pagedOnly || total > LIMIT || offset > 0}
    {#if page}
      <span class="muted range" data-testid="org-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) }) : t('org.none')}</span>
    {/if}
    <span class="spacer"></span>
    <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="org-prev">‹</button>
    <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="org-next">›</button>
  {/if}
</div>

{#if !page}
  <!-- Headers without a row would read as an empty list. -->
  {#if poll.status === 'failed'}
    <div class="banner warn" data-testid="org-list-failed">
      <span>{poll.message}</span>
      <button type="button" onclick={() => poll.reload()} data-testid="org-list-retry">{t('lagtrend.state.retry')}</button>
    </div>
  {:else}
    <p class="muted" data-testid="org-list-reading">{t('tboard.reading')}</p>
  {/if}
{:else if poll.status === 'failed'}
  <div class="banner warn" data-testid="org-list-failed">
    <span>{t('lagtrend.state.listFailed', { msg: poll.message, at: shortTime(okAt) })}</span>
    <button type="button" onclick={() => poll.reload()} data-testid="org-list-retry">{t('lagtrend.state.retry')}</button>
  </div>
{/if}
{#if page && total === 0 && empty}
  {@render empty()}
{:else}
<DataTable {columns} {rows} cle={(r) => r.name} {name} {sort} {down} onsort={(key, desc) => router.set({ sort: key, dir: desc ? 'desc' : 'asc', offset: null })} {testid} {rowClass} {colonnes} {choisi} {onchoisi} {zoom} stale={poll.status === 'failed'} />
{/if}

<style>
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .held {
    min-height: 30px;
  }
  .tools button {
    padding: 0 var(--s2);
  }
  .range {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
</style>
