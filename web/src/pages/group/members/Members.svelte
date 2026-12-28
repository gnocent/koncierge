<script lang="ts">
  // Consumer group › Members: who holds which partitions, and is the work well shared? One bar per member against one line, the fair share.
  // This file only puts the figures, the line of choice and the card together.
  import Card from '../../../components/frame/Card.svelte';
  import { countedTurns } from '../../../lib/countedTurns.ts';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import FamilyDetail from '../../../components/group/draw/FamilyDetail.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { paced } from '../../../lib/groupBytes';
  import { atFault } from '../../../lib/groupChoice';
  import { common } from '../../../lib/groupCrowd';
  import { dateTime } from '../../../lib/format';
  import { partitionKey, readChoice, type Chosen } from '../../../lib/groupChoice';
  import { matching, searchable } from '../../../lib/groupFilter';
  import type { RebalanceEvent } from '../../../lib/groupFacts';
  import type { Member } from '../../../lib/groupModel';
  import { count, DASH, list, per } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { memberShare } from '../../../lib/memberShare';
  import { brokerHref } from '../../../lib/topology';
  import { enc, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import type { Snippet } from 'svelte';
  import type { TabProps } from '../tabs';
  import { escapes, inVoid } from '../../../lib/zoomOn';
  import { groupAgain } from '../zoom.svelte';
  import Brokers from './Brokers.svelte';
  import Crowd from './Crowd.svelte';
  import { crowdGeometry, readShare } from './crowd';
  import Detail from './Detail.svelte';
  import { membersFrame, type Wide } from './frame';
  import Machines from './Machines.svelte';
  import Nobody from './Nobody.svelte';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Table from './Table.svelte';
  import { worst } from './seats';
  import { topline } from './top';
  import { arrived, work, type Base } from './work';

  let { cluster, name, base, keep, at, group, data, droite = $bindable() }: TabProps = $props();

  const model = $derived(data.model);
  const events = $derived(data.events as unknown as RebalanceEvent[]);
  const share = $derived(memberShare(group));
  const facts = $derived(model ? work({ model, share, group, events }) : null);
  // A large consumer group: to filter is to zoom, the drawing and the table follow the part kept. The figures stay those of the whole.
  const view = $derived(model?.crowd ? data.shown : model);
  const drawn = $derived(view === model ? facts : view ? work({ model: view, share, group, events }) : null);
  const sub = $derived(router.query.get('sub') === 'balance' ? 'balance' : 'chain');
  // The rows of a large group at a past date say no rate: its sums, those of the server, are what its bars count.
  const converges = $derived(!!facts && (facts.moves.length > 0 || (facts.epoch !== null && share.members.some((m) => m.behindEpoch))));
  const counted = $derived(!!facts && (model?.crowd ? facts.idle || converges || !model.members.every((m) => !m.partitions || m.produced !== null) : facts.base === 'partitions'));
  const axis = $derived<Base>(counted || router.query.get('axe') === 'partitions' ? 'partitions' : 'messages');

  // `member=<id>` is the older address of a member, still written by the advice and the flows.
  const asked = $derived(router.query.get('lu') ?? (router.query.get('member') ? `member:${router.query.get('member')}` : null));
  const picked = $derived(view ? readChoice(asked, view) : null);
  // The table of the balance of an ordinary group is not narrowed by the filter: a second click does nothing there.
  const z = groupAgain(() => (sub === 'chain' || model?.crowd ? view : null));
  // A link may choose a member by `member=`: the first click writes the choice in `lu=`.
  const outside = (e: Event) => {
    if (router.query.has('member') && inVoid(e)) router.set({ lu: null, member: null });
    else z.outside(e);
  };
  const onpick = (c: Chosen) => {
    if (router.query.has('member')) router.set({ member: null });
    z.onpick(c);
  };
  const onvoid = () => (router.query.has('member') ? router.set({ lu: null, member: null }) : z.close());
  let drawing = $state<HTMLElement>();
  function escape(e: KeyboardEvent) {
    if (router.query.has('member') && escapes(e)) router.set({ lu: null, member: null });
    else z.escape(e);
  }

  // Nobody to share between: the partitions that wait, and nothing to count the work in.
  const nobody = $derived(!!model && !model.members.length && model.rows.length > 0);
  // A date long past: the members are known, their partitions are not kept.
  const gone = $derived(at !== undefined && !!model?.members.length && !model.rows.length);

  // The filter of the card: what it does not keep fades, nothing moves.
  const crowd = $derived(!!view?.crowd);
  const query = $derived(router.query.get('q') ?? '');
  // The drawing of a large group has the field on the line of its headings.
  const cornered = $derived(crowd && sub === 'chain');
  const filtered = $derived(!!model && (model.crowd || sub === 'chain') && searchable(model, query));
  const kept = $derived(filtered && model && !model.crowd ? matching(model, query) : null);

  let screen = $state(1440);
  let wideBox = $state(0);
  const narrow = $derived(screen < 1360);

  // The short words as soon as the long ones would be cut: first in the figures, then in the answer.
  let across = $state(1440);
  const top = $derived.by(() => {
    if (!model || !facts) return null;
    const of = (narrow: boolean, wide: boolean) => topline({ model, work: facts, group, share, events, narrow, wide, words: { t, tn }, volume: paced });
    return [of(false, true), of(false, false)].find((x) => lineFits(x.verdict, x.items, across)) ?? of(true, false);
  });

  // A figure of what is not read leads to the lag; the others stay here.
  const OF_LAG = ['reads', 'unread', 'erased', 'waiting'];
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: keep(`${base}/g/${enc(name)}`, { view: OF_LAG.includes(i.id) ? 'topics' : 'members' }) })));

  // ── the right column: what is chosen, else the partition shown; without a member, the one that waits the most
  const detailed = $derived.by<Chosen | null>(() => {
    if (picked && picked.kind !== 'topic') return picked;
    if (view?.crowd) return view.members.length ? atFault(view) : families.length ? { kind: 'family', key: families[0].key } : null;
    const row = !view ? null : view.members.length ? (drawn?.shown ?? null) : worst(view.rows);
    return row ? { kind: 'partition', key: partitionKey(row.topic, row.partition) } : null;
  });
  const rebalances = $derived(countedTurns(data.events).map((e) => e.ts_hi / 1000));
  $effect(() => {
    if (!detailed) return;
    droite = detail;
    return () => {
      droite = undefined;
    };
  });

  // ── no one reads a large consumer group: its families that wait the most, then the others together
  const families = $derived.by(() => {
    if (!view?.crowd || view.members.length) return [];
    const of = new Map<string, { topics: number; lag: number | null; rows: typeof view.rows }>();
    for (const tp of view.topics) {
      const key = tp.family ?? tp.name;
      const f = of.get(key) ?? { topics: 0, lag: 0, rows: [] };
      f.topics++;
      f.lag = f.lag === null || tp.lag === null ? null : f.lag + tp.lag - (tp.lost ?? 0);
      f.rows.push(...tp.rows);
      of.set(key, f);
    }
    const stem = common([...of.keys()]).length;
    const all = [...of].map(([key, f]) => ({ key, name: key.slice(stem), ...f })).sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0));
    const most = wideBox > 1131 ? 10 : 6;
    if (all.length <= most + 1) return all;
    const rest = all.slice(most);
    const lag = rest.reduce<number | null>((a, f) => (a === null || f.lag === null ? null : a + f.lag), 0);
    return [...all.slice(0, most), { key: '', name: tn('gmembersTab.crowd.more', rest.length), topics: rest.reduce((a, f) => a + f.topics, 0), lag, rows: rest.flatMap((f) => f.rows) }];
  });

  // ── the value of a member of a large group: what it reads of what is produced for it when it is late
  const most = $derived(Math.max(0, ...(view?.members.map((m) => m.produced ?? 0) ?? [])));
  const valueOf = (m: Member) => {
    if (!m.partitions) return '0';
    const late = m.late && readShare(m, axis) < 1;
    const whole = axis === 'messages' ? per(m.produced, most) : count(m.partitions);
    if (!late) return whole;
    const done = axis === 'messages' ? per(m.read, most) : count(m.late);
    return narrow ? `${done}/${whole}` : `${done} / ${whole}`;
  };
  const crowdOf = (w: number, h: number) => crowdGeometry({ model: view!, whole: model!, base: axis, w, h, on: detailed?.kind === 'host' ? detailed.key : null, text: valueOf, wide: measure });

  // ── what the line of choice says of each axis
  const spread = (l: number[], say: (v: number) => string) => {
    if (!l.length) return '';
    const [a, b] = [Math.min(...l), Math.max(...l)];
    return say(a) === say(b) ? say(a) : t(Number.isInteger(a) && b - a === 1 ? 'gmembersTab.or' : 'gmembersTab.range', { a: say(a), b: say(b) });
  };
  const axes = $derived.by(() => {
    if (!model || !facts || sub !== 'chain' || !model.members.length) return undefined;
    const off = counted;
    // Of a large group, a member without partition produces nothing: that is not "not measured".
    const rates = model.members.map((m) => (model.crowd && !m.partitions ? 0 : m.produced));
    const known = rates.every((v) => v !== null);
    const most = Math.max(0, ...rates.map((v) => v ?? 0));
    const why = facts.idle ? t('gmembersTab.noProduced') : facts.moves.length || share.members.some((m) => m.behindEpoch) ? t('gmembersTab.converging') : t('gmembersTab.unmeasured');
    return [
      { value: 'messages', text: t('gmembersTab.messages'), tag: off || !known ? why : t('gmembersTab.produced', { v: spread(rates as number[], (v) => per(v, most)) }), testid: 'group-members-axis-messages', off, why: off ? why : undefined },
      { value: 'partitions', text: t('gmembersTab.partitions'), tag: t('gmembersTab.each', { v: spread(model.members.map((m) => m.partitions), (v) => String(v)) }), testid: 'group-members-axis-partitions' },
    ];
  });

  // ── what the drawing takes
  const stuck = $derived(new Map((group.summary.blocked ?? []).flatMap((b) => [b.partition, ...(b.others ?? [])].map((p) => [partitionKey(b.topic, p), { at: (b.since ?? 0) / 1000, least: !!b.no_commit }] as const))));
  const since = (m: Member) => arrived(m, events);
  const fresh = $derived(new Set(data.events.filter((e) => e.type === 'group_clients_changed').flatMap((e) => (Array.isArray(e.details.new) ? (e.details.new as string[]) : []))));
  const behindEpoch = $derived(new Set(share.members.filter((m) => m.behindEpoch).map((m) => m.id)));
  const measure: Wide = (text, size, bold) => textWidth(text, `${bold ? 600 : 400} ${size}px sans-serif`);
  const frameOf = (w: number, h: number) => membersFrame({ model: view!, work: drawn!, base: axis, chosen: picked, w, h, wide: measure });

  const nobodyLegend = $derived([{ signe: lateSign, texte: t('gmembersTab.sign.thickUnread') }]);

  // Only the signs of what is drawn.
  const crowdLegend = $derived.by(() => {
    if (!view || !facts || sub !== 'chain') return undefined;
    const late = view.total.late > 0;
    const orphans = view.members.length && !facts.moves.length ? view.rows.filter((r) => r.member === null).length : 0;
    const all: [boolean, Snippet, string][] = [
      [true, readSign, t(axis === 'messages' ? 'gmembersTab.sign.read' : 'gmembersTab.crowd.upToDate')],
      [late, unreadSign, t('gmembersTab.sign.unread')],
      [true, thickSign, t(axis === 'messages' ? 'gmembersTab.sign.thickMessages' : 'gmembersTab.sign.thickPartitions')],
      [late, lateSign, t('gmembersTab.sign.lateRibbon')],
      [view.members.some((m) => m.leads), leaderSign, t('gmembersTab.sign.leader')],
      [view.members.some((m) => m.rows.some((r) => stuck.has(partitionKey(r.topic, r.partition)))), stuckSign, t('gmembersTab.sign.stuck')],
      [orphans > 0, stuckSign, tn('gmembersTab.crowd.orphans', orphans)],
    ];
    return all.filter(([shown], i) => shown && all.findIndex(([on, , said]) => on && said === all[i][2]) === i).map(([, signe, texte]) => ({ signe, texte }));
  });
  const legend = $derived.by(() => {
    if (!model || !view || !facts || sub !== 'chain' || !view.members.length || gone || (model.crowd && query && !view.rows.length)) return undefined;
    if (crowd) return crowdLegend;
    const late = model.total.late > 0;
    const moves = facts.moves.length > 0;
    const unmeasured = model.rows.some((r) => r.member !== null && (r.produced === null || r.read === null));
    // The broker is written in the segments wide enough for it.
    const names = frameOf(Math.max(900, wideBox), 0).machines.some((p) => p.lines.some((l) => l.parts.some((s) => s.say === 'full' && s.row.leader !== null)));
    const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
      [true, readSign, facts.epoch !== null ? 'gmembersTab.sign.held' : 'gmembersTab.sign.read'],
      [late, unreadSign, 'gmembersTab.sign.unread'],
      [unmeasured, waitedSign, 'gmembersTab.sign.unmeasured'],
      [moves || stuck.size > 0 || (!moves && facts.orphans.length > 0), stuckSign, 'gmembersTab.sign.stuck'],
      [moves, waitedSign, 'gmembersTab.sign.waited'],
      [facts.hot.length > 0, hotSign, 'gmembersTab.sign.hot'],
      [names, brokerSign, 'gmembersTab.sign.broker'],
      [true, thickSign, axis === 'messages' ? 'gmembersTab.sign.thickMessages' : 'gmembersTab.sign.thickPartitions'],
      [late, lateSign, 'gmembersTab.sign.lateRibbon'],
      [model.members.some((m) => m.leads), leaderSign, 'gmembersTab.sign.leader'],
    ];
    return all.filter(([shown]) => shown).map(([, signe, key]) => ({ signe, texte: t(key) }));
  });
