<script lang="ts">
  // The table of the list of consumer groups: the pages of the list, nine columns shown, the others ticked in the list of columns. A click
  // on a row chooses the group; its name opens it.
  import Broken from '../../components/frame/Broken.svelte';
  import Strip from '../../components/group/draw/Strip.svelte';
  import Deviation from '../../components/Deviation.svelte';
  import GroupNature from '../../components/GroupNature.svelte';
  import GroupType from '../../components/GroupType.svelte';
  import LagTrendCell from '../../components/LagTrendCell.svelte';
  import OrgList, { type Column } from '../../components/OrgList.svelte';
  import { api, type GroupListReading, type GroupRow, type ListQuery } from '../../lib/api';
  import { catchView } from '../../lib/catchup';
  import { windowHelp, type RateWindow } from '../../lib/flow';
  import { bytes, duration, num, shortTime } from '../../lib/format';
  import type { Cells } from '../../lib/fil';
  import { about, count, DASH, per, span } from '../../lib/groupSay';
  import { isKnownState } from '../../lib/groupState';
  import { stateTip, stateWord } from '../../lib/groupStateText';
  import { reprocessCell, reprocessWhy } from '../../lib/groupSuite';
  import { t, tn, type Key } from '../../lib/i18n';
  import { coincidesView, drainView, retentionView } from '../../lib/lagtrendText';
  import { groupLevel } from '../../lib/level';
  import { listFilters } from '../../lib/listFilters';
  import { pictos } from '../../lib/pictos';
  import { enc, router } from '../../lib/router.svelte';
  import { lagCause } from '../../lib/shareGroup';
  import { tip } from '../../lib/tip';
  import { unitFoot } from '../../lib/unitFoot.svelte';
  import { balanceCell } from '../../lib/topology';
  import { balanceCellWords } from '../../lib/topologyText';
  import { groupTone, lastAdvanceOf, verdictSaid, verdictSource } from '../../lib/verdict';
  import { bytesPerSecond } from '../../lib/volume';
  import { isLate } from './plan';
  import { aged, calmState, icon, paints } from './row';
  import { lagColumns } from '../../components/streams/lagRead';
  import { reading as pointing } from '../../lib/readout';

  let {
    cluster,
    base,
    at,
    keep,
    ages,
    from,
    period,
    staleAt,
    teams,
    chosen,
    onpick,
    zoom,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The age over the period, by group, as the board's curves give it. */
    ages: Map<string, Cells>;
    /** Seconds: the date of the first column of the curves, and their period. */
    from: number;
    period: number;
    staleAt: string | undefined;
    teams: readonly unknown[];
    chosen: string | undefined;
    onpick: (name: string) => void;
    /** The chosen row, when a second click leads on: its key and what it says. */
    zoom?: { key: string; name: string; open?: boolean };
  } = $props();

  const DAY = 80;

  // What the page shown says of its reading, and the largest lag of it, the full length of the small bars.
  let reading = $state.raw<GroupListReading & { at: number; most: number }>();
  const load = (l: ListQuery, s: AbortSignal) =>
    api.groups(cluster, { ...l, brief: true }, s).then((p) => {
      reading = { at: p.at, offsets_at: p.offsets_at, offsets_pending: p.offsets_pending, most: Math.max(0, ...(p.items ?? []).map((r) => r.lag ?? 0)) };
      return p;
    });
  const readingAt = () => (at === undefined ? reading?.offsets_at : (reading?.at ?? at));
  const clock = () => readingAt() ?? reading?.at ?? Date.now();
  const filters = $derived(listFilters(router.query, 'groups'));

  const isUnreadable = (r: GroupRow) => at === undefined && !reading?.offsets_pending && !!r.commits_refused;
  const manual = (r: GroupRow) => r.coordination === 'manual';
  /** The row as the drawings read it. */
  const asRow = (r: GroupRow) => r as unknown as Parameters<typeof isLate>[0];
  const unreadable = (r: GroupRow) => (r.lag_unreadable ? t('group.lagUnreadable.tip', { cause: lagCause(r.lag_unreadable) }) : undefined);
  const levelClass = (r: GroupRow) => {
    const n = groupLevel(r);
    return n === 'mute' ? '' : n;
  };
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');

  function advanceWords(r: GroupRow): string {
    const last = lastAdvanceOf(r);
    return last ? t('group.ago', { d: duration(clock() - last) }) : (r.rate ?? 0) > 0 ? t('group.advancing') : DASH;
  }
  const advanceSource = (r: GroupRow) => {
    const src = verdictSource(r) ?? (['stopped', 'slow', 'hot_partition'].includes(r.verdict?.name ?? '') ? 'captures' : undefined);
    return src ? t(`verdict.source.${src}` as Key) : undefined;
  };
  const coincides = (r: GroupRow) => {
    const c = coincidesView(r.lag_context, r.catchup?.topic);
    return c ? `${c.tag} ${c.text}` : undefined;
  };

  // Bytes are estimated from the mean size of the messages, of the present only.
  const inBytes = $derived(at === undefined && router.query.get('unit') === 'bytes');
  $effect(() => {
    const options = [
      { value: 'msg', text: t('otime.unit.msg') },
      { value: 'bytes', text: t('otime.unit.bytes'), off: at !== undefined, why: at !== undefined ? t('otime.bytesPast') : undefined },
    ];
    return unitFoot.declare({ options, value: inBytes ? 'bytes' : 'msg' });
  });
  /** A floor where a topic is left out of the estimate; never 0 for what is not estimated. */
  const estimate = (r: GroupRow, v: number | undefined, say: (n: number) => string) => (v === undefined ? DASH : `${r.bytes_partial ? '≥' : '≈'} ${say(v)}`);

  // A state that is not known here keeps the name Kafka gave it.
  const stateName = (s: string) => (isKnownState(s) ? stateWord(s) : s);
  const NAMED = 2;
  function topicNames(r: GroupRow): string {
    const named = (r.topics ?? []).slice(0, NAMED);
    const rest = (r.topics_total ?? r.topics?.length ?? 0) - named.length;
    if (!named.length) return DASH;
    return rest > 0 ? `${named.join(', ')} ${tn('gboard.table.moreTopics', rest)}` : named.join(', ');
  }

  const columns: Column<GroupRow>[] = $derived([
    { id: 'name', label: t('gboard.by.group'), sort: 'name', text: (r) => r.name },
    { id: 'verdict', label: t('gboard.table.state'), sort: 'verdict', text: (r) => (r.verdict ? verdictSaid(r.verdict.name, r) : DASH), help: t('col.verdict.help'), cell: verdictCell },
    { id: 'state', fold: 'wide', label: t('gboard.table.kafkaState'), sort: 'state', text: (r) => stateName(r.state), hint: (r) => stateTip(r.state) },
    { id: 'members', fold: true, label: t('gboard.table.members'), sort: 'members', text: (r) => (manual(r) ? DASH : (r.members ?? DASH)), num: true, cell: membersCell },
    { id: 'partitions', fold: true, label: t('gboard.table.partitions'), sort: 'partitions', text: (r) => num(r.partitions ?? 0), num: true },
    { id: 'read', fold: true, label: t(inBytes ? 'gboard.table.readBytes' : 'gboard.table.read'), sort: 'rate', text: () => '', num: true, gesture: 'read', help: windowHelp(readOver), cell: readCell },
    { id: 'lag', fold: true, label: t('gboard.table.unread'), sort: 'lag', help: t('col.barHelp'), text: (r) => count(r.lag), hint: unreadable, cell: lagCell },
    { id: 'behind', fold: true, label: t('gboard.table.age'), sort: 'behind', text: () => '', num: true, cell: ageCell },
    { id: 'day', fold: true, label: about(period), text: () => '', cell: dayCell },
    // Live only: at a date nothing is kept of the ages.
    ...(at === undefined ? [{ id: 'retention', fold: 'panel' as const, label: t('gboard.table.left'), sort: 'retention', text: () => '', num: true, help: t('lagtrend.ret.help'), cell: retentionCell }] : []),
    { id: 'type', fold: 'always', label: t('col.type'), sort: 'type', text: (r) => r.type ?? 'classic', help: t('col.type.help'), cell: typeCell },
    { id: 'coordination', fold: 'always', label: t('col.coordination'), text: (r) => (manual(r) ? t('group.manual') : t('coordination.coordinated')) },
    { id: 'coordinator', fold: 'always', label: t('group.roles.coordinator'), text: () => '', help: t('topo.col.coordinator.help'), cell: coordinatorCell },
    { id: 'topics', fold: 'wide', label: t('col.topics'), sort: 'topics', text: topicNames, hint: (r) => r.topics?.join('\n') || undefined },
    { id: 'balance', fold: 'always', label: t('topo.col.balance'), text: (r) => balanceCellWords(balanceCell(r.balance?.state, r.balance?.worst_x, r.balance?.idle)), help: t('group.balance.title.tip') },
    { id: 'trend', fold: 'always', label: t('lagtrend.col'), sort: 'trend', text: () => '', help: t('lagtrend.col.help'), hint: coincides, cell: trendCell },
    { id: 'catchup', fold: 'always', label: t('col.catchup'), sort: 'catchup', text: () => '', help: `${t('catchup.formula')}\n${windowHelp(readOver)}`, cell: catchCell },
    ...(at === undefined ? [{ id: 'reprocess', fold: 'always' as const, label: t('group.reprocess.col'), sort: 'reprocess', text: (r: GroupRow) => reprocessCell(r.reprocess), num: true, help: t('group.reprocess.help'), hint: (r: GroupRow) => reprocessWhy(r.reprocess_reason) || undefined }] : []),
    { id: 'lag_max', fold: 'always', label: t('col.lagMax'), text: (r) => num(r.lag_max), num: true, hint: unreadable },
    { id: 'last_advance', fold: 'always', label: t('group.lastAdvance'), text: advanceWords, hint: advanceSource },
    ...(teams.length ? [{ id: 'team', fold: 'always' as const, label: t('team.label'), text: (r: GroupRow) => r.team ?? DASH }] : []),
  ]);
