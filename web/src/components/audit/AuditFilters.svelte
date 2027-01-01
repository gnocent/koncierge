<script lang="ts">
  // The filters of the journal of audit: nature, period, clusters, author, type of action, object, text. They are in the address and the
  // server applies them; this component only says what is chosen and gives the new filters back.
  import { FAMILIES, PERIODS, SHOWS, type AuditFilters, type Period, type Show } from '../../lib/audit';
  import { t, tk } from '../../lib/i18n';
  import FilterLine from '../frame/FilterLine.svelte';
  import type { Groupe } from '../frame/FilterDrawer.svelte';
  import { local, localMoment } from '../../lib/localDate';

  let {
    filters,
    onchange,
    prefix,
    clusters = [],
    fixedCluster = false,
    mine = false,
    platform = false,
    bare = false,
  }: {
    filters: AuditFilters;
    onchange: (f: AuditFilters) => void;
    /** `journal` on the journal of a cluster, `audit` elsewhere: the names of the blocks for the tests. */
    prefix: string;
    /** The clusters that the caller operates, to choose among. */
    clusters?: { id: string; label?: string }[];
    /** The cluster is the page's (a chip says it), not a filter. */
    fixedCluster?: boolean;
    /** "Mes actions": no author to choose, no changes, and the blocks "by where" instead. */
    mine?: boolean;
    /** The journal of one platform access: no change (a change has no access). */
    platform?: boolean;
    /** In the head of a card: no panel of its own. */
    bare?: boolean;
  } = $props();

  const set = (patch: Partial<AuditFilters>) => onchange({ ...filters, ...patch });

  // The line « Filtrer »: period (one choice, a token only once chosen), types of action and clusters (several), way in of « Mes actions » (one).
  // Past this many clusters a search narrows the blocks of the drawer (the ones chosen stay).
  const VIAS = ['ui', 'assistant', 'platform'];
  const SEARCH_FROM = 8;
  let search = $state('');
  const searching = $derived(clusters.length > SEARCH_FROM);
  const withClusters = $derived(!fixedCluster && !platform && !mine && clusters.length > 1);
  const shown = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return !searching || !q ? clusters : clusters.filter((c) => filters.clusters.includes(c.id) || (c.label ?? c.id).toLowerCase().includes(q));
  });
  const groupes = $derived<Groupe[]>([
    { id: 'period', titre: t('audit.f.period'), options: PERIODS.map((p) => ({ id: p, titre: t(`audit.period.${p}` as 'audit.period.all') })) },
    { id: 'kind', titre: t('audit.f.kind'), options: FAMILIES.map((k) => ({ id: k as string, titre: t(`audit.kind.${k}` as 'audit.kind.topics') })) },
    ...(withClusters ? [{ id: 'cluster', titre: t('audit.f.clusters'), options: shown.map((c) => ({ id: c.id, titre: c.label ?? c.id })) }] : []),
    { id: 'nature', titre: t('audit.f.show'), options: SHOWS.filter((s) => s !== 'all' && !((mine || platform) && s === 'changes')).map((s) => ({ id: s, titre: t(`audit.show.${s}` as 'audit.show.all') })) },
    ...(mine ? [] : [{ id: 'actor', titre: t('audit.f.actor'), options: [{ id: 'me', titre: t('audit.actor.me') }, ...(platform ? [] : [{ id: 'unknown', titre: t('audit.actor.unknown') }])] }]),
    ...(mine ? [{ id: 'via', titre: t('audit.mine.via'), options: VIAS.map((v) => ({ id: v, titre: tk(`audit.via.${v}` as 'audit.via.ui') })) }] : []),
  ]);
  const actifs = $derived([
    ...(filters.periodChosen ? [`period:${filters.period}`] : []),
    ...filters.kinds.map((k) => `kind:${k}`),
    ...(withClusters ? filters.clusters.map((c) => `cluster:${c}`) : []),
    ...(filters.show !== 'all' ? [`nature:${filters.show}`] : []),
    ...(!mine && (filters.actor === 'me' || filters.actor === 'unknown') ? [`actor:${filters.actor}`] : []),
    ...(mine && filters.via ? [`via:${filters.via}`] : []),
  ]);
  const TESTIDS: Record<string, string> = { period: 'audit-period-', kind: 'audit-kind-', cluster: 'audit-cluster-', nature: 'audit-nature-', actor: 'audit-actor-', via: 'audit-via-' };
  // The two of the author are written whole: the check of the identifiers of the v33 looks for them in the sources.
  const FIXED_IDS: Record<string, string> = Object.fromEntries([
    { key: 'actor:me', testid: 'audit-actor-me' },
    { key: 'actor:unknown', testid: 'audit-actor-unknown' },
  ].map((x) => [x.key, x.testid]));
  const testids = $derived<Record<string, string>>(Object.fromEntries(groupes.flatMap((g) => g.options.map((o) => [`${g.id}:${o.id}`, FIXED_IDS[`${g.id}:${o.id}`] ?? `${TESTIDS[g.id]}${o.id}`]))));
  // A group of one choice keeps the option that was just added; the others are as they were.
  function pick(next: string[]) {
    const added = next.filter((a) => !actifs.includes(a));
    const of = (g: string) => next.filter((a) => a.startsWith(`${g}:`)).map((a) => a.slice(g.length + 1));
    const one = (g: string) => (added.find((a) => a.startsWith(`${g}:`))?.slice(g.length + 1) ?? of(g)[0]) as string | undefined;
    const period = one('period') as Period | undefined;
    // The author typed is not a token of the line: it stays unless the token of « Moi » or « Auteur inconnu » is the one removed.
    const picked = one('actor');
    const actor = picked ?? (filters.actor === 'me' || filters.actor === 'unknown' ? '' : filters.actor);
    set({
      show: (one('nature') ?? 'all') as Show,
      actor: mine ? filters.actor : actor,
      period: period ?? '24h',
      periodChosen: period !== undefined,
      kinds: of('kind'),
      clusters: withClusters ? of('cluster') : filters.clusters,
      via: mine ? ((one('via') ?? '') as AuditFilters['via']) : filters.via,
    });
  }

  // The bounds of "Autre", on the clock of the screen.
  const bound = (ms: number) => (ms ? local(ms).slice(0, 16) : '');
  const setBound = (name: 'from' | 'to', value: string) => {
    const ms = localMoment(value).ms;
    set({ period: 'other', periodChosen: true, [name]: Number.isFinite(ms) ? ms : 0 });
  };

  // The texts are sent when they are left (or Enter): a request for each letter would read the journal that often.
  let object = $state('');
  let text = $state('');
  let author = $state('');
  $effect(() => {
    object = filters.object;
    text = filters.q;
    author = filters.actor === 'me' || filters.actor === 'unknown' ? '' : filters.actor;
  });
  const commit = () => {
    if (object !== filters.object || text !== filters.q) set({ object: object.trim(), q: text.trim() });
  };
  const commitAuthor = () => {
    if (author.trim() !== filters.actor) set({ actor: author.trim() });
  };
  // A field filled is seen without the drawer: a token of its value that a click empties.
  const typed = $derived(
    [
      ...(!mine && filters.actor && filters.actor !== 'me' && filters.actor !== 'unknown' ? [{ id: 'actor', label: t('audit.f.actor'), value: filters.actor, clear: { actor: '' } }] : []),
      ...(filters.object ? [{ id: 'object', label: t('audit.f.object'), value: filters.object, clear: { object: '' } }] : []),
      ...(filters.q ? [{ id: 'text', label: t('audit.f.text'), value: filters.q, clear: { q: '' } }] : []),
    ] as { id: string; label: string; value: string; clear: Partial<AuditFilters> }[],
  );
  const byKey = (e: KeyboardEvent, f: () => void) => {
    if (e.key === 'Enter') f();
  };

