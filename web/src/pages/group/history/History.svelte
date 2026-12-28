<script lang="ts">
  // Consumer group › History: what disturbed it? One axis of time for all that could have, and at the bottom the lag, the only consequence.
  // This file reads what the tab alone needs, holds the choice and puts the bands together.
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Pending from '../Pending.svelte';
  import FilterLine from '../../../components/frame/FilterLine.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import { untrack, type Snippet } from 'svelte';
  import { api, type CurvePoint, type GroupCommits, type StoredEvent } from '../../../lib/api';
  import { listAnnotations } from '../../../lib/api/chronicle';
  import { eventSentence } from '../../../lib/events';
  import { dateTime } from '../../../lib/format';
  import { readChoice, writeChoice } from '../../../lib/groupChoice';
  import { GroupCompare } from '../../../lib/groupCompare.svelte';
  import { readPeriod, settled } from '../../../lib/groupRead';
  import { t, tk, tn } from '../../../lib/i18n';
  import { markTitle } from '../../../lib/markTitle';
  import type { Mark } from '../../../lib/marks';
  import { pictos } from '../../../lib/pictos';
  import { Poll } from '../../../lib/poll.svelte';
  import { prefs } from '../../../lib/prefs.svelte';
  import { clientsMoment } from '../../../lib/rebalances';
  import { enc, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import type { TabProps } from '../tabs';
  import Commits from './Commits.svelte';
  import Crowd from './Crowd.svelte';
  import Detail from './Detail.svelte';
  import { facts as factsOf } from './facts';
  import { historyFrame, MORE_LINES, type Shown } from './frame';
  import Ground from './Ground.svelte';
  import Late from './Late.svelte';
  import Moment from './Moment.svelte';
  import Moves from './Moves.svelte';
  import { defaultPick, moveNamed, movesOf, samePick, type HistoryPick } from './pick';
  import Rung from './Rung.svelte';
  import { tableAsked } from './detail';
  import Table from './Table.svelte';
  import { topline } from './top';
  import Who from './Who.svelte';

  let { cluster, name, base, keep, at, win, group, data, droite = $bindable() }: TabProps = $props();

  /** As many events as `GroupData` reads at most: a list that long was cut. */
  const MORE = 2000;

  // ── what the tab reads itself: the commits and the text of the notes. A failure keeps the last value.
  interface Read { key: string; curve: CurvePoint[] | null; commits: GroupCommits | null; notes: Map<number, string> }
  const poll = new Poll();
  let last = $state.raw<Read | null>(null);
  const key = $derived(`${cluster}|${name}|${at}`);
  const read = $derived(last?.key === key ? last : null);
  const noted = $derived(data.chronicle.some((i) => i.source === 'annotation'));
  $effect(() => {
    const [c, n, d, w, k, notes, mute] = [cluster, name, at, win, key, noted, sharing];
    untrack(() => {
      poll.reset();
      poll.start(async (signal) => {
        const { from, to } = readPeriod(w, d ?? Date.now());
        const [curve, commits, said] = await Promise.allSettled([
          mute ? Promise.resolve(null) : api.curve(c, 'group_commits', n, from, to, d, signal),
          d === undefined && !mute ? api.groupCommits(c, n, signal) : Promise.resolve(null),
          notes ? listAnnotations(c, from, to) : Promise.resolve(null),
        ] as const);
        if (signal.aborted) return;
        if (curve.status === 'rejected' && !last) throw curve.reason;
        const kept = last?.key === k ? last : null;
        last = {
          key: k,
          curve: settled<CurvePoint[] | null>(curve, kept?.curve ?? null),
          commits: settled<GroupCommits | null>(commits, kept?.commits ?? null),
          notes: said.status === 'fulfilled' ? new Map((said.value?.items ?? []).map((a) => [a.id, a.text])) : (kept?.notes ?? new Map()),
        };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const model = $derived(data.model);
  const events = $derived(data.events);
  const ready = $derived(!!model && (read !== null || poll.status === 'failed'));
  // A large consumer group: to filter is to zoom. The members, the lag, the table and the detail follow the part kept (`q=`); the figures,
  // the rebalances, the alerts and the commits stay those of the whole. Null while the first part of an address is read.
  const crowd = $derived(!!model?.crowd);
  const view = $derived(crowd ? data.shown : model);
  const part = $derived(crowd && !!view && view !== model);
  const nothing = $derived(part && !view!.rows.length);

  // ── the view, and what the filter keeps: both in the address
  const table = $derived(tableAsked(router.query));
  // A share group commits nothing: no band, no choice for it, nothing read.
  const sharing = $derived((group.group.type ?? group.summary.type) === 'share');
  const KINDS = $derived((['move', 'alerts', 'done', 'commit'] as const).filter((k) => !(sharing && k === 'commit')));
  const showing = $derived.by(() => {
    const asked = router.query.get('show')?.split(',') ?? [];
    const kept = KINDS.filter((k) => asked.includes(k));
    return kept.length ? kept : [...KINDS];
  });
  const shown = $derived(Object.fromEntries([...KINDS.map((k) => [k, showing.includes(k) && !(k === 'move' && data.noEvents)]), ...(sharing ? [['commit', false]] : [])]) as Shown);
  function onshow(actifs: string[]) {
    const kept = KINDS.filter((k) => actifs.includes(`show:${k}`));
    router.set({ show: kept.length && kept.length < KINDS.length ? kept.join(',') : null }, false);
  }

  // « Comparer à » and the usual, on the lag of the drawing only.
  const compare = new GroupCompare({
    get cluster() { return cluster; },
    // What it is compared with is of the whole: not beside a part.
    get name() { return table || part ? '' : name; },
    get at() { return at; },
    get win() { return win; },
    what: 'lag',
    topics: [],
    get columns() { return model?.win ?? null; },
  });
  const refs = $derived.by(() => {
    const out: { kind: 'cmp' | 'usual'; label: string; cells: (number | null)[] }[] = [];
    if (compare.cmp && compare.choice) out.push({ kind: 'cmp', label: t(`gactivity.cmp.${compare.choice}`), cells: compare.cmp });
    if (compare.usual) out.push({ kind: 'usual', label: t('gactivity.cmp.usual'), cells: compare.usual });
    return out;
  });

  /** The name of an alert: the short one of a shipped rule, the one given to a rule that is written. */
  const long = (m: Mark) => (m.type.startsWith('rule_crossed:') ? m.type.slice('rule_crossed:'.length) : markTitle(m.kind, m.type, m.details));

  /** The words of a mark. */
  function say(m: Mark): string {
    if (m.type.startsWith('rule_crossed:')) return long(m);
    if (m.kind === 'alert') return tk(`gsettings.rule.${m.type.split(':')[0]}`, {}, long(m));
    if (m.kind === 'note' || m.kind === 'declared') return read?.notes.get(m.ref) || markTitle(m.kind, m.type, m.details);
    const e = m.source === 'event' ? events.find((v) => v.id === m.ref && v.ts_hi === m.at && v.type === m.type) : undefined;
    if (e?.type === 'group_clients_changed') return clientsMoment(e);
    if (e?.type === 'offsets_removed') {
      const s = eventSentence(e);
      if (s) return s.segs.map((v) => (typeof v === 'string' ? v : 'topic' in v ? v.topic : v.label)).join('');
    }
    return markTitle(m.kind, m.type, m.details);
  }

  const facts = $derived(
    ready && model
      ? factsOf({ model, group, events, limit: MORE, chronicle: data.chronicle, noChronicle: data.noChronicle, curve: read?.curve ?? null, commits: read?.commits ?? null, at, say, long })
      : null,
  );
  const offset = (s: number) => (prefs.zone === 'utc' ? 0 : -new Date(s * 1000).getTimezoneOffset());
  const frameOf = (w: number, h: number) => historyFrame({ model: view!, whole: model!, facts: facts!, w, h, events, shown, offsetMin: offset, past: at !== undefined && Date.now() / 1000, share: sharing ? new Map((group.group.members ?? []).map((m) => [m.id, Object.values(m.assigned ?? {}).flat()])) : undefined });
  // Past 48 partitions the positions have no column: what the retention deleted comes from the sums of the server.
  const lostCells = $derived(data.shownServed && view ? data.shownServed.total.lost?.slice(data.shownServed.hours - view.win.cols) : undefined);
  // What does not follow the size of the drawing: the height it needs, and the signs of the legend.
  const probe = $derived(facts && view ? frameOf(900, 0) : null);

  // ── the choice: the address holds a rebalance or an object, the page the rest
  let local = $state.raw<HistoryPick | null>(null);
  $effect.pre(() => {
    void key;
    untrack(() => (local = null));
  });
  const moves = $derived(facts ? movesOf(facts.story, events) : []);
  const addressed = $derived.by((): HistoryPick | null => {
    const named = moveNamed(router.query.get('rb'), moves);
    if (named) return { kind: 'move', id: named.id };
    const choice = view ? readChoice(router.query.get('lu'), view) : null;
    return choice ? { kind: 'object', choice } : null;
  });
  const explicit = $derived(addressed ?? local);
  const pick = $derived(explicit ?? (facts ? defaultPick(facts, moves, !group.group?.members?.length && !(model?.manual && model.members.length)) : null));

  /** A second time on what is chosen changes nothing: Escape lets go of it. */
  function choose(p: HistoryPick) {
    if (samePick(explicit, p)) return;
    local = p.kind === 'move' || p.kind === 'object' ? null : p;
    router.set({ rb: p.kind === 'move' ? p.id : null, lu: p.kind === 'object' ? writeChoice(p.choice) : null }, false);
  }
  let drawing = $state<HTMLElement>();
  function escape(e: KeyboardEvent) {
    // Escape in the drawer of the filter closes the drawer, and nothing else.
    if (e.key !== 'Escape' || e.defaultPrevented || !explicit || !drawing?.contains(document.activeElement) || document.activeElement?.closest('[role="dialog"]')) return;
    local = null;
    router.set({ rb: null, lu: null }, false);
  }

  // ── the right column: what is chosen says
  $effect(() => {
    droite = facts && view && !nothing ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });

  // ── the figures
  let width = $state(0);
  const narrow = $derived(width < 1200);
  const top = $derived.by(() => {
    if (!model || !facts) return null;
    const of = (short: boolean) => topline({ model, facts, group, narrow: short, words: { t, tn }, pending: data.grid !== 'there' });
    const long = of(false);
    // The short words as soon as the long ones would be cut.
    const { verdict, items } = lineFits(long.verdict, long.items, width) ? long : of(true);
    const page = `${base}/g/${enc(name)}`;
    const href = (id: string) =>
      id === 'alerts' ? keep(`${base}/alerts`) : id === 'unread' ? keep(page, { view: 'topics' }) : id === 'members' ? keep(page, { view: sharing ? 'topics' : 'members' }) : keep(page, { view: 'activity', rbview: 'table' });
    // Without the events, what is counted from them would be a false zero.
    if (data.noEvents) return { verdict: { niveau: 'mute' as const, nom: t('ghistoryTab.top.noEvents'), texte: t('ghistoryTab.top.noEventsText') }, items: [] };
    return { verdict, items: items.map((item) => ({ ...item, href: href(item.id) })) };
  });

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (table || !facts || !probe || nothing) return undefined;
    const { moment, story, caught } = facts;
    const { none, late, lanes } = probe;
    const left = !!probe.gone?.ribbons.length;
    const spans = story.moves.some((m) => m.exact);
    const lost = (view?.total.lost ?? 0) > 0;
    const idle = none || (probe.crowd ? probe.crowd.idle : lanes.some((l) => !l.held.length));
    const short = (long: Parameters<typeof t>[0], brief: Parameters<typeof t>[0]) => (narrow ? brief : long);
    const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
      [!(none || moment), stable, short('ghistoryTab.sign.stable', 'ghistoryTab.sign.stableShort')],
      [!(late || caught), ontime, 'ghistoryTab.sign.ontime'],
      // The band of the rebalances names its own two colours.
      [spans && left && !!probe.bands.move, out, 'ghistoryTab.sign.out'],
      [spans && !left, stopped, 'ghistoryTab.sign.stopped'],
      [spans && !left, absent, 'ghistoryTab.sign.absent'],
      [!spans && story.moves.length > 0 && !!probe.bands.move, arrival, 'ghistoryTab.sign.arrival'],
      [!!probe.changes, unsure, 'ghistoryTab.sign.changes'],
      [idle, probe.crowd && !none ? absentee : ring, none ? 'ghistoryTab.sign.nobody' : 'ghistoryTab.sign.idle'],
      [lanes.some((l) => l.member.leads), crown, 'ghistoryTab.sign.leader'],
      [!!moment, same, 'ghistoryTab.sign.same'],
      [!!moment, changed, 'ghistoryTab.sign.changed'],
      [!!moment && !none, share, short('ghistoryTab.sign.read', 'ghistoryTab.sign.readShort')],
      [none && lost, stuck, 'ghistoryTab.sign.lost'],
      // The plate says it where there is one.
      [!(none && lost) && (probe.unknown !== null && !view?.cut) || !!facts.unread, missing, 'ghistoryTab.sign.missing'],
      [late || !!caught, scale, short('ghistoryTab.sign.scale', 'ghistoryTab.sign.scaleShort')],
    ];
    const signs = all.filter(([drawn]) => drawn).map(([, signe, k]) => ({ signe, texte: t(k) }));
    for (const r of refs) signs.push({ signe: r.kind === 'cmp' ? dashed : solid, texte: r.label });
    if (compare.failed) signs.push({ signe: solid, texte: t('gactivity.cmp.failed') });
    return signs;
  });
</script>

{#snippet stable()}<Sign paint="url(#gh-rest)" />{/snippet}
{#snippet ontime()}<Sign paint="url(#gd-ok)" />{/snippet}
{#snippet out()}<Sign paint="url(#gh-go)" />{/snippet}
{#snippet back()}<Sign paint="url(#gh-come)" />{/snippet}
{#snippet arrival()}<Sign paint="url(#gh-seen)" />{/snippet}
{#snippet stopped()}<Sign kind="stuck" />{/snippet}
{#snippet stuck()}<Sign kind="stuck" />{/snippet}
{#snippet missing()}<Sign kind="missing" />{/snippet}
{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet absent()}<svg class="sign" width="20" height="12" viewBox="0 0 20 12" aria-hidden="true"><path class="line" d="M0 6H20" /></svg>{/snippet}
{#snippet ring()}<svg class="sign" width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect class="ring" x="0.7" y="0.7" width="22.6" height="10.6" rx="3" /></svg>{/snippet}
{#snippet absentee()}<svg class="sign" width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect class="ring quiet" x="0.7" y="0.7" width="22.6" height="10.6" rx="3" /></svg>{/snippet}
{#snippet crown()}<svg class="sign picto" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.crown}</svg>{/snippet}
{#snippet same()}<svg class="sign" width="14" height="14" viewBox="-10 -10 20 20" aria-hidden="true"><circle class="disc good" r="9" /><path class="tick" d="M-4 0l3 3.2 5-6" /></svg>{/snippet}
{#snippet changed()}<svg class="sign" width="14" height="14" viewBox="-10 -10 20 20" aria-hidden="true"><circle class="disc" r="9" /><path class="tick" d="M-3-3l6 6m0-6l-6 6" /></svg>{/snippet}
{#snippet share()}<svg class="sign" width="24" height="12" viewBox="0 0 24 12" aria-hidden="true"><rect class="due" width="24" height="12" rx="3" /><rect class="got" y="3" width="24" height="6" /></svg>{/snippet}

{#snippet unsure()}<svg class="sign" width="16" height="12" viewBox="0 0 16 12" aria-hidden="true"><rect class="unsure" x="0.7" y="0.7" width="14.6" height="10.6" rx="2" fill="url(#gh-seen)" /></svg>{/snippet}
{#snippet dashed()}<svg class="sign reference" width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><path d="M0 6H26" stroke-dasharray="5 3" /></svg>{/snippet}
{#snippet solid()}<svg class="sign reference" width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><path d="M0 6H26" /></svg>{/snippet}

{#snippet filter()}
  <FilterLine
    compact
    resume={showing.length === KINDS.length ? t('ghistoryTab.show.all') : t('ghistoryTab.show.some', { n: showing.length, total: KINDS.length })}
    groupes={[{ id: 'show', titre: t('ghistoryTab.show.title'), options: KINDS.map((id) => ({ id, titre: t(`ghistoryTab.show.${id}`) })) }]}
    actifs={showing.map((k) => `show:${k}`)}
    onchange={onshow}
    testids={Object.fromEntries(KINDS.map((k) => [`show:${k}`, `group-history-show-${k}`]))}
  />
{/snippet}
{#snippet head()}
  <span class="head">
    {#if !nothing}{@render filter()}{/if}
    <GroupFilter model={data.model} label={t('ghistoryTab.filter')} testid="group-history-filter" pending={data.pending} partial={data.partial} />
  </span>
{/snippet}
<svelte:window onkeydown={escape} />

{#snippet detail()}
  {#if facts && view && (pick || !data.noEvents)}<Detail {pick} {facts} {moves} model={pick?.kind === 'object' || pick?.kind === 'caught' ? view : model!} {events} commits={read?.commits ?? null} {cluster} {name} {base} {keep} {at} {group} />{/if}
{/snippet}

{#if top}
  <div class="figures" bind:clientWidth={width}><Indicators testid="group-history-top" verdict={top.verdict} items={top.items} /></div>
{/if}
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gactivity.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => (data.retry(), poll.reload())}>{t('gactivity.retry')}</button>
  </p>
{/if}
{#if facts}
  <ChoiceLine
    name="group-history"
    question={t('ghistoryTab.question')}
    vues={[
      { forme: 'drawing', id: 'ribbon', testid: 'group-rebalances-view-ribbon' },
      { forme: 'table', id: 'table', testid: 'group-rebalances-view-table' },
    ]}
    vue={table ? 'table' : 'ribbon'}
    onvue={(id) => router.set({ rbview: id === 'table' ? id : null, as: null }, false)}
  />
{/if}
<Card testid="group-history" plein legende={legend} filtre={!facts ? undefined : crowd ? head : table ? filter : undefined}>
  {#if nothing}
    <Empty testid="group-history-nothing" phrase={t('gactivity.filter.none', { q: router.query.get('q')?.trim() ?? '' })} action={{ texte: t('gactivity.filter.remove'), testid: 'group-history-nothing-clear', onclick: () => router.set({ q: null }, false) }} />
  {:else if !facts || !probe || !view}
    <Empty testid="group-history-reading" phrase={t('gactivity.reading')} />
  {:else}
    <DrawDefs />
    <div class="drawing" bind:this={drawing} data-testid={table ? undefined : 'group-ribbon'}>
    {#if table}
      <Table model={view} {facts} {moves} {group} choice={pick} {shown} {narrow} onpick={choose} />
    {:else}
      {#if !crowd}<div class="show">{@render filter()}</div>{/if}
      <DrawBox label={t('ghistoryTab.label')} minH={probe.minH} footH={28}>
        {#snippet foot(w, h)}
          <TimeMarks axis={frameOf(w, probe.minH).axis} y={h - 12} />
        {/snippet}
        {#snippet children(w, h)}
          {@const f = frameOf(w, h)}
          <Ground frame={f} />
          {#if f.bands.move}<Moves frame={f} chosen={pick?.kind === 'move' ? pick.id : null} changed={pick?.kind === 'changes'} onmove={(id) => choose({ kind: 'move', id })} onchanges={() => choose({ kind: 'changes' })} />{/if}
          {#if f.crowd}<Crowd frame={f} chosen={pick?.kind === 'object' ? pick.choice : null} onpick={(choice) => choose({ kind: 'object', choice })} />{:else if f.bands.who}<Who frame={f} chosen={pick?.kind === 'object' ? pick.choice : null} members={group.group?.members ?? []} onpick={(choice) => choose({ kind: 'object', choice })} />{/if}
          {#if f.bands.alert}<Rung frame={f} chosen={pick?.kind === 'fact' ? pick.key : null} onpick={(k) => (k === MORE_LINES ? router.set({ rbview: 'table' }, false) : choose({ kind: 'fact', key: k }))} />{/if}
          {#if f.bands.commit}<Commits frame={f} chosen={pick?.kind === 'commits'} onpick={() => choose({ kind: 'commits' })} />{/if}
          {#if f.bands.lag}<Late frame={f} {refs} {lostCells} />{/if}
          {#if data.grid !== 'there'}
            {#each [f.bands.who, f.bands.lag] as band, i (i)}
              {#if band}<Pending box={{ x: f.cols.a, y: band.y, w: f.read.x1 - f.cols.a, h: band.h }} failed={data.grid === 'failed'} onretry={() => data.retry()} />{/if}
            {/each}
          {/if}
          <Moment frame={f} />
          <TimeMarks axis={f.axis} y={h - 12} folded={view.cut ? { from: view.win.from, y0: f.bands.move?.y ?? 40, y1: h - 28 } : undefined} />
          {#if at === undefined}
            <g>
              <title>{t('ghistoryTab.changingTip')}</title>
              <text class="m" x={f.cols.v} y={h - 9} font-size="12">{t('ghistoryTab.changing')}</text>
            </g>
          {/if}
        {/snippet}
      </DrawBox>
    {/if}
    </div>
  {/if}
</Card>

<style>
  /* The box of the drawing keeps the height the card gives it; the filter is placed over its top margin. */
  .drawing {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .show {
    position: absolute;
    top: var(--s2);
    right: var(--s3);
    z-index: 1;
  }
  /* On a phone the drawing scrolls sideways: the filter has its own row above it. */
  @media (max-width: 700px) {
    .show {
      position: static;
      flex: none;
      align-self: flex-end;
      margin: var(--s2) var(--s2) 0;
    }
  }
  .reference {
    stroke: var(--muted);
    stroke-width: 1.6;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .sign {
    display: block;
  }
  .line {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .ring {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.4;
    stroke-dasharray: 4 3;
  }
  .ring.quiet {
    stroke: var(--border-strong);
  }
  .unsure {
    fill-opacity: 0.35;
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 3 3;
  }
  .disc {
    fill: var(--bad);
  }
  .disc.good {
    fill: var(--muted);
  }
  .tick {
    fill: none;
    stroke: var(--surface);
    stroke-width: 2.2;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .due {
    fill: color-mix(in srgb, var(--bad) 22%, var(--surface));
  }
  .got {
    fill: var(--warn);
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
