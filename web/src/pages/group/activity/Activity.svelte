<script lang="ts">
  // Consumer group › Activity: what happened, and since when. One drawing over one scale of time: the period, now, then what is to come,
  // band under band. This file only puts the bands together.
  import Keep from '../../../components/frame/Keep.svelte';
  import Deviation from '../../../components/Deviation.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import type { DashboardBlock } from '../../../lib/api';
  import { inPairs, paced } from '../../../lib/groupBytes';
  import { minutesAt } from '../../../lib/localDate';
  import Empty from '../../../components/frame/Empty.svelte';
  import Pending from '../Pending.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import { deviation } from '../../../lib/usual';
  import { tip } from '../../../lib/tip';
  import { dateTime } from '../../../lib/format';
  import { searchable } from '../../../lib/groupFilter';
  import { parseMarksScope } from '../../../lib/marks';
  import { atFault, readChoice } from '../../../lib/groupChoice';
  import { GroupCompare } from '../../../lib/groupCompare.svelte';
  import { crowdLines } from '../../../lib/groupCrowd';
  import { partitionKey } from '../../../lib/groupChoice';
  import { TOP } from '../../../lib/groupDay';
  import { dayStory } from './facts';
  import { t, tn } from '../../../lib/i18n';
  import { prefs } from '../../../lib/prefs.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import type { Snippet } from 'svelte';
  import type { TabProps } from '../tabs';
  import { groupAgain } from '../zoom.svelte';
  import CrowdMembers from './CrowdMembers.svelte';
  import CrowdTopics from './CrowdTopics.svelte';
  import Crossing from './Crossing.svelte';
  import Detail from './Detail.svelte';
  import { dayFrame, risesOf, type Chosen, type DayFrame } from './frame';
  import Flux from './Flux.svelte';
  import Marks from './Marks.svelte';
  import Members from './Members.svelte';
  import Partitions from './Partitions.svelte';
  import Tank from './Tank.svelte';
  import { topline } from './top';
  import Topics from './Topics.svelte';
  import Turns from './Turns.svelte';

  let { cluster, name, base, keep, at, shut, win, group, data, droite = $bindable(), onshown }: TabProps = $props();

  const model = $derived(data.model);
  // The drawing, its legend and what is chosen in it follow the filter; the answer, the figures and « Que faire ? » are of the whole.
  const shown = $derived(data.shown);
  const filtered = $derived(shown !== null && shown !== model);
  const nothing = $derived(filtered && !shown?.rows.length);
  // A part of a topic is drawn: the lines of the whole topics would not compare.
  const partial = $derived(!!shown?.topics.some((tp) => tp.rows.length < (model?.topics.find((m) => m.name === tp.name)?.rows.length ?? 0)));
  const looked = $derived(!!model && searchable(model, router.query.get('q') ?? ''));
  // The object of the address, else the one at fault.
  const picked = $derived(shown ? readChoice(router.query.get('lu'), shown) : null);
  // Without the partitions of a date long past, there is nothing to choose.
  const gone = $derived(at !== undefined && !!model && !model.rows.length);
  // Nobody reads a large group: the first line is the one to look at, not one partition among thousands.
  const first = $derived.by((): Chosen | null => {
    if (!shown?.crowd || shown.members.length) return null;
    const { by, rows } = crowdLines(shown, data.shownServed);
    const key = rows[0]?.key;
    return key === undefined ? null : by === 'partition' ? { kind: 'partition', key: partitionKey(shown.topics[0].name, Number(key)) } : { kind: by, key };
  });
  const chosen = $derived(gone || nothing ? null : (picked ?? first ?? (shown ? atFault(shown) : null)));
  $effect(() => onshown?.(chosen));
  const z = groupAgain(() => shown);
  const onpick = z.onpick;
  let drawing = $state<HTMLElement>();
  // The arrows go from one named object of the drawing to the next.
  function keys(e: KeyboardEvent) {
    if (!drawing?.contains(document.activeElement)) return;
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0;
    const picks = [...drawing.querySelectorAll<SVGGElement>('[data-testid="activity-pick"]')];
    const at = picks.indexOf(document.activeElement?.closest('[data-testid="activity-pick"]') as SVGGElement);
    if (!step || at < 0) return;
    e.preventDefault();
    picks[(at + step + picks.length) % picks.length].focus();
  }
  const compare = new GroupCompare({
    get cluster() { return cluster; },
    get name() { return name; },
    get at() { return at; },
    get win() { return win; },
    what: 'read',
    get topics() { return shown?.topics.map((tp) => tp.name) ?? []; },
    get columns() { return model?.win ?? null; },
    get crowd() { return !!model?.crowd; },
    get query() { return router.query.get('q')?.trim() ?? ''; },
  });
  const refs = $derived.by(() => {
    const out: { kind: 'cmp' | 'usual'; label: string; cells: (number | null)[] }[] = [];
    if (partial) return out;
    if (compare.cmp && compare.choice) out.push({ kind: 'cmp', label: t(`gactivity.cmp.${compare.choice}`), cells: compare.cmp });
    if (compare.usual) out.push({ kind: 'usual', label: t('gactivity.cmp.usual'), cells: compare.usual });
    return out;
  });
  // The marks are drawn here only when the address asks: the drawing by itself says nothing of the chronicle.
  const marks = $derived(router.query.has('marks') ? parseMarksScope(router.query.get('marks')) : 'none');
  const hyp = $derived(group.summary.catchup?.hypothesis ?? null);
  // The mean size of a message, for a group of one topic only.
  const size = $derived(model?.topics.length === 1 ? (model.topics[0].sizes?.read?.mean ?? null) : null);
  // The closest loss among the positions; live only.
  const loss = $derived.by(() => {
    if (at !== undefined) return null;
    let out: { ms: number; open: boolean } | null = null;
    const kept = filtered ? new Set(shown?.rows.map((r) => r.key)) : null;
    for (const p of group.positions ?? []) {
      if (kept && !kept.has(`${p.topic}|${p.partition}`)) continue;
      const ms = p.retention_left_ms;
      if (ms !== undefined && ms !== null && (!out || ms < out.ms)) out = { ms, open: !!p.retention_left_open };
    }
    return out;
  });
  // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member".
  const lost = $derived(!model?.members.length && !!group.coord_lost);
  // What the server could not judge is drawn grey, never red.
  const unjudged = $derived(group.summary.verdict?.name === 'unknown');
  const frameOf = (w: number, h: number): DayFrame => dayFrame({ served: data.shownServed, model: shown!, events: data.events, w, h, past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt, rising: filtered ? null : rising });
  // When the rise of a lag began, as the server dates it.
  const rising = $derived(group.summary.catchup?.trend === 'rising' && group.summary.catchup.since !== undefined ? group.summary.catchup.since / 1000 : null);

  const day = $derived(model ? dayStory(model, data.events) : null);
  const drawnDay = $derived(shown === model ? day : shown ? dayStory(shown, data.events) : null);
  // The short words as soon as the long ones would be cut.
  let width = $state(0);
  const top = $derived.by(() => {
    if (!model || !day) return null;
    const { total } = model;
    const volume = (read: number | null, produced: number | null) => paced([{ of: inPairs(total), read, produced }]);
    const of = (short: boolean) => topline({ model, story: day, detail: group, at, words: { t, tn }, rises: risesOf(model, day, rising), short, since: data.eventsSince, volume, pending: data.grid !== 'there' });
    const long = of(false);
    const { verdict, items } = lineFits(long.verdict, long.items, width) ? long : of(true);
    return { verdict, items: items.map(({ to, ...item }) => ({ ...item, href: keep(`${base}/g/${enc(name)}`, { view: to }) })) };
  });

  $effect(() => {
    droite = model ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });

  // In the column, under the object chosen: what the reading is against its habit, and the two curves to keep on the dashboard.
  const usual = $derived(at === undefined && ['pct', 'zero'].includes(deviation(group.summary.usual?.read)?.state ?? '') ? group.summary.usual?.read : undefined);
  const pinBlock = (measure: string) => ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [cluster], object: 'group', selection: { mode: 'names', names: [name] }, measure, reduce: 'each', window: 'now' }) as DashboardBlock;
  const pins = $derived(
    at === undefined
      ? [
          { block: pinBlock('group_read'), testid: 'group-pin-load', name: t('gactivity.pin.load') },
          { block: pinBlock('group_delay'), testid: 'group-pin-lag', name: t('gactivity.pin.delay') },
        ]
      : undefined,
  );

  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (!model || !shown || gone || nothing) return undefined;
    const lagging = shown.total.late > 0 || !!shown.spell;
    const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
      [true, produced, 'gactivity.sign.produced'],
      [shown.members.length > 0, read, 'gactivity.sign.read'],
      [lagging, unread, 'gactivity.sign.unread'],
      [shown.rows.some((r) => r.past > 0), missing, 'gactivity.sign.missing'],
      [(shown.total.lost ?? 0) > 0, stuck, 'gactivity.sign.stuck'],
      [true, scale, 'gactivity.sign.scale'],
      [at === undefined, estimate, 'gactivity.sign.estimate'],
    ];
    // With the grey lines in the legend too, the longest entry is said short where the line is narrow.
    const short = shown.manual || ((refs.length > 0 || compare.failed) && width < 1100);
    const signs = all.filter(([shown]) => shown).map(([, signe, key]) => ({ signe, texte: t(short && key === 'gactivity.sign.read' ? 'gactivity.sign.readShort' : key) }));
    for (const r of refs) signs.push({ signe: r.kind === 'cmp' ? dashed : solid, texte: r.label });
    if (compare.failed) signs.push({ signe: solid, texte: t('gactivity.cmp.failed') });
    return signs;
  });
