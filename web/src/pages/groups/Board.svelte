<script lang="ts">
  // Consumption › Consumer groups: which ones are late, since when, and what do they have in common? This file puts the figures, the line
  // of choice and the card together, and says the state of the reading.
  import { GROUP_OBJECTS, groupCriteres } from '../../lib/criteres';
  import { silentSources } from '../../lib/collection';
  import { untrack, type Snippet } from 'svelte';
  import { minutesAt } from '../../lib/localDate';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Named from '../../components/frame/Named.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import FilterChips from '../../components/FilterChips.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { api, type BoardAxis, type BoardQuery, type GroupType } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../../lib/export';
  import { dateTime, duration, shortTime } from '../../lib/format';
  import type { Etat } from '../../lib/frame.svelte';
  import { about, count } from '../../lib/groupSay';
  import { health } from '../../lib/health.svelte';
  import { t, tn, type Key } from '../../lib/i18n';
  import { FILTER_PARAMS, listFilters } from '../../lib/listFilters';
  import { viewPhoto } from '../../lib/photoView';
  import type { Poll } from '../../lib/poll.svelte';
  import { session } from '../../lib/session.svelte';
  import { GROUP_TYPES } from '../../lib/shareGroup';
  import { href, router } from '../../lib/router.svelte';
  import { lineFits } from '../../lib/topFit';
  import { prefs } from '../../lib/prefs.svelte';
  import type { Cells } from '../../lib/fil';
  import { readPeriod } from '../../lib/groupRead';
  import Chain from './Chain.svelte';
  import { chain } from './chain';
  import { again } from '../../lib/again.svelte';
  import { pacedBytes } from '../../lib/volume';
  import { weightOf } from '../../lib/weight';
  import { groupsUndo, groupsZoom, heldFilters } from '../../lib/zoomOn';
  import { translate } from './address';
  import Filters from './Filters.svelte';
  import { PHONE, plan } from './plan';
  import Ranking from './Ranking.svelte';
  import Table from './Table.svelte';
  import Sizes from './Sizes.svelte';
  import { familyOf, sizes, TILES } from './sizes';
  import { BoardData } from './data.svelte';
  import Detail from './Detail.svelte';
  import { defaultChoice, topline, type By } from './top';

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

  const AXES: BoardAxis[] = ['host', 'subnet', 'broker', 'topic'];
  const asked = $derived(router.query.get('by'));
  const by = $derived<By>(asked === 'size' || AXES.includes(asked as BoardAxis) ? (asked as By) : 'group');
  const q = $derived(router.query.get('q') ?? '');
  const filters = $derived(listFilters(router.query, 'groups'));
  const query = $derived<BoardQuery>({ q: q || undefined, ...filters, by: by === 'group' ? undefined : by });
  const data = new BoardData({
    get cluster() { return cluster; },
    get at() { return at; },
    get win() { return router.query.get('win'); },
    get query() { return query; },
  });
  $effect(() => {
    void [cluster, at];
    untrack(() => register(data.poll));
  });
  const board = $derived(data.board);
  const late = $derived(board?.summary.late ?? 0);

  // An address of the former screen is written as one of this one.
  $effect(() => {
    const changes = translate(router.query);
    if (changes) router.set(changes);
  });

  // A type that the cluster has no group of falls back on « all ». The counts of the board are those at its other filters, so the cluster
  // itself is asked (one group) before the type is dropped.
  const type = $derived(router.query.get('type') ?? '');
  $effect(() => {
    const [c, ty, d, counts] = [cluster, type as GroupType, at, board?.counts];
    if (!GROUP_TYPES.includes(ty) || !counts || counts.type[ty] > 0) return;
    const ctl = new AbortController();
    api
      .groups(c, { limit: 1, offset: 0, at: d }, ctl.signal)
      .then((p) => {
        if (p.counts && !(p.counts.type[ty] > 0)) router.set({ type: null });
      })
      .catch(() => {});
    return () => ctl.abort();
  });

  // ── the figures and the advice
  let width = $state(0);
  const narrow = $derived(width > 0 && width < 1050);
  const top = $derived.by(() => {
    if (!board) return null;
    const { read, read_bytes, read_bytes_partial, produced, produced_bytes, produced_bytes_partial } = board.summary;
    const volume = pacedBytes(weightOf([{ rate: read ?? 0, bytes_rate: read_bytes, bytes_partial: read_bytes_partial }]), weightOf([{ rate: produced ?? 0, bytes_rate: produced_bytes, bytes_partial: produced_bytes_partial }]));
    const of = (narrow: boolean, bare?: boolean) => topline({ summary: board.summary, rows: board.rows, at, readAt: board.read_at, narrow, bare, volume, partial: board.groups_partial, words: { t, tn } });
    const fits = (x: ReturnType<typeof of>) => !width || lineFits(x.verdict, x.items, width);
    const long = of(false);
    if (fits(long)) return long;
    const short = of(true);
    return fits(short) ? short : of(true, true);
  });
  // Each figure leads to the list in the view that says it.
  const AT: Record<string, Record<string, string>> = { lag: { as: 'table', sort: 'lag', dir: 'desc' }, read: { by: 'size' }, nomember: { state: 'Empty' }, restless: { as: 'table', sort: 'verdict' } };
  // The figures are those of the object of the title: their links keep it.
  const held = $derived(heldFilters(router.query, GROUP_OBJECTS));
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: keep(`${base}/org`, { ...held, tab: 'groups', ...AT[i.id] }) })));

  // A source of Koncierge that does not answer: the figures are then the last known, and it is said first.
  const mute = $derived(at === undefined ? (silentSources(health.data?.clusters.find((c) => c.id === cluster)?.cells ?? [])) : []);
  const etat = $derived.by<Etat | undefined>(() => {
    // Nothing read yet: the column must not say that there is nothing to do.
    if (!board && !mute.length) return { niveau: 'mute', texte: t(data.poll.status === 'failed' ? 'gboard.failed' : 'gboard.reading'), conseils: [{ texte: t('gboard.advice.unknown') }] };
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute.length) conseils.push({ texte: t('flow.advice.mute'), texteTestid: 'groups-advice-mute', href: href('/koncierge/health', { cluster, source: mute[0].source }), testid: 'groups-advice-mute-link' });
    // The sentence is written by `suite`, which sets the names apart.
    // Nothing says that nothing is to be done while the collection is silent.
    if (top?.advice && !(mute.length && !late)) conseils.push({ texte: '', suite: advised });
    else if (top && at === undefined && late) conseils.push({ texte: t('gboard.advice.filtered') });
    const niveau: Etat['niveau'] = mute.length || !top || top.verdict.niveau === 'note' ? 'mute' : top.verdict.niveau;
    const texte = mute.length || !top ? t('groups.state.mute') : board?.summary.total === 0 ? t(board.groups_partial ? 'bdesc.detail.groupsUnread' : 'gboard.empty') : late ? tn('gboard.pill', late) : niveau === 'ok' ? t('groups.state.ok') : t(niveau === 'warn' ? 'gboard.pill.look' : 'gboard.pill.unmeasured');
    return { niveau, texte, conseils };
  });

  // ── what the reading says of itself: the age is the server's clock at the answer, then the time the answer has been on this screen
  const STALE_MS = 5 * 60_000;
  let tick = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (tick = Date.now()), 30_000);
    return () => clearInterval(id);
  });
  const sinceAnswer = $derived(Math.max(0, tick - data.readAt));
  const ageOf = (from: number | undefined) => (at === undefined && board?.offsets_at !== undefined && board.now !== undefined && from !== undefined ? Math.max(0, board.now - from) + sinceAnswer : undefined);
  const offsetsAge = $derived(ageOf(board?.offsets_at));
  const stale = $derived(offsetsAge !== undefined && offsetsAge > STALE_MS);
  const topologyAge = $derived(ageOf(board?.at));
  const offsetsOnly = $derived(stale && topologyAge !== undefined && topologyAge <= STALE_MS);

  // ── the line of choice
  const families = $derived(new Set((board?.rows ?? []).map(familyOf)).size);
  // Counts in words are dropped all together by the line that lacks room: the short form holds them.
  const brief = $derived((width > 0 && width < 1050) || (board?.summary.total ?? 0) > 99);
  const tag = (a: BoardAxis) => {
    const v = board?.axes?.[a];
    return !v ? undefined : brief ? `${v.late}/${v.total}` : t('gboard.by.of', { late: count(v.late), total: count(v.total) });
  };
  const sizeTag = $derived((board?.rows.length ?? 0) > TILES ? tn('gboard.by.families', families) : tn('gboard.by.partitions', (board?.rows ?? []).reduce((a, r) => a + (r.partitions ?? 0), 0)));
  const choices = $derived([
    { value: 'group', text: t('gboard.by.group'), tag: board ? (brief ? `${late}/${board.groups_partial ? '≥ ' : ''}${board.summary.total}` : t('gboard.by.of', { late: count(late), total: board.groups_partial ? t('gboard.atLeast', { n: count(board.summary.total) }) : count(board.summary.total) })) : undefined, testid: 'groups-by-group' },
    ...AXES.map((a) => ({ value: a as string, text: t(`gboard.by.${a}`), tag: tag(a), testid: `groups-by-${a}` })),
    { value: 'size', text: t('gboard.by.size'), tag: board ? sizeTag : undefined, testid: 'groups-by-size' },
  ]);

  // ── the card
  // On a phone the count alone holds beside the field.
  const title = (n: number) => (board?.groups_partial ? tn('gboard.table.titleAtLeast', n) : width && width < 420 ? count(n) : tn('gboard.table.title', n));
  const filtered = $derived(FILTER_PARAMS.some((p) => !!router.query.get(p)));
  // The figures are those of the object of the title, not of what narrows the list under them.
  const narrowed = $derived(FILTER_PARAMS.some((p) => !GROUP_OBJECTS.includes(p) && !!router.query.get(p)));
  const table = $derived(router.query.get('as') === 'table');
  // Those of the drawer are the tokens of the field: a chip over the drawing says only what the field cannot. The sizes have no field.
  const IN_FIELD = ['team', 'type', 'trend', 'nature', 'balance', 'coordination', 'state', 'health', 'verdict', 'min_lag'];
  const inField = $derived(by === 'size' && !table ? [] : IN_FIELD);
  const chipped = $derived(FILTER_PARAMS.some((p) => !inField.includes(p) && !GROUP_OBJECTS.includes(p) && !!router.query.get(p)));
  const family = $derived(router.query.get('family') ?? '');
  // A verdict or the manual assignment asked alone: no group of this kind on the cluster, which says so in place of « nothing matches ».
  const only = $derived(!q && Object.keys(filters).length === 1 ? Object.keys(filters)[0] : undefined);
  const noVerdict = $derived(only === 'verdict' ? router.query.get('verdict') : null);
  const onlyManual = $derived(only === 'coordination' && router.query.get('coordination') === 'manual');
  const clear = { texte: t('frame.filter.clear'), testid: 'groups-empty-clear', onclick: () => router.set({ ...Object.fromEntries(FILTER_PARAMS.map((p) => [p, null])), q: null }) };
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);

  // ── the drawing: the curves come on their own pace, and until then nothing is measured
  const curves = $derived(data.curves);
  const lags = $derived(new Map<string, Cells>((curves?.cells ?? []).flatMap((c) => (c.lag ? [[c.name, c.lag]] : []))));
  const ages = $derived(new Map<string, Cells>((curves?.cells ?? []).map((c) => [c.name, c.behind])));
  const span = $derived.by(() => {
    if (curves) return { from: curves.from, now: curves.from + curves.cols * curves.step };
    const { from, to } = readPeriod(router.query.get('win'), at ?? board?.now ?? board?.at ?? 0);
    return { from: from / 1000, now: to / 1000 };
  });
  const reads = $derived(new Map<string, Cells>((curves?.cells ?? []).flatMap((c) => (c.read ? [[c.name, c.read]] : []))));
  const planOf = (w: number, h: number) => plan({ rows: board!.rows, ages, width: w, height: h, from: span.from, now: span.now, past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt, phone: w < PHONE });
  const axis = $derived(AXES.find((a) => a === by));
  const byTopic = $derived(!!axis && axis !== 'topic' && !!board?.axes?.[axis]?.by_topic);
  const chainOf = (w: number, h: number) => {
    const p = planOf(w, h);
    return { p, c: chain({ plan: p, byTopic, values: board!.values ?? [], more: board!.more, rest: board!.rest, from: span.from, now: span.now, past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt }) };
  };
  // The one of the address, else the one to look at first.
  const fallback = $derived(board ? defaultChoice(by, board.rows) : null);
  const chosen = $derived(router.query.get('lu') ?? fallback);
  const { pick: onpick, close, escape, outside, next } = again({ narrow: groupsZoom, widen: groupsUndo });
  // The magnifying glass of the chosen box: where a second click leads on, on the corner given.
  const zoomAt = (lu: string, x: number, y: number, name: string) => {
    const n = next(lu, name);
    return n && { ...n, x, y };
  };
  const tableZoom = $derived.by(() => {
    const name = chosen?.startsWith('group:') ? chosen.slice(6) : undefined;
    const n = name === undefined ? undefined : next(chosen!, name);
    return n && name !== undefined ? { ...n, key: name } : undefined;
  });
  // The group that can be annotated from the foot of the column; its form opens above the card.
  // A group of the address that the whole list does not have: it is said, and nothing is written on its name.
  const gone = $derived.by(() => {
    const name = chosen?.startsWith('group:') ? chosen.slice(6) : undefined;
    const whole = board && !q && !FILTER_PARAMS.some((p) => !!router.query.get(p)) && board.rows.length >= board.summary.total;
    return name && whole && !board!.rows.some((r) => r.name === name) ? name : undefined;
  });
  const noted = $derived(at === undefined && chosen?.startsWith('group:') && !gone ? chosen.slice(6) : undefined);
  let noteHost = $state<HTMLElement>();
  let drawing = $state<HTMLElement>();
  // The size of the drawing: the rows behind a folded line are those of its plan.
  let drawnW = $state(0);
  let drawnH = $state(0);
  const folded = $derived.by(() => {
    if (!board || !chosen?.startsWith('fold:') || !drawnW || !drawnH) return { late: [], calm: [] };
    const p = planOf(drawnW, drawnH);
    return { late: p.lateFold?.rows ?? [], calm: p.calmFold?.rows ?? [] };
  });
  const phone = $derived(drawnW > 0 && drawnW < PHONE);
  const legend = $derived.by(() => {
    if (!board?.rows.length) return undefined;
    if (axis) return [{ signe: scale, texte: t('glag.sign.late') }, byTopic ? { signe: blank, texte: t('gboard.chain.byTopic') } : { signe: cause, texte: t(`gboard.chain.cause.${axis}`) }];
    if (by === 'size') {
      const surface = { signe: blank, texte: t('gboard.size.sign.surface') };
      if (board.rows.length > TILES) return [surface, { signe: one, texte: t('gboard.size.sign.group') }, { signe: scale, texte: t('glag.sign.late') }];
      return [surface, { signe: read, texte: t('gboard.size.sign.read', { d: about(span.now - span.from) }) }, { signe: cause, texte: t('gboard.size.sign.late') }];
    }
    if (by !== 'group') return undefined;
    return [
      { signe: scale, texte: t('glag.sign.late') },
      { signe: produced, texte: t('gboard.sign.produced') },
      { signe: read, texte: t('glag.sign.read') },
      { signe: unread, texte: t('glag.sign.unread') },
      ...(board.rows.some((r) => r.lost || r.retention_left?.lost) ? [{ signe: stuck, texte: t('glag.sign.erased') }] : []),
    ];
  });

  // ── the foot of the column: the physical flows, the photo of the screen, the export of the list at its filters
  const view = 'groups';
  const exported = $derived({ q: q || undefined, ...filters, sort: router.query.get('sort') ?? 'name', desc: router.query.get('dir') === 'desc' || undefined });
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
      read: offsetPages((offset, date, s) => api.groups(cluster, { ...f, limit: EXPORT_PAGE, offset, at: date }, s)),
    });
  }
  const exportCount = (s: AbortSignal) => api.groups(cluster, { ...exported, limit: 1, offset: 0, at }, s).then((r) => r.total);
  // The photo is dated by the reading, never by the moment of the click; none when no reading is known.
  const photo = () => {
    const r = router.route;
    const when = router.num('at') ?? board?.offsets_at ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
</script>

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="groups-photo" />{/if}
  {#if noted}{#key noted}<ObjectActs {cluster} object={{ kind: 'group', name: noted }} host={noteHost} />{/key}{/if}
  <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} />
{/snippet}

{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet produced()}<Sign paint="url(#gd-produced)" />{/snippet}
{#snippet read()}<Sign kind="read" />{/snippet}
{#snippet unread()}<Sign kind="unread" />{/snippet}
{#snippet stuck()}<Sign kind="stuck" />{/snippet}
{#snippet cause()}<Sign kind="chip" tint="bad" />{/snippet}
{#snippet blank()}<Sign kind="chip" tint="rackn" />{/snippet}
{#snippet one()}<Sign kind="chip" tint="ok" small />{/snippet}

{#snippet chips()}
  <FilterChips view="groups" count={false} skip={[...inField, ...GROUP_OBJECTS]} />
  {#if table}<div class="headfield">{@render field()}</div>{/if}
{/snippet}

<!-- On the head of the card of the table; on the line of the heads of the columns of a drawing. -->
{#snippet field()}
  {#if board}<Filters counts={board.counts} {teams} />{/if}
{/snippet}

{#snippet nothing()}
  <p class="muted">{t('filter.none.why')}</p>
  <FilterChips view="groups" prefix="org-none" count={false} />
{/snippet}

{#snippet advised()}
  <span data-testid={late ? 'groups-advice-trouble' : 'groups-advice-calm'}><Named text={top?.advice ?? ''} names={top?.strong} /></span>
{/snippet}

{#snippet column()}
  {#if gone}<p class="gone" data-testid="groups-detail-gone">{t('frame.gone', { name: gone })}</p>{/if}
  <Detail {cluster} {base} {at} {keep} {register} q={q} {filters} {board} {by} values={data.by === axis ? (board?.values ?? []) : []} {chosen} {fallback} {folded} {onpick} onclose={router.query.get('lu') ? close : undefined} />
{/snippet}

<svelte:window onkeydown={escape} />

<Screen id="groupes" criteres={groupCriteres(router.query)} {fil} {etat} tient pied={foot} conseilsEnTete voies={chosen && /^(group|host|broker):/.test(chosen) ? undefined : [{ href: keep(`${base}/flow`, { view: 'physical' }), testid: 'groups-flow-physical', title: t('flow.viewHelp') }]} droite={board?.rows.length ? column : undefined}>
  {@render banners?.()}
  <div class="figures" bind:clientWidth={width}>{#if top}<Indicators testid="summary-band" verdict={{ ...top.verdict, ...(mute.length && top.verdict.niveau === 'ok' ? { niveau: 'mute' as const } : {}), ...(narrowed || q ? { texte: t(groupCriteres(router.query).length ? 'again.unfiltered' : 'again.cluster'), bulle: top.verdict.texte } : {}) }} {items} />{/if}</div>
  <ChoiceLine
    name="groups-by"
    question={t('gboard.by.question')}
    axes={choices}
    axe={by}
    onaxe={(v) => router.set({ by: v === 'group' ? null : v, lu: null, as: null, sort: null, dir: null, offset: null }, false)}
    vues={[{ forme: 'drawing', id: 'drawing', testid: 'org-as-blocks' }, { forme: 'table', id: 'table', testid: 'org-as-table' }]}
    vue={table ? 'table' : 'drawing'}
    onvue={(v) => router.set({ as: v === 'table' ? 'table' : null, sort: null, dir: null, offset: null })}
  />
  {#if at !== undefined}<p class="note" data-testid="org-state-date">{t('lagtrend.state.date', { at: dateTime(at) })}</p>{/if}
  {#if board?.offsets_pending && at === undefined}<p class="note" data-testid="org-state-pending">{t('lagtrend.state.pending')}</p>{/if}
  {#if stale}<p class="banner warn" data-testid="org-state-stale" data-only={offsetsOnly ? 'offsets' : 'all'}>{t(offsetsOnly ? 'lagtrend.state.staleOffsets' : 'lagtrend.state.stale', { at: shortTime(board!.offsets_at!), d: duration(offsetsAge!) })}</p>{/if}
  {#if at === undefined && board?.refused}<p class="banner warn" data-testid="org-state-rights">{tn('lagtrend.state.rights', board.refused)} {#if session.info?.super}<a href="/koncierge/rights" data-testid="org-state-rights-link">{t('lagtrend.state.rightsLink')}</a>{/if}</p>{/if}
  {#if data.poll.status === 'failed' && board}
    <p class="banner warn" role="alert">{data.poll.message} <button type="button" onclick={() => data.poll.reload()} data-testid="org-list-retry">{t('lagtrend.state.retry')}</button></p>
  {/if}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  <Card testid="org" plein outils={chipped ? chips : undefined} titre={table && board?.rows.length ? title(board.summary.total) : undefined} filtre={table ? field : undefined} legende={table ? undefined : legend}>
    <div class="inside">
      <!-- The tiles of the sizes take the whole card: their filters are those of the other views. -->
      {#if !table && by !== 'size'}<div class="field">{@render field()}</div>{/if}
      {#if !board}
        {#if data.poll.status === 'failed'}
          <Empty testid="groups-failed" phrase={`${t('gboard.failed')} ${data.poll.message}`} action={{ texte: t('lagtrend.state.retry'), testid: 'org-list-retry', onclick: () => data.poll.reload() }} />
        {:else}
          <Empty testid="groups-reading" phrase={t('gboard.reading')} />
        {/if}
      {:else if !board.rows.length}
        <div class="none" data-testid="groups-empty">
          {#if noVerdict}
            <Empty testid="org-no-verdict" picto="people" phrase={t(`filter.none.verdict.${noVerdict}` as Key)} action={clear} />
          {:else if onlyManual}
            <Empty testid="org-no-manual" picto="people" phrase={t('filter.none.manual')} action={clear} />
          {:else if filtered || q}
            <Empty testid="org-no-match" picto="people" phrase={t('filter.none.groups')} action={clear} exemple={Object.keys(filters).length ? nothing : undefined} />
          {:else}
            <Empty testid="org-nothing" picto="people" phrase={t('gboard.empty')} />
          {/if}
        </div>
      {:else if table}
        <DrawDefs />
        <div class="rows" bind:this={drawing}>
        <Table {cluster} {base} {at} {keep} {ages} from={span.from} period={span.now - span.from} staleAt={stale ? shortTime(board.offsets_at!) : undefined} {teams} chosen={chosen?.startsWith('group:') ? chosen.slice(6) : undefined} onpick={(n) => onpick(`group:${n}`)} zoom={tableZoom} />
        </div>
      {:else if by === 'group'}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="drawing" onclick={outside} bind:this={drawing} bind:clientWidth={drawnW} bind:clientHeight={drawnH}>
          <!-- On a phone the drawing is as tall as what it says, at the width of the screen. -->
          <DrawBox label={t('gboard.draw')} minH={360} minW={phone ? 0 : undefined} h={phone ? planOf(drawnW, 0).h : undefined}>
            {#snippet children(w, h)}
              <Ranking p={planOf(w, h)} {lags} {ages} from={span.from} period={span.now - span.from} past={at !== undefined} {chosen} {onpick} {zoomAt} />
            {/snippet}
          </DrawBox>
        </div>
      {:else if by === 'size'}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="drawing" onclick={outside} bind:this={drawing} bind:clientWidth={drawnW} bind:clientHeight={drawnH}>
          <DrawBox label={t('gboard.draw')} minH={360}>
            {#snippet children(w, h)}
              <Sizes s={sizes({ rows: board!.rows, width: w, height: h })} {reads} from={span.from} period={span.now - span.from} {chosen} {onpick} {zoomAt} />
            {/snippet}
          </DrawBox>
        </div>
      {:else if axis && data.by !== axis}
        <Empty testid="groups-reading" phrase={t('gboard.reading')} />
      {:else if axis}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="drawing" onclick={outside} bind:this={drawing} bind:clientWidth={drawnW} bind:clientHeight={drawnH}>
          <DrawBox label={t('gboard.draw')} minH={360}>
            {#snippet children(w, h)}
              <Chain {...chainOf(w, h)} {axis} {lags} {ages} from={span.from} period={span.now - span.from} {chosen} {onpick} {zoomAt} />
            {/snippet}
          </DrawBox>
        </div>
      {/if}
    </div>
  </Card>
</Screen>

<style>
  .gone {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .note-host {
    flex: none;
  }
  .note-host:empty {
    display: none;
  }
  .note,
  .banner {
    margin: 0;
  }
  .inside {
    position: relative;
    height: 100%;
  }
  /* On the line of the heads of the columns, at the right. */
  .field {
    position: absolute;
    z-index: 1;
    top: 5px;
    right: 12px;
    width: 200px;
  }
  /* On a phone the field has its own line: over the heads of the columns it hides them. */
  @media (max-width: 700px) {
    .inside:has(> .drawing) {
      display: flex;
      flex-direction: column;
    }
    .inside:has(> .drawing) .field {
      position: static;
      align-self: flex-end;
      padding: var(--s2) var(--s2) 0;
    }
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  @media (max-width: 700px) {
    .drawing {
      height: auto;
    }
  }
  .rows {
    display: contents;
  }
  .none {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 240px;
  }
  .headfield {
    width: 200px;
    margin-left: auto;
  }
</style>
