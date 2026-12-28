<script lang="ts">
  // Broker › Restarts: the answer and the figures first, then « Prêt à redémarrer ? », its runs and what a restart would touch.
  // The page gives the broker and the date;
  import { untrack, type Snippet } from 'svelte';
  import { closed, closedWhy } from '../../../lib/actions';
  import ExportButton from '../../../components/ExportButton.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import type { BrokerDetail, ImpactMode } from '../../../lib/api';
  import { duration, num, shortCount, shortDate, sinceClock, timeOfDay } from '../../../lib/format';
  import { t, tk, tn, tnk, type Key, type PluralKey } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { readAddress, unitOf, type Scope } from './address';
  import { undecidedQuorum } from './checks';
  import { restartData } from './data.svelte';
  import Detail from './Detail.svelte';
  import { caseOf, exportRows } from './detail';
  import Past from './Past.svelte';
  import { chosen, fromDeparture, past, took, isHabit } from './past';
  import Safe from './Safe.svelte';
  import Steps from './Steps.svelte';
  import Table from './Table.svelte';
  import { answer, steps } from './steps';
  import { topline } from './top';

  let {
    broker,
    id,
    cluster,
    at,
    lost = false,
    silentSince,
    onaway,
    onundo,
    undone = 0,
    onside,
    onadvice,
    onfoot,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at?: number;
    lost?: boolean;
    silentSince?: number;
    onaway: (brokers: number[] | null) => void;
    /** « Rendre » opened in the band: the page closes the form of its bar. `undone` closes « Rendre » when the page opens a gesture. */
    onundo?: () => void;
    undone?: number;
    /** The column on the right, « Que faire ? » and the foot of the column, held by the page. */
    onside: (detail: Snippet | undefined) => void;
    onadvice: (advice: Snippet | undefined) => void;
    onfoot: (foot: Snippet | undefined) => void;
  } = $props();

  // The reader and the closed cluster; the date is said apart.
  const shut = $derived(closedWhy(closed(cluster, undefined)));

  const address = $derived(readAddress(router.query));
  // A machine or a rack that the broker does not name is read as the broker alone.
  const by = $derived(unitOf(address.by, { id, machine: broker.machine, rack: broker.rack }) ? address.by : 'broker');
  // Chosen in the table only; else the server chooses by the state of the broker.
  let asked = $state<ImpactMode>();
  const read = restartData(() => ({ cluster, id, at, unit: unitOf(by, { id, machine: broker.machine, rack: broker.rack }), mode: address.view === 'table' ? asked : undefined }));
  $effect(() => {
    void id;
    untrack(() => (asked = undefined));
  });
  // The server no longer answers: what stands is dated, nothing is judged on it and no gesture is offered.
  const stale = $derived(read.staleAt === undefined ? undefined : timeOfDay(read.staleAt, true));
  const real = $derived(at !== undefined || read.data.impact?.mode === 'real');

  // The reasons counted in partitions; the others are a sentence.
  const COUNTED = ['hopeless', 'offline', 'under_min', 'out_of_isr', 'reassigning', 'already', 'acks_all_refused', 'at_mercy'];
  const reason = (code: string, n: number | undefined) =>
    COUNTED.includes(code) && n !== undefined ? `${num(n)} ${tnk(`ready.r.${code}` as PluralKey, n)}` : tk(`ready.r.${code}` as Key);
  const words = { t, tn, reason, num, short: shortCount, duration: (ms: number) => took(ms, duration), since: sinceClock, clock: (ms: number) => timeOfDay(ms), date: shortDate };
  // At a date nothing is judged.
  const top = $derived(
    at === undefined
      ? topline({ id, by, ready: read.data.ready, runs: read.data.runs, failed: read.poll.status !== 'idle' && !read.data.ready, lost, silentSince, stale, words })
      : null,
  );

  const model = $derived(steps({ id, by, ready: read.data.ready, runs: read.data.runs, away: read.data.away, lost, machine: broker.machine, shut: stale ? t('brst.stale.shut', { time: stale }) : shut || undefined, words: { t, tn, num } }));
  // The form of the removal goes when the answer no longer offers it (another scope, another verdict).
  const offered = $derived(model.cards[0].acts.some((a) => a.kind === 'remove' && !a.off));
  $effect(() => {
    if (!offered) untrack(() => onaway(null));
  });

  const placed = $derived((read.data.map?.racks ?? []).flatMap((r) => r.machines.flatMap((m) => m.brokers.map((b) => ({ id: b.id, rack: r.name, machine: m.name })))));
  const safeDrawn = $derived(at === undefined && !!read.data.ready && placed.length > 0);
  const stopping = $derived(by === 'broker' ? t('brst.scope.broker', { id }) : ((by === 'machine' ? broker.machine : broker.rack) ?? ''));

  // What stops: each choice carries its answer when the server says it; none while the broker is away or catching up.
  const scopes = $derived.by(() => {
    const r = read.data.ready;
    const quiet = !!top && (!!stale || lost || !!read.data.runs?.now);
    const undecided = !!r && undecidedQuorum(r);
    const note = (v: Scope) => {
      if (quiet || !r) return undefined;
      if (v === by) return t(answer(r.ready.verdict, r.last, undecided, v === 'machine'));
      const w = v === 'broker' ? undefined : r[v];
      return w && t(answer(w.state, w.last, false, v === 'machine'));
    };
    const size = (v: 'machine' | 'rack') => (by === v ? r?.brokers.length : r?.[v]?.brokers.length);
    const machines = size('machine');
    const racks = size('rack');
    return [
      { value: 'broker', text: t('brst.scope.broker', { id }), tag: note('broker') },
      { value: 'machine', text: machines ? tn('brst.scope.machineOf', machines, { n: num(machines) }) : t('brst.scope.machine'), tag: note('machine'), off: !broker.machine, why: t('brst.scope.noMachine') },
      { value: 'rack', text: racks ? tn('brst.scope.rackOf', racks, { n: num(racks) }) : t('brst.scope.rack'), tag: note('rack'), off: !broker.rack, why: t('brst.scope.noRack') },
    ];
  });

  const kind = $derived(at === undefined && !stale ? caseOf({ by, ready: read.data.ready, runs: read.data.runs, lost }) : null);
  const history = $derived(read.data.runs ? past(fromDeparture(read.data.runs)) : undefined);
  const auto = $derived(kind === 'yes');
  const pick = $derived(history ? chosen(history, address.lu, auto) : undefined);
  const advice = $derived.by(() => {
    const r = read.data.ready;
    if (stale) return t('brst.todo.stale');
    if (!kind) return '';
    if (kind === 'away') {
      const since = read.data.runs?.now?.left_at ?? silentSince;
      const down = isHabit(history?.expected) ? history!.expected!.down : undefined;
      return since === undefined || down === undefined ? t('brst.todo.away') : t('brst.todo.awayPast', { time: timeOfDay(since + 3 * down), host: broker.host });
    }
    if (kind === 'stopped') return t('brst.todo.stopped', { id: r!.stopped![0]!.broker });
    if (kind === 'late') return t('brst.todo.late', { id: r!.late![0]!.broker });
    if (kind !== 'yes') return t(`brst.todo.${kind}`);
    if (by !== 'broker') return t('brst.todo.yesMany');
    const sync = isHabit(history?.expected) ? history!.expected!.sync : undefined;
    return sync === undefined ? t('brst.todo.yes') : t('brst.todo.yesTime', { time: took(sync, duration) });
  });

  const lines = $derived(read.data.runs ? exportRows(read.data.runs) : []);
  const name = $derived(`broker-${id}-restarts`);
  const exportLines = (format: Format, when: number) => snapshotJob({ cluster, view: name, at: at ?? when, filters: {}, format: format === 'json' ? 'json' : 'csv', items: () => lines });
  $effect(() => {
    onside(detail);
    onfoot(exported);
    return () => {
      onside(undefined);
      onfoot(undefined);
      onadvice(undefined);
    };
  });
  // A body in braces: an effect takes what it returns for its teardown, and `onadvice` returns the snippet.
  $effect(() => {
    onadvice(advice ? todo : undefined);
  });
