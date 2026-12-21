<script lang="ts">
  // The families of the cluster (v34, lot D1): blocks by default, whose area follows the size, the rate produced or read, or the lag; the
  // timeline and the table. The API filters, sorts and pages. All of it is in the address. The script is that of the families branch of
  // `Organization`; the children of v33 are mounted as they are.
  import { untrack, type Snippet } from 'svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ToolsSlot from '../components/frame/ToolsSlot.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Info from '../components/Info.svelte';
  import FamiliesMap from '../components/topics/FamiliesMap.svelte';
  import { sizeCell, countCell, readCell, lagCell, shareBar } from '../components/topics/FamilyCells.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import FilterSlider from '../components/FilterSlider.svelte';
  import OrgList, { type Column } from '../components/OrgList.svelte';
  import OrgNoMatch from '../components/OrgNoMatch.svelte';
  import OrgTime from '../components/OrgTime.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import VolumeBytes from '../components/VolumeBytes.svelte';
  import { api, type Family, type ListQuery } from '../lib/api';
  import { catchWord } from '../lib/catchup';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { hasTrouble, producedWords, rateWords, readWords, troubleWords, windowHelp, windowWords, type RateWindow } from '../lib/flow';
  import { bytes, bytesFit, num } from '../lib/format';
  import { t, tn, type Key, type PluralKey } from '../lib/i18n';
  import { ARROWS } from '../lib/lagtrend';
  import { listFilters } from '../lib/listFilters';
  import { familyActive, familyGroups, familyTestids, filterPatch } from '../lib/topics/familyFilters';
  import { familyFacts, familyState as familyStateOf } from '../lib/topics/familyState';
  import { orgBlocks, orgFigures, type OrgFigures } from '../lib/orgSummary';
  import { Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import { familyVolume, rateFit } from '../lib/volume';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The levels above the screen and the banners of the cluster: the page gives them, the screen is `families`. */
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  type Measure = 'size' | 'produced' | 'read' | 'lag';
  type Mode = 'blocks' | 'time' | 'table';

  const q = $derived(router.query.get('q') ?? '');
  const team = $derived(router.query.get('team') ?? '');
  const tag = $derived(router.query.get('tag') ?? '');
  // The view « Temporel » (v28): the families over the period of the band, a row each.
  const time = $derived(router.query.get('as') === 'time');
  // A sort is a question for the table: a link that sorts opens it.
  const table = $derived(!time && (router.query.get('as') === 'table' || router.query.has('sort')));
  const mode = $derived<Mode>(time ? 'time' : table ? 'table' : 'blocks');
  const measures: Measure[] = ['size', 'produced', 'read', 'lag'];
  const by = $derived<Measure>(measures.find((m) => m === router.query.get('by')) ?? 'size');
  // The growth (v32): bytes gained or lost by column, in the view « Temporel ».
  const timeBy = $derived<Measure | 'growth'>(time && router.query.get('by') === 'growth' ? 'growth' : by);
  const choices = $derived<(Measure | 'growth')[]>(time ? ['size', 'growth', ...measures.slice(1)] : measures);
  const measureChoices = $derived<Choice<Measure | 'growth'>[]>(choices.map((m) => ({ value: m, text: t(`org.by.${m}`) })));

  // The band of six indicators, on the list as a whole.
  const bandPoll = new Poll();
  let figures = $state.raw<OrgFigures | null>(null);
  $effect(() => {
    const d = at;
    untrack(() =>
      bandPoll.start(async (signal) => {
        const r = await orgFigures(cluster, 'families', d, signal);
        if (!signal.aborted) figures = r;
      }, d === undefined),
    );
    return () => bandPoll.stop();
  });
  // Where each indicator leads: the list, in the view that says it.
  const bandHref = (key: string) =>
    ({
      families: keep(`${base}/org`),
      active: keep(`${base}/org`, { as: 'time', by: 'produced' }),
      produced: keep(`${base}/org`, { as: 'time', by: 'produced' }),
      read: keep(`${base}/org`, { as: 'time', by: 'read' }),
      size: keep(`${base}/org`, { by: 'size' }),
      single: keep(`${base}/org`, { as: 'table' }),
    })[key] ?? keep(`${base}/org`);
  const band = $derived.by<Indicateur[] | null>(() =>
    figures
      ? orgBlocks('families', figures, at).map((b) => ({
          id: b.key,
          valeur: b.value ?? '—',
          libelle: [b.label, b.sub?.replace(/^·\s*/, ''), b.detail].filter(Boolean).join(' · '),
          href: bandHref(b.key),
          testid: `summary-${b.key}`,
        }))
      : null,
  );

  let timer: ReturnType<typeof setTimeout> | undefined;
  function filter(e: Event) {
    const v = (e.target as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null, offset: null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  // What the view Temporel takes of the filters of the list: the name, the family, the team and the tag. The others are dropped from the
  // address when it is entered, so that the screen and the export say the same thing.
  const IGNORED_IN_TIME = ['health', 'readers', 'state', 'coordination', 'activity', 'verdict', 'topic', 'type', 'read_idle', 'min_bytes', 'min_lag', 'min_partitions', 'min_mean_size', 'nature', 'host', 'net', 'coordinator', 'broker', 'balance'];
  function show(as: string) {
    router.set({
      as: as === 'blocks' ? null : as,
      sort: null,
      dir: null,
      offset: null,
      ...(as === 'time' ? Object.fromEntries(IGNORED_IN_TIME.map((k) => [k, null])) : {}),
    });
  }
  const views = $derived([
    { id: 'blocks', titre: t('donnees.family.view.map'), picto: 'overview' as const, testid: 'org-as-blocks' },
    { id: 'time', titre: t('donnees.family.view.time'), picto: 'hourglass' as const, testid: 'org-as-time' },
    { id: 'table', titre: t('donnees.family.view.table'), picto: 'configuration' as const, testid: 'org-as-table' },
  ]);

  // Bytes a second for what is produced and read, estimated from the mean size of the messages: of the present only.
  const unit = $derived<'msg' | 'bytes'>(router.query.get('unit') === 'bytes' && at === undefined ? 'bytes' : 'msg');
  const units = $derived<Choice<'msg' | 'bytes'>[]>([
    { value: 'msg', text: t('otime.unit.msg') },
    { value: 'bytes', text: t('otime.unit.bytes'), off: at !== undefined, why: at !== undefined ? t('otime.bytesPast') : undefined },
  ]);
  // The filters of the list that the route of the grid takes.
  const timeFilters = $derived({ q: q || undefined, team: team || undefined, tag: tag || undefined });
  // A family opens its topics, in the same view.
  const timeHref = (name: string) => keep(`${base}/org`, { tab: 'topics', family: name, as: 'time', by: router.query.get('by') ?? undefined, unit: router.query.get('unit') ?? undefined });

  // The size in bytes is a current state: a date sorts on the partitions.
  const sizeKey = $derived(at === undefined ? 'bytes' : 'partitions');
  const sortOf = $derived<Record<Measure, string>>({ size: sizeKey, produced: 'rate', read: 'read', lag: 'lag' });
  const lagWords = (n: number | undefined) => t('org.lagWords', { n: num(n ?? 0) });
  /** The read of a family adds up its groups, and says how many; none, it says so. */
  const readOf = (n: number | undefined, groups: number | undefined) => (groups ? readWords(n ?? 0, groups) : t('org.noState'));

  // The bytes/s beside the messages/s of a column of what is produced: a block to sort on them.
  const bytesSort = $derived({ sort: 'bytes_rate', label: t('vol.sortBytes'), help: t('vol.sortBytes.help'), testid: 'sort-produced-bytes' });

  // What the rates are computed over: the window of the flow for what a family produces (the sum of the rates of the window of its topics)
  // and for what groups read; at a date, the slices of 5 minutes for all.
  const overLive: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  const familyProducedHelp = $derived(windowHelp(overLive));
  const readHelp = $derived(`${t('col.readHelp')}\n${windowHelp(overLive)}`);
  // What the blocks « produit » and « lu » of the measure are computed over (v33 wrote it in the bubble of an arrow): in words beside the blocks.
  const measureOver = $derived<RateWindow | undefined>(by === 'produced' || by === 'read' ? overLive : undefined);

  const familyColumns: Column<Family>[] = $derived([
    { id: 'name', label: t('col.name'), sort: 'name', text: (r) => r.name },
    { id: 'topics', label: t('col.topics'), sort: 'topics', text: (r) => num(r.topics), num: true, cell: topicsCell },
    { id: 'partitions', label: t('col.partitions'), sort: 'partitions', text: (r) => num(r.partitions), num: true, cell: partitionsCell },
    { id: 'bytes', label: t('col.size'), sort: 'bytes', text: (r, rows) => (r.bytes ? bytesFit(rows.map((x) => x.bytes))(r.bytes) : '—'), num: true, hint: (r) => (r.bytes ? bytes(r.bytes) : undefined), cell: sizeCell },
    { id: 'produced', label: t('col.produced'), sort: 'rate', text: (r) => rateWords(r.rate), num: true, gesture: 'produced', help: familyProducedHelp, alt: at === undefined ? bytesSort : undefined, cell: familyProduced },
    { id: 'read', label: t('col.read'), sort: 'read', text: (r) => (r.groups ? rateWords(r.read) : '—'), num: true, gesture: 'read', help: readHelp, cell: readCell },
    { id: 'groups', label: t('col.groups'), sort: 'groups', text: (r) => num(r.groups), num: true, cell: groupsCell },
    { id: 'lag', label: t('col.lag'), sort: 'lag', text: (r) => num(r.lag), num: true, cell: lagCell },
    { id: 'state', label: t('col.state'), text: (r) => (r.state ? catchWord(r.catchup) : t('org.noState')), cell: familyState },
  ]);

  // --- export ----------------------------------------------------------------------------
  // The whole list at the filters of the screen, read page by page: not the page shown.
  const view = 'families';
  // A link may carry filters that the view Temporel ignores: the export leaves them out as the screen does.
  const filters = $derived.by(() => {
    const all = listFilters(router.query, view);
    return time ? { family: all.family, team: all.team, tag: all.tag } : all;
  });
  const exported = $derived({
    q: q || undefined,
    ...filters,
    sort: router.query.get('sort') ?? 'name',
    desc: router.query.get('dir') === 'desc' || undefined,
  });
  function exportJob(format: Format, when: number) {
    const f = exported;
    return listJob({
      cluster,
      view,
      at: when,
      // A live list is read as the screen shows it, its pages all of one reading (listJob); a list at a date, at that date.
      live: at === undefined,
      filters: f,
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages((offset, date, s) => api.families(cluster, { ...f, limit: EXPORT_PAGE, offset, at: date }, s)),
    });
  }
  const exportCount = (s: AbortSignal) => api.families(cluster, { ...exported, limit: 1, offset: 0, at }, s).then((r) => r.total);
  const load = (l: ListQuery, s: AbortSignal) => api.families(cluster, l, s);

  // --- the filters (a21) and the state (a6) -----------------------------------------------
  const say = (key: string, params?: Record<string, string | number>, n?: number) => (n === undefined ? t(key as Key, params) : tn(key as PluralKey, n, params));
  const groups = $derived(familyGroups(router.query, say, { bytes, num }));
  const actifs = $derived(familyActive(router.query));
  const filterIds = $derived(familyTestids(groups));
  const changeFilters = (next: string[]) => router.set(filterPatch(actifs, next));
  // Silent source: the band has no reading of the cluster. The families in trouble are those of the page the band read.
  const etat = $derived(figures ? familyStateOf(familyFacts(figures.families, !figures.counts), say) : undefined);

  // Notches of the sizes (in MiB) and of the lags (in messages), as v33.
  const MIB = 1024 * 1024;
  const SIZES = [0, 1, 100, 1024, 10 * 1024, 100 * 1024];
  const LAGS = [0, 1, 100, 1_000, 10_000, 100_000];

  /** What the bubble of a tile says: the name, what it holds, what it produces and what is read of it. */
  function tipOf(f: Family): string {
    const delay = catchWord(f.catchup);
    const lines = [f.name, `${tn('flow.topicCount', f.topics)} · ${tn('unit.partitions', f.partitions)}`, producedWords(f.rate), `${readOf(f.read, f.groups)}${delay ? ` · ${delay}` : ''}`];
    if (f.bytes > 0) lines.push(bytes(f.bytes));
    if (f.offline > 0) lines.push(t('donnees.family.offline', { n: num(f.offline) }));
    if (f.under_replicated > 0) lines.push(t('donnees.family.under', { n: num(f.under_replicated) }));
    if (hasTrouble(f)) lines.push(t('flow.troubleTip', { n: f.trouble, of: f.pairs }));
    return lines.join('\n');
  }

  const legend: Key[] = ['flow.legend.ok', 'flow.legend.warn', 'flow.legend.bad'];
  const swatches = ['var(--ok)', 'var(--warn)', 'var(--bad)'];
</script>

{#snippet acts()}
  <ActionBar items={[]}>
    <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} compact />
  </ActionBar>
{/snippet}

<Screen id="familles" {fil} actions={acts} {etat}>
  {@render banners?.()}
  {#if band}<Indicators items={band} testid="summary-band" />{/if}
  <div class="viewbar" data-testid="viewbar">
    <ViewSwitch items={views} valeur={mode} onchange={show} />
    {#if !table}
      <Blocks label={time ? t('otime.measure') : t('org.by.label')} choices={measureChoices} value={timeBy} onchange={(m) => router.set({ by: m === 'size' ? null : m })} said={measureOver ? t('donnees.by.over', { window: windowWords(measureOver) }) : undefined} name="org-by" bare />
      {#if time && (by === 'produced' || by === 'read')}
        <Blocks label={t('otime.unit')} choices={units} value={unit} onchange={(v) => router.set({ unit: v === 'msg' ? null : v })} name="org-unit" />
      {/if}
      {#if measureOver}<Info text={windowHelp(measureOver)} />{/if}
    {/if}
    <input type="search" placeholder={t('org.search')} aria-label={t('org.search')} value={q} oninput={filter} data-testid="org-filter" />
  </div>
  <section class="panel zone" data-testid="org">
  <ToolsSlot off={time}>
    <div data-testid="org-filters">
      <FilterLine groupes={groups} actifs={actifs} onchange={changeFilters} testids={filterIds}>
        <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => t('filter.atLeast', { n: num(v) })} name="org-min-lag" />
        <FilterSlider label={t('filter.size')} param="min_bytes" marks={SIZES} scale={MIB} short={(v) => bytes(v * MIB)} words={(v) => t('filter.atLeast', { n: bytes(v * MIB) })} unit="MiB" decimals name="org-min-bytes" />
      </FilterLine>
    </div>
  </ToolsSlot>
  <!-- The key of the colours is under the bar of the view, not in it: the bar keeps one line, at the same height on every tab. -->
  {#if mode === 'blocks'}
    <div class="key" data-testid="org-key">
      <div class="legend">
        {#each legend as key, i (key)}
          <span><span class="sw" style:background={swatches[i]}></span>{t(key)}</span>
        {/each}
        <span><span class="sw" style:background="var(--well)"></span>{t('org.noState')}</span>
      </div>
      <Info text={t('org.help')} />
    </div>
  {/if}

    {#if time}
      <OrgTime {cluster} of="families" by={timeBy} {unit} {at} win={router.query.get('win')} filters={timeFilters} href={timeHref} />
    {:else if table}
      <OrgList columns={familyColumns} {load} {at} {filters} {empty} {register} testid="org-families">
        {#snippet name(r: Family)}<a href={keep(`${base}/org`, { tab: 'topics', family: r.name })}>{r.name}</a>{/snippet}
      </OrgList>
    {:else}
      <FamiliesMap
        {load}
        {at}
        {filters}
        {empty}
        sort={sortOf[by]}
        figure={(f: Family) => (by === 'size' ? f.bytes : by === 'produced' ? f.rate : by === 'read' ? f.read : f.lag)}
        fallback={by === 'size' ? (f: Family) => f.partitions : undefined}
        href={(f: Family) => keep(`${base}/org`, { tab: 'topics', family: f.name, by: router.query.get('by') ?? undefined })}
        trouble={(f: Family) => (hasTrouble(f) ? { text: troubleWords(f), href: keep(`${base}/flow`, { family: f.name }), tip: t('flow.troubleTip', { n: f.trouble, of: f.pairs }) } : undefined)}
        tipOf={tipOf}
        {register}
      />
    {/if}
  </section>
</Screen>

{#snippet empty()}<OrgNoMatch {view} />{/snippet}
{#snippet topicsCell(r: Family, rows: Family[])}{@render countCell(r, rows, 'topics')}{/snippet}
{#snippet partitionsCell(r: Family, rows: Family[])}{@render countCell(r, rows, 'partitions')}{/snippet}
{#snippet groupsCell(r: Family, rows: Family[])}{@render countCell(r, rows, 'groups')}{/snippet}
{#snippet familyProduced(r: Family, rows: Family[])}<span class="prod">{@render shareBar(r.rate, rows.map((x) => x.rate))}<span class="fl" aria-hidden="true">▲</span>{#if at !== undefined}{rateWords(r.rate)}{:else}{rateWords(r.rate)} · <VolumeBytes said={familyVolume(r, rateFit(rows))} />{/if}</span>{/snippet}
<!-- The arrow of the slope is drawn by the style, not written: the text of the cell stays the word of the catch-up. -->
{#snippet familyState(r: Family)}<span class="fa" data-arrow={r.catchup?.trend ? ARROWS[r.catchup.trend] : undefined}>{r.state ? catchWord(r.catchup) : t('org.noState')}</span>{/snippet}

<style>
  .prod {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .fl {
    font-size: var(--t1);
    color: var(--muted);
  }
  .fa[data-arrow]::before {
    content: attr(data-arrow) ' ';
  }
  .key {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  .sw {
    display: inline-block;
    width: 0.7rem;
    height: 0.6rem;
    border-radius: var(--r1);
    margin-right: var(--s1);
    border: 1px solid var(--border);
  }
  .zone {
    padding: var(--s3);
    min-width: 0;
  }
</style>