</script>

{#snippet detail()}
  {#if shown && drawnDay && chosen}<Detail tabbed choice={chosen} model={shown} story={drawnDay} {group} {cluster} {name} {base} {keep} {at} {shut} pin={pins} />{:else if pins}<Keep pin={pins} />{/if}
  {@render kept()}
{/snippet}
{#snippet produced()}<Sign paint="url(#gd-produced)" />{/snippet}
{#snippet read()}<Sign kind="read" />{/snippet}
{#snippet unread()}<Sign kind="unread" />{/snippet}
{#snippet missing()}<Sign kind="missing" />{/snippet}
{#snippet stuck()}<Sign kind="stuck" />{/snippet}
{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet estimate()}<Sign kind="estimate" />{/snippet}
{#snippet dashed()}<svg class="ref" width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><path d="M0 6H26" stroke-dasharray="5 3" /></svg>{/snippet}
{#snippet solid()}<svg class="ref" width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><path d="M0 6H26" /></svg>{/snippet}

<svelte:window onkeydown={(e) => (keys(e), z.escape(e))} />

{#if top}
  <div class="figures" bind:clientWidth={width}><Indicators testid="group-activity-top" verdict={top.verdict} items={top.items} /></div>
{/if}
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gactivity.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('gactivity.retry')}</button>
  </p>
{/if}
{#snippet kept()}
  {#if usual}<p class="usual" data-testid="group-activity-usual">{t('gactivity.usualRead')} <Deviation figure={usual} unit="rate" /></p>{/if}
{/snippet}

<Card testid="group-activity" plein legende={legend}>
  {#if !model || !shown}
    <Empty testid="group-activity-reading" phrase={t('gactivity.reading')} />
  {:else if nothing}
    <Empty testid="group-activity-nothing" phrase={t('gactivity.filter.none', { q: router.query.get('q')?.trim() ?? '' })} action={{ texte: t('gactivity.filter.remove'), testid: 'group-filter-topic-clear', onclick: () => router.set({ q: null }, false) }} />
  {:else}
    <DrawDefs />
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" bind:this={drawing} onclick={z.outside}>
    <!-- In the corner of the drawing, over the column of the values. A group of one topic and a few members has nothing to look for. -->
    {#if looked}
      <div class="corner">
        <GroupFilter {model} label={t('gactivity.filter.short')} placeholder={t('gactivity.filter.short')} testid="group-filter-topic" pending={data.pending} partial={data.partial} />
      </div>
    {/if}
    <DrawBox label={t('gactivity.label')} minH={440}>
      {#snippet foot(w, h)}
        {@const f = frameOf(w, 500)}
        <TimeMarks axis={f.axis} y={h - 9} />
      {/snippet}
      {#snippet children(w, h)}
        {@const f = frameOf(w, h)}
        <Crossing {f} part="under" {lost} />
        {#if f.gone}
          <text class="m" data-testid="activity-gone" x={f.x.x0} y={TOP + 4}>{t('gactivity.gone')}</text>
          {#if f.y.turns}<Turns {f} since={data.eventsSince} />{/if}
        {:else}
          <Flux {f} hyp={filtered || model.curves ? null : hyp} {refs} />
          <Topics {f} {size} {chosen} {onpick} />
          {#if f.crowd && !(f.model.manual && f.model.members.length)}<CrowdMembers {f} {chosen} {onpick} {lost} {unjudged} />{:else}<Members {f} {chosen} {onpick} {lost} {unjudged} />{/if}
          {#if f.y.turns}<Turns {f} since={data.eventsSince} />{/if}
          {#if f.crowd}<CrowdTopics {f} {chosen} {onpick} />{:else}<Partitions {f} {chosen} {onpick} />{/if}
        {/if}
        <Tank {f} hyp={filtered ? null : hyp} stable={!filtered && group.summary.catchup?.state === 'keeping_pace'} {loss} {size} lostServed={data.shownServed?.total.lost?.slice(data.shownServed.hours - f.model.win.cols) ?? null} />
        <Crossing {f} part="over" {lost} {unjudged} corner={looked ? 168 : 0} />
        {#if marks !== 'none'}<Marks {f} items={data.chronicle} scope={marks} />{/if}
        {#if data.grid !== 'there'}
          {#each [f.y.flux, f.y.topics, f.y.members, f.y.partitions, f.y.tank] as band, i (i)}
            <Pending box={i ? { x: f.x.x0, y: band.y, w: f.x.x1 - f.x.x0, h: band.h } : { x: f.x.x0 - 28, y: band.y - 8, w: w - f.x.x0 + 28, h: band.h + 12 }} failed={data.grid === 'failed'} onretry={() => data.retry()} />
          {/each}
        {/if}
        <TimeMarks axis={f.axis} y={h - 9} folded={shown!.cut ? { from: shown!.win.from, y0: f.y.flux.y - 8, y1: h - 28 } : undefined} />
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
  .corner {
    position: absolute;
    z-index: 1;
    top: 0;
    right: 0;
  }
  .corner :global(.champ) {
    width: auto;
  }
  .corner :global(.field),
  .corner :global(.champ input) {
    box-sizing: border-box;
    flex: none;
    width: 168px;
  }
  /* What is said of the part read stays legible over the drawing. */
  .corner :global(.note) {
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .usual {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .ref {
    display: block;
    stroke: var(--muted);
    stroke-width: 1.6;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
