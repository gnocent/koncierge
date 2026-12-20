<script lang="ts" module>
  import type { Gesture } from '../lib/flow';

  export interface Column<R> {
    id: string;
    label: string;
    /** The key of the API's sort; a column without it does not sort. */
    sort?: string;
    /** The text of a cell; `rows` are those of the page, for a figure written in the unit of the whole column (bytesFit). */
    text: (r: R, rows: R[]) => string | number;
    num?: boolean;
    /** A column of rates says in its head whether they are produced or read. */
    gesture?: Gesture;
    help?: string;
    /** A second key to sort the column on, drawn as a small block beside its head (the bytes/s of a column of messages/s). */
    alt?: { sort: string; label: string; help?: string; testid: string };
    /** A tooltip of a cell. */
    hint?: (r: R, rows: R[]) => string | undefined;
    /** The cell is a badge of this tone (see app.css: bad, warn, ok, unk; anything else is neutral); none: plain text. */
    tone?: (r: R) => string | undefined;
    /** The column folds away under 1400 px (the table has more columns than a narrow screen holds; at 1280 px it must not scroll). 'wide': under 1750 px, where the name would be cut letter by letter. The data stays in the page. */
    fold?: boolean | 'wide' | 'panel';
    /** The cell drawn by this snippet instead of the text. */
    cell?: import('svelte').Snippet<[R, R[]]>;
  }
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
  import { tip } from '../lib/tip';
  import Rate from './Rate.svelte';

  const LIMIT = 100;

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
  } = $props();

  const q = $derived(router.query.get('q') ?? '');
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  const sort = $derived(router.query.get('sort') ?? 'name');
  const down = $derived(router.query.get('dir') === 'desc');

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

  function order(c: Column<Row>, key = c.sort) {
    // The first click on a figure shows the biggest first.
    const dir = sort === key ? (down ? 'asc' : 'desc') : c.num ? 'desc' : 'asc';
    router.set({ sort: key, dir, offset: null });
  }
</script>

<div class="tools">
  {#if page}
    <span class="muted range" data-testid="org-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) }) : t('org.none')}</span>
  {/if}
  <span class="spacer"></span>
  <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="org-prev">‹</button>
  <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="org-next">›</button>
</div>

{#if poll.status === 'failed' && page}
  <div class="banner warn" data-testid="org-list-failed">
    <span>{t('lagtrend.state.listFailed', { msg: poll.message, at: shortTime(okAt) })}</span>
    <button type="button" onclick={() => poll.reload()} data-testid="org-list-retry">{t('lagtrend.state.retry')}</button>
  </div>
{/if}
{#if page && total === 0 && empty}
  {@render empty()}
{:else}
<div class="scroll">
<table class="data dense" class:stale={poll.status === 'failed'} data-testid={testid}>
  <thead>
    <tr>
      {#each columns as c (c.id)}
        <th class:num={c.num} class:fold={c.fold === true || c.fold === 'wide'} class:wide={c.fold === 'wide'} class:panel={c.fold === 'panel'} aria-sort={c.sort && sort === c.sort ? (down ? 'descending' : 'ascending') : undefined} use:tip={c.help}>
          {#snippet label()}{#if c.gesture}<Rate gesture={c.gesture} text={c.label} />{:else}{c.label}{/if}{/snippet}
          {#if c.sort}
            <button class="sort" onclick={() => order(c)} data-testid={`sort-${c.id}`}>{@render label()}{sort === c.sort ? (down ? ' ↓' : ' ↑') : ''}</button>
          {:else}
            {@render label()}
          {/if}
          {#if c.alt}
            <button class="sort alt" aria-pressed={sort === c.alt.sort} onclick={() => order(c, c.alt?.sort)} use:tip={c.alt.help} data-testid={c.alt.testid}>{c.alt.label}{sort === c.alt.sort ? (down ? ' ↓' : ' ↑') : ''}</button>
          {/if}
        </th>
      {/each}
    </tr>
  </thead>
  <tbody>
    {#each rows as r (r.name)}
      <tr class={rowClass?.(r)} data-class={rowClass?.(r)}>
        {#each columns as c, i (c.id)}
          {@const tone = c.tone?.(r)}
          <td class:num={c.num} class:fold={c.fold === true || c.fold === 'wide'} class:wide={c.fold === 'wide'} class:panel={c.fold === 'panel'} data-col={c.id} use:tip={c.hint?.(r, rows)}>
            {#if i === 0}{@render name(r)}{:else if c.cell}{@render c.cell(r, rows)}{:else if tone}<span class="badge tone-{tone}">{c.text(r, rows)}</span>{:else}{c.text(r, rows)}{/if}
          </td>
        {/each}
      </tr>
    {/each}
  </tbody>
</table>
</div>
{/if}

<style>
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .tools button {
    padding: 0 var(--s2);
  }
  .range {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  /* A table wider than the panel (a column of type, of team) scrolls in it, and does not widen the page. */
  .scroll {
    max-width: 100%;
    overflow-x: auto;
    container-type: inline-size;
  }
  /* 'panel': a column that folds only when the box that holds the table is under 1300 px (a panel open beside it, or a screen that narrow), never by the rule of the screen (@media) that serves the columns 'fold'. */
  @container (max-width: 1300px) {
    th.panel,
    td.panel {
      display: none;
    }
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1);
    font-size: var(--t1);
    white-space: nowrap;
  }
  /* The headings take two lines: the figures never push the last column out, and the name keeps a word. */
  .dense :global(th) {
    white-space: normal;
    vertical-align: bottom;
  }
  /* The name takes the room: the figures stay together, on the right. */
  .dense :global(td:first-child) {
    width: 100%;
    white-space: normal;
    word-break: break-all;
  }
  .sort {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0;
    font-weight: 600;
    font-size: var(--t1);
    color: inherit;
  }
  .sort:hover {
    color: var(--accent);
  }
  /* The second key of a column: a small block beside the head, pressed when the list is sorted on it. */
  .sort.alt {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-weight: 500;
    font-size: var(--t1);
    color: var(--muted);
  }
  .sort.alt[aria-pressed='true'] {
    color: var(--accent);
    border-color: var(--accent);
  }
  /* The class of a group (lag): a bar at the left of the row says it to deal with; a row that drains is simplified, greyed and never coloured as an alert. No line is added to the table. */
  tr.cls-act :global(td:first-child) {
    box-shadow: inset 3px 0 0 var(--bad);
  }
  tr.cls-easing :global(td) {
    color: var(--muted);
  }
  tr.cls-easing :global(td:first-child) {
    box-shadow: inset 3px 0 0 var(--border-strong);
  }
  tr.cls-easing :global(.badge),
  tr.cls-easing :global(.rc b),
  tr.cls-easing :global(.lt b) {
    color: var(--muted);
  }
  @media (max-width: 1400px) {
    th.fold,
    td.fold {
      display: none;
    }
  }
  @media (max-width: 1750px) {
    th.wide,
    td.wide {
      display: none;
    }
  }
  .stale {
    opacity: 0.55;
  }
  .sort:active {
    transform: none;
  }
</style>
