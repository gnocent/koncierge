<script lang="ts">
  // Consumer group › Description: who reads what, from which machine? One drawing, from the topic to the member; every rack is a place, at
  // the same height on both sides. This file reads what the drawing only adds words with, chooses, and puts the parts together.
  import ConnectorMentions from '../../../components/ConnectorMentions.svelte';
  import StreamMention from '../../../components/StreamMention.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import ClientsFacts from '../../../components/group/ClientsFacts.svelte';
  import StaticGone from '../../../components/group/StaticGone.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import FamilyDetail from '../../../components/group/draw/FamilyDetail.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { untrack } from 'svelte';
  import type { Snippet } from 'svelte';
  import { api } from '../../../lib/api';
  import type { ResourceAccess } from '../../../lib/api/security';
  import { dateTime } from '../../../lib/format';
  import { readChoice, type Chosen } from '../../../lib/groupChoice';
  import { story } from '../../../lib/groupDay';
  import { searchable } from '../../../lib/groupFilter';
  import { lineFits } from '../../../lib/topFit';
  import { count } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { memberShare } from '../../../lib/memberShare';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { brokerHref, topologyHref } from '../../../lib/topology';
  import { assignWords } from '../../../lib/topologyText';
  import ActivityDetail from '../activity/Detail.svelte';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { TabProps } from '../tabs';
  import { groupAgain } from '../zoom.svelte';
  import Core from './Core.svelte';
  import Zones from './Zones.svelte';
  import Crowd from './Crowd.svelte';
  import Detail from './Detail.svelte';
  import Flows from './Flows.svelte';
  import Lanes from './Lanes.svelte';
  import Machines from './Machines.svelte';
  import Reader from './Reader.svelte';
  import { paint, rackKey } from './paint';
  import { plan } from './plan';
  import { topline, type TopicInfo } from './top';
  import Topics from './Topics.svelte';

  let { cluster, name, base, keep, at, group, data, droite = $bindable() }: TabProps = $props();

  const model = $derived(data.model);
  // The drawing, its legend and what is chosen in it follow the filter; the answer and the figures are of the whole.
  const shown = $derived(data.shown);
  const share = $derived(memberShare(group));

  // ── the slow readings: each fails by itself, and nothing waits for them
  const slow = new Poll();
  let producers = $state.raw<Record<string, TopicInfo>>({});
  let retention = $state.raw<Record<string, number>>({});
  let access = $state.raw<ResourceAccess | null>(null);
  // The default of the brokers comes from a declaration, not from them.
  let accessDeclared = $state(false);
  // A large group: the flows with their detail take seconds, and its drawing says none of their words.
  const large = $derived((group.positions_total ?? 0) > 48 || (group.topics?.length ?? 0) > 4);
  const names = $derived(JSON.stringify((group.topics ?? []).map((x) => x.topic)));
  $effect(() => {
    const [c, n, d, topics, crowded] = [cluster, name, at, JSON.parse(names) as string[], large];
    untrack(() => ((producers = {}), (retention = {}), (access = null)));
    return untrack(() =>
      slow.start(
        async (signal) => {
          await Promise.allSettled([
            ...(crowded ? [] : [api.flow(c, { group: n }, d, signal).then((f) => {
              const out: Record<string, TopicInfo> = {};
              for (const tp of f.topics ?? []) {
                const from = (f.links ?? []).filter((l) => l.kind === 'produced' && l.target === tp.id);
                const who = (f.producers ?? []).filter((p) => from.some((l) => l.source === p.id));
                out[tp.name] = { meanSize: tp.mean_size, ...(who.some((p) => p.uncounted) ? {} : { producers: who.reduce((a, p) => a + p.count, 0) }) };
              }
              producers = out;
            })]),
            ...(crowded ? [] : topics).slice(0, 4).map((tp) =>
              api.topicConfig(c, tp, signal).then((r) => {
                const v = Number(r.items.find((i) => i.key === 'retention.ms')?.value);
                if (v > 0) retention = { ...retention, [tp]: v };
              }),
            ),
            ...(d === undefined ? [api.securityAccess(c, { resource: `group:${n}` }, signal).then((r) => ((access = r.resource ?? null), (accessDeclared = !!r.settings.declared?.allow_everyone)))] : []),
          ]);
        },
        d === undefined,
        60_000,
      ),
    );
  });
  const info = $derived(Object.fromEntries((group.topics ?? []).map(({ topic }) => [topic, { ...producers[topic], retentionMs: retention[topic] }])));

  // ── the choice: the member that must give a partition back, else the one that awaits one, else the latest, else the busiest
  const fallback = $derived.by<Chosen | null>(() => {
    if (!shown?.members.length) return null;
    // A large group: the machine at fault, the first of the list.
    // The reader of a manual group has no machine.
    if (shown.crowd) return shown.machines.length ? { kind: 'host', key: shown.machines[0].host } : { kind: 'member', key: shown.members[0].id };
    const of = (id: string) => share.members.find((m) => m.id === id);
    const worst = [...shown.members].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0) || (b.read ?? 0) - (a.read ?? 0))[0];
    const found = shown.members.find((m) => of(m.id)?.toGiveUp?.length) ?? shown.members.find((m) => of(m.id)?.waits.length) ?? worst;
    return { kind: 'member', key: found.id };
  });
  const picked = $derived(shown ? readChoice(router.query.get('lu'), shown) : null);
  const chosen = $derived(picked ?? fallback);
  const z = groupAgain(() => shown);
  const onpick = z.onpick;
  let drawing = $state<HTMLElement>();

  // ── the filter
  const query = $derived(router.query.get('q')?.trim() ?? '');
  const nothing = $derived(!!query && !!model?.rows.length && !shown?.rows.length);
  // At a date long past, the partitions are no longer kept.
  const gone = $derived(at !== undefined && !!model && !model.rows.length);

  let across = $state(1440);
  let wide = $state(0);
  // The short words as soon as the long ones would be cut.
  const top = $derived.by(() => {
    if (!model) return null;
    const of = (narrow: boolean) => topline({ model, share, group, access, accessDeclared, topics: info, at, narrow, phone: across < 600, words: { t, tn } });
    const long = of(false);
    return lineFits(long.verdict, long.items, across) ? long : of(true);
  });
  const page = (extra: Record<string, string | undefined>) => keep(`${base}/g/${enc(name)}`, extra);
  const items = $derived(
    (top?.items ?? []).map((i) => ({
      ...i,
      href: i.id === 'access' ? page({ view: 'access', axe: 'access' }) : i.id === 'team' ? (group.summary.team ? keep(`${base}/org`, { tab: 'teams', lu: `team:${group.summary.team}` }) : page({ view: 'access' })) : page({ view: 'members' }),
    })),
  );

  const planOf = (w: number, h: number) => plan({ model: shown!, share, group, w, h, chosen });
  const leader = $derived(group.roles?.leader);
  const broker = (id: number) => brokerHref(keep, base, id);
  const topology = (id: number) => topologyHref(keep, base, { side: 'brokers', pick: String(id) });

  $effect(() => {
    if (!model) return;
    droite = detail;
    return () => {
      droite = undefined;
    };
  });

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (!model || !shown || shown.crowd || gone || nothing) return undefined;
    const drawn = planOf(Math.max(900, wide), 0);
    const kinds = new Set(drawn.ribbons.map((r) => r.kind));
    const short = wide < 1100;
    // Past four racks they are folded: each lane writes its name, and the ribbons past the third share one grey.
    const named = shown.racks.length > 4 ? shown.racks.slice(0, 3) : shown.racks;
    const out: { signe: Snippet; texte: string; ton?: 'bad'; testid?: string }[] = named.map((r, i) => ({ signe: [rack0, rack1, rack2, rackN][Math.min(i, 3)], texte: i ? r : t('gdescription.rack', { rack: r }) }));
    if (named.length < shown.racks.length) out.push({ signe: rackN, texte: tn('gdescription.sign.moreRacks', shown.racks.length - named.length) });
    const add = (when: boolean, signe: Snippet, texte: string) => when && out.push({ signe, texte });
    add(kinds.has('crosses') && !shown.manual, crosses, t('gdescription.sign.crosses'));
    add(kinds.has('stays') && !shown.manual, stays, t(short ? 'gdescription.sign.staysShort' : 'gdescription.sign.stays'));
    add(!drawn.idle, thick, t(short ? 'gdescription.sign.thickShort' : 'gdescription.sign.thick'));
    add(shown.rows.some((r) => r.past > 0), missing, t(short ? 'gdescription.sign.pastShort' : 'gdescription.sign.past'));
    add(kinds.has('waits'), waits, t('gdescription.sign.waits'));
    // An assignment that took long is said in red, whatever the room.
    if (leader?.assign_ms !== undefined && leader.assign_slow && shown.members.some((m) => m.leads)) out.push({ signe: crown, texte: t('gdescription.sign.leader', { d: assignWords(leader.assign_ms) }), ton: 'bad', testid: 'group-assign-slow' });
    else add(shown.members.some((m) => m.leads), crown, leader?.assign_ms === undefined || short ? t('gdescription.sign.leaderShort') : t('gdescription.sign.leader', { d: assignWords(leader.assign_ms) }));
    add(kinds.has('unread'), unread, t('gdescription.sign.unread'));
    return out;
  });
  const first = $derived(shown ? paint(shown.racks[0] ?? null, shown.racks) : '');
