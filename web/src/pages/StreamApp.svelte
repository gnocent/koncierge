<script lang="ts">
  import { streamsStateTone } from '../lib/groupState';
  // One Kafka Streams application, deduced: how sure it is and why, the drawing of its topology
  // (topics read, sub-topologies linked by the repartition topics, stores, topics written), what
  // is wrong (a group that stopped, a repartition read by another group) and what cannot be seen,
  // said in words. At a date, the same page is deduced from what was stored.
  import { untrack, type Snippet } from 'svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Icon from '../components/Icon.svelte';
  import StreamChecks from '../components/StreamChecks.svelte';
  import PresenceStrip from '../components/PresenceStrip.svelte';
  import StreamInstances from '../components/StreamInstances.svelte';
  import StreamNodePanel, { type StreamNodeKind } from '../components/StreamNodePanel.svelte';
  import StreamLife from '../components/StreamLife.svelte';
  import StreamRestore from '../components/StreamRestore.svelte';
  import StreamTopology from '../components/StreamTopology.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { api, type StreamApp } from '../lib/api';
  import { bytes, dateTime, duration, num, shortDate, shortTime } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { spanWords } from '../lib/heat';
  import { enc, router } from '../lib/router.svelte';
  import { lagsInWindow, passOldSince, staleSinceOf, streamBand, streamEtat, structureUnknown } from '../lib/streams';
  import { whyText } from '../lib/streamsWhy';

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

  const poll = new Poll();
  let app = $state.raw<StreamApp | null>(null);

  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    untrack(() => {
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

  // The panes of the application (the table of the tree): the summary is the opening one, so it has no `view` in the address.
  const PANES = ['summary', 'members', 'activity'] as const;
  const pane = $derived<(typeof PANES)[number]>(router.query.get('view') === 'members' ? 'members' : router.query.get('view') === 'activity' ? 'activity' : 'summary');
  const paneHref = (v: (typeof PANES)[number]) => keep(`${base}/streams/${enc(name)}`, { view: v === 'summary' ? undefined : v });

  // The state of the page and its strip come from the reading already there (pure functions of `lib/streams.ts`): nothing is read for them.
  const etat = $derived.by(() => {
    if (!here) return undefined;
    const { niveau, why } = streamEtat(view ?? here, staleSinceOf(here) !== undefined);
    const first = here.anomalies[0];
    const conseils =
      why === 'stopped'
        ? [{ texte: t('streams.stopped'), texteTestid: 'stream-advice-stopped' }]
        : why === 'anomaly'
          ? [{ texte: t('streams.anomaly.banner', { topic: first.topic }), texteTestid: 'stream-advice-anomaly', href: keep(`${base}/g/${enc(first.group)}`), lien: first.group, testid: 'stream-advice-anomaly-group' }]
          : why === 'stale'
            ? [{ texte: t('streams.state.stale', { at: shortTime(here.at), d: duration((here.now_ms ?? here.at) - here.at) }), texteTestid: 'stream-advice-stale' }]
            : why === 'rising'
              ? [{ texte: t('streams.band.rising', { n: rising ?? 0 }), texteTestid: 'stream-advice-rising' }]
              : [];
    return { niveau, texte: t(`streams.etat.${why}` as Key), conseils };
  });
  const band = $derived.by<Indicateur[]>(() => {
    if (!here) return [];
    return streamBand(view ?? here).map((i) => {
      const valeur =
        i.value === null
          ? '?'
          : i.id === 'kept'
            ? `${i.atLeast ? '≥ ' : ''}${bytes(i.value)}`
            : i.id === 'restore'
              ? duration(i.value)
              : `${i.id === 'subs' ? '≥ ' : ''}${num(i.value)}`;
      return { id: i.id, valeur, libelle: t(`streams.band.ind.${i.id}` as Key), niveau: i.niveau, tendance: i.trend, href: paneHref(i.pane), testid: `stream-ind-${i.id}` };
    });
  });

  // The node open in the column on the right lives in the address (`node=<kind>:<key>`); only the summary draws the topology.
  const nodeParam = $derived(router.query.get('node'));
  const chosen = $derived.by(() => {
    const at = nodeParam ? nodeParam.indexOf(':') : -1;
    if (!nodeParam || at < 1 || pane !== 'summary') return null;
    const kind = nodeParam.slice(0, at);
    return kind === 'src' || kind === 'rep' || kind === 'store' || kind === 'out' ? { kind: kind as StreamNodeKind, id: nodeParam.slice(at + 1) } : null;
  });
  const pick = (kind: StreamNodeKind, id: string) => router.set({ node: `${kind}:${id}` });

  let machines = $state(false);
  // The curves are those of the window of the time band, read here: the server serves the hourly points of the 15 days.
  const win = $derived(windowMs(router.query.get('win')));
  const period = $derived(spanWords(win / 1000));
  const view = $derived(here ? { ...here, lags: lagsInWindow(here.lags, win) } : null);
  const rising = $derived(view?.lags?.find((l) => l.rising)?.index);
  const stateTone = streamsStateTone;
  const passOld = $derived(here && at === undefined ? passOldSince(here) : undefined);
  const unknown = $derived(here ? structureUnknown({ subtopologies: here.subtopologies.length, stores: here.stores.length }) : false);
</script>

{#snippet title()}
  <h1 class="mono" data-testid="stream-name"><Icon name="flows" size={20} /> {here?.name ?? name}</h1>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`streams.pane.${v}` as Key), href: paneHref(v), testid: `stream-tab-${v}` }))} courant={pane} />
{/snippet}