</script>

{#snippet detail()}
  {#if view && detailed?.kind === 'family'}<FamilyDetail family={detailed.key} model={view} />
  {:else if view && detailed}<Detail choice={detailed} model={view} {cluster} {name} {base} {keep} {at} {group} {rebalances} />{/if}
{/snippet}

{#snippet readSign()}<Sign paint="url(#mem-read)" />{/snippet}
{#snippet unreadSign()}<Sign kind="unread" />{/snippet}
{#snippet stuckSign()}<Sign kind="stuck" />{/snippet}
{#snippet waitedSign()}<Sign kind="missing" />{/snippet}
{#snippet hotSign()}<span class="two"><svg width="26" height="11" viewBox="0 0 26 11" aria-hidden="true"><path d="M0 1c10 0 14 3 26 3v7c-12 0-16-3-26-3z" style="fill: var(--series-1)" opacity="0.72" /></svg><Sign paint="url(#mem-hot)" /></span>{/snippet}
{#snippet brokerSign()}<svg width="13" height="13" aria-hidden="true"><Pic name="broker" x={0} y={0} size={13} /></svg>{/snippet}
{#snippet thickSign()}<svg width="26" height="11" viewBox="0 0 26 11" aria-hidden="true"><path d="M0 1c10 0 14 3 26 3v7c-12 0-16-3-26-3z" style="fill: var(--series-1)" opacity="0.45" /></svg>{/snippet}
{#snippet lateSign()}<svg width="26" height="11" viewBox="0 0 26 11" aria-hidden="true"><path d="M0 1c10 0 14 3 26 3v7c-12 0-16-3-26-3z" fill="url(#gd-late)" opacity="0.9" /></svg>{/snippet}
{#snippet leaderSign()}<svg width="14" height="14" aria-hidden="true"><Pic name="crown" x={0} y={0} size={14} /></svg>{/snippet}

<svelte:window onkeydown={escape} bind:innerWidth={screen} />

<div bind:clientWidth={across}>{#if top}<Indicators testid="group-members" verdict={top.verdict} {items} />{/if}</div>
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gmembersTab.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('gmembersTab.retry')}</button>
  </p>
{/if}
{#if model && !nobody && !gone}
  <ChoiceLine
    name="group-members"
    question={t(sub === 'chain' ? 'gmembersTab.question' : 'gmembersTab.table.question')}
    {axes}
    axe={axis}
    onaxe={(v) => router.set({ axe: v === 'partitions' ? v : null }, false)}
    vues={[
      { forme: 'drawing', id: 'chain', testid: 'group-sub-chain' },
      { forme: 'table', id: 'balance', testid: 'group-sub-balance' },
    ]}
    vue={sub}
    onvue={(id) => router.set({ sub: id === 'balance' ? id : null }, false)}
  />
{/if}
{#snippet corner()}
  <div class="corner">
    <GroupFilter model={data.model} label={t('gmembersTab.filter')} placeholder={t('gmembersTab.crowd.find')} testid="group-members-filter" pending={data.pending} partial={data.partial} />
  </div>
{/snippet}
{#snippet filter()}
  <span class="filter">
    {#if kept && model}<span class="kept" data-testid="group-members-filtered">{t('gmembersTab.filtered', { n: count(kept.size), total: count(model.rows.length) })}</span>{/if}
    <GroupFilter model={data.model} label={t('gmembersTab.filter')} testid="group-members-filter" pending={data.pending} partial={data.partial} />
  </span>
{/snippet}

{#if model}
  <DrawDefs />
  <svg class="paints" width="0" height="0" aria-hidden="true" focusable="false">
    <defs>
      <linearGradient id="mem-read" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="read" stop-opacity="0.2" /><stop offset="1" class="read" stop-opacity="0.62" /></linearGradient>
      <linearGradient id="mem-hot" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="read" stop-opacity="0.48" /><stop offset="1" class="read" stop-opacity="1" /></linearGradient>
      <linearGradient id="mem-count" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="counted" stop-opacity="0.3" /><stop offset="1" class="counted" stop-opacity="0.75" /></linearGradient>
      <linearGradient id="mem-flux" x1="0" x2="1"><stop offset="0" class="produced" stop-opacity="0.5" /><stop offset="1" class="produced" stop-opacity="0.16" /></linearGradient>
      <linearGradient id="mem-back" x1="0" x2="1"><stop offset="0" class="back" /><stop offset="1" class="back-end" /></linearGradient>
      <linearGradient id="mem-back-late" x1="0" x2="1"><stop offset="0" class="late" /><stop offset="1" class="late-end" /></linearGradient>
      <linearGradient id="mem-back-tired" x1="0" x2="1"><stop offset="0" class="tired" /><stop offset="1" class="tired-end" /></linearGradient>
    </defs>
  </svg>
{/if}
<Card testid={sub === 'chain' || nobody ? 'group-chain' : 'group-members-table'} plein legende={nobody ? nobodyLegend : sub === 'chain' && crowd ? crowdLegend : legend} filtre={filtered && !cornered ? filter : undefined}>
  {#if !model || !view}
    <Empty testid="group-members-reading" phrase={t('gmembersTab.reading')} />
  {:else if nobody}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing under" onclick={outside}>
      {#if cornered}{@render corner()}{/if}
      <DrawBox label={t('gmembersTab.nobody.label')} minH={540} minW={crowd ? 900 : Math.max(900, Math.min(10, view.rows.length) * 100 + 28)}>
        {#snippet children(w, h)}
          <Nobody {w} {h} rows={view.rows} families={crowd ? families : undefined} chosen={picked} {kept} href={(id) => brokerHref(keep, base, id)} lag={keep(`${base}/g/${enc(name)}`, { view: 'topics' })} {onpick} />
        {/snippet}
      </DrawBox>
    </div>
  {:else if model.crowd && query && !view.rows.length}
    <Empty testid="group-members-nothing" phrase={t('gactivity.filter.none', { q: query.trim() })} action={{ texte: t('gactivity.filter.remove'), testid: 'group-members-nothing-clear', onclick: () => router.set({ q: null }, false) }} />
  {:else if !model.members.length || !facts}
    <Empty testid="group-members-empty" phrase={t('gmembersTab.empty')} />
  {:else if gone}
    <div class="gone" data-testid="group-members-gone">
      <p>{t('gmembersTab.goneLong')}</p>
      <dl>
        {#each model.machines as m (m.host)}
          <dt><svg width="18" height="18" aria-hidden="true"><Pic name="machine" x={0} y={0} size={18} /></svg>{m.host || DASH}{#if m.rack}<span>{t('gmembersTab.rack', { rack: m.rack })}</span>{/if}</dt>
          <dd>{list(m.members.map((x) => x.label))}</dd>
        {/each}
      </dl>
    </div>
  {:else if sub === 'balance'}
    <div class="drawing" bind:this={drawing}>
      <Table model={view} whole={model} work={drawn ?? facts} choice={detailed} {narrow} dated={at !== undefined && group.group.type === 'consumer'} {behindEpoch} href={(id) => brokerHref(keep, base, id)} {onpick} />
    </div>
  {:else if crowd}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing under" bind:this={drawing} bind:clientWidth={wideBox} onclick={outside}>
      {@render corner()}
      <DrawBox label={t('gmembersTab.label')} minH={crowdOf(Math.max(900, wideBox), 420).h}>
        {#snippet children(w, h)}
          <Crowd c={crowdOf(w, h)} model={view} work={drawn ?? facts} base={axis} chosen={picked} {behindEpoch} {stuck} value={valueOf} href={(id) => brokerHref(keep, base, id)} {onpick} {onvoid} />
        {/snippet}
      </DrawBox>
    </div>
  {:else}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" bind:this={drawing} bind:clientWidth={wideBox} onclick={outside}>
      <DrawBox label={t('gmembersTab.label')} minH={frameOf(Math.max(900, wideBox), 0).h}>
        {#snippet children(w, h)}
          {@const f = frameOf(w, h)}
          <Brokers {f} model={view} {kept} href={(id) => brokerHref(keep, base, id)} />
          <Machines {f} model={view} work={drawn ?? facts} base={axis} chosen={picked} {stuck} {since} {fresh} {behindEpoch} {narrow} {kept} {onpick} />
        {/snippet}
      </DrawBox>
    </div>
  {/if}
</Card>

<style>
  .drawing {
    height: 100%;
  }
  .under {
    position: relative;
  }
  .corner {
    position: absolute;
    z-index: 1;
    top: 5px;
    right: 8px;
    display: flex;
    justify-content: flex-end;
  }
  .corner :global(.field) {
    flex-basis: 180px;
    width: 180px;
  }
  /* A phone has no free corner over the headings: the field takes its own line. */
  @media (max-width: 700px) {
    .corner {
      position: static;
      padding: var(--s2) var(--s2) 0;
    }
    .corner :global(.field) {
      flex: 1 1 auto;
      width: 100%;
    }
  }
  .gone {
    padding: var(--s4);
  }
  .gone p {
    margin: 0 0 var(--s4);
    color: var(--muted);
  }
  .gone dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: var(--s3) var(--s5);
    margin: 0;
  }
  .gone dt {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-weight: 600;
  }
  .gone dt span {
    color: var(--muted);
    font-weight: 400;
  }
  .gone dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .two {
    display: inline-flex;
    gap: var(--s1);
    align-items: center;
  }
  .filter {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .kept {
    color: var(--muted);
    font-size: var(--t2);
    white-space: nowrap;
  }
  @media (max-width: 700px) {
    .filter {
      flex-wrap: wrap;
      justify-content: flex-end;
    }
  }
  .paints {
    position: absolute;
    overflow: hidden;
  }
  .read {
    stop-color: var(--series-2);
  }
  .produced {
    stop-color: var(--series-1);
  }
  .counted {
    stop-color: var(--muted);
  }
  .back {
    stop-color: color-mix(in srgb, var(--series-1) 4%, var(--surface));
  }
  .back-end {
    stop-color: color-mix(in srgb, var(--series-1) 10%, var(--surface));
  }
  .late {
    stop-color: color-mix(in srgb, var(--bad) 4%, var(--surface));
  }
  .late-end {
    stop-color: color-mix(in srgb, var(--bad) 14%, var(--surface));
  }
  .tired {
    stop-color: color-mix(in srgb, var(--warn) 6%, var(--surface));
  }
  .tired-end {
    stop-color: color-mix(in srgb, var(--warn) 24%, var(--surface));
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
