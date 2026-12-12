<script lang="ts">
  // The Résumé of a topic (provisional, lot D): the six indicators and the line of facts, the connectors, the catalogue card and the
  // groups that read it. Nothing is kept here: the page gives the topic, the date and the window, and takes back what the card saves.
  import ConnectorMentions from '../../components/ConnectorMentions.svelte';
  import Deviation from '../../components/Deviation.svelte';
  import Info from '../../components/Info.svelte';
  import Rate from '../../components/Rate.svelte';
  import CriticalMark from '../../components/CriticalMark.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import FlowPanel from '../../components/FlowPanel.svelte';
  import Spark from '../../components/Spark.svelte';
  import TeamBadge from '../../components/TeamBadge.svelte';
  import TopicProfile from '../../components/TopicProfile.svelte';
  import StatePill from '../../components/frame/StatePill.svelte';
  import TimeStrip from '../../components/TimeStrip.svelte';
  import TopicFlow from '../../components/topics/TopicFlow.svelte';
  import TopicCatalog from '../../components/TopicCatalog.svelte';
  import VolumeBytes from '../../components/VolumeBytes.svelte';
  import type { Flow, FlowNode, TopicDetail, TopicTimeline } from '../../lib/api';
  import { groupsOf, nodeFacts, rateWords, type RateWindow } from '../../lib/flow';
  import { bytes, num, rate } from '../../lib/format';
  import type { Niveau } from '../../lib/frame.svelte';
  import { panelOf, topicFlowColumns, type TopicFlowNode } from '../../lib/topics/flow';
  import { t, tn } from '../../lib/i18n';
  import { lastWriteFull } from '../../lib/lastWrite';
  import { enc } from '../../lib/router.svelte';
  import { approxCount, headline, oneCopy } from '../../lib/retentionEffective';
  import { topicVolume } from '../../lib/volume';

  let {
    topic,
    cluster,
    base,
    name,
    at,
    win,
    editable,
    keep,
    produced,
    producedOver,
    read,
    readOver,
    readers,
    flow,
    timeline,
    alerts,
    mute,
    oncritical,
    onsaved,
  }: {
    topic: TopicDetail;
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    /** The period chosen in the band, null when none. */
    win: string | null;
    editable: boolean;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    produced: number | undefined;
    producedOver: RateWindow;
    read: { n: number; groups: number } | null;
    readOver: RateWindow;
    readers: FlowNode[];
    /** The flow of the topic (`api.flow` with `topic`), null while unknown or when it failed. */
    flow: Flow | null;
    /** The partitions on the axis of time of the band; null while it is read. */
    timeline: TopicTimeline | null;
    /** The alerts under way that name the topic; undefined while unknown. */
    alerts: number | undefined;
    /** Set when the source is silent (the poll failed with a reading in hand): the time of the reading the page shows. */
    mute?: { since: string };
    oncritical: (critical: boolean) => void;
    onsaved: (e: { description: string; tags: string[] }) => void;
  } = $props();

  const s = $derived(topic.summary);
  const oneCopyBytes = $derived(oneCopy(topic.retention, s.bytes, s.replication));
  const headRetention = $derived(at === undefined && (topic.retention || s.policy) ? headline(topic.retention, s.policy) : null);
  // The lag of the groups, added up; absent when no group reads it or none is measured.
  const lag = $derived(readers.some((g) => g.lag !== undefined) ? readers.reduce((a, g) => a + (g.lag ?? 0), 0) : undefined);
  const cols = $derived(topicFlowColumns(flow));
  let picked = $state<string | null>(null);
  const chosen = $derived(cols && picked ? ([...cols.producers, ...cols.middle, ...cols.groups].find((n) => n.id === picked) ?? null) : null);
  const panel = $derived(
    chosen && cols ? panelOf(chosen, cols, { href: (path, extra) => keep(`${base}${path}`, extra), t: (k, v) => t(k as never, v), rate, lag: (n) => tn('flow.lag', n) }) : null,
  );
  // The marks of the six indicators (b27): a level (shape and word) on each, and for the rate produced the curve and the direction, read from the
  // series the page already holds (the partitions on the axis of time, added up by column). A silent source marks them all « sans état ».
  const total = $derived.by<(number | null)[]>(() => {
    const items = timeline?.items ?? [];
    const step = timeline?.step ?? 0;
    const n = Math.max(0, ...items.map((i) => i.produced.length));
    if (!n || !step) return [];
    // A value under zero is a partition not read at that point: it is left out, and a point no partition read is absent.
    return Array.from({ length: n }, (_, k) => {
      const seen = items.map((i) => i.produced[k]).filter((v): v is number => v !== undefined && v >= 0);
      return seen.length ? seen.reduce((a, b) => a + b, 0) / step : null;
    });
  });
  // Direction: the second half of the period against the first, a gap under a tenth of the larger one is « stable »; only the points present count.
  const trend = $derived.by<'up' | 'down' | 'flat' | undefined>(() => {
    if (total.length < 4) return undefined;
    const h = Math.floor(total.length / 2);
    const mean = (xs: (number | null)[]) => {
      const v = xs.filter((x): x is number => x !== null);
      return v.length ? v.reduce((a, b) => a + b, 0) / v.length : undefined;
    };
    const [a, b] = [mean(total.slice(0, h)), mean(total.slice(total.length - h))];
    if (a === undefined || b === undefined) return undefined;
    return Math.abs(b - a) <= Math.max(a, b) * 0.1 ? 'flat' : b > a ? 'up' : 'down';
  });
  const ARROW = { up: '↑', down: '↓', flat: '→' };
  const worst = (xs: (string | undefined)[]): Niveau => (xs.includes('bad') ? 'bad' : xs.includes('warn') ? 'warn' : 'ok');
  const level = (n: Niveau): Niveau => (mute ? 'mute' : n);
  // The indicators that evaluate nothing carry no level: only a silent source marks them « sans état ».
  const unrated = $derived<Niveau | undefined>(mute ? 'mute' : undefined);
  const lvPartitions = $derived(level(s.under_min_isr > 0 || s.offline > 0 ? 'bad' : s.under_replicated > 0 ? 'warn' : 'ok'));
  const lvReaders = $derived(level(worst(readers.map((g) => g.state))));
  const lines = $derived(timeline?.items.length ?? 0);
  const trouble = $derived(
    [
      s.under_replicated > 0 ? `${num(s.under_replicated)} ${t('panel.underReplicated')}` : '',
      s.under_min_isr > 0 ? `${num(s.under_min_isr)} ${t('panel.underMin')}` : '',
      s.offline > 0 ? `${num(s.offline)} ${t('panel.offline')}` : '',
    ].filter(Boolean),
  );
