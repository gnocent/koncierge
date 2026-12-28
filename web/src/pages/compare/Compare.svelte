<script lang="ts">
  // Before and after: what changed between two dates of a cluster? This file reads, and puts the answer, the figures, the line of choice and
  // the card together; the dates live in the address.
  import { untrack, type Snippet } from 'svelte';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Icon from '../../components/Icon.svelte';
  import { api, type BrokerLot, type TopologyDiff } from '../../lib/api';
  import { dateTime, locale, num, timeOfDay, tz } from '../../lib/format';
  import type { Etat } from '../../lib/frame.svelte';
  import { t, tnk, type Key } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { pageOf } from '../../lib/objectPage';
  import { again, openPage, type Next } from '../../lib/again.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Picto } from '../../lib/pictos';
  import { openParam, readAddress, translate } from './address';
  import Comings from './Comings.svelte';
  import Dates from './Dates.svelte';
  import Detail from './Detail.svelte';
  import Drawing from './Drawing.svelte';
  import Table from './Table.svelte';
  import Topics from './Topics.svelte';
  import { changes, emptied, model, unread, type Line } from './model';
  import { answer, type FigureId } from './verdict';

  let {
    cluster,
    base,
    keep,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const old = translate(router.query);
  if (old) router.set(old, false);

  const poll = new Poll();
  let diff = $state.raw<TopologyDiff | null>(null);
  // Read only when a broker was emptied: whether to advise a rebalancing is the word of the comparison of the brokers.
  let lot = $state.raw<BrokerLot | null>(null);

  const HOUR = 3_600_000;
  // Without dates, the last hour: Date.now() once, not at each reading.
  const opened = Date.now();
  const address = $derived(readAddress(router.query));
  const to = $derived(address.to ?? opened);
  const from = $derived(address.from ?? to - HOUR);

  $effect(() => {
    const [c, a, b] = [cluster, from, to];
    untrack(() => {
      if (a >= b) {
        diff = null;
        return;
      }
      poll.start(async (signal) => {
        const r = await api.diff(c, a, b, signal);
        if (signal.aborted) return;
        diff = r;
        const l = emptied(r).length ? await api.brokerLot(c, 'broker', address.to === null ? undefined : b, signal).catch(() => null) : null;
        if (!signal.aborted) lot = l;
      }, false);
    });
    return () => poll.stop();
  });

  // What is shown is of these two dates, or nothing is.
  const ordered = $derived(from < to);
  const answered = $derived(ordered && poll.status !== 'nodata' && poll.status !== 'failed' ? diff : null);
  const far = $derived(answered ? unread(answered, from, to) : null);
  const read = $derived(far ? null : answered);

  // The first reading kept: before it there is nothing to compare, and the screen says since when there is.
  const first = $derived(clusters.byId(cluster)?.history_from);
  const tooOld = $derived(poll.status === 'nodata' && !!first && from < first);
  const day = (ms: number) => new Date(ms).toLocaleDateString(locale(), { day: 'numeric', month: 'short', ...tz() });
  // Watched since today only: the day says nothing, the hour does.
  const today = $derived(!!first && day(first) === day(Date.now()));

  let skipped = $state<'from' | 'to' | null>(null);
  let asked = $state(false);
  const dates = $derived(asked || !ordered || skipped !== null);

  const said = $derived(
    answer(
      { order: !ordered, noData: poll.status === 'nodata', since: tooOld ? (today ? { time: timeOfDay(first!) } : { day: day(first!) }) : undefined, failed: poll.status === 'failed', diff: read, far, past: address.to !== null, lot },
      { say: (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)), num, when: (ms) => dateTime(ms) },
    ),
  );
  const etat = $derived.by<Etat | undefined>(() => {
    if (!said.pill.court) return undefined;
    return {
      ...said.pill,
      conseils: said.advice.map((a) => ({ texte: a.texte, gras: a.names, texteTestid: a.texteTestid, ...(a.to ? { href: keep(`${base}/${a.to}`), voir: { more: t('comparep.rebalance') } } : {}), ...(a.machine ? { href: keep(`${base}/compare`, { open: openParam({ kind: 'machine', host: a.machine }) ?? undefined }), voir: { name: a.machine, icon: 'machine' as const } } : {}) })),
    };
  });

  const openBroker = $derived(address.open?.kind === 'broker' ? address.open.id : null);
  const openLine = $derived(openBroker !== null ? `b${openBroker}` : address.open?.kind === 'machine' ? `m${address.open.host}` : null);
  // A second click on the line open goes to the page of the broker or of the machine, when it has one at these dates: not once gone.
  const pageOfLine = (l: Line) => (l.gone || l.rest ? null : pageOf(router.path, router.query, lines?.crowd ? `machine:${l.host}` : `broker:${l.brokers[0]}`));
  const glass = (l: Line): Next | undefined => (openLine === l.key && pageOfLine(l) ? { name: lines?.crowd ? l.host : `broker ${l.brokers[0]}`, open: true } : undefined);
  const openObject = (l: Line) => {
    const page = openLine === l.key ? pageOfLine(l) : null;
    // The rest of the screen speaks of the second date: so does the page, unless that date is now.
    if (page) return openPage(address.to === undefined ? page : { ...page, query: { ...page.query, at: String(address.to) } });
    if (!lines?.crowd) toggle(l.brokers[0]);
    else router.set({ open: openParam({ kind: 'machine', host: l.host }) });
  };
  const toggle = (id: number) => router.set({ open: openParam({ kind: 'broker', id }) });
  // The drawing narrows to nothing: a second click does nothing; Escape and a click in the empty close the column.
  const gestures = again({ narrow: () => null, widen: () => null, params: ['open'] });
  const lines = $derived(read ? model(read) : null);

  const still = $derived(!!read && !changes(read) && read.figures.every((f) => f.stale_since === undefined));
  const since = (span: number) => router.set({ from: to - span });

  const comings = $derived(!!read && !read.partitions.total && !read.brokers_left.total && !read.brokers_joined.total && read.topics_created.total + read.topics_deleted.total > 0);

  // « Lire la période » replays the two dates on the map of the racks; closed while the dates are in the wrong order.
  const play = $derived<ActionItem[]>([
    {
      id: 'play',
      libelle: t('compare.play'),
      primaire: true,
      href: keep(base, { at: undefined, play_from: String(from), play_to: String(to) }),
      ferme: ordered ? undefined : t('compare.order'),
      testid: 'compare-play',
      icone: 'play',
    },
  ]);

  // The photo is of the two dates on screen, never of the moment of the click.
  const photo = () => {
    const r = router.route;
    if (!read) return null;
    const query = new URLSearchParams(router.query);
    query.set('from', String(from));
    query.set('to', String(to));
    return viewPhoto({ name: r.name, params: r.params, path: router.path, query, clusterName, at: to });
  };
  const clusterName = $derived(clusters.byId(cluster)?.name ?? cluster);
  let noteHost = $state<HTMLElement>();

  // Each figure leads to what shows it; those of the brokers gone keep the identifiers of the figures they replace.
  const FIGURES: Record<FigureId, { id: string; testid?: string; to: Record<string, string> }> = {
    left: { id: 'compare-ind-left', testid: 'compare-left', to: {} },
    joined: { id: 'compare-ind-joined', testid: 'compare-joined', to: {} },
    replicas: { id: 'compare-ind-replicas', testid: 'compare-replicas', to: {} },
    leaders: { id: 'compare-ind-leaders', testid: 'compare-leaders', to: { view: 'table' } },
    isrs: { id: 'compare-ind-isrs', testid: 'compare-isrs', to: { view: 'table' } },
    topics: { id: 'compare-ind-topicsGroups', to: { open: 'topics' } },
    groups: { id: 'compare-ind-groups', to: { open: 'groups' } },
    held: { id: 'compare-ind-held', to: {} },
    offline: { id: 'compare-ind-offline', to: { view: 'table' } },
    underMin: { id: 'compare-ind-under-min', to: { view: 'table' } },
    changes: { id: 'compare-ind-changes', to: {} },
    settings: { id: 'compare-ind-settings', to: { open: 'topics' } },
  };
  const items = $derived<Indicateur[]>(
    said.figures.slice(0, 5).map((f) => {
      const { id, testid, to: query } = FIGURES[f.id];
      return { id: f.id, valeur: f.value, libelle: f.label, niveau: f.level, href: keep(`${base}/compare`, { view: undefined, open: undefined, ...query }), testid: id, valeurTestid: testid };
    }),
  );
