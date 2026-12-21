<script lang="ts">
  // The groups that read a topic, what is wrong first: what each reads of it,
  // how far behind in messages and in time, its state and its members. A name
  // leads to the reading of this topic by that group, under the group. A filter
  // narrows a long list; past 200 rows, the worst only.
  import { untrack } from 'svelte';
  import { api, type FlowNode, type GroupRow, type TopicReader } from '../lib/api';
  import { behindWords, producedWords, readWords, windowHelp, type RateWindow } from '../lib/flow';
  import { catchView } from '../lib/catchup';
  import { stateTip, stateWord as kafkaState } from '../lib/groupStateText';
  import { lagClass } from '../lib/lagtrend';
  import LagTrendCell from './LagTrendCell.svelte';
  import { duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { isStopped } from '../lib/lag';
  import { lagSeconds, readRef, type ReadRef } from '../lib/lagtime';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import { crossing, enc, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import CurveIcon from './CurveIcon.svelte';
  import Indicators, { type Indicateur } from './frame/Indicators.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';
  import Spark from './Spark.svelte';
  import type { Niveau } from '../lib/frame.svelte';
  import MiniFlow, { type MiniLink, type MiniNode } from './MiniFlow.svelte';
  import Rate from './Rate.svelte';

  let {
    cluster,
    name,
    at,
    win,
    keep,
    producers,
    produced,
    onalign,
  }: {
    cluster: string;
    name: string;
    at: number | undefined;
    /** The period of the band: the mean read rate of a group over it converts its lag into time when it has no usual. */
    win?: string | null;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The producers of the topic, as the flow counts them. */
    producers?: FlowNode;
    /** What is produced into it, in msg/s. */
    produced?: number;
    /** Opens the alignment of the groups of the topic; by default, the action of the bar of the topic. */
    onalign?: () => void;
  } = $props();

  // The groups of the flow beside the list: past this many, the most read.
  const FLOW_GROUPS = 16;

  const ROWS = 200;
  // Past this many groups, a filter.
  const FILTER = 8;

  const poll = new Poll();
  let readers = $state.raw<TopicReader[] | null>(null);
  let q = $state('');
  // What converts a lag into a delay: the usual of the group (live, from the list of the groups) and what it read of the topic on average
  // over the period (the commits of the pair, cut in the columns of the period). Either may be missing: the delay is then « — ».
  let usuals = $state.raw(new Map<string, GroupRow>());
  let means = $state.raw(new Map<string, number>());
  // The lag of each pair over the columns of the period, for the micro-curve of its line.
  let lagGrid = $state.raw<{ from: number; step: number; cells: Map<string, (number | null)[]> } | null>(null);

  $effect(() => {
    const [c, n, d, w] = [cluster, name, at, win ?? null];
    untrack(() => {
      poll.start(async (signal) => {
        const r = await api.topicGroups(c, n, d, signal);
        if (signal.aborted) return;
        readers = r;
        const { cols, step } = periodColumns(w);
        const to = d ?? Date.now();
        const keys = r.slice(0, 200).map((g) => `${g.group}|${n}`);
        const [list, grid, lags] = await Promise.all([
          api.groups(c, { topic: n, limit: 200, offset: 0, at: d }, signal).catch(() => null),
          keys.length ? api.grid(c, 'group_commit', { keys }, to - cols * step * 1000, to, cols, d, signal).catch(() => null) : null,
          keys.length ? api.grid(c, 'group_lag', { keys }, to - cols * step * 1000, to, cols, d, signal).catch(() => null) : null,
        ]);
        if (signal.aborted) return;
        lagGrid = lags ? { from: lags.from, step: lags.step, cells: new Map(lags.rows.map((row) => [row.key.slice(0, row.key.lastIndexOf('|')), row.cells])) } : null;
        usuals = new Map((list?.items ?? []).map((g) => [g.name, g]));
        means = new Map(
          (grid?.rows ?? []).flatMap((row) => {
            const v = row.cells.filter((x): x is number => x !== null);
            return v.length ? [[row.key.slice(0, row.key.lastIndexOf('|')), v.reduce((a, b) => a + b, 0) / v.length] as const] : [];
          }),
        );
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // What what they read is computed over: the window of the flow live, the slices of 5 minutes at a date.
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');

  // The flow (the drawing, then a line a group) or the table, in the address (`view=table`).
  const view = $derived(router.query.get('view') === 'table' ? 'table' : 'flow');
  const views = $derived([
    { id: 'flow', titre: t('donnees.cons.view.flow'), picto: 'flow' as const, testid: 'consumers-view-flow' },
    { id: 'table', titre: t('donnees.cons.view.table'), picto: 'configuration' as const, testid: 'consumers-view-table' },
  ]);
  const showView = (id: string) => router.set({ view: id === 'flow' ? null : id });
  const base = $derived(`/c/${enc(cluster)}`);
  const here = (extra?: Record<string, string | undefined>) => keep(`${base}/t/${enc(name)}`, { tab: 'consumers', ...extra });

  const found = $derived((readers ?? []).filter((g) => !q || g.group.toLowerCase().includes(q.toLowerCase())));

  /** What its state means here, in the words of the strip of the log. */
  function stateWord(g: TopicReader): string {
    if (!g.health) return t('consumers.noPosition');
    if (isStopped(g) && (g.lag ?? 0) > 0) return t('log.state.stopped');
    return t(g.health === 'ok' ? 'log.state.ok' : 'log.state.late');
  }

  // Groups that read the topic from different places: the advice to align them (the gesture is the one of the bar of the topic).
  const diverge = $derived.by(() => {
    const lags = new Set((readers ?? []).filter((g) => g.lag !== undefined).map((g) => g.lag));
    return (readers?.length ?? 0) > 1 && lags.size > 1;
  });

  // The flow of the topic in three steps: who writes, the topic, who reads (the filter narrows it as it narrows the lines).
  const flow = $derived.by(() => {
    const list = [...found].sort((a, b) => b.rate - a.rate);
    if (!list.length) return null;
    const top = list.slice(0, FLOW_GROUPS);
    const rest = list.slice(FLOW_GROUPS);
    const into = produced ?? 0;
    const nodes: MiniNode[] = [
      {
        id: 'producers',
        col: 0,
        label: !producers || producers.uncounted ? t('flow.producersUncounted') : tn('flow.producers', producers.count),
        facts: producedWords(into),
        rate: into,
        href: keep(`/c/${enc(cluster)}/flow`, { topic: name }),
      },
      { id: 'topic', col: 1, label: name, facts: producedWords(into), rate: into },
      ...top.map(
        (g): MiniNode => ({ id: `g:${g.group}`, col: 2, label: g.group, facts: readWords(g.rate), rate: g.rate, state: g.health === 'ok' ? '' : g.health, href: keep(crossing(cluster, g.group, name)) }),
      ),
    ];
    const links: MiniLink[] = [
      { source: 'producers', target: 'topic', rate: into, gesture: 'produced' },
      ...top.map((g): MiniLink => ({ source: 'topic', target: `g:${g.group}`, rate: g.rate, gesture: 'read', state: g.health === 'ok' ? '' : g.health })),
    ];
    if (rest.length) {
      const r = rest.reduce((s, g) => s + g.rate, 0);
      nodes.push({ id: 'others', col: 2, label: t('flow.othersGroups', { n: num(rest.length) }), facts: readWords(r), rate: r });
      links.push({ source: 'topic', target: 'others', rate: r, gesture: 'read' });
    }
    return { nodes, links };
  });

  // The strip: what the groups that read the topic are, together.
  const band = $derived.by<Indicateur[] | null>(() => {
    const r = readers;
    if (!r?.length) return null;
    const lags = r.filter((g) => g.lag !== undefined);
    const total = lags.reduce((s, g) => s + (g.lag ?? 0), 0);
    const worst = lags.reduce<TopicReader | null>((m, g) => (!m || (g.lag ?? 0) > (m.lag ?? 0) ? g : m), null);
    const level: Niveau | undefined = !lags.length ? undefined : r.some((g) => g.health === 'bad') ? 'bad' : r.some((g) => g.health === 'warn') ? 'warn' : 'ok';
    const known = r.filter((g) => g.catchup);
    const never = known.filter((g) => g.catchup?.state === 'never').length;
    const rate = r.reduce((s, g) => s + g.rate, 0);
    return [
      { id: 'groups', valeur: num(r.length), libelle: t('donnees.cons.ind.groups'), href: here(), testid: 'consumers-ind-groups' },
      { id: 'members', valeur: num(r.reduce((s, g) => s + (g.coordination === 'manual' ? 0 : g.members), 0)), libelle: t('donnees.cons.ind.members'), href: here({ view: 'table' }), testid: 'consumers-ind-members' },
      { id: 'lag', valeur: lags.length ? num(total) : '—', libelle: t('donnees.cons.ind.lag'), niveau: level, href: here({ view: 'table' }), testid: 'consumers-ind-lag' },
      {
        id: 'maxlag',
        valeur: worst ? num(worst.lag ?? 0) : '—',
        libelle: worst && (worst.lag ?? 0) > 0 ? t('donnees.cons.ind.maxLag', { group: worst.group }) : t('donnees.cons.ind.maxLagNone'),
        href: worst ? keep(crossing(cluster, worst.group, name)) : here(),
        testid: 'consumers-ind-maxlag',
      },
      { id: 'catchup', valeur: known.length ? num(never) : '—', libelle: t('donnees.cons.ind.never'), niveau: known.length ? (never > 0 ? 'bad' : 'ok') : undefined, href: here({ view: 'table' }), testid: 'consumers-ind-catchup' },
      { id: 'read', valeur: readWords(rate), libelle: t('donnees.cons.ind.read'), href: keep(`${base}/flow`, { topic: name }), testid: 'consumers-ind-read' },
    ];
  });

  /** What the figure of the catch-up rests on, and over which window. */
  function catchHelp(g: TopicReader): string {
    const v = catchView(g.catchup, readOver);
    return [v?.base || v?.note, windowHelp(readOver)].filter(Boolean).join('\n');
  }

  const lagMax = $derived(Math.max(0, ...[...(lagGrid?.cells.values() ?? [])].flatMap((c) => c.map((v) => v ?? 0))));

  /** The rate its lag is told at: its usual, the part of it that goes to this topic, else what it read of it on average over the period. */
  function refOf(g: TopicReader): ReadRef | null {
    const row = usuals.get(g.group);
    return readRef({ usual: row?.usual, share: row && row.rate && row.rate > 0 ? Math.min(1, g.rate / row.rate) : undefined, period: means.get(g.group) });
  }

  /** Its lag in time: the lag over the rate of `refOf`, never the age measured (that is its own column). */
  function delayOf(g: TopicReader): { text: string; tip: string } {
    if (g.lag === undefined) return { text: '—', tip: t('consumers.delay.noLag') };
    if (g.lag === 0) return { text: t('flow.upToDate'), tip: t('consumers.delay.zero') };
    const ref = refOf(g);
    const s = lagSeconds(g.lag, ref?.rate);
    if (s === null || !ref) return { text: '—', tip: t('consumers.delay.noRate') };
    return { text: t('flow.approx', { d: duration(Math.max(1, s) * 1000) }), tip: t(ref.source === 'usual' ? 'consumers.delay.usual' : 'consumers.delay.mean', { rate: readWords(ref.rate) }) };
  }
</script>

<section class="panel zone" aria-label={t('topic.tab.consumers')} data-testid="topic-consumers">
  <header>
    <h2>{t('consumers.title')}</h2>
    {#if readers}
      <span class="muted count" data-testid="consumers-count">{q ? t('consumers.shown', { n: num(found.length), total: num(readers.length) }) : tn('flow.groupCount', readers.length)}</span>
    {/if}
  </header>
  {#if poll.status === 'failed' && !readers}
    <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
  {:else if !readers}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !readers.length}
    <p class="muted none" data-testid="consumers-none">{t('topic.noReader')}</p>
  {:else}
    <!-- The band comes first under the title line, the bar of the view under it (the band stands at the same place on every screen that has one, frame.spec.ts). -->
    {#if band}<Indicators items={band} testid="consumers-indicators" />{/if}
    <div class="viewbar">
      <ViewSwitch items={views} valeur={view} onchange={showView} />
      {#if readers.length > FILTER}
        <input type="search" placeholder={t('org.search')} aria-label={t('org.search')} bind:value={q} data-testid="consumers-filter" />
      {/if}
    </div>
    <p class="muted help">{t('consumers.help')}</p>
    {#if diverge && at === undefined}
      <p class="advice" data-testid="consumers-align-advice">
        <span>{t('donnees.cons.align.advice')}</span>
        {#if onalign}<button type="button" onclick={onalign} data-testid="consumers-align">{t('align.action')}</button>{/if}
      </p>
    {/if}
    {#if view === 'table'}
      <table class="data dense" data-testid="consumers">
        <thead>
          <tr>
            <th>{t('consumers.group')}</th>
            <th>{t('consumers.state')}</th>
            <th class="num">{t('group.members')}</th>
            <th class="num"><Rate gesture="read" text={t('consumers.read')} /></th>
            <th class="num">{t('consumers.lag')}</th>
            <th>{t('consumers.delay')}</th>
            <th use:tip={t('consumers.behind.help')}>{t('group.behindLabel')}</th>
            <th use:tip={`${t('catchup.formula')}\n${windowHelp(readOver)}`}>{t('col.catchup')}</th>
            <th use:tip={t('lagtrend.col.help')}>{t('lagtrend.col')}</th>
          </tr>
        </thead>
        <tbody>
          {#each found.slice(0, ROWS) as g (g.group)}
            {@const d = delayOf(g)}
            {@const klass = lagClass(g.catchup?.trend, g.health)}
            <tr class="{g.health ?? 'none'}{klass === 'easing' ? ' easing' : ''}" data-testid={`consumer-${g.group}`} data-health={g.health ?? 'none'} data-class={klass}>
              <td class="who">
                <a href={keep(crossing(cluster, g.group, name))} data-testid={`consumer-link-${g.group}`}><i class="dot"></i>{g.group}</a>
                {#if g.lost}<span class="lost">{t('consumers.lost')}</span>{/if}
              </td>
              <td class="state"><span class="said">{stateWord(g)}</span> <span class="muted kafka" use:tip={stateTip(g.state)}>{kafkaState(g.state)}</span></td>
              <td class="num">{g.coordination === 'manual' ? '—' : num(g.members)}</td>
              <td class="num"><Rate gesture="read" n={g.rate} over={readOver} /></td>
              <td class="num lag">{g.lag === undefined ? '—' : num(g.lag)}</td>
              <td class="delay" data-testid="consumer-delay" use:tip={d.tip}>{d.text}</td>
              <td class="delay" data-testid="consumer-behind">{g.behind ? behindWords(g.behind) : '—'}</td>
              <td class="delay"><span data-testid="consumer-catchup" data-state={g.catchup?.state ?? 'none'} use:tip={catchHelp(g)}>{catchView(g.catchup, readOver)?.word ?? '—'}</span></td>
              <td class="delay"><LagTrendCell catchup={g.catchup} health={g.health} now={at ?? Date.now()} testid="consumer-trend" /></td>
            </tr>
          {:else}
            <tr><td colspan="9" class="muted">{t('consumers.nothing')}</td></tr>
          {/each}
        </tbody>
      </table>
      {#if found.length > ROWS}<p class="muted more">{t('consumers.more', { n: num(found.length - ROWS) })}</p>{/if}
    {:else}
      {#if flow}
        <div class="flow" data-anchor="flow">
          <h3>{t('miniflow.topicTitle')}</h3>
          <MiniFlow
            titles={[t('miniflow.producers'), t('miniflow.topic'), t('miniflow.groups')]}
            nodes={flow.nodes}
            links={flow.links}
            testid="topic-miniflow"
            note={t('miniflow.topicNote')}
          />
        </div>
      {/if}
      <div class="lines" data-testid="consumers-lines">
        {#each found.slice(0, ROWS) as g (g.group)}
          {@const d = delayOf(g)}
          {@const klass = lagClass(g.catchup?.trend, g.health)}
          {@const cells = lagGrid?.cells.get(g.group)}
          {@const members = g.coordination === 'manual' ? 0 : g.members}
          <div class="line {g.health ?? 'none'}{klass === 'easing' ? ' easing' : ''}" data-testid={`consumer-line-${g.group}`} data-health={g.health ?? 'none'} data-class={klass}>
            <span class="who">
              <a href={keep(`${base}/g/${enc(g.group)}`)} data-testid={`consumer-line-link-${g.group}`}><i class="dot"></i>{g.group}</a>
              <span class="said">{stateWord(g)}</span>
              {#if g.lost}<span class="lost">{t('consumers.lost')}</span>{/if}
            </span>
            <span class="sil" use:tip={tn('donnees.cons.members', members)}>
              {#each Array.from({ length: Math.min(members, 3) }) as _, i (i)}<CurveIcon name="people" size={12} />{/each}
              <span class="t">{members > 0 ? tn('donnees.cons.members', members) : t('donnees.cons.noMember')}</span>
            </span>
            <span class="trace" use:tip={t('donnees.cons.lagTip')}>
              {#if lagGrid}<Spark cells={cells ?? Array(lagGrid.cells.values().next().value?.length ?? 0).fill(null)} from={lagGrid.from} step={lagGrid.step} max={lagMax} w={96} h={18} na={cells ? undefined : t('donnees.cons.sparkNa')} testid="consumer-line-spark" />{/if}
              <span class="t lag">{g.lag === undefined ? t('donnees.cons.lagNone') : t('donnees.cons.lag', { n: num(g.lag) })}</span>
            </span>
            <span class="t delay" use:tip={d.tip}>{t('donnees.cons.delay', { d: d.text })}</span>
            <span class="t delay" use:tip={catchHelp(g)}>{t('donnees.cons.catchup', { w: catchView(g.catchup, readOver)?.word ?? '—' })}</span>
            <span class="slope"><LagTrendCell catchup={g.catchup} health={g.health} now={at ?? Date.now()} testid="consumer-line-trend" /></span>
            <a class="cross" href={keep(crossing(cluster, g.group, name))} aria-label={t('donnees.cons.cross', { group: g.group })} use:tip={t('donnees.cons.cross', { group: g.group })} data-testid={`consumer-line-cross-${g.group}`}>↗</a>
          </div>
        {:else}
          <p class="muted">{t('consumers.nothing')}</p>
        {/each}
      </div>
      {#if found.length > ROWS}<p class="muted more">{t('consumers.more', { n: num(found.length - ROWS) })}</p>{/if}
    {/if}
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s2) var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .count {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .help,
  .more,
  .none {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  /* A group that drains is simplified: greyed, never coloured as an alert. */
  tr.easing :global(td) {
    color: var(--muted);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  /* The nine columns hold from 1280 px: the headings and the state (our word, then Kafka's) may go on two lines; the figures do not. */
  .dense :global(th),
  .dense .state {
    white-space: normal;
  }
  /* The name takes the room: the figures stay together, on the right. */
  .who {
    width: 100%;
    white-space: normal !important;
    word-break: break-all;
  }
  .who a {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    font-weight: 500;
  }
  .dot {
    flex: none;
    width: 0.62rem;
    height: 0.62rem;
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
  .warn .lag,
  .warn .said,
  .warn .delay {
    color: var(--warn-ink);
  }
  .bad .lag,
  .bad .said,
  .bad .delay {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .kafka {
    font-size: var(--t1);
  }
  .advice {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2) var(--s3);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .flow {
    margin-top: var(--s3);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  .flow h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .lines {
    display: grid;
    gap: var(--s2);
    margin-top: var(--s3);
  }
  .line {
    display: grid;
    grid-template-columns: minmax(10rem, 1.6fr) auto minmax(9rem, auto) auto auto minmax(6rem, auto) auto;
    align-items: center;
    gap: var(--s2) var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t2);
  }
  .line .who {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    min-width: 0;
    word-break: break-all;
  }
  .line .who a {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    font-weight: 500;
  }
  .line .sil,
  .line .trace {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .line .t {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .line .delay,
  .line .sil .t {
    color: var(--muted);
  }
  .line.easing {
    color: var(--muted);
  }
  .cross {
    font-size: var(--t3);
    text-decoration: none;
  }
  @media (max-width: 900px) {
    .line {
      grid-template-columns: 1fr auto;
    }
  }
  .lost {
    margin-left: var(--s2);
    padding: 0 var(--s1);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--bad-ink);
    box-shadow: inset 0 0 0 1px var(--bad);
  }
</style>
