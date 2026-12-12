<script lang="ts">
  // The map of the families (v34 D1 a22): one tile per family (`FamilyTile`), its area the chosen measure, placed by the squarified treemap of
  // `lib/topics/map.ts`. The server filters and sorts on the measure, only the first ones are loaded, the zeros are not drawn; the others are in the
  // table. Same data and same identifiers as the blocks of v33 (`family-map`, `org-family-<name>`, `org-trouble-<name>`, `org-blocks-note`).
  import { untrack, type Snippet } from 'svelte';
  import type { Family, ListQuery, Page } from '../../lib/api';
  import type { ListFilters } from '../../lib/listFilters';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { router } from '../../lib/router.svelte';
  import { squarify } from '../../lib/topics/map';
  import { tip } from '../../lib/tip';
  import FamilyTile from './FamilyTile.svelte';

  const MAX = 150;

  let {
    load,
    at,
    filters,
    sort,
    figure,
    fallback,
    href,
    trouble,
    tipOf,
    empty,
    register,
    height = 520,
  }: {
    load: (q: ListQuery, s: AbortSignal) => Promise<Page<Family>>;
    at: number | undefined;
    filters: ListFilters;
    /** The key of the API's sort for the chosen measure. */
    sort: string;
    figure: (f: Family) => number;
    /** The area when no family has a figure: the size in bytes is not always known. */
    fallback?: (f: Family) => number;
    /** The address of a family: its topics. */
    href: (f: Family) => string;
    /** The counter of the pairs in trouble of a family: its text, its address and its bubble. */
    trouble: (f: Family) => { text: string; href: string; tip: string } | undefined;
    /** The bubble of a tile. */
    tipOf?: (f: Family) => string;
    empty?: Snippet;
    register: (p: Poll) => void;
    height?: number;
  } = $props();

  const q = $derived(router.query.get('q') ?? '');
  const poll = new Poll();
  let page = $state.raw<Page<Family> | null>(null);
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

  let width = $state(960);
  const rows = $derived(page?.items ?? []);
  const fell = $derived(!!fallback && !rows.some((r) => figure(r) > 0));
  const area = $derived(fell && fallback ? fallback : figure);
  const drawn = $derived(rows.filter((r) => area(r) > 0));
  const byName = $derived(new Map(drawn.map((r) => [r.name, r])));
  const placed = $derived(squarify(drawn.map((r) => ({ key: r.name, v: area(r) })), width, height));
  const zeros = $derived(rows.length - drawn.length);
  const total = $derived(page?.total ?? 0);
  const levelOf = (f: Family) => (f.offline > 0 || f.state === 'bad' ? 'bad' : f.state === 'warn' || f.trouble > 0 || f.under_replicated > 0 ? 'warn' : f.state ? 'ok' : 'none');
</script>

{#if page}
  <p class="muted note" data-testid="org-blocks-note">
    {#if total > rows.length}{t('org.top', { n: num(rows.length), total: num(total) })}{:else}{t('org.count', { n: num(total) })}{/if}
    {#if zeros > 0}· {t('org.zero', { n: num(zeros) })}{/if}
    {#if fell}· {t('org.sizeNote')}{/if}
    {#if total > rows.length}· <button class="link" onclick={() => router.set({ as: 'table', sort, dir: 'desc', offset: null })} data-testid="org-blocks-rest">{t('org.restTable', { n: num(total - rows.length) })}</button>{/if}
  </p>
  {#if drawn.length}
    <div class="carte" bind:clientWidth={width} style:height={`${height}px`} data-testid="family-map">
      {#each placed as p (p.it.key)}
        {@const f = byName.get(p.it.key)}
        {#if f}
          {@const c = trouble(f)}
          <div class="case" data-testid={`org-family-${f.name}`} data-state={levelOf(f)} style:left={`${(p.x / width) * 100}%`} style:top={`${(p.y / height) * 100}%`} style:width={`${(p.w / width) * 100}%`} style:height={`${(p.h / height) * 100}%`}>
            <FamilyTile family={f} href={href(f)} tip={tipOf?.(f)} width={Math.max(40, p.w - 24)} />
            {#if c}<a class="compte" href={c.href} data-testid={`org-trouble-${f.name}`} use:tip={c.tip}>{c.text}</a>{/if}
          </div>
        {/if}
      {/each}
    </div>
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
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: var(--t2);
  }
  .carte {
    position: relative;
    width: 100%;
  }
  .case {
    position: absolute;
    box-sizing: border-box;
    overflow: hidden;
  }
  .case :global(.famille) {
    height: 100%;
  }
  .compte {
    position: absolute;
    right: var(--s2);
    bottom: var(--s1);
    font-size: var(--t1);
    color: var(--bad);
  }
</style>