{#snippet nodePanel()}
  {#if here && chosen}
    <StreamNodePanel app={view ?? here} kind={chosen.kind} id={chosen.id} {base} {keep} onclose={() => router.set({ node: null })} />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !here) ? undefined : panes} droite={here && chosen ? nodePanel : undefined}>
{@render banners?.()}
{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="stream-unknown">{t('streams.unknown', { name })}</div>
{:else if poll.status === 'nodata' && !here}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed' && !here}
  <div class="state panel" data-testid="stream-error"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !here}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <div class="row head">
    <span class="pill {stateTone(here.state)}" data-testid="stream-state" data-state={here.state}><i></i>{here.state}</span>
    <span class="badge" class:ok={here.confidence === 'certain'} data-testid="stream-confidence" data-confidence={here.confidence}>{t(`streams.conf.${here.confidence}`).toLowerCase()}</span>
    {#if here.anomalies.length}<span class="badge bad" data-testid="stream-anomaly">{t('streams.anomaly')}</span>{/if}
    <span class="spacer"></span>
    <a data-go class="act" href={keep(`${base}/g/${enc(here.name)}`)} data-testid="stream-group"><CurveIcon name="people" size={14} testid="stream-group-icon" /> {t('streams.group')}</a>
    <a data-go class="act" href={keep(`${base}/g/${enc(here.name)}`, { view: 'members', sub: 'machines' })} data-testid="stream-machines"><CurveIcon name="machine" size={14} testid="stream-machines-icon" /> {t('streams.machines')}</a>
    <a data-go class="act" href={keep(`${base}/streams`)} data-testid="stream-back">{t('streams.back')}</a>
  </div>

  <Indicators items={band} testid="stream-indicators" />

  {#if staleSinceOf(here) !== undefined}
    <div class="banner warn" data-testid="streams-state-stale">{t('streams.state.stale', { at: shortTime(here.at), d: duration((here.now_ms ?? here.at) - here.at) })}</div>
  {/if}
  {#if passOld !== undefined}
    <div class="banner warn" data-testid="stream-pass-old">{t('streams.pass.old', { at: shortTime(passOld) })}</div>
  {/if}
  {#if here.confidence === 'probable'}
    <div class="banner info" data-testid="stream-probable">{t('streams.probable', { basis: t(`streams.basis.${here.basis}` as Key) })}</div>
  {/if}
  {#if passOld === undefined && here.members === 0 && here.instances?.known === true}
    <div class="banner bad" data-testid="stream-stopped"><b>{t('streams.stopped')}</b>{#if here.lag_known && here.lag > 0}{' '}<span>{t('streams.stopped.lag', { lag: num(here.lag) })}</span>{/if}</div>
  {/if}
  {#each here.anomalies as a (a.topic + a.group)}
    <div class="banner bad" data-testid="stream-anomaly-banner" data-group={a.group}>
      <b>{t('streams.anomaly.banner', { topic: a.topic })}</b>
      <a class="mono" href={keep(`${base}/g/${enc(a.group)}`)} data-testid="stream-anomaly-group">{a.group}</a>
      {t('streams.anomaly.rest', { lag: num(a.lag) })}
    </div>
  {/each}

  {#if pane === 'summary'}
  <StreamTopology app={view ?? here} {period} {base} {keep} selected={nodeParam} onpick={pick} />
  <p class="muted small sub-note" data-testid="stream-fig-sub"><b>{unknown ? '?' : `≥ ${num(here.subtopologies.length)}`}</b> {t('streams.fig.sub')}</p>

  <div class="panel keys small" data-testid="stream-legend">
    <h3>{t('streams.legend')}</h3>
    <p>
      <svg width="46" height="10" aria-hidden="true"><path class="lk" d="M0,5 H46" /></svg>
      {t('streams.legend.certain')}
    </p>
    <p>
      <svg width="46" height="10" aria-hidden="true"><path class="lk sup" d="M0,5 H46" /></svg>
      {t('streams.legend.sup')}
    </p>
    <p>
      <svg width="46" height="14" aria-hidden="true"><rect class="ghost" x="1" y="1" width="44" height="12" rx="3" /></svg>
      {t('streams.legend.ghost')}
    </p>
    <p><span class="mono">≈</span> {t('streams.legend.approx')}</p>
  </div>

  <div class="panel blind small" data-testid="stream-blind">
    <h3>{t('streams.blind.title')}</h3>
    <ul>
      {#each here.blind as code (code)}
        <li data-testid="stream-blind-item" data-code={code}>{t(`streams.blind.${code}` as Key)}</li>
      {/each}
    </ul>
    <p class="muted">{t('streams.blind.foot')}</p>
  </div>
  {:else if pane === 'members'}
  {#if here.instances}
    {@const ins = here.instances}
    {@const bf = ins.before}
    <div class="panel band" data-testid="stream-band">
      <span class:bad={bf.red}>
        {#if !ins.items}
          <b data-testid="stream-band-count" data-unknown="true">{t('streams.band.unknown', { why: whyText(ins.why) })}</b>
        {:else}
          <b data-testid="stream-band-count">{tn('streams.band.count', ins.items.length)}{#if (bf.state === 'dropped' || bf.state === 'absent') && bf.count > 0}{bf.drop_to > 0 ? (bf.state === 'dropped' ? t('streams.band.since', { n: bf.count, at: shortDate(bf.drop_to) }) : t('streams.band.before', { n: bf.count, at: dateTime(bf.drop_to) })) : t('streams.band.beforeUndated', { n: bf.count })}{/if}.</b>
        {/if}
      </span>
      {#if rising !== undefined}<span class="muted" data-testid="stream-band-rising">{t('streams.band.rising', { n: rising })}</span>{/if}
      <span class="spacer"></span>
      <button class="act" aria-expanded={machines} onclick={() => (machines = !machines)} data-testid="stream-band-toggle">{machines ? t('streams.band.hide') : t('streams.band.show')}</button>
    </div>
    {#if machines}<StreamInstances app={here} {base} {keep} />{/if}
  {/if}
  <div class="panel presence-panel"><PresenceStrip presence={here.presence} why={whyText(here.presence_why)} /></div>
  <StreamRestore app={here} {base} {keep} />
  {:else}
  <StreamLife app={here} {base} {keep} />
  <StreamChecks app={here} {cluster} {base} {keep} />
  {/if}
{/if}
</Screen>

<style>
  .presence-panel {
    padding: var(--s4);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .head {
    gap: var(--s2);
    margin: var(--s1) 0 var(--s2);
  }
  .small {
    font-size: var(--t1);
  }
  h1 {
    overflow-wrap: anywhere;
  }
  .badge.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .badge.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .banner.bad {
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    background: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
  .banner.info {
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .band {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    padding: var(--s2) var(--s3);
  }
  .band .bad {
    color: var(--bad-ink);
  }
  .sub-note {
    margin: var(--s1) 0 0;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 500;
    background: var(--layer);
    border: 1px solid var(--border);
  }
  .pill i {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .pill.ok i {
    background: var(--ok);
  }
  .pill.warn i {
    background: var(--warn);
  }
  .pill.bad i {
    background: var(--bad);
  }
  .keys,
  .blind {
    margin-top: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .keys h3,
  .blind h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .keys p {
    margin: var(--s1) 0;
  }
  .keys svg {
    vertical-align: middle;
  }
  .lk {
    fill: none;
    stroke: var(--muted);
    stroke-opacity: 0.6;
    stroke-width: 3;
  }
  .lk.sup {
    stroke-dasharray: 2 6;
    stroke-linecap: round;
  }
  .ghost {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 5 4;
  }
  .blind ul {
    margin: var(--s1) 0 var(--s1);
    padding-left: var(--s4);
  }
  .blind li {
    margin: var(--s1) 0;
  }
</style>