</script>

{#snippet todo()}{advice}{/snippet}
{#snippet detail()}
  <Detail {cluster} {id} {at} {by} {kind} ready={read.data.ready} runs={read.data.runs} {pick} expected={history?.expected} {placed} {silentSince} limit={read.data.limit} impact={read.data.impact} elect={at === undefined && !shut && !stale} />
{/snippet}
{#snippet exported()}
  <ExportButton {cluster} view={name} title={t('export.title.list')} {at} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportLines} off={lines.length ? undefined : t('brst.past.never')} />
{/snippet}

{#if top}<Indicators testid="broker-restarts-indicators" verdict={top.verdict} items={top.items} />{/if}

<ChoiceLine
  name="ready-scope"
  question={at === undefined ? t('brst.scope') : undefined}
  axes={at === undefined ? scopes : undefined}
  axe={by}
  onaxe={(v) => router.set({ by: v === 'broker' ? null : v, lu: null })}
  vues={[
    { forme: 'drawing', id: 'draw', testid: 'broker-restarts-view-draw' },
    { forme: 'table', id: 'table', testid: 'broker-restarts-view-table' },
  ]}
  vue={address.view}
  onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
/>
{#if at !== undefined}
  <p data-testid="broker-away-past">{t('phys.broker.awayPast')}</p>
  <p data-testid="restart-ready-past">{t('ready.past')}</p>
{/if}

{#if address.view === 'table'}
  {#if at === undefined && (read.data.impact?.modes.length ?? 0) > 1}
    <div class="modes" role="group" aria-label={t('impact.title')}>
      {#each read.data.impact!.modes as mode (mode)}
        <button type="button" aria-pressed={read.data.impact!.mode === mode} data-testid="impact-mode-{mode}" onclick={() => (asked = mode)}>{t(`impact.mode.${mode}`)}</button>
      {/each}
    </div>
  {/if}
  <Table {cluster} past={real} ready={read.data.ready} impact={read.data.impact} failed={read.poll.status !== 'idle' && (at === undefined ? !read.data.ready : !read.data.impact)} />
{:else}
  <Card testid="broker-restarts-card">
  <div class="stack">
  {#if at === undefined}
  <div class="stack" class:old={!!stale}>
  <Steps {cluster} {model} away={read.data.away} failed={read.poll.status !== 'idle' && !read.data.away} onremove={() => read.data.ready && onaway(read.data.ready.brokers)} {onundo} reset={undone} />
  <Safe
    ready={read.data.ready}
    {placed}
    {by}
    name={stopping}
    away={by === 'broker' && (lost || read.data.runs?.now?.phase === 'away')}
    catching={by === 'broker' && read.data.runs?.now?.phase === 'catching' ? read.data.runs.now : undefined}
    failed={read.poll.status !== 'idle' && !read.data.ready}
  />
  </div>
  {/if}
  <Past
    runs={read.data.runs}
    failed={read.poll.status !== 'idle' && !read.data.runs ? read.poll.message : undefined}
    {cluster}
    {id}
    {at}
    {lost}
    {silentSince}
    lu={address.lu}
    ready={!stale && read.data.ready?.ready.verdict === 'yes'}
    {auto}
  />
  <!-- One legend for the drawings of the card, each sign only with its drawing. -->
  {#if safeDrawn || read.data.runs}
    <p class="legend">
      {#if read.data.runs}
        <span><Sign kind="stripe-bad" />{t('brst.past.legend.away')}</span>
        <span><Sign kind="paint" paint="url(#gd-plain)" />{t('brst.past.legend.catching')}</span>
      {/if}
      <span><Sign kind="icon" icon="crown" />{[read.data.runs ? t('brst.past.legend.leads') : '', safeDrawn ? t('brst.safe.legend.takes') : ''].filter(Boolean).join(' ; ')}</span>
      {#if history?.expected}<span><Sign kind="frame" dashed />{history.expected.of === 'others' ? t('brst.past.legend.neighbours') : isHabit(history.expected) ? t('brst.past.legend.expected') : tn('brst.past.legend.thin', history.expected.runs, { n: num(history.expected.runs) })}</span>{/if}
      {#if safeDrawn}
        <span><Sign kind="chip" tint="ok" />{t('brst.safe.legend.ok')}</span>
        <span><Sign kind="stripe-bad" />{t('brst.safe.legend.late')}</span>
        <span><Sign kind="shut" />{t('brst.safe.legend.off')}</span>
        <span><Sign kind="unknown" />{t('brst.safe.legend.unknown')}</span>
        <span class="at">{t('ready.at', { at: timeOfDay(read.data.ready!.at) })}</span>
      {/if}
    </p>
  {/if}
  </div>
  </Card>
{/if}

<style>
  .stack {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  /* An old reading: no green on it. */
  .old {
    filter: grayscale(1);
    opacity: 0.6;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .legend .at {
    margin-left: auto;
  }
  .modes {
    display: flex;
    gap: var(--s2);
  }
  .modes button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
  }
</style>
