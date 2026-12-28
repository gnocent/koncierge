<script lang="ts">
  // Data, Families: which data go round, and which ones weigh? The verdict and five figures, then one basin for each family. All of it
  // is in the address; an address of the former screen is translated once, on arrival.
  import { onMount, untrack, type Snippet } from 'svelte';
  import { closed } from '../../lib/actions';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import { periodColumns } from '../../lib/period';
  import { spanWords } from '../../lib/heat';
  import { span } from '../../lib/groupSay';
  import TopicCreate from '../../components/TopicCreate.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { clusters } from '../../lib/clusters.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import { api } from '../../lib/api';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../../lib/export';
  import type { Etat } from '../../lib/frame.svelte';
  import { t, tn, tk, tnk } from '../../lib/i18n';
  import { about, count, hoursRead } from '../../lib/groupSay';
  import { again } from '../../lib/again.svelte';
  import { heldFilters } from '../../lib/zoomOn';
  import { listFilters, FILTER_PARAMS } from '../../lib/listFilters';
  import type { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { statePills, stateKey, type StateStroke } from '../../lib/topicState';
  import { lineFits } from '../../lib/topFit';
  import { familyParam, readAddress, toggleStates, translate } from './address';
  import { FamiliesData } from './data.svelte';
  import Detail from './Detail.svelte';
  import Drawing from './Map.svelte';
  import Time from '../topics/Time.svelte';
  import Filters from './Filters.svelte';
  import Table from './Table.svelte';
  import { bysOf, familyLines, MAX_ROWS } from './time';
  import { commonPrefix, type SaidFamily } from './says';
  import { advice, axisCounts, choose, growthOf, isCrowd, pillOf, topline } from './top';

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
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  onMount(() => {
    const patch = translate(router.query);
    if (patch) router.set(patch);
  });

  const address = $derived(readAddress(router.query));
  const q = $derived(router.query.get('q') ?? '');
  const filters = $derived(listFilters(router.query, 'families'));
  // The states are filtered here: the legend counts every family.
  const query = $derived({ ...filters, q: q || undefined, state: undefined });
  const data: FamiliesData = new FamiliesData({
    get cluster() { return cluster; },
    get at() { return at; },
    get query() { return query; },
    get time() { return timed; },
    get curves() { return wanted; },
  });
  const inTime = $derived(address.view === 'time');
  const tabled = $derived(address.view === 'table');
  const win = $derived(router.query.get('win'));
  const length = $derived(periodColumns(win));
  const timed = $derived(address.view === 'time' ? { bys: bysOf(address.axis), win } : null);
  const overTime = $derived(data.time);
  $effect(() => {
    void [cluster, at];
    untrack(() => register(data.poll));
  });
  const page = $derived(data.page);
  // The curve at the foot of each basin: what is read or left to read, else what is produced.
  const wanted = $derived(!inTime && !tabled && page ? (address.axis === 'read' || address.axis === 'lag' ? address.axis : ('produced' as const)) : null);
  const curves = $derived(data.curves);
  const grown = $derived(
    new Map(
      data.size.flatMap((r) => {
        const known = r.cells.filter((v): v is number => v !== null);
        return known.length > 1 ? [[r.name, known[known.length - 1] - known[0]] as const] : [];
      }),
    ),
  );
  // Less than a day in a cluster that has not been followed as long.
  const over = $derived.by(() => {
    const now = at ?? Date.now();
    return about(hoursRead({ from: now / 1000 - 86_400, cols: 24, step: 3600 }, clusters.byId(cluster)?.history_from, now) * 3600);
  });
  const all = $derived<SaidFamily[]>((page?.families ?? []).map((f) => ({ ...f, grown: grown.get(f.name), over, past: at !== undefined })));
  const rows = $derived(address.states.length ? all.filter((f) => address.states.includes(f.topic_state)) : all);
  const past = $derived(at !== undefined);
  const prefix = $derived(commonPrefix(rows.map((f) => f.name)));
  // Under this height the lines would run into one another: the drawing scrolls.
  const timeHeight = $derived(Math.max(420, 62 + 15 * Math.min(rows.length, MAX_ROWS)));
  const words = { t: tk, tn: tnk };
  // Over 7 days and more the server keeps what it computed: the bubble of the title says how old it is.
  const aged = $derived.by(() => {
    const made = inTime && at === undefined && length.step >= 7200 ? overTime.period?.computed : undefined;
    return made && Date.now() - made >= 60_000 ? t('otime.age', { d: span((Date.now() - made) / 1000) }) : undefined;
  });

  // Since when nothing answers: the figures on screen are those of then.
  const stale = $derived(data.poll.status === 'failed' && data.page ? data.readAt / 1000 : undefined);

  // ── the figures
  let width = $state(0);
  const top = $derived.by(() => {
    if (!page) return null;
    const total = growthOf(all, page.total);
    const of = (narrow: boolean) => topline({ families: all, groups: page.groups, total: page.total, grown: total, over, stale, now: Date.now() / 1000, past, narrow, words });
    const long = of(false);
    let got = !width || lineFits(long.verdict, long.items, width) ? long : of(true);
    // Still too long, the families without a team leave the line: the table says them.
    if (width && !lineFits(got.verdict, got.items, width)) got = { ...got, items: got.items.filter((i) => i.id !== 'orphans') };
    // Who takes the place is a fact, not a doubt.
    return got.verdict.niveau === 'mute' && all.length ? { ...got, verdict: { ...got.verdict, niveau: 'note' as const } } : got;
  });
  // The filters of the address stay: a figure leads to the list it was counted on.
  const held = $derived(heldFilters(router.query, ['q', ...FILTER_PARAMS]));
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: keep(`${base}/org`, i.id === 'orphans' ? { ...held, as: 'table' } : { ...held, by: i.id === 'late' ? 'lag' : i.id === 'size' ? undefined : i.id }) })));

  const counts = $derived(axisCounts(all, Object.fromEntries(grown)));
  const chosen = $derived(choose(rows, address.lu, past) as SaidFamily | undefined);
  const timeLines = $derived(inTime ? familyLines({ families: rows, axis: address.axis, heat: overTime.heat, chosen: chosen?.name, prefix, words }) : []);
  // One consumer group behind most of the late families: the figures name it, the map does not repeat the trouble.
  const common = $derived(!!top?.items.some((i) => i.id === 'late' && i.niveau === 'bad') && counts.lag > 1 && new Set(all.filter((f) => f.late).map((f) => f.readers?.find((r) => !r.stopped)?.group)).size === 1);
  const filtered = $derived(!!q || address.states.length > 0 || FILTER_PARAMS.some((p) => !!router.query.get(p)));
  // No topic at all: the screen is its sentence and its button, without figures, axes nor filter.
  const place = $derived(q || FILTER_PARAMS.some((p) => !!router.query.get(p)) ? undefined : all.reduce((a, f) => a + f.bytes, 0));
  const empty = $derived(!!page && !all.length && !filtered);
  const bare = $derived(empty && !past && stale === undefined && closed(cluster, at) === null);
  // Always an advice: without one, the column says that nothing is to do, which nobody has judged. At a date it says so itself.
  const only = (niveau: Etat['niveau'], texte: string): Etat => ({ niveau, texte: '', conseils: [{ texte, texteTestid: 'families-advice' }] });
  const etat = $derived.by<Etat | undefined>(() => {
    if (past) return all.length ? pill([]) : undefined;
    if (!page) return only('mute', t(data.poll.status === 'failed' ? 'fboard.advice.unreachable' : 'fboard.reading'));
    if (!all.length) return only('mute', t(filtered ? 'fboard.advice.noMatch' : bare ? 'fboard.advice.first' : 'fboard.advice.emptyClosed'));
    return pill(said ? [said] : []);
  });
  function pill(conseils: Etat['conseils']): Etat {
    return { ...pillOf(all, stale, words), conseils };
  }
  function clearFilters() {
    router.set(Object.fromEntries(['q', ...FILTER_PARAMS].map((p) => [p, null])));
  }
  const said = $derived.by(() => {
    if (!page || !all.length) return undefined;
    const names: string[] = [];
    const a = advice({ families: all, chosen, stale, past, words, names });
    if (!a) return undefined;
    const to = a.health ? href('/koncierge/health', { cluster }) : a.family ? keep(`${base}/org`, { tab: 'topics', family: a.family }) : undefined;
    return { texte: a.texte, gras: [a.family, ...names], texteTestid: 'families-advice', href: to, testid: 'families-advice-link' };
  });

  // ── the card
  let creating = $state(false);
  const entry = $derived<ActionItem[]>(
    [null, 'past'].includes(closed(cluster, at))
      ? [{ id: 'create', libelle: t('action.title.create'), presse: creating, onclick: () => (creating = !creating), testid: 'topic-create-action', icone: 'plus', ferme: at === undefined ? undefined : t('donnees.topics.createPast') }]
      : [],
  );
  // A click chooses; a second one opens the topics of the family, which the menu holds.
  const zoom = again({ narrow: () => null, widen: () => null });
  const onpick = (name: string) => zoom.pick(familyParam(name)!);
  const nextOf = (name: string) => zoom.next(familyParam(name)!, name);
  const pills = $derived.by(() => {
    const by: Partial<Record<SaidFamily['topic_state'], number>> = {};
    for (const f of all) by[f.topic_state] = (by[f.topic_state] ?? 0) + 1;
    return statePills(by, address.states);
  });
  function onstate(word: string) {
    const pill = pills.find((p) => p.word === word);
    if (pill) router.set({ state: toggleStates(address.states, pill.codes) }, false);
  }
  const SIGNS: Record<StateStroke, Snippet> = $derived({ bad: badSign, warn: warnSign, dashed: dashedSign, hatched: hatchedSign, plain: plainSign });
  const timeLegend = $derived([
    ...(address.axis === 'produced' || address.axis === 'read'
      ? [{ signe: madeSign, texte: t('tboard.time.produced') }, { signe: underSign, texte: t('tboard.time.read') }]
      : address.axis === 'lag'
        ? [{ signe: ageSign, texte: t('tboard.sign.scale') }]
        : [{ signe: keptSign, texte: t('tboard.time.grew') }]),
    { signe: noSign, texte: t('tboard.time.ownScale') },
  ]);
  const legend = $derived([
    { signe: address.axis === 'lag' ? ageSign : daySign, texte: address.axis === 'lag' ? t('tboard.sign.scale') : t(address.axis === 'read' ? 'fboard.sign.day.read' : 'fboard.sign.day.produced') },
    { signe: barSign, texte: t('fboard.sign.bar') },
    { signe: groupSign, texte: t('fboard.sign.group') },
    ...(rows.some((f) => f.readers?.some((r) => !r.stopped && r.rate === undefined)) ? [{ signe: hatchedSign, texte: t('fboard.sign.unmeasured') }] : []),
  ]);

  const tag = (n: number) => (n ? t('fboard.axis.of', { n, total: all.length }) : undefined);
  const axes = $derived([
    { value: 'size', text: t('donnees.area.size'), tag: counts.growth ? tn('fboard.axis.growing', counts.growth, { n: counts.growth }) : undefined, testid: 'org-by-size' },
    { value: 'produced', text: t('tboard.axis.produced'), testid: 'org-by-produced' },
    { value: 'read', text: t('tboard.axis.read'), testid: 'org-by-read' },
    { value: 'lag', text: t('tboard.axis.lag'), tag: tag(counts.lag), testid: 'org-by-lag' },
  ]);
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'org-as-blocks' },
    { forme: 'time' as const, id: 'time', testid: 'org-as-time' },
    { forme: 'table' as const, id: 'table', testid: 'org-as-table' },
  ];

  // ── the foot of the column
  const view = 'families';
  const SERVER_SORTS = ['name', 'topics', 'partitions', 'bytes', 'rate', 'bytes_rate', 'read', 'groups', 'lag'];
  const exported = $derived({ q: q || undefined, ...filters, sort: SERVER_SORTS.find((s) => s === router.query.get('sort')) ?? 'name', desc: router.query.get('dir') === 'desc' || undefined });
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
  let noteHost = $state<HTMLElement>();
  // The photo is dated by the reading, never by the moment of the click; none when no reading is known.
  const photo = () => {
    const r = router.route;
    const when = at ?? data.readAt;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
</script>


{#snippet acts()}<div class="acts"><ActionBar items={entry} /></div>{/snippet}
{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="families-photo" />{/if}
  <!-- A family has no note of its own: it is the cluster's. -->
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />{/if}
  <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} />
{/snippet}
{#snippet badSign()}<Sign kind="frame" tone="bad" />{/snippet}
{#snippet warnSign()}<Sign kind="frame" tone="warn" />{/snippet}
{#snippet dashedSign()}<Sign kind="frame" dashed />{/snippet}
{#snippet hatchedSign()}<Sign kind="missing" />{/snippet}
{#snippet plainSign()}<Sign kind="frame" />{/snippet}
{#snippet daySign()}<Sign kind="day" tint={address.axis === 'read' ? 'read' : 'produced'} />{/snippet}
{#snippet madeSign()}<Sign kind="day" tint="produced" />{/snippet}
{#snippet keptSign()}<Sign kind="paint" paint="color-mix(in srgb, var(--kept) 22%, var(--surface))" />{/snippet}
{#snippet underSign()}<Sign kind="under" />{/snippet}
{#snippet lateSign()}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><rect x="1" y="1" width="10" height="10" rx="3" fill="var(--surface)" stroke="var(--bad)" stroke-width="1.8" /></svg>
{/snippet}
{#snippet groupSign()}<Sign kind="strand" />{/snippet}
{#snippet barSign()}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><rect x="3" y="0.5" width="6" height="11" rx="2" fill="color-mix(in srgb, var(--kept) 22%, var(--surface))" stroke="color-mix(in srgb, var(--kept) 70%, var(--surface))" /><rect x="3" y="0.5" width="6" height="4" rx="2" fill="color-mix(in srgb, var(--bad) 70%, var(--surface))" /></svg>
{/snippet}
{#snippet noSign()}{/snippet}
{#snippet ageSign()}<Sign kind="scale" />{/snippet}
{#snippet detail()}
  {#if address.lu && page && all.length >= page.total && !all.some((f) => f.name === address.lu)}<p class="gone" data-testid="families-detail-gone">{t('frame.gone', { name: address.lu })}</p>{/if}
  {#if chosen}<Detail family={chosen} {cluster} {base} {keep} {at} />{/if}
{/snippet}

<svelte:window onkeydown={zoom.escape} />

<Screen id="familles" {fil} {etat} aide={aged} actions={acts} pied={foot} voies={chosen ? undefined : [{ href: keep(`${base}/flow`, { view: 'physical' }), testid: 'families-flow-physical', title: t('flow.viewHelp') }]} droite={chosen ? detail : undefined} droiteSansTitre conseilsEnTete tient>
  {@render banners?.()}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  {#if creating}<TopicCreate {cluster} onclose={() => (creating = false)} />{/if}
  <div class="figures" bind:clientWidth={width}>{#if top && all.length}<Indicators testid="summary-band" verdict={top.verdict} {items} />{/if}</div>
  {#if !empty}
    <ChoiceLine name="org-by" question={t('fboard.axis.question')} {axes} axe={address.axis} vues={views} vue={address.view} onaxe={(v) => router.set({ by: v === 'size' ? null : v })} onvue={(v) => router.set({ as: v === 'draw' ? null : v, sort: null, dir: null, offset: null })} />
  {/if}
  {#if data.poll.status === 'failed' && page}
    <p class="failed" role="alert">{data.poll.message} <button type="button" onclick={() => data.poll.reload()} data-testid="org-list-retry">{t('fboard.retry')}</button></p>
  {/if}
  <Card
    testid="org"
    plein={!tabled}
    filtres={pills.map((p) => ({ id: p.word, texte: t(stateKey(p.codes[0])), compte: count(p.count), signe: (common || isCrowd(rows)) && p.stroke === 'bad' && p.word !== 'offline' && address.axis !== 'lag' ? lateSign : SIGNS[p.stroke], on: p.on, testid: `org-state-${p.word}` }))}
    onfiltre={onstate}
    legende={rows.length && !tabled ? (inTime ? timeLegend : legend) : undefined}
  >
    {#snippet filtre()}{#if !empty}<Filters />{/if}{/snippet}
    {#if !page}
      {#if data.poll.status === 'failed'}
        <Empty testid="org-list-failed" phrase={`${t('fboard.failed')} ${data.poll.message}`} action={{ texte: t('fboard.retry'), testid: 'org-list-retry', onclick: () => data.poll.reload() }} />
      {:else}
        <Empty testid="families-reading" phrase={t('fboard.reading')} />
      {/if}
    {:else if !rows.length}
      <div class="void">
        <svg width="56" height="56" aria-hidden="true"><DrawPicto name="folder" x={0} y={0} size={56} /></svg>
        {#if filtered}
          <Empty testid="org-no-match" phrase={t('fboard.noMatch')} action={{ texte: t('fboard.noMatch.clear'), testid: 'org-none-chips-clear', onclick: clearFilters }} />
        {:else}
          <Empty testid="org-nothing" phrase={t('fboard.empty')} action={closed(cluster, at) === null && !past ? { texte: t('action.title.create'), testid: 'topics-empty-create', onclick: () => (creating = true) } : undefined} />
        {/if}
      </div>
    {:else if tabled}
      <Table families={rows} {past} chosen={chosen?.name} {onpick} {nextOf} />
    {:else if inTime}
      <DrawDefs />
      {#if data.timePoll.status === 'failed' && !overTime.period}
        <Empty testid="org-list-failed" phrase={`${t('fboard.failed')} ${data.timePoll.message}`} action={{ texte: t('fboard.retry'), testid: 'org-list-retry', onclick: () => data.timePoll.reload() }} />
      {:else}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="drawing" data-testid="org-time" onclick={zoom.outside}>
          {#if at === undefined && length.step >= 7200 && !overTime.period}<p class="rest" data-testid="org-time-computing">{t('tboard.time.computing', { p: spanWords(length.cols * length.step) })}</p>{/if}
          <DrawBox label={t('fboard.time.draw')} minH={timeHeight}>
            {#snippet children(w, h)}
              <Time lines={timeLines} {win} families axis={address.axis} heat={overTime.heat} period={overTime.period} chosen={chosen?.name} family={chosen?.name} nextOf={(_kind, name) => nextOf(name)} {past} {w} {h} onpick={(key) => key && onpick(key)} />
            {/snippet}
          </DrawBox>
        </div>
      {/if}
    {:else}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="drawing" data-testid="org-blocks" onclick={zoom.outside}>
        <div class="map" data-testid="family-map">
        <DrawBox label={t('fboard.draw')} minH={420}>
          {#snippet children(w, h)}
            <Drawing families={rows} {place} axis={address.axis} {curves} chosen={chosen?.name} {common} {past} {w} {h} {onpick} {nextOf} />
          {/snippet}
        </DrawBox>
        </div>
      </div>
    {/if}
  </Card>
</Screen>

<style>
  .gone {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  /* Empty, the host of the note would still take a gap of the column and push the figures down. */
  .note-host:empty {
    display: none;
  }
  /* The state of an empty cluster carries the advice alone. */
  :global([data-testid='state-pill'][title='']) {
    display: none;
  }
  /* Over the map the field of the filter shares the line that says what the surface is. */
  @media (min-width: 1000px) {
    :global([data-testid='org']:has([data-testid='org-blocks'])) {
      position: relative;
    }
    :global([data-testid='org']:has([data-testid='org-blocks']) > .tete) {
      position: absolute;
      top: 0;
      right: 0;
      width: 17rem;
    }
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .acts {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .rest {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .void {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    height: 100%;
    min-height: 16rem;
  }
  .void > :global(.vide) {
    flex: none;
    height: auto;
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .map {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }
</style>