</script>

{#snippet question()}
  <span class="when">
    {t('comparep.from')}
    <button type="button" aria-expanded={dates} onclick={() => (asked = !asked)} title={t('comparep.dates')} data-testid="compare-dates-open">{dateTime(from)}</button>
    {t('comparep.to')}
    <button type="button" aria-expanded={dates} onclick={() => (asked = !asked)} title={t('comparep.dates')}>{address.to === null ? t('comparep.now') : dateTime(to)}</button>
  </span>
{/snippet}

{#snippet sheet()}
  {#if read && lines}<Detail {cluster} past={address.to !== null} diff={read} {lines} open={address.open} {comings} {base} {from} {to} {keep} onclose={() => router.set({ open: null })} />{/if}
{/snippet}

{#snippet calm(level: 'ok' | 'warn', title: string, text: string, card: { testid: string }, buttons: { text: string; testid: string; run: () => void }[])}
  <section class="panel calm {level}" data-testid={card.testid}>
    <div><strong>{title}</strong><p>{text}</p></div>
    {#each buttons as b (b.testid)}<button type="button" onclick={b.run} data-testid={b.testid}>{b.text}</button>{/each}
  </section>
{/snippet}

{#snippet big(p: Picto, text: string)}
  <section class="panel big">
    <DrawPicto name={p} x={0} y={0} size={40} />
    <p>{text}</p>
  </section>
{/snippet}

{#snippet foot()}
  {#if read}<PhotoButton photo={() => photo()!} title={clusterName} object={{ cluster, name: cluster }} testid="compare-photo" />{/if}
  <ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />
{/snippet}

{#snippet acts()}
  <ActionBar items={play} />
{/snippet}

{#snippet title()}
  <h1><Icon name="events" size={20} /> {t('compare.title')}</h1>
{/snippet}

<svelte:window onkeydown={gestures.escape} />

<Screen id={screenId} {fil} {etat} titre={title} actions={acts} droite={read && !still ? sheet : undefined} droiteSansTitre pied={foot} voies={[{ href: keep(base), testid: 'compare-back-racks' }]} tient={still || tooOld || !!read} conseilsEnTete>
{@render banners?.()}
{#if still && read}
  {@render calm('ok', t('comparep.calm.title', { date: dateTime(from) }), t('comparep.same.text'), { testid: 'compare-empty' }, [
    { text: t('comparep.calm.7d'), testid: 'compare-since-7d', run: () => since(168 * 3_600_000) },
    { text: t('comparep.calm.14d'), testid: 'compare-since-14d', run: () => since(336 * 3_600_000) },
  ])}
{:else if tooOld}
  <div data-testid="no-data">
    {@render calm('warn', t('comparep.trou.title', { date: dateTime(from) }), t('comparep.trou.since', { date: dateTime(first) }), { testid: 'compare-nodata' }, [
      { text: today ? t('comparep.trou.go.today', { time: timeOfDay(first!) }) : t('comparep.trou.go', { day: day(first!) }), testid: 'compare-since-first', run: () => router.set({ from: first!, ...(to <= first! ? { at: null, to: null } : {}) }) },
    ])}
  </div>
{:else if said.head}
  <Indicators {items} verdict={said.head} testid="compare-figures" />
{/if}

<div class="choices">
  <!-- A line with nothing to choose is not drawn: the two dates stay. -->
  {#if comings || still || !read}{@render question()}{/if}
  <ChoiceLine
    name="compare-by"
    {question}
    axes={comings || still || !read ? [] : [
      { value: 'broker', text: t('comparep.axis.broker'), tag: lines ? num(lines.brokers) : undefined, testid: 'compare-by-broker' },
      { value: 'topic', text: t('comparep.axis.topic'), tag: read ? num(read.topics.total) : undefined, testid: 'compare-by-topic' },
    ]}
    axe={address.axis}
    onaxe={(v) => router.set({ by: v === 'topic' ? v : null })}
    vues={comings || still || !read ? [] : [
      { forme: 'drawing', id: 'draw', testid: 'compare-view-racks' },
      { forme: 'table', id: 'table', testid: 'compare-view-table' },
    ]}
    vue={address.view}
    onvue={(id) => router.set({ view: id === 'table' ? id : null })}
  />
</div>

<!-- The dates open over the drawing, which keeps its height; dates in the wrong order leave nothing to cover, and push their banner down. -->
{#if dates}
  <div class="pick" class:over={ordered}><div><Dates {from} {to} atNow={address.to === null} bind:skipped /></div></div>
{/if}
<div class="note-host" bind:this={noteHost}></div>

{#if !ordered}
  <div class="banner warn" data-testid="compare-order">{t('compare.order')}</div>
{:else if tooOld}
  {@render big('events', today ? t('comparep.trou.nothing.today', { time: timeOfDay(first!) }) : t('comparep.trou.nothing', { day: day(first!) }))}
{:else if poll.status === 'nodata'}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed'}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if far}
  <div class="state panel" data-testid="compare-far"><strong>{said.pill.texte}</strong></div>
{:else if !read}
  <p class="muted loading">{t('common.loading')}</p>
{:else if still}
  {@render big('balance', tnk('comparep.calm.brokers', read.figures.length, { n: num(read.figures.length) }))}
{:else}
  {@const diff = read}
  {#if comings}
    <section class="panel zone" aria-label={t('org.topics')} data-testid="compare-topics">
      <Comings deleted={diff.topics_deleted} created={diff.topics_created} brokers={diff.figures.length} href={(n, gone) => keep(`${base}/t/${enc(n)}`, { at: String(gone ? from : to) })} />
    </section>
  {/if}
  <section class="panel zone" class:bare={comings || (address.view === 'draw' && address.axis === 'topic' && !diff.topics.items?.length && diff.topics_created.total + diff.topics_deleted.total + diff.topic_configs.total + diff.topic_partitions.total > 0)} aria-label={t('compare.title')} data-testid="compare-drawing">
    {#if address.view === 'table'}
      <Table partitions={diff.partitions} href={(p) => keep(`${base}/t/${enc(p.topic)}`, { tab: 'activity', view: 'history', partition: String(p.partition), at: String(to) })} />
    {:else if address.axis === 'broker' && lines}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div data-testid="compare-by-rack" onclick={gestures.outside}><Drawing model={lines} open={openLine} onopen={openObject} zoom={glass} /></div>
    {:else if diff.topics.items?.length}
      <Topics topics={diff.topics.items} total={diff.topics.total} figures={diff.figures} href={(n) => keep(`${base}/t/${enc(n)}`, { at: String(to) })} />
    {:else if !(diff.topics_created.total + diff.topics_deleted.total + diff.topic_configs.total + diff.topic_partitions.total)}
      <p class="muted none" data-testid="compare-topics-none">{t('comparep.noTopics')}</p>
    {/if}
  </section>
{/if}
</Screen>

<style>
  .choices {
    margin-bottom: var(--s2);
  }
  .choices > .when {
    font-size: var(--t3);
    font-weight: 600;
  }
  .when button {
    padding: 0 var(--s2);
    border: 1px solid transparent;
    border-radius: var(--r1);
    background: var(--accent-soft);
    color: var(--accent);
    font-family: inherit;
    font-weight: inherit;
    font-size: var(--t3);
    cursor: pointer;
  }
  .over {
    position: relative;
    z-index: 5;
  }
  .over > div {
    position: absolute;
    inset: 0 0 auto;
    filter: drop-shadow(0 6px 10px rgb(0 0 0 / 0.14));
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    overflow-x: auto;
  }
  /* The card of the changes takes its height, never more than what is left: it then scrolls inside. */
  :global(.screen.tient .contenu) > section.zone:last-child {
    flex: 0 1 auto !important;
    overflow: auto;
  }
  .calm {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
    padding: var(--s3) var(--s4);
    margin-bottom: var(--s2);
    border-left: 4px solid var(--accent);
  }
  .calm.warn {
    border-left-color: var(--warn);
  }
  .calm > div {
    flex: 1 1 18rem;
    min-width: 0;
  }
  .calm strong {
    font-size: var(--t4);
  }
  .calm.warn strong {
    color: var(--warn-ink);
  }
  .calm p {
    margin: 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .big {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--s3);
    min-height: 20rem;
    padding: var(--s4);
    text-align: center;
    font-size: var(--t3);
    font-weight: 600;
  }
  .none {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .bare {
    display: none;
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
</style>