</script>

<section class="filters" class:panel={!bare} class:bare data-testid="audit-filters">
  <FilterLine {groupes} {actifs} onchange={pick} {testids}>
    {#if withClusters && searching}
      <input type="search" class="search" bind:value={search} placeholder={t('audit.clusters.search')} aria-label={t('audit.clusters.search')} data-testid="audit-cluster-search" />
    {/if}
    {#if !mine}
      <label class="free">{t('audit.f.actor')}<input type="text" bind:value={author} placeholder={t('audit.actor.placeholder')} onblur={commitAuthor} onkeydown={(e) => byKey(e, commitAuthor)} data-testid="audit-actor" /></label>
    {/if}
    <label class="free">{t('audit.f.object')}<input type="text" bind:value={object} onblur={commit} onkeydown={(e) => byKey(e, commit)} data-testid="audit-object" /></label>
    <label class="free">{t('audit.f.text')}<input type="text" bind:value={text} onblur={commit} onkeydown={(e) => byKey(e, commit)} data-testid="audit-text" /></label>
  </FilterLine>
  {#if filters.period === 'other'}
    <div class="period">
      <label>{t('audit.period.from')}<input type="datetime-local" step="60" value={bound(filters.from)} onchange={(e) => setBound('from', e.currentTarget.value)} data-testid="audit-from" /></label>
      <label>{t('audit.period.to')}<input type="datetime-local" step="60" value={bound(filters.to)} onchange={(e) => setBound('to', e.currentTarget.value)} data-testid="audit-to" /></label>
    </div>
  {/if}
  {#if typed.length}
    <div class="typed" data-testid="audit-typed">
      {#each typed as x (x.id)}
        <button type="button" class="jeton" title={t('frame.filter.remove')} aria-label="{t('frame.filter.remove')} : {x.label} {x.value}" onclick={() => set(x.clear)} data-testid={`audit-typed-${x.id}`}>{x.label}&nbsp;: {x.value} ✕</button>
      {/each}
    </div>
  {/if}
</section>

<style>
  .filters {
    display: grid;
    gap: var(--s2) var(--s4);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .filters.bare {
    flex: 1 1 20rem;
    min-width: 0;
    margin: 0;
    padding: 0;
  }
  .period,
  .typed {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--s1) var(--s3);
  }
  label {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .jeton {
    padding: 0 var(--s2);
    border: 1px solid var(--accent);
    border-radius: 999px;
    background: var(--accent-soft);
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--accent);
    cursor: pointer;
    overflow-wrap: anywhere;
  }
  .search {
    min-width: 11rem;
    max-width: 16rem;
  }
  input[type='text'] {
    min-width: 11rem;
    max-width: 100%;
  }
</style>
