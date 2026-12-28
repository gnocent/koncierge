<script lang="ts">
  // One Kafka Streams application, deduced: how sure it is and why, the drawing of its topology
  // (topics read, sub-topologies linked by the repartition topics, stores, topics written), what
  // is wrong (a group that stopped, a repartition read by another group) and what cannot be seen,
  // said in words. At a date, the same page is deduced from what was stored.
  import Absent from '../components/Absent.svelte';
  import { absentState } from '../lib/absent';
  import { untrack, type Snippet } from 'svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Icon from '../components/Icon.svelte';
  import Card from '../components/frame/Card.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { screenPhoto } from '../lib/photoObjects';
  import ExportButton from '../components/ExportButton.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import Detail from './stream/Detail.svelte';
  import { byDefault, parse, todo, type StreamNodeKind } from './stream/detail';
  import { STEPS_FROM } from './stream/life';
  import Topology from './stream/Topology.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { api, type StreamApp } from '../lib/api';
  import { bytes, duration, shortTime } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import { Poll } from '../lib/poll.svelte';
  import { spanWords } from '../lib/heat';
  import { enc, router } from '../lib/router.svelte';
  import { passOldSince, staleSinceOf, streamEtat } from '../lib/streams';
  import { whyText } from '../lib/streamsWhy';
  import type { StreamPeriod } from '../lib/streamsDraw';
  import Legend from './stream/Legend.svelte';
  import Kept from './stream/Kept.svelte';
  import Life from './stream/Life.svelte';
  import Presence from './stream/Presence.svelte';
  import Steps from './stream/Steps.svelte';
  import Tiles from './stream/Tiles.svelte';
  import { topline } from './stream/top';
  import Table from './stream/Table.svelte';
  import { sheet as sheetOf } from './stream/table';
  import { bandDefault } from '../lib/bandDefault.svelte';
  import See from '../components/frame/See.svelte';
  import Around from '../components/frame/Around.svelte';
  import { again } from '../lib/again.svelte';

  let {
    cluster,
    base,
    name,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // The state of an application moves over days: its page opens on a week.
  $effect(() => bandDefault.declare('7d'));
  const poll = new Poll();
  let app = $state.raw<StreamApp | null>(null);

  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
      // What was read for another cluster or date does not stand under this one.
      app = null;
      poll.reset();
      register(poll);
      poll.start(async (signal) => {
        const a = await api.streamApp(c, n, d, signal);
        if (!signal.aborted) app = a;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  // What is on screen is the application asked for, never the one before it.
  const here = $derived(app && app.name === name ? app : null);
  // The reading that followed failed: the last one stays drawn, grey, with nothing green and no gesture.
  const lost = $derived(!!here && (poll.status === 'failed' || poll.status === 'nodata' || poll.status === 'waiting'));
  const lostText = $derived(lost ? t('sapp.lost', { at: shortTime(here!.at), why: poll.status === 'failed' ? poll.message : t(poll.status === 'nodata' ? 'panel.noData' : 'panel.firstReading') }) : '');

  // The panes of the application (the table of the tree): the health is the opening one, so it needs no `view` in the address.
  const PANES = ['activity', 'summary', 'members'] as const;
  const pane = $derived<(typeof PANES)[number]>(router.query.get('view') === 'members' ? 'members' : router.query.get('view') === 'summary' ? 'summary' : 'activity');
  // `node=` without a pane is an address of when the summary opened the page: it goes there, on the same object.
  $effect(() => {
    const node = router.query.get('node');
    if (node && !router.query.get('view')) router.set({ view: 'summary', lu: node, node: null });
  });
  const paneHref = (v: (typeof PANES)[number]) => keep(`${base}/streams/${enc(name)}`, { view: v === 'activity' ? undefined : v });

  // The state of the page and its strip come from the reading already there (pure functions of `lib/streams.ts`): nothing is read for them.
  const etat = $derived.by(() => {
    if (!here) return undefined;
    const { niveau, why } = streamEtat(here, staleSinceOf(here) !== undefined);
    // Nothing is advised at a past date; an old reading says only that it is old, whatever else is wrong.
    const conseils =
      at !== undefined
        ? []
        : lost
          ? [{ texte: lostText, texteTestid: 'stream-advice-stale' }]
        : staleSinceOf(here) !== undefined
          ? [{ texte: t('streams.state.stale', { at: shortTime(here.at), d: duration((here.now_ms ?? here.at) - here.at) }), texteTestid: 'stream-advice-stale' }]
          : here.computing || !here.findings
            ? []
            : [{ texte: '', suite: advised }];
    // The pill says the verdict of the figures, the advices stay those of the state.
    const v = top!.verdict;
    // How the application was recognised and the state of its consumer group are said in the bubble of the pill.
    const bulle = `${v.nom}. ${t('sapp.pill.group', { state: here.state })} ${recognised}`;
    return { niveau: v.niveau === 'note' ? ('mute' as const) : v.niveau, texte: v.nom, bulle, conseils };
  });
  let innerWidth = $state(1440);
  const recognised = $derived(!here ? '' : here.confidence === 'certain' ? t('sapp.pill.certain') : t('streams.probable', { basis: t(`streams.basis.${here.basis}` as Key) }));
  let noteHost = $state<HTMLElement>();
  const photo = () => screenPhoto(cluster, `/streams/${enc(name)}`, name, here!.at, top!.verdict, top!.items);
  const passOld = $derived(here && at === undefined ? passOldSince(here) : undefined);
  const stale = $derived(!!here && (lost || staleSinceOf(here) !== undefined || passOld !== undefined));
  const top = $derived(here ? topline({ app: here, stale, narrow: innerWidth < 1400, words: { t, tn } }) : null);
  /** The pane that explains each figure. */
  const EXPLAINED: Record<string, (typeof PANES)[number]> = { instances: 'members', lag: 'activity', kept: 'members', restore: 'members', subs: 'summary' };
  const figures = $derived((top?.items ?? []).map((i) => ({ ...i, href: i.id === 'kept' || i.id === 'restore' ? keep(`${base}/streams/${enc(name)}`, { view: 'members', by: 'state' }) : paneHref(EXPLAINED[i.id]) })));

  // What the column on the right shows lives in the address (`lu=<kind>:<key>`); `node=` of an older address is still read.
  const picked = $derived(router.query.get('lu') ?? router.query.get('node'));
  const chosen = $derived(here ? (parse(picked) ?? byDefault(here, pane)) : null);
  // The drawing cannot be narrowed to one of its objects: a second click does nothing.
  const gestures = again({ narrow: () => null, widen: () => null });
  const pick = (kind: StreamNodeKind, id: string) => {
    if (router.query.get('lu') !== `${kind}:${id}`) router.set({ lu: `${kind}:${id}`, node: null }, false);
  };

  // The file is the table of the tab that is open.
  const exportRows = () => (sheet?.rows ?? []).map((r) => Object.fromEntries(sheet!.columns.map((c, i) => [c.id, r.cells[i].sort === null ? null : r.cells[i].text])));
  const exportTable = (format: Format, when: number) => snapshotJob({ cluster, view: `streams-${name}`, at: at ?? when, filters: { app: name, table: tableId }, format: format === 'json' ? 'json' : 'csv', items: exportRows });

  // The two axes of the members, each with its answer on its tag.
  const by = $derived(router.query.get('by') === 'state' ? 'state' : 'presence');
  const memberAxes = $derived.by(() => {
    const n = here?.instances?.items?.length;
    const total = here?.kept_state?.total;
    return [
      { value: 'presence', text: t('sapp.members.presence'), tag: n === undefined ? undefined : t('sapp.members.of', { n, m: Math.max(n, here!.instances!.before.count) }) },
      { value: 'state', text: t('sapp.members.state'), tag: total === null || total === undefined ? undefined : bytes(total) },
    ];
  });
  // The curves are those of the window of the time band.
  const win = $derived(windowMs(router.query.get('win')));
  const period = $derived(spanWords(win / 1000));
  const span = $derived((['1h', '6h', '24h', '7d', '15d'].includes(router.query.get('win') ?? '') ? router.query.get('win') : '7d') as StreamPeriod);
  // The two views of every tab, and the table of the one that is open.
  // The testids are written here for the guard of the identifiers: stream-view-draw, stream-view-table.
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'stream-view-draw' },
    { forme: 'table' as const, id: 'table', testid: 'stream-view-table' },
  ];
  const as = $derived(router.query.get('as') === 'table' ? 'table' : 'draw');
  const onvue = (v: string) => router.set({ as: v === 'table' ? 'table' : null });
  const tableId = $derived(pane === 'summary' ? ('steps' as const) : pane === 'members' ? ('instances' as const) : ('health' as const));
  const sheet = $derived(here ? sheetOf(here, tableId, { t, tn }, at !== undefined) : null);
</script>

<svelte:window bind:innerWidth onkeydown={gestures.escape} />

{#snippet title()}
  <h1 data-testid="stream-name" use:tip={here?.confidence === 'probable' ? recognised : undefined}><Icon name="flows" size={20} /> {here?.name ?? name}</h1>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`streams.pane.${v}` as Key), href: paneHref(v), testid: `stream-tab-${v}` }))} courant={pane} />
{/snippet}