</script>

{#snippet detail()}
  {#if shown}
    {#if chosen?.kind === 'family'}
      <FamilyDetail family={chosen.key} model={shown} />
    {:else if chosen && chosen.kind !== 'member'}
      <ActivityDetail choice={chosen} model={shown} story={story(shown, data.events)} {group} {cluster} {name} {base} {keep} {at} />
    {:else}
      <Detail choice={chosen} model={shown} {share} {group} {name} {base} {keep} />
    {/if}
  {/if}
  <div class="lines" data-testid="group-summary-lines">
    {#if group.clients || at !== undefined}<ClientsFacts clients={group.clients} now={group.at} past={at !== undefined} />{/if}
    <StaticGone gone={group.static_gone} reason={group.static_reason} now={group.at ?? Date.now()} />
    <ConnectorMentions {cluster} {base} group={name} row />
    {#if group.streams_app}<StreamMention {cluster} {base} {name} {at} {keep} row />{/if}
  </div>
{/snippet}

{#snippet rackSign(i: number)}
  {@const r = shown?.racks[i] ?? null}
  <svg width="18" height="12" aria-hidden="true"><rect x="0.7" y="0.7" width="16.6" height="10.6" rx="3" fill="url(#gt-rack{rackKey(r, shown?.racks ?? [])}-chip)" style:stroke={paint(r, shown?.racks ?? [])} stroke-width="1.4" /></svg>
{/snippet}
{#snippet rack0()}{@render rackSign(0)}{/snippet}
{#snippet rack1()}{@render rackSign(1)}{/snippet}
{#snippet rack2()}{@render rackSign(2)}{/snippet}
{#snippet rackN()}{@render rackSign(3)}{/snippet}
{#snippet band(colour: string, opacity: number)}<svg width="26" height="11" viewBox="0 0 26 11" aria-hidden="true"><path d="M0 1c10 0 14 3 26 3v7c-12 0-16-3-26-3z" style:fill={colour} {opacity} /></svg>{/snippet}
{#snippet crosses()}{@render band(first, 0.9)}{/snippet}
{#snippet stays()}{@render band(first, 0.4)}{/snippet}
{#snippet thick()}<Sign kind="ribbon" />{/snippet}
{#snippet missing()}<Sign kind="missing" />{/snippet}
{#snippet waits()}<svg width="26" height="12" aria-hidden="true"><path d="M0 6h26" style:stroke={first} stroke-width="2.5" stroke-dasharray="3 4" /></svg>{/snippet}
{#snippet crown()}<svg width="14" height="14" aria-hidden="true"><Pic name="crown" x={0} y={0} size={14} /></svg>{/snippet}
{#snippet unread()}<svg width="14" height="14" aria-hidden="true"><path d="M7 1v12" style:stroke="var(--bad)" stroke-width="3" stroke-linecap="round" /></svg>{/snippet}

{#snippet filter()}
  <span class="filter">
    {#if query && shown && model}<span class="kept" data-testid="group-desc-filtered">{t('gdescription.filtered', { n: count(shown.rows.length), total: count(model.rows.length) })}</span>{/if}
    <GroupFilter {model} label={t('gdescription.filter')} testid="group-desc-filter" pending={data.pending} partial={data.partial} />
  </span>
{/snippet}

<svelte:window onkeydown={z.escape} />

<div bind:clientWidth={across}>{#if top}<Indicators testid="group-description-top" verdict={top.verdict} {items} />{/if}</div>
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gdescription.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('gdescription.retry')}</button>
  </p>
{/if}
<Card testid="group-description" plein legende={legend} filtre={model && !shown?.crowd && searchable(model, query) ? filter : undefined}>
  {#if !model || !shown}
    <Empty testid="group-description-reading" phrase={t('gdescription.reading')} />
  {:else if gone}
    <Empty testid="group-description-gone" phrase={t('gdescription.gone')} />
  {:else if nothing}
    <Empty testid="group-description-nothing" phrase={t('gdescription.filterNone', { q: query })} action={{ texte: t('gdescription.filterRemove'), testid: model.crowd ? 'group-desc-filter-remove' : 'group-desc-filter-clear', onclick: () => router.set({ q: null }, false) }} />
  {:else if shown.crowd}
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" data-anchor="flow" data-testid="group-sankey" bind:this={drawing} onclick={z.outside}>
      <Crowd model={shown} {filter} {group} {chosen} {picked} {base} {keep} {onpick} />
    </div>
  {:else}
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" data-anchor="flow" data-testid="group-sankey" bind:this={drawing} bind:clientWidth={wide} onclick={z.outside}>
      <DrawBox label={t('gdescription.label')} minH={planOf(Math.max(900, wide), 0).minH}>
        {#snippet children(w, h)}
          {@const p = planOf(w, h)}
          <Lanes {p} model={shown!} part="back" href={broker} {onpick} />
          <Core {p} model={shown!} {group} part="back" chosen={!chosen} brokerLink={broker} {topology} />
          <Topics {p} part="back" {info} {chosen} {onpick} />
          <Machines lost={!shown.members.length && !!group.coord_lost} {p} model={shown!} part="back" {leader} epoch={share.epoch} {chosen} {onpick} />
          {#if p.reader}<Reader box={p.reader} model={shown!} part="back" {onpick} />{/if}
          <Flows {p} model={shown!} />
          <Topics {p} part="front" {info} {chosen} {onpick} />
          <Lanes {p} model={shown!} part="front" href={broker} {onpick} />
          <Machines lost={!shown.members.length && !!group.coord_lost} {p} model={shown!} part="front" {leader} epoch={share.epoch} {chosen} {onpick} />
          <Core {p} model={shown!} {group} part="front" chosen={!chosen} brokerLink={broker} {topology} />
          {#if p.reader}<Reader box={p.reader} model={shown!} part="front" small={p.tight} {onpick} />{/if}
          <Zones x={[p.x.t0, p.x.l1, p.x.r0, p.x.r1]} top={p.top} foot={p.foot} />
          <text class="m" x={p.x.t0} y="22">{t(shown!.topics.length > 1 ? 'gdescription.head.topics' : 'gdescription.head.topic')}</text>
          <text class="m" x={p.x.l0} y="22">{t(p.tight ? 'gdescription.head.partitionTight' : 'gdescription.head.partition')}</text>
          <text class="m" x={p.x.g0} y="22">{t('gdescription.head.group')}</text>
          <text class="m" x={p.x.r0} y="22">{t(p.reader ? 'gdescription.head.reader' : p.narrow || (model!.topics.length > 1 && p.x.r1 - p.x.r0 < 420) ? 'gdescription.head.machinesShort' : 'gdescription.head.machines')}</text>
        {/snippet}
      </DrawBox>
    </div>
  {/if}
</Card>

<style>
  /* The box of the drawing keeps the height the card gives it. */
  .drawing {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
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
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .lines {
    display: grid;
    gap: var(--s2);
    margin-top: var(--s2);
    min-width: 0;
    font-size: var(--t1);
  }
</style>