</script>

{#snippet verdictCell(r: GroupRow)}
  {#if r.verdict}<b class={groupTone(r)} data-testid="org-group-verdict">{verdictSaid(r.verdict.name, r)}</b>{:else}{DASH}{/if}
{/snippet}

{#snippet membersCell(r: GroupRow)}
  {#if manual(r) || r.members === undefined}{DASH}{:else}<span class:bad={r.members === 0} class:strong={r.members === 0}>{r.members}</span>{/if}
{/snippet}

{#snippet readCell(r: GroupRow)}
  {#if r.members === 0 && !manual(r)}<span class="bad">{t('gboard.table.nothing')}</span>
  {:else if inBytes}{estimate(r, r.read_bytes, bytesPerSecond)}
  {:else}{per(r.rate_unknown ? undefined : r.rate, r.produced)} / {per(r.produced)}{#if at === undefined} <Deviation figure={r.usual?.read} unit="rate" />{/if}{/if}
{/snippet}

{#snippet lagCell(r: GroupRow)}
  {@const late = isLate(asRow(r))}
  <span class="cell">
    <svg width="80" height="10" aria-hidden="true">
      <rect class="track" width="80" height="10" rx="3" />
      {#if r.lag && reading?.most}<rect width={Math.max(3, 80 * Math.sqrt(r.lag / reading.most))} height="10" rx="3" fill="url(#gd-{late ? 'late' : 'ok'})" />{/if}
    </svg>
    <span class={late ? aged(asRow(r)) : undefined} class:strong={late}>{inBytes ? estimate(r, r.lag_bytes, bytes) : count(r.lag)}</span>
  </span>
{/snippet}

{#snippet ageCell(r: GroupRow)}
  {#if isLate(asRow(r))}<b class={aged(asRow(r))}>{span(r.behind!.age! / 1000)}</b>
  {:else if calmState(asRow(r))}<span class="muted">{calmState(asRow(r))}</span>
  {:else}<span class="ok">{t('gboard.row.upToDate')}</span>{/if}
{/snippet}

{#snippet dayCell(r: GroupRow)}
  <svg class="day" width={DAY} height="14" viewBox="0 0 {DAY} 14" preserveAspectRatio="none" aria-hidden="true"><g use:pointing={lagColumns(0, DAY, from * 1000, period * 1000, ages.get(r.name) ?? [])}><Strip paints={paints(asRow(r), ages)} x0={0} x1={DAY} y={1} h={12} /></g></svg>
{/snippet}

<!-- What can still be read before the retention takes it: a figure for those that are late, the whole sentence in the bubble. -->
{#snippet retentionCell(r: GroupRow)}
  {@const hidden = isUnreadable(r)}
  {@const left = r.retention_left}
  {@const erased = !hidden && (!!left?.lost || !!r.lost)}
  {@const v = hidden ? { main: DASH, sub: t('lagtrend.state.unreadable'), note: '', tone: '' as const } : retentionView(erased ? { ...left, lost: true } : left)}
  {@const word = erased ? t('gboard.table.erased') : !hidden && isLate(asRow(r)) && left?.ms !== undefined ? `${left.open ? '≤ ' : ''}${span(left.ms / 1000)}` : DASH}
  <span data-testid="org-group-retention" data-tone={v.tone || undefined} class={word === DASH ? 'muted' : v.tone} class:strong={erased} use:tip={[v.main, v.sub, v.note].filter(Boolean).join('\n')}>{word}</span>
{/snippet}

{#snippet typeCell(r: GroupRow)}<GroupType type={r.type} protocol={r.protocol} testid="org-group-type" />{/snippet}

{#snippet coordinatorCell(r: GroupRow)}
  {#if r.coordinator === undefined}{DASH}
  {:else}
    <button type="button" class="co" onclick={() => router.set({ coordinator: String(r.coordinator), offset: null })} use:tip={t('topo.col.coordinator.tip', { id: r.coordinator })} data-testid="org-group-coordinator" data-broker={r.coordinator}>b{r.coordinator}{r.coordinator_rack ? ` ${r.coordinator_rack}` : ''}</button>{#if r.coordinator_unreachable}<span class="bad" data-testid="org-group-coordinator-unreachable" use:tip={t('group.roles.unreachable.tip', { id: r.coordinator })}> {t('topo.broker.unreachable')}</span>{/if}
  {/if}
{/snippet}

<!-- The gaps to the usual are said here: the columns shown keep their figures bare. -->
{#snippet trendCell(r: GroupRow)}
  <LagTrendCell catchup={r.catchup} health={groupLevel(r)} now={clock()} unreadable={isUnreadable(r)} {staleAt} context={r.lag_context} />
  {#if at === undefined}<Deviation figure={r.usual?.lag} unit="lag" /> <Deviation figure={r.usual?.read} unit="rate" />{/if}
{/snippet}

{#snippet catchCell(r: GroupRow)}
  {@const v = catchView(r.catchup, readOver)}
  {#if !v}{DASH}
  {:else}
    <span class="rc {v.state === 'stopped' || v.state === 'unknown' || ((v.state === 'never' || v.state === 'keeping_pace') && groupLevel(r) === 'ok') ? '' : levelClass(r)}" data-testid="org-group-catchup" data-state={v.state}>
      <b>{v.word}{#if v.state === 'eta' && drainView(r.catchup, readingAt())?.clock}{' '}<span data-testid="org-group-drain" use:tip={t('lagtrend.drain.help')}>· {drainView(r.catchup, readingAt())?.clock}</span>{/if}</b>
      <span class="muted">
        {#if v.hypothesis}{v.hypothesis.tag}{v.hypothesis.time ? ` : ${v.hypothesis.time}` : ' :'} {v.hypothesis.short}{:else if v.state === 'eta'}{v.baseShort}{:else if v.state === 'keeping_pace'}{v.noteShort} · {v.baseShort}{:else}{v.noteShort}{/if}
      </span>
      {#if v.state === 'eta' && r.catchup?.topic && readingAt() !== undefined}
        <span class="muted" data-testid="org-group-drain-base">{t('lagtrend.drain.base', { topic: r.catchup.topic, at: shortTime(readingAt() ?? 0) })}</span>
      {/if}
    </span>
  {/if}
{/snippet}

{#snippet named(r: GroupRow)}
  <span class="named">
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[icon(asRow(r))]}</svg>
    <a class="nm" href={keep(`${base}/g/${enc(r.name)}`)} title={r.name}><Broken text={r.name} /></a><GroupNature nature={r.nature} />
  </span>
{/snippet}

<div class="table">
  <OrgList {columns} {load} {at} {filters} name={named} register={() => {}} testid="org-groups" byDefault={{ sort: 'behind', down: true }} colonnes="groups-list" pagedOnly choisi={chosen} onchoisi={onpick} {zoom} />
</div>

<style>
  .table {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    overflow: auto;
    font-size: var(--t2);
  }
  /* On a phone the table scrolls sideways: the name stays in view. */
  @media (max-width: 700px) {
    .table :global([data-head='name']),
    .table :global([data-col='name']) {
      position: sticky;
      left: 0;
      z-index: 1;
      background: var(--surface);
    }
    .table .nm {
      display: inline-block;
      width: 10.5rem;
      max-width: none;
      vertical-align: middle;
      white-space: normal;
      overflow-wrap: anywhere;
    }
    /* The state takes two lines rather than cut the names. */
    .table :global(table.data.dense td[data-col='verdict']) {
      white-space: normal;
    }
  }
  .table :global(.tools) {
    flex: none;
    min-height: 0;
    margin: 0;
    padding: 0 var(--s3);
  }
  .table :global(table.data.dense th),
  .table :global(table.data.dense td) {
    font-size: var(--t2);
    white-space: nowrap;
  }
  .table :global(table.data.dense td:first-child) {
    word-break: normal;
    white-space: nowrap;
  }
  .table :global(table.data.dense th) {
    font-size: var(--t1);
  }
  .table :global(table.data.dense td) {
    vertical-align: middle;
  }
  .table :global(table.data.dense tr.chosen) {
    outline: none;
  }
  .table :global(table.data.dense tr.chosen td) {
    background: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .table :global(.dev) {
    font-size: var(--t1);
  }
  .named,
  .cell {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .named svg {
    flex: none;
  }
  .named :global(.k) {
    stroke: var(--pic-line);
  }
  .named :global(.w) {
    fill: var(--pic-paper);
  }
  .named :global(.i) {
    fill: var(--pic-line);
  }
  /* A long name is cut, whole in its bubble: it would push the age, the sorted column, out of the card. */
  .nm {
    max-width: clamp(13rem, 23cqw, 30rem);
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--text);
    font-weight: 600;
    text-decoration: none;
  }
  .rc,
  .rc b,
  .rc > span {
    display: block;
    white-space: normal;
  }
  .co {
    padding: 0 var(--s1);
  }
  svg {
    display: block;
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 11%, var(--surface));
  }
  .muted {
    color: var(--muted);
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
  .strong {
    font-weight: 700;
  }
</style>