{#snippet advised()}
  {#if here}
    {@const why = streamEtat(here, false).why}
    <div data-testid={why === 'stopped' ? 'stream-advice-stopped' : why === 'anomaly' ? 'stream-advice-anomaly' : why === 'rising' ? 'stream-advice-rising' : 'stream-advice'}>
      {#each todo(here, { t, tn }) as p, i (i)}
        <p class="advice">{#each p.parts as s, j (j)}{#if s.strong}<b>{s.text}</b>{:else}{s.text}{/if}{/each}</p>
        {#if p.group}<See href={keep(`${base}/g/${enc(p.group)}`)} name={p.group} testid="stream-advice-anomaly-group" />{/if}
        {#if p.rights}<See href={keep(`${base}/security`, { tab: 'acls', type: 'topic', name: p.rights, match: 'resource' })} testid="stream-advice-rights" />{/if}
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet table()}
  <Card testid="stream-table-card"><Table sheet={sheet!} id={tableId} /></Card>
{/snippet}

{#snippet column()}
  {#if here}
    {#if chosen}<Detail app={here} choice={chosen} {cluster} {base} {keep} past={at !== undefined || lost} />{/if}
    <Around {cluster} target={{ kind: 'app', name, group: { name, late: here.behind_ms ?? undefined, lag: here.lag_known ? here.lag : undefined } }} {keep} {at} titled testids={{ groupsTestid: 'stream-group', membersTestid: 'stream-machines', flowTestid: 'stream-flow-physical' }} />
  {/if}
{/snippet}

{#snippet foot()}
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'group', name }} {photo} host={noteHost} />{/if}
  <ExportButton {cluster} view="streams" title={t('export.title.list')} {at} filters={{ app: name, table: tableId }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportTable} what={t('export.what.streams')} />
{/snippet}

<Screen id={screenId} {fil} etat={poll.status === 'notfound' ? absentState(keep(`${base}/streams`)) : etat} tient={!!here && pane === 'activity' && as !== 'table'} conseilsEnTete titre={title} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !here) ? undefined : panes} droite={here ? column : undefined} pied={here ? foot : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound'}
  <Absent testid="stream-unknown" live={t('absent.stream', { name })} past={t('streams.unknown', { name })} list={keep(`${base}/streams`)} />
{:else if poll.status === 'nodata' && !here}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed' && !here}
  <div class="state panel" data-testid="stream-error"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !here}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <div bind:this={noteHost} data-testid="note-host"></div>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="stack" onclick={(e) => (e.target as Element).closest('svg.draw') && gestures.outside(e)}>
  <Indicators items={figures} verdict={top!.verdict} testid="stream-indicators" />

  {#if lost}
    <div class="banner warn" data-testid="stream-read-lost">{lostText} <button type="button" data-testid="stream-retry" onclick={() => poll.reload()}>{t('sapp.retry')}</button></div>
  {/if}

  {#if staleSinceOf(here) !== undefined}
    <div class="banner warn" data-testid="streams-state-stale">{t('streams.state.stale', { at: shortTime(here.at), d: duration((here.now_ms ?? here.at) - here.at) })}</div>
  {/if}
  {#if passOld !== undefined}
    <div class="banner warn" data-testid="stream-pass-old">{t('streams.pass.old', { at: shortTime(passOld) })}</div>
  {/if}
  {#if pane === 'summary'}
  <ChoiceLine name="stream-summary" question={t('sapp.views.question.summary')} vues={views} vue={as} {onvue} />
  <div class:stale>
  {#if as === 'table'}
    {@render table()}
  {:else if here.subtopologies.length <= STEPS_FROM}
    <Topology app={here} period={span} selected={picked} onpick={pick} />
  {:else}
    <Steps app={here} selected={picked} onpick={pick} />
  {/if}
  </div>
  {:else if pane === 'members'}
  <ChoiceLine name="stream-members" question={t('sapp.members.question')} axes={memberAxes} axe={by} onaxe={(v) => router.set({ by: v === 'state' ? 'state' : null })} vues={views} vue={as} {onvue} />
  <div class:stale>
    {#if as === 'table'}
      {@render table()}
    {:else if by === 'state'}
      <Kept app={here} />
    {:else}
      <Presence app={here} period={span} past={at !== undefined} />
    {/if}
  </div>
  {:else}
  <ChoiceLine name="stream-activity" question={t('sapp.views.question.health')} vues={views} vue={as} {onvue} />
  <div class:stale>
  {#if as === 'table'}
    {@render table()}
  {:else}
    <Legend testid="stream-health" items={[...(here.stores.length && !here.lives?.some((l) => l.status === 'unknown') ? ['store' as const] : []), ...(here.repartitions.length ? ['rep' as const] : []), ...(here.lives?.some((l) => l.status === 'idle') ? ['idle' as const] : []), 'scale']}>
      <Tiles app={here} />
      <Life app={here} period={span} past={at !== undefined} {base} {keep} />
    </Legend>
  {/if}
  </div>
  {/if}
  </div>
{/if}
</Screen>

<style>
  /* The last reading, no more: greyed, still readable. */
  .stale {
    opacity: 0.6;
    filter: grayscale(0.85);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .stack {
    display: grid;
    gap: var(--s2);
    grid-template-columns: minmax(0, 1fr);
  }
  /* A screen that holds in the window: the card of the drawing takes what is left and scrolls inside. */
  @media (min-width: 1101px) and (min-height: 700px) {
    :global(.screen.tient) .stack,
    :global(.screen.tient) .stack > :last-child {
      display: flex;
      flex-direction: column;
      min-height: 0;
    }
    :global(.screen.tient) .stack > :global(*) {
      flex: none;
    }
    :global(.screen.tient) .stack > :last-child {
      flex: 0 1 auto;
    }
  }
  .advice {
    margin: 0 0 var(--s2);
  }
  h1 {
    overflow-wrap: anywhere;
  }
</style>
