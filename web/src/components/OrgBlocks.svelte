<script lang="ts" generics="Row extends { name: string }">
  // The biggest of a list as blocks: the server filters and sorts on the chosen
  // measure, only the first ones are ever loaded, and the zeros are not drawn.
  import { untrack, type Snippet } from 'svelte';
  import type { ListQuery, Page } from '../lib/api';
  import type { ListFilters } from '../lib/listFilters';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import BlockMap, { type Block } from './BlockMap.svelte';

  const MAX = 150;

  let {
    load,
    at,
    filters,
    sort,
    figure,
    fallback,
    block,
    empty,
    register,
    testid,
    prefix,
  }: {
    load: (q: ListQuery, s: AbortSignal) => Promise<Page<Row>>;
    at: number | undefined;
    /** The filters of the list, from the address. */
    filters: ListFilters;
    /** The key of the API's sort for the chosen measure. */
    sort: string;
    /** The area of a block. */
    figure: (r: Row) => number;
    /** The area when no block has a figure: the size in bytes is not always known. */
    fallback?: (r: Row) => number;
    block: (r: Row, fell: boolean) => Block;
    /** What an empty list says. */
    empty?: Snippet;
    register: (p: Poll) => void;
    testid: string;
    prefix: string;
  } = $props();

  const q = $derived(router.query.get('q') ?? '');
  const poll = new Poll();
  let page = $state.raw<Page<Row> | null>(null);

  $effect(() => {
    const query: ListQuery = { q: q || undefined, ...filters, sort, desc: true, limit: MAX, offset: 0, at };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await load(query, signal);
        if (!signal.aborted) page = r;
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const rows = $derived(page?.items ?? []);
  const fell = $derived(!!fallback && !rows.some((r) => figure(r) > 0));
  const area = $derived(fell && fallback ? fallback : figure);
  const blocks = $derived(rows.map((r) => ({ ...block(r, fell), value: area(r) })).filter((b) => b.value > 0));
  const zeros = $derived(rows.length - blocks.length);
  const total = $derived(page?.total ?? 0);
</script>

{#if page}
  <p class="muted note" data-testid="org-blocks-note">
    {#if total > rows.length}{t('org.top', { n: num(rows.length), total: num(total) })}{:else}{t('org.count', { n: num(total) })}{/if}
    {#if zeros > 0}· {t('org.zero', { n: num(zeros) })}{/if}
    {#if fell}· {t('org.sizeNote')}{/if}
    <!-- The others, smaller, are in the table, sorted on the same measure. -->
    {#if total > rows.length}· <button class="link" onclick={() => router.set({ as: 'table', sort, dir: 'desc', offset: null })} data-testid="org-blocks-rest">{t('org.restTable', { n: num(total - rows.length) })}</button>{/if}
  </p>
  {#if blocks.length}
    <BlockMap {blocks} {testid} {prefix} />
  {:else if !rows.length && empty}
    {@render empty()}
  {:else}
    <p class="muted" data-testid="org-nothing">{rows.length ? t('org.allZero') : t('org.none')}</p>
  {/if}
{:else if poll.status === 'nodata'}
  <p class="muted" data-testid="no-data">{t('panel.noData')}</p>
{:else if poll.status === 'waiting'}
  <p class="muted loading">{t('panel.firstReading')}</p>
{:else if poll.status === 'failed'}
  <p>{t('common.error', { msg: poll.message })}</p>
{:else}
  <p class="muted loading">{t('common.loading')}</p>
{/if}

<style>
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
</style>
