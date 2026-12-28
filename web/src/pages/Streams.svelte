<script lang="ts">
  // The Kafka Streams applications of a cluster, deduced from its groups, the names of its topics and the positions of its groups
  // (nothing is read in the applications): which one asks for an action, and why? The answer and four figures, then the drawing or the
  // table, and in the column what to do and the application chosen. At a date, the same list is deduced from what was stored.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import Sign from '../components/group/draw/Sign.svelte';
  import Barrel from '../components/streams/Barrel.svelte';
  import Seat from '../components/streams/Seat.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { screenPhoto } from '../lib/photoObjects';
  import ExportButton from '../components/ExportButton.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import { api, type StreamList } from '../lib/api';
  import type { StreamItem } from '../lib/api/ecosystem';
  import { snapshotJob, type Format } from '../lib/export';
  import { bytes, duration, num, shortTime } from '../lib/format';
  import { tint } from '../lib/groupDraw';
  import { t, tn } from '../lib/i18n';
  import { again } from '../lib/again.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { passOldSince, staleSinceOf } from '../lib/streams';
  import type { StreamPeriod } from '../lib/streamsDraw';
  import Detail from './streams/Detail.svelte';
  import { todo } from './streams/detail';
  import { filtered, findingsOf, ordered } from './streams/facts';
  import Rows from './streams/Rows.svelte';
  import Table from './streams/Table.svelte';
  import { topline } from './streams/top';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const poll = new Poll();
  let list = $state.raw<StreamList | null>(null);

  // Another cluster: the applications of the last one go.
  $effect(() => {
    void cluster;
    untrack(() => (list = null));
  });
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const l = await api.streams(c, d, signal);
        if (!signal.aborted) list = l;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // A reading older than this is said so: the cards are those of the last reading, never extrapolated (the age is the list's own date against
  // the clock of the screen; nothing is read in the cluster for it).
  const staleSince = $derived(at === undefined ? staleSinceOf(list) : undefined);

  const passOld = $derived(at === undefined ? passOldSince(list) : undefined);

  // --- the address -------------------------------------------------------------------------
  const q = $derived(router.query.get('q') ?? '');
  const conf = $derived(router.query.get('conf') === 'certain' || router.query.get('conf') === 'probable' ? router.query.get('conf')! : '');

  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(raw: string) {
    const v = raw.trim();
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  const all = $derived(list?.items ?? []);
  // The confidence is a filter of the line « Filtrer »: one value at most, no value for all. The identifiers of the v33 are written here for the guard:
  // streams-conf-certain, streams-conf-probable.
  const filterGroups = $derived([
    {
      id: 'conf',
      titre: t('streams.conf.label'),
      options: [
        { id: 'certain', titre: `${t('streams.conf.certain')}${list ? ` · ${num(all.filter((a) => a.confidence === 'certain').length)}` : ''}` },
        { id: 'probable', titre: `${t('streams.conf.probable')}${list ? ` · ${num(all.filter((a) => a.confidence === 'probable').length)}` : ''}` },
      ],
    },
  ]);
  const filterTestids: Record<string, string> = { 'conf:certain': 'streams-conf-certain', 'conf:probable': 'streams-conf-probable' };
  const activeFilters = $derived(conf ? [`conf:${conf}`] : []);
  function filterChange(next: string[]) {
    const picked = next.filter((a) => a !== `conf:${conf}`).pop() ?? next[0];
    router.set({ conf: picked ? picked.slice('conf:'.length) : null });
  }
  // The text is the one typed (the address follows after a moment): the field is not rewritten under the hand.
  let text = $state('');
  $effect(() => {
    const v = q;
    untrack(() => {
      if (v !== text.trim()) text = v;
    });
  });
  function typed(v: string) {
    text = v;
    search(v);
  }
  const shown = $derived(ordered(filtered(all, q, conf)));

  // The applications shown, as the API serves them (the topics in one cell, the anomalies as the JSON the file writes for an object); at a date, dated at it.
  const exportRows = () => shown.map((a) => ({ ...a, sources: a.sources.join(' '), written: a.written.join(' ') }));
  const exportStreams = (format: Format, when: number) => snapshotJob({ cluster, view: 'streams', at: at ?? when, filters: { q: q || undefined, conf: conf || undefined }, format: format === 'json' ? 'json' : 'csv', items: exportRows });

  const self = $derived(keep(`${base}/streams`));
  const period = $derived((['1h', '6h', '24h', '7d', '15d'].includes(router.query.get('win') ?? '') ? router.query.get('win') : '24h') as StreamPeriod);
  let innerWidth = $state(1440);
  let noteHost = $state<HTMLElement>();
  const photo = () => screenPhoto(cluster, '/streams', 'Streams', list!.at, top!.verdict, top!.items);
  let innerHeight = $state(900);

  // ── the figures, each a way to what explains it
  const top = $derived(list && all.length > 0 ? topline({ list, stale: staleSince !== undefined || passOld !== undefined, narrow: innerWidth < 1400, words: { t, tn } }) : null);
  const HREF: Record<string, () => string> = {
    instances: () => self,
    lag: () => keep(`${base}/streams`, { as: 'table' }),
    kept: () => keep(`${base}/streams`, { as: 'table' }),
    orphans: () => keep(`${base}/streams`, { lu: 'orphans' }),
  };
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: HREF[i.id]() })));
  const wrong = $derived(all.filter((a) => findingsOf(a).length).length);
  const etat = $derived.by<Etat | undefined>(() => {
    if (!top) return undefined;
    const { niveau } = top.verdict;
    const level = niveau === 'note' ? 'mute' : niveau;
    // What to do is of the live view, once judged: at a date nothing is to be done.
    const names: string[] = [];
    const conseils = at === undefined && !list?.computing && (wrong || level === 'ok') ? [{ texte: todo(ordered(all)[0], { t, tn }, names), gras: names, texteTestid: 'streams-advice', ...rights(ordered(all)[0]) }] : [];
    return { niveau: level, texte: wrong ? tn('slist.pill', wrong) : t(level === 'ok' && list!.live ? 'slist.pill.ok' : 'slist.pill.unseen'), conseils };
  });

  /** A repartition never purged: the way to the rights on its topic. */
  function rights(a: StreamItem | undefined) {
    const f = a && findingsOf(a)[0];
    return f?.code === 'repart_stuck' && f.topic ? { href: keep(`${base}/security`, { tab: 'acls', type: 'topic', name: f.topic, match: 'resource' }) } : {};
  }

  // ── the choice: that of the address (`lu=app:<name>`), else the first of the list
  const lu = $derived(router.query.get('lu') ?? '');
  const chosen = $derived(lu === 'orphans' ? null : (shown.find((a) => `app:${a.name}` === lu) ?? shown[0] ?? null));
  // The list cannot be narrowed to one application: a second click does nothing.
  const gestures = again({ narrow: () => null, widen: () => null });
  // A second click on the application chosen by the address opens it, as its name does in the table.
  const onpick = (name: string) => {
    if (lu === `app:${name}`) router.go(keep(`${base}/streams/${name}`));
    else router.set({ lu: `app:${name}` }, false);
  };
  const forgotten = $derived(list?.orphans?.judged ? list.orphans.items : []);
  const forgottenSize = $derived(forgotten.every((o) => o.bytes !== null) ? bytes(forgotten.reduce((n, o) => n + (o.bytes ?? 0), 0)) : '—');

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    const oneCopy = shown.some((a) => a.steps.some((s) => s.stores.some((k) => k.copies === 1)));
    const gone = shown.some((a) => a.instances?.known && (!a.instances.items?.length || (a.instances.before.state === 'dropped' && a.instances.before.count > a.instances.items.length)));
    const all: [boolean, Snippet, string][] = [
      [true, read, t('slist.legend.read')],
      [true, store, t('sdraw.legend.store')],
      [oneCopy, single, t('sdraw.legend.oneCopy')],
      [gone, left, t('sdraw.legend.gone')],
      [true, scale, t(innerWidth < 1400 ? 'slist.legend.scale.short' : 'slist.legend.scale')],
    ];
    return all.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
  });

  // The testids of the two views are written here for the guard of the identifiers: streams-view-draw, streams-view-table.
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'streams-view-draw' },
    { forme: 'table' as const, id: 'table', testid: 'streams-view-table' },
  ];
  const as = $derived(router.query.get('as') === 'table' ? 'table' : 'draw');
  // The filter is at the head of the card of a long list, or of a filtered one.
  const filterable = $derived(all.length > 12 || !!q || !!conf);