</script>

<div class="shortcuts" data-testid="topic-shortcuts">
  {#if s.team}<TeamBadge team={s.team} href={keep(`${base}/org`, { tab: 'topics', team: s.team })} testid="topic-team" go />{/if}
  <CriticalMark {cluster} kind="topic" {name} critical={s.critical === true} {editable} onchanged={oncritical} />
  <span class="spacer"></span>
  <a data-go class="act" href={keep(`${base}/flow`, { topic: s.name })} data-testid="topic-flow"><CurveIcon name="flow" size={16} testid="topic-flow-picto" /> {t('donnees.topic.go.flow')} ↗</a>
  <a data-go class="act" href={keep(base)} data-testid="topic-brokers"><CurveIcon name="overview" size={16} testid="topic-brokers-picto" /> {t('donnees.topic.go.brokers')} ↗</a>
  {#if alerts !== undefined}<a data-go class="act" href={keep(`${base}/alerts`)} data-testid="topic-alerts"><CurveIcon name="bell" size={16} testid="topic-alerts-picto" /> {t('donnees.topic.go.alerts', { n: num(alerts) })} ↗</a>{/if}
</div>

{#snippet shape(n: Niveau)}
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    {#if n === 'ok'}
      <circle cx="6" cy="6" r="5" fill="currentColor" />
    {:else if n === 'warn'}
      <path d="M6 1 L11 11 H1 Z" fill="currentColor" />
    {:else if n === 'bad'}
      <rect x="1" y="1" width="10" height="10" fill="currentColor" />
    {:else}
      <circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
    {/if}
  </svg>
{/snippet}

{#snippet goTo(pane: string, id: string)}
  <a class="figgo" href={keep(`${base}/t/${enc(name)}`, { tab: pane })} aria-label={t(`topic.tab.${pane}` as never)} title={t(`topic.tab.${pane}` as never)} data-testid="topic-go-{id}">↗</a>
{/snippet}

{#snippet markOf(id: string, n: Niveau | undefined, curve = false)}
  <span class="mark {n ?? ''}" data-testid="topic-mark-{id}" data-niveau={n}>
    {#if n}{@render shape(n)}<span>{t(`frame.state.${n}`)}</span>{/if}
    {#if curve && timeline && total.filter((v) => v !== null).length > 1}
      <Spark cells={total} from={timeline.from / 1000} step={timeline.step} w={72} testid="topic-produced-spark" />
    {/if}
    {#if curve && trend}<span class="trend" data-testid="topic-produced-trend" role="img" aria-label={t(`frame.trend.${trend}`)}>{ARROW[trend]} {t(`frame.trend.${trend}`)}</span>{/if}
  </span>
{/snippet}

<div class="panel strip" data-testid="topic-indicators">
  <div class="figure" class:warn={s.under_replicated > 0} class:bad={s.under_min_isr > 0 || s.offline > 0} data-testid="topic-partitions-figure">
    <b>{num(s.partitions)}</b>
    <span>{t('col.partitions')} · {t('donnees.topic.sum.factor', { r: num(s.replication), m: num(s.min_isr) })}{trouble.length ? ` · ${trouble.join(' · ')}` : ''}</span>
    {@render markOf('partitions', lvPartitions)}
    {@render goTo('partitions', 'partitions')}
  </div>
  {#if produced !== undefined}<div class="figure" data-testid="topic-produced"><b>{rateWords(produced)}</b>{#if at === undefined && s.rate !== undefined}<Deviation figure={s.usual?.rate} unit="rate" head /><span class="two"><VolumeBytes said={topicVolume(s)} /></span>{/if}<span><Rate gesture="produced" text={t('topic.rate')} over={producedOver} say /></span>{@render markOf('produced', unrated, true)}{@render goTo('messages', 'produced')}</div>{/if}
  {#if read}<div class="figure" data-testid="topic-read"><b>{rateWords(read.n)}</b><span><Rate gesture="read" text={t('topic.readBy', { groups: tn('flow.groupCount', read.groups) })} over={readOver} say /></span>{@render markOf('read', lvReaders)}{@render goTo('consumers', 'read')}</div>{/if}
  {#if at !== undefined}
    <div class="figure past" data-testid="topic-head-live"><b>{t('reteff.liveShort')}</b><span>{t('reteff.head.live')}</span>{@render markOf('live', unrated)}</div>
  {:else}
    {#if s.messages_approx !== undefined}
      <div class="figure" data-testid="topic-kept"><b>{approxCount(s.messages_approx)}</b><span>{t('reteff.head.kept')}<Info text={s.policy?.includes('compact') ? t('reteff.head.keptCompacted') : t('reteff.head.keptHelp')} /></span>{@render markOf('kept', unrated)}{@render goTo('messages', 'kept')}</div>
    {/if}
    {#if oneCopyBytes !== undefined}
      <div class="figure" data-testid="topic-copy-size"><b>{bytes(oneCopyBytes)}</b><span>{t('reteff.head.size', { disk: bytes(s.bytes) })}</span>{@render markOf('size', unrated)}{@render goTo('partitions', 'size')}</div>
    {/if}
  {/if}
  {#if lag !== undefined}<div class="figure" data-testid="topic-lag"><b>{num(lag)}</b><span>{t('consumers.lag')}</span>{@render markOf('lag', lvReaders)}{@render goTo('consumers', 'lag')}</div>{/if}
</div>

{#if mute}
  <p class="mute" data-testid="topic-mute-note"><StatePill niveau="mute" texte={t('donnees.topics.state.mute')} testid="topic-mute-pill" /> {t('topic.advice.mute', { since: mute.since })}</p>
{/if}

<div class="columns solo">
  <section class="panel zone" aria-label={t('donnees.flow.label')} data-testid="topic-flow-block">
    <header><h2>{t('donnees.flow.label')}</h2>{#if win}<span class="muted" data-testid="topic-flow-instant">{t('donnees.flow.instant')}</span>{/if}</header>
    {#if cols}
      <div class="slot" class:open={!!panel}>
        <TopicFlow {cols} {base} bind:picked />
        {#if panel && flow}
          <FlowPanel
            node={panel.node}
            title={panel.title}
            live={flow.live}
            at={flow.at}
            zoom={panel.zoom}
            exits={panel.exits}
            curves={panel.curves}
            left={0}
            top={8}
            onclose={() => (picked = null)}
          />
        {/if}
      </div>
    {/if}
    <aside class="readers" aria-label={t('topic.readers')} data-testid="topic-readers">
      <h3>{t('topic.readers')}</h3>
      {#each readers as g (g.id)}
        {@const facts = nodeFacts(g, 'group')}
        <a class="reader {g.state ?? 'none'}" href={keep(`${base}/g/${enc(g.name)}`)} data-testid={`topic-reader-${g.name}`} data-state={g.state ?? 'none'}>
          <i class="dot"></i>
          <span class="who">
            <span class="name">{g.name}</span>
            <span class="facts"><Rate gesture="read" n={g.rate} groups={groupsOf(g, 'group')} over={readOver} />{facts ? ` · ${facts}` : ''}</span>
          </span>
        </a>
      {:else}
        {#each topic.groups ?? [] as g (g)}
          <a class="reader none" href={keep(`${base}/g/${enc(g)}`)}><i class="dot"></i><span class="who"><span class="name">{g}</span></span></a>
        {:else}
          <p class="muted nobody">{t('topic.noReader')}</p>
        {/each}
      {/each}
    </aside>
  </section>
</div>

<div class="columns duo">
  <section class="panel zone" aria-label={t('log.title')} data-testid="topic-log-block">
    <header>
      <h2>{t('log.title')}</h2>
{#if at === undefined}
  <div class="sub" data-testid="topic-facts">
    {#if headRetention}
      <div class="figure" class:bad={headRetention.bad} data-testid="topic-retention"><b>{headRetention.value}</b><span>{headRetention.label}</span></div>
    {/if}
    <div class="figure" data-testid="topic-last-message"><b>{lastWriteFull(s, topic.offsets_at ?? topic.at ?? Date.now())}</b><span>{t('reteff.head.last')}</span></div>
  </div>
{/if}

    </header>
    {#if timeline}
      <TimeStrip tl={timeline} commits={new Map()} colours={new Map()} stateOf={() => undefined} lags={new Map()} aggregate={lines > 12} canRead={false} />
    {:else}
      <p class="muted">{t('common.loading')}</p>
    {/if}
  </section>

  <section class="panel zone" class:fixed={at !== undefined || win !== null} data-fixed={at !== undefined || win !== null} aria-label={t('donnees.profile7.title')} data-testid="topic-profile-block">
    <header>
      <h2>{t('donnees.profile7.title')}</h2>
      <span class="muted" data-testid="topic-profile-fixed">{t('donnees.profile7.fixed')}</span>
    </header>
    <TopicProfile {cluster} {name} at={undefined} win="7d" retention={topic.retention} meanSize={s.mean_size} />
  </section>
</div>

{#if s.declared_by}
  <p class="declared small" data-testid="topic-declared-by" data-connect={s.declared_by}>
    <a href={keep(`${base}/connect`, { connect: s.declared_by })} data-testid="topic-declared-by-link"><CurveIcon name="plug" size={14} /> {t('connect.declared.topic', { connect: s.declared_by })} ↗</a>
  </p>
{/if}
<ConnectorMentions {cluster} {base} topic={name} />

{#if (editable && at === undefined) || s.description || s.tags?.length}
  <TopicCatalog
    {cluster}
    topic={name}
    description={s.description ?? ''}
    tags={s.tags ?? []}
    editable={editable && at === undefined}
    tagHref={(tag) => keep(`${base}/org`, { tab: 'topics', tag })}
    {onsaved}
  />
{/if}

<style>
  .shortcuts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  .spacer {
    flex: 1;
  }
  .figgo {
    text-decoration: none;
    font-size: var(--t3);
    margin-left: var(--s1);
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s5);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s3);
  }
  .figure.past b {
    font-size: var(--t3);
    font-weight: 400;
    color: var(--muted);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  .figure.bad b {
    color: var(--bad-ink);
  }
  /* The bytes/s under the messages/s: a second line, as large as the figure of a list. */
  .figure .two :global(.vol) {
    color: var(--text);
    font-size: var(--t3);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .figure .two :global(.dash) {
    color: var(--muted);
  }
  .mark {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .mark.ok {
    color: var(--ok);
  }
  .mark.warn {
    color: var(--warn);
  }
  .mark.bad {
    color: var(--bad);
  }
  .mark.mute {
    color: var(--muted);
  }
  .mark .trend {
    color: var(--text);
  }
  .mute {
    margin: 0 0 var(--s3);
    font-size: var(--t2);
  }
  .columns.duo {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--s3);
    margin-top: var(--s3);
    align-items: start;
  }
  .columns.solo {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    min-width: 0;
  }
  .fixed {
    opacity: 0.7;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .slot {
    position: relative;
  }
  .slot.open {
    min-height: 24rem;
  }
  .sub {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin-left: auto;
  }
  .readers {
    margin-top: var(--s3);
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .reader {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    padding: var(--s1) var(--s1);
    border-radius: var(--r1);
    color: var(--text);
  }
  .reader:hover {
    background: var(--layer);
    text-decoration: none;
  }
  .dot {
    flex: none;
    width: 0.62rem;
    height: 0.62rem;
    margin-top: var(--s1);
    border-radius: 50%;
    background: var(--role-follower);
  }
  .ok .dot {
    background: var(--ok);
  }
  .warn .dot {
    background: var(--warn);
  }
  .bad .dot {
    background: var(--bad);
  }
  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .name {
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .facts {
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .bad .facts {
    color: var(--bad-ink);
  }
  .warn .facts {
    color: var(--warn-ink);
  }
  .nobody {
    margin: 0;
  }
</style>