</script>

<svelte:window bind:innerWidth bind:innerHeight onkeydown={gestures.escape} />

{#snippet read()}<Sign kind="flow" tint="read" />{/snippet}
{#snippet store()}<svg width="12" height="16" aria-hidden="true"><Barrel x={0} base={15} w={12} h={15} part={0.6} /></svg>{/snippet}
{#snippet single()}<svg width="12" height="16" aria-hidden="true"><Barrel x={0} base={15} w={12} h={15} part={0.6} red /></svg>{/snippet}
{#snippet left()}<svg width="14" height="14" aria-hidden="true"><Seat x={0} y={0} size={14} here={false} /></svg>{/snippet}
{#snippet scale()}<Sign kind="scale" />{/snippet}

{#snippet filter()}
  <FilterLine compact groupes={filterGroups} actifs={activeFilters} onchange={filterChange} testids={filterTestids} libre={{ titre: t('streams.search'), valeur: text, onchange: typed, testid: 'streams-filter' }} />
{/snippet}

{#snippet foot()}
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} {photo} host={noteHost} />{/if}
  <ExportButton {cluster} view="streams" title={t('export.title.list')} {at} filters={{ q: q || undefined, conf: conf || undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportStreams} what={t('export.what.streams')} />
{/snippet}

{#snippet detail()}
  <!-- A filter that matches nothing chooses nothing: the forgotten topics are shown when asked for, or when there is no application to choose. -->
  {#if chosen || lu === 'orphans'}<Detail app={chosen} orphans={list?.orphans} {cluster} {base} {keep} {at} now={(list?.at ?? 0) / 1000} />{/if}
{/snippet}

{#snippet orphanLine()}
  <a href={keep(`${base}/streams`, { lu: 'orphans' })} data-testid="streams-orphans-line">{tn('slist.orphans.line', forgotten.length, { size: forgottenSize })}</a>
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('streams.help')} conseilsEnTete={!!top} droite={top ? detail : undefined} pied={top && poll.status !== 'notfound' && poll.status !== 'nodata' ? foot : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound' || poll.status === 'nodata'}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed' && !list}
  <div class="state panel" data-testid="streams-error"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !list}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else if all.length === 0}
  <div class="panel empty" data-testid="streams-empty">
    <p><b>{t('streams.empty')}</b></p>
    <p class="muted small">{t('streams.empty.rule')}</p>
  </div>
{:else if top}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="streams-stale">{t('common.error', { msg: poll.message })}</div>{/if}
  {#if staleSince !== undefined}<p class="banner warn" data-testid="streams-state-stale">{t('streams.state.stale', { at: shortTime(staleSince), d: duration((list?.now_ms ?? staleSince) - staleSince) })}</p>{/if}
  {#if passOld !== undefined}<p class="banner warn" data-testid="streams-pass-old">{t('streams.pass.old', { at: shortTime(passOld) })}</p>{/if}
  <div bind:this={noteHost} data-testid="note-host"></div>
  <div class="stack">
  <Indicators testid="streams-band" verdict={top.verdict} {items} />
  {#if list.computing}<p class="muted computing" data-testid="streams-computing">{t('streams.computing')}</p>{/if}
  <ChoiceLine name="streams" question={t('slist.question')} vues={views} vue={as} onvue={(v) => router.set({ as: v === 'table' ? 'table' : null }, false)} />
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="view" class:stale={staleSince !== undefined} onclick={(e) => (e.target as Element).closest('svg.draw') && gestures.outside(e)}>
    <Card testid="streams-cards" plein filtre={filterable ? filter : undefined} legende={as === 'draw' && shown.length ? legend : undefined} apres={forgotten.length ? orphanLine : undefined}>
      {#if !shown.length}
        <p class="muted none" data-testid="streams-nomatch">{t('streams.nomatch')}</p>
      {:else if as === 'table'}
        <Table stale={staleSince !== undefined || passOld !== undefined} items={shown} now={list.at / 1000} chosen={chosen?.name ?? null} asked={lu?.startsWith('app:') ? lu.slice(4) : null} {onpick} open={(app) => keep(`${base}/streams/${app}`)} />
      {:else}
        <Rows stale={staleSince !== undefined || passOld !== undefined} items={shown} height={Math.max(360, innerHeight - 450)} {period} now={list.at / 1000} chosen={chosen?.name ?? null} asked={lu?.startsWith('app:') ? lu.slice(4) : null} {onpick} live={list.live} computing={!!list.computing} />
      {/if}
    </Card>
  </div>
  </div>
{/if}
</Screen>

<style>
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .empty {
    text-align: center;
    padding: var(--s5) var(--s3);
  }
  .empty p {
    max-width: 38rem;
    margin: var(--s1) auto;
  }
  .small {
    font-size: var(--t1);
  }
  .stack {
    display: grid;
    gap: var(--s2);
    grid-template-columns: minmax(0, 1fr);
  }
  .computing {
    margin: 0;
    font-size: var(--t1);
  }
  /* The last reading, no more: greyed, still readable and still open. */
  .stale {
    opacity: 0.6;
    filter: grayscale(0.85);
  }
  .none {
    text-align: center;
    padding: var(--s3);
  }
</style>
